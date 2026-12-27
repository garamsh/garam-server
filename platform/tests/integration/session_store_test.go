package integration_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

func TestSessionStore_RoundTrip(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	users := userpg.New(p)
	s := authnpg.NewSessionStore(p)
	userGRN := grnOf("user", "ada")
	require.NoError(t, users.Create(ctx, user.New(userGRN, "ada")))

	token, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, s.Create(ctx, token, authn.NewSession(userGRN, time.Hour)))

	got, err := s.Get(ctx, token)
	require.NoError(t, err)
	assert.Equal(t, userGRN, got.User)

	_, err = s.Get(ctx, "unknown-token")
	assert.ErrorIs(t, err, authn.ErrSessionNotFound)

	// Expired sessions behave as absent.
	stale, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, s.Create(ctx, stale, authn.NewSession(userGRN, -time.Hour)))
	_, err = s.Get(ctx, stale)
	assert.ErrorIs(t, err, authn.ErrSessionNotFound)

	require.NoError(t, s.Delete(ctx, token))
	_, err = s.Get(ctx, token)
	assert.ErrorIs(t, err, authn.ErrSessionNotFound)
	// Delete is idempotent.
	require.NoError(t, s.Delete(ctx, token))
}

// TestSessionStore_CreatePrunesExpired holds that an expired session's
// row is removed rather than merely read as absent, which is what bounds
// the table across every sign-in ever made. The row is read from the
// table, because Get declines an expired session either way.
//
// The standing session is the control, and it is created before the
// sweeping call rather than by it: a session the same statement inserts
// is out of reach of that statement's delete, so it would survive a
// sweep that took the whole table with it and prove nothing.
func TestSessionStore_CreatePrunesExpired(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	users := userpg.New(p)
	s := authnpg.NewSessionStore(p)
	userGRN := grnOf("user", "ada")
	require.NoError(t, users.Create(ctx, user.New(userGRN, "ada")))

	standing, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, s.Create(ctx, standing, authn.NewSession(userGRN, time.Hour)))

	stale, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, s.Create(ctx, stale, authn.NewSession(userGRN, -time.Hour)))
	// The row survives its own create; the next one is what removes it.
	require.Equal(t, 1, countRows(t, p,
		"SELECT count(*) FROM sessions WHERE token_hash = $1", authn.HashToken(stale)))

	fresh, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, s.Create(ctx, fresh, authn.NewSession(userGRN, time.Hour)))

	assert.Equal(t, 0, countRows(t, p,
		"SELECT count(*) FROM sessions WHERE token_hash = $1", authn.HashToken(stale)),
		"the expired session was pruned")
	assert.Equal(t, 1, countRows(t, p,
		"SELECT count(*) FROM sessions WHERE token_hash = $1", authn.HashToken(standing)),
		"a session that is still live outlives the sweep")
	assert.Equal(t, 1, countRows(t, p,
		"SELECT count(*) FROM sessions WHERE token_hash = $1", authn.HashToken(fresh)))
}

// signedInThen is when the person of a test's device signed in.
var signedInThen = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// openDevice opens a device session for the user, bound to key.
func openDevice(t *testing.T, p *pgxpool.Pool, userGRN grn.GRN, key, deviceName string) (authn.CLITokens, *authn.Session) {
	t.Helper()
	tokens, err := authn.NewDeviceTokens(time.Now())
	require.NoError(t, err)
	session, err := authnpg.NewAuthorizationCodeStore(p).OpenDevice(context.Background(), userGRN, "desktop", key, deviceName, signedInThen, "", tokens)
	require.NoError(t, err)
	return tokens, session
}

// deviceFixture is a person and the store a device's session lives in.
func deviceFixture(t *testing.T) (*pgxpool.Pool, *authnpg.SessionStore, grn.GRN) {
	t.Helper()
	p := pool(t)
	userGRN := grnOf("user", "ada")
	require.NoError(t, userpg.New(p).Create(context.Background(), user.New(userGRN, "ada")))
	return p, authnpg.NewSessionStore(p), userGRN
}

func TestSessionStore_ADevicesRefreshTokenBuysTheNextPairOnlyForItsKeyAndIsNotSpentByAnother(t *testing.T) {
	ctx := context.Background()
	p, s, userGRN := deviceFixture(t)
	tokens, _ := openDevice(t, p, userGRN, "key-a-"+strings.Repeat("a", 37), "Ada's laptop")

	next, err := authn.NewDeviceTokens(time.Now())
	require.NoError(t, err)
	_, err = s.RefreshDevice(ctx, tokens.Refresh, "desktop", "key-b-"+strings.Repeat("b", 37), next)
	assert.ErrorIs(t, err, authn.ErrRefreshTokenNotLive, "another key's refresh")

	_, err = s.Refresh(ctx, tokens.Refresh, next)
	assert.ErrorIs(t, err, authn.ErrRefreshTokenNotLive, "a bound session is not refreshed as a CLI's, without its key")

	refreshed, err := s.RefreshDevice(ctx, tokens.Refresh, "desktop", "key-a-"+strings.Repeat("a", 37), next)
	require.NoError(t, err, "the refresh by the other key left the token unspent")
	assert.Equal(t, "key-a-"+strings.Repeat("a", 37), refreshed.Key)

	_, err = s.RefreshDevice(ctx, next.Refresh, "desktop", "key-a-"+strings.Repeat("a", 37), deviceTokens(t))
	assert.NoError(t, err, "the next token buys the pair after it")
}

func TestSessionStore_ADeviceUnusedForNinetyDaysCannotRefresh(t *testing.T) {
	ctx := context.Background()
	p, s, userGRN := deviceFixture(t)
	key := "key-a-" + strings.Repeat("a", 37)
	tokens, opened := openDevice(t, p, userGRN, key, "")
	assert.WithinDuration(t, time.Now().Add(90*24*time.Hour), tokens.RefreshExpiresAt, time.Minute,
		"a device's refresh token is made to last 90 days")
	assert.WithinDuration(t, time.Now().Add(90*24*time.Hour), opened.RefreshExpiresAt, time.Minute)

	// 90 days pass without a use: its refresh token is the one that
	// lapsed.
	_, err := p.Exec(ctx, `UPDATE sessions SET refresh_expires_at = now() - interval '1 second' WHERE id = $1`, opened.ID)
	require.NoError(t, err)
	next, err := authn.NewDeviceTokens(time.Now())
	require.NoError(t, err)
	_, err = s.RefreshDevice(ctx, tokens.Refresh, "desktop", key, next)
	assert.ErrorIs(t, err, authn.ErrRefreshTokenNotLive)
}

func TestSessionStore_AListedDeviceAnswersItsNameAndLastUse(t *testing.T) {
	ctx := context.Background()
	p, s, userGRN := deviceFixture(t)
	key := "key-a-" + strings.Repeat("a", 37)
	tokens, _ := openDevice(t, p, userGRN, key, "Ada's laptop")

	listed, err := s.List(ctx, userGRN)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, "Ada's laptop", listed[0].DeviceName)
	assert.Equal(t, key, listed[0].Key)
	opened := listed[0].LastUsedAt
	assert.WithinDuration(t, time.Now(), opened, time.Minute)

	time.Sleep(20 * time.Millisecond)
	next, err := authn.NewDeviceTokens(time.Now())
	require.NoError(t, err)
	_, err = s.RefreshDevice(ctx, tokens.Refresh, "desktop", key, next)
	require.NoError(t, err)
	listed, err = s.List(ctx, userGRN)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.True(t, listed[0].LastUsedAt.After(opened), "a refresh moves the last use")
}

// A native client's session made before sessions were bound to a key has
// the client's id for its name and no key. The CLI's refresh must not
// carry it on, or the key binding is a door with a second, unlocked one.
func TestSessionStore_ALegacyNativeSessionIsNotRefreshedWithoutAKey(t *testing.T) {
	ctx := context.Background()
	p, _, userGRN := deviceFixture(t)
	s := authnpg.NewSessionStore(p).WithNativeClients([]string{"desktop"})

	legacy, err := authn.NewCLITokens(time.Now())
	require.NoError(t, err)
	insertUnbound(t, p, userGRN, "desktop", legacy)
	cli, err := authn.NewCLITokens(time.Now())
	require.NoError(t, err)
	insertUnbound(t, p, userGRN, "ada-laptop", cli)

	next, err := authn.NewCLITokens(time.Now())
	require.NoError(t, err)
	_, err = s.Refresh(ctx, legacy.Refresh, next)
	assert.ErrorIs(t, err, authn.ErrRefreshTokenNotLive, "a native client's unbound session is refused the key-less refresh")
	_, err = s.RefreshDevice(ctx, legacy.Refresh, "desktop", "key-a-"+strings.Repeat("a", 37), next)
	assert.ErrorIs(t, err, authn.ErrRefreshTokenNotLive, "and no key claims an unbound session")

	_, err = s.Refresh(ctx, cli.Refresh, next)
	assert.NoError(t, err, "the CLI's own session is refreshed as before")
}

func TestSessionStore_ADevicesRefreshTokenIsNotSpentForAnotherClient(t *testing.T) {
	ctx := context.Background()
	p, s, userGRN := deviceFixture(t)
	key := "key-a-" + strings.Repeat("a", 37)
	tokens, _ := openDevice(t, p, userGRN, key, "")
	next, err := authn.NewDeviceTokens(time.Now())
	require.NoError(t, err)
	_, err = s.RefreshDevice(ctx, tokens.Refresh, "other", key, next)
	assert.ErrorIs(t, err, authn.ErrRefreshTokenNotLive)
	_, err = s.RefreshDevice(ctx, tokens.Refresh, "desktop", key, next)
	assert.NoError(t, err, "the other client's attempt left the token unspent")
}

// A device whose answer was lost holds the token it spent and no other.
func TestSessionStore_ADevicesSpentRefreshTokenIsTakenOnceMoreWithinAMinute(t *testing.T) {
	ctx := context.Background()
	p, s, userGRN := deviceFixture(t)
	key := "key-a-" + strings.Repeat("a", 37)
	tokens, _ := openDevice(t, p, userGRN, key, "")
	lost, again, after := deviceTokens(t), deviceTokens(t), deviceTokens(t)
	_, err := s.RefreshDevice(ctx, tokens.Refresh, "desktop", key, lost)
	require.NoError(t, err)

	_, err = s.RefreshDevice(ctx, tokens.Refresh, "desktop", "key-b-"+strings.Repeat("b", 37), again)
	assert.ErrorIs(t, err, authn.ErrRefreshTokenNotLive, "another key's retry")
	_, err = s.RefreshDevice(ctx, tokens.Refresh, "desktop", key, again)
	require.NoError(t, err)

	_, err = s.RefreshDevice(ctx, tokens.Refresh, "desktop", key, after)
	assert.ErrorIs(t, err, authn.ErrRefreshTokenNotLive, "it is taken once more and no further")
	_, err = s.RefreshDevice(ctx, lost.Refresh, "desktop", key, after)
	assert.ErrorIs(t, err, authn.ErrRefreshTokenNotLive, "the pair of the lost answer is dead")
	_, err = s.Get(ctx, lost.Access)
	assert.Error(t, err, "its access token too")
	_, err = s.RefreshDevice(ctx, again.Refresh, "desktop", key, after)
	assert.NoError(t, err)
}

func TestSessionStore_ADevicesSpentRefreshTokenIsDeadOnceTheNextOneIsSpent(t *testing.T) {
	ctx := context.Background()
	p, s, userGRN := deviceFixture(t)
	key := "key-a-" + strings.Repeat("a", 37)
	tokens, _ := openDevice(t, p, userGRN, key, "")
	second, third := deviceTokens(t), deviceTokens(t)
	_, err := s.RefreshDevice(ctx, tokens.Refresh, "desktop", key, second)
	require.NoError(t, err)
	_, err = s.RefreshDevice(ctx, second.Refresh, "desktop", key, third)
	require.NoError(t, err)

	_, err = s.RefreshDevice(ctx, tokens.Refresh, "desktop", key, deviceTokens(t))
	assert.ErrorIs(t, err, authn.ErrRefreshTokenNotLive)
}

func TestSessionStore_ADevicesSpentRefreshTokenIsDeadAMinuteLater(t *testing.T) {
	ctx := context.Background()
	p, s, userGRN := deviceFixture(t)
	key := "key-a-" + strings.Repeat("a", 37)
	tokens, opened := openDevice(t, p, userGRN, key, "")
	_, err := s.RefreshDevice(ctx, tokens.Refresh, "desktop", key, deviceTokens(t))
	require.NoError(t, err)
	var left time.Duration
	require.NoError(t, p.QueryRow(ctx,
		`SELECT previous_refresh_until - now() FROM sessions WHERE id = $1`, opened.ID).Scan(&left))
	assert.InDelta(t, time.Minute, left, float64(10*time.Second))

	execSQL(t, p, `UPDATE sessions SET previous_refresh_until = now() - interval '1 second'`)
	_, err = s.RefreshDevice(ctx, tokens.Refresh, "desktop", key, deviceTokens(t))
	assert.ErrorIs(t, err, authn.ErrRefreshTokenNotLive)
}

// The later of two refreshes of one token is a retry like any other.
func TestSessionStore_TwoRefreshesOfOneDeviceTokenLeaveOnePairLive(t *testing.T) {
	ctx := context.Background()
	p, s, userGRN := deviceFixture(t)
	key := "key-a-" + strings.Repeat("a", 37)
	tokens, _ := openDevice(t, p, userGRN, key, "")
	pairs := []authn.CLITokens{deviceTokens(t), deviceTokens(t)}

	errs := make(chan error, len(pairs))
	for _, next := range pairs {
		go func() {
			_, err := s.RefreshDevice(ctx, tokens.Refresh, "desktop", key, next)
			errs <- err
		}()
	}
	for range pairs {
		require.NoError(t, <-errs)
	}
	live := 0
	for _, pair := range pairs {
		if _, err := s.Get(ctx, pair.Access); err == nil {
			live++
		}
	}
	assert.Equal(t, 1, live)
}

func deviceTokens(t *testing.T) authn.CLITokens {
	t.Helper()
	tokens, err := authn.NewDeviceTokens(time.Now())
	require.NoError(t, err)
	return tokens
}

// insertUnbound stores a CLI session no key is bound to, as a native
// client's was made before ADR-0370.
func insertUnbound(t *testing.T, p *pgxpool.Pool, userGRN grn.GRN, name string, tokens authn.CLITokens) {
	t.Helper()
	_, err := p.Exec(context.Background(), `INSERT INTO sessions
	  (token_hash, user_grn, created_at, expires_at, kind, name, refresh_hash, refresh_expires_at)
	  VALUES ($1, $2, now(), $3, 'cli', $4, $5, $6)`,
		authn.HashToken(tokens.Access), userGRN.String(), tokens.AccessExpiresAt, name,
		authn.HashToken(tokens.Refresh), tokens.RefreshExpiresAt)
	require.NoError(t, err)
}

// A device's session keeps when its person signed in, which is not when
// the device was let in, and a refresh leaves it.
func TestSessionStore_ADevicesSessionIsSignedInWhenItsPersonWas(t *testing.T) {
	ctx := context.Background()
	p, s, userGRN := deviceFixture(t)
	key := "key-a-" + strings.Repeat("a", 37)
	tokens, _ := openDevice(t, p, userGRN, key, "Ada's laptop")
	held, err := s.Get(ctx, tokens.Access)
	require.NoError(t, err)
	assert.True(t, held.SignedInAt.Equal(signedInThen), held.SignedInAt)

	next, err := authn.NewDeviceTokens(time.Now())
	require.NoError(t, err)
	_, err = s.RefreshDevice(ctx, tokens.Refresh, "desktop", key, next)
	require.NoError(t, err)
	held, err = s.Get(ctx, next.Access)
	require.NoError(t, err)
	assert.True(t, held.SignedInAt.Equal(signedInThen), held.SignedInAt)

	// One that keeps no such time was signed in at none.
	execSQL(t, p, `UPDATE sessions SET authenticated_at = NULL`)
	held, err = s.Get(ctx, next.Access)
	require.NoError(t, err)
	assert.True(t, held.SignedInAt.IsZero())
}
