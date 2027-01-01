package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/keptsecret"
	keptsecretpg "github.com/garamsh/garam-server/platform/internal/keptsecret/postgres"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

type keptWorld struct {
	pool     *pgxpool.Pool
	store    *keptsecretpg.Store
	org      grn.GRN
	ada, bob grn.GRN
}

func newKeptWorld(t *testing.T) keptWorld {
	t.Helper()
	p := pool(t)
	users := userpg.New(p)
	return keptWorld{
		pool: p, store: keptsecretpg.New(p, sealpg.NewKeySpace(p, spaceKeys(t))), org: newPolicyOrg(t, p),
		ada: createPerson(t, users, "keptada"), bob: createPerson(t, users, "keptbob"),
	}
}

// invitationOf is a kept invitation's answer, whose token is words.
func invitationOf(words string) string {
	return `{"invitation":{"token":"` + words + `"}}`
}

// keep keeps a secret for person whose token is words.
func (w keptWorld) keep(t *testing.T, person grn.GRN, words string, until time.Time) keptsecret.Secret {
	t.Helper()
	kept, err := w.store.Keep(context.Background(), keptsecret.New{
		Org: w.org, For: person, Bot: scopedGRN("acme", "bot", "helper"),
		Operation: keptsecret.CreateInvitation, Of: "grn:acme//invitation/one",
		Until: until, Answer: []byte(invitationOf(words)),
	})
	require.NoError(t, err)
	return kept
}

func TestKeptSecret_IsTakenOnceByWhomItWaitsFor(t *testing.T) {
	ctx := context.Background()
	w := newKeptWorld(t)
	kept := w.keep(t, w.ada, secret, time.Time{})

	waiting, err := w.store.Waiting(ctx, w.org, w.ada)
	require.NoError(t, err)
	require.Equal(t, []keptsecret.Secret{kept}, waiting)

	others, err := w.store.Waiting(ctx, w.org, w.bob)
	require.NoError(t, err)
	assert.Empty(t, others)
	_, err = w.store.Find(ctx, w.org, w.bob, kept.ID)
	assert.ErrorIs(t, err, keptsecret.ErrNotFound)
	_, err = w.store.Take(ctx, w.org, w.bob, kept.ID)
	assert.ErrorIs(t, err, keptsecret.ErrNotFound)
	_, err = w.store.Take(ctx, scopedGRN("other", "org", "other"), w.ada, kept.ID)
	assert.ErrorIs(t, err, keptsecret.ErrNotFound)
	_, err = w.store.Take(ctx, w.org, w.ada, "not-an-id")
	assert.ErrorIs(t, err, keptsecret.ErrNotFound)

	var stored []byte
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT answer FROM kept_secrets`).Scan(&stored))
	assert.NotContains(t, string(stored), secret, "the answer is stored sealed")

	_, err = w.store.Read(ctx, w.org, w.bob, kept.ID)
	assert.ErrorIs(t, err, keptsecret.ErrNotFound)
	read, err := w.store.Read(ctx, w.org, w.ada, kept.ID)
	require.NoError(t, err)
	assert.JSONEq(t, invitationOf(secret), string(read))

	found, err := w.store.Find(ctx, w.org, w.ada, kept.ID)
	require.NoError(t, err)
	assert.Equal(t, kept, found)
	answer, err := w.store.Take(ctx, w.org, w.ada, kept.ID)
	require.NoError(t, err)
	assert.JSONEq(t, invitationOf(secret), string(answer))
	_, err = w.store.Take(ctx, w.org, w.ada, kept.ID)
	assert.ErrorIs(t, err, keptsecret.ErrNotFound)
}

func TestKeptSecret_IsGoneWhenWhatItOpensEndsAndAfterADay(t *testing.T) {
	ctx := context.Background()
	w := newKeptWorld(t)

	day := w.keep(t, w.ada, "a", time.Time{})
	assert.InDelta(t, keptsecret.Longest.Seconds(), day.ExpiresAt.Sub(day.CreatedAt).Seconds(), 1)
	later := w.keep(t, w.ada, "b", day.CreatedAt.Add(48*time.Hour))
	assert.InDelta(t, keptsecret.Longest.Seconds(), later.ExpiresAt.Sub(later.CreatedAt).Seconds(), 1)
	ended := w.keep(t, w.ada, "c", day.CreatedAt.Add(-time.Minute))

	waiting, err := w.store.Waiting(ctx, w.org, w.ada)
	require.NoError(t, err)
	assert.Len(t, waiting, 2)
	_, err = w.store.Find(ctx, w.org, w.ada, ended.ID)
	assert.ErrorIs(t, err, keptsecret.ErrNotFound)
	_, err = w.store.Read(ctx, w.org, w.ada, ended.ID)
	assert.ErrorIs(t, err, keptsecret.ErrNotFound)
	_, err = w.store.Take(ctx, w.org, w.ada, ended.ID)
	assert.ErrorIs(t, err, keptsecret.ErrNotFound)

	require.NoError(t, w.store.Forget(ctx))
	var rows int
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT count(*) FROM kept_secrets`).Scan(&rows))
	assert.Equal(t, 2, rows, "what has expired alone is deleted")
}

func TestKeptSecret_GoesWithTheAccountItWaitsFor(t *testing.T) {
	ctx := context.Background()
	w := newKeptWorld(t)
	w.keep(t, w.ada, "a", time.Time{})
	stays := w.keep(t, w.bob, "b", time.Time{})

	accounts := accountpg.New(w.pool, keySpace(t, w.pool))
	_, _, err := accounts.Request(ctx, w.ada)
	require.NoError(t, err)
	execSQL(t, w.pool, `UPDATE users SET deletion_requested_at = deletion_requested_at - interval '7 days',
		deletion_due_at = deletion_due_at - interval '7 days' WHERE grn = $1`, w.ada.String())
	require.NoError(t, accounts.Erase(ctx, w.ada))

	var left []string
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT array_agg(for_grn) FROM kept_secrets`).Scan(&left))
	assert.Equal(t, []string{stays.For.String()}, left)
}

func TestKeptSecret_AnAnswerOfTheWrongShapeIsNotKept(t *testing.T) {
	w := newKeptWorld(t)
	_, err := w.store.Keep(context.Background(), keptsecret.New{
		Org: w.org, For: w.ada, Bot: scopedGRN("acme", "bot", "helper"),
		Operation: keptsecret.CreateInstance, Of: "grn:acme/iam/instance/one",
		Answer: []byte(`{"instance":{},"registration":{"registrationToken":"t"}}`),
	})
	assert.ErrorIs(t, err, keptsecret.ErrShape)
}

func TestKeptSecret_IsGivenOnceToTwoWhoTakeItAtOnce(t *testing.T) {
	ctx := context.Background()
	w := newKeptWorld(t)
	for range 20 {
		kept := w.keep(t, w.ada, secret, time.Time{})
		start, answered := make(chan struct{}), make(chan error, 2)
		for range 2 {
			go func() {
				<-start
				_, err := w.store.Take(ctx, w.org, w.ada, kept.ID)
				answered <- err
			}()
		}
		close(start)
		first, second := <-answered, <-answered
		if first != nil {
			first, second = second, first
		}
		require.NoError(t, first)
		require.ErrorIs(t, second, keptsecret.ErrNotFound)
	}
}

// What a row says of its answer is sealed with it, so a row given
// another's, or another name, person or end, opens nothing.
func TestKeptSecret_DoesNotOpenOnceItsRowIsChanged(t *testing.T) {
	ctx := context.Background()
	w := newKeptWorld(t)
	for name, change := range map[string]string{
		"another row's answer": `UPDATE kept_secrets SET answer = (SELECT answer FROM kept_secrets WHERE id <> $1 LIMIT 1) WHERE id = $1`,
		"another operation":    `UPDATE kept_secrets SET operation = 'issueOperatorKey' WHERE id = $1`,
		"another person":       `SELECT $1::uuid`,
		"another thing":        `UPDATE kept_secrets SET of_grn = of_grn || 'x' WHERE id = $1`,
		"a later end":          `UPDATE kept_secrets SET expires_at = expires_at + interval '1 hour' WHERE id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			execSQL(t, w.pool, `DELETE FROM kept_secrets`)
			w.keep(t, w.bob, "other", time.Time{})
			kept := w.keep(t, w.ada, secret, time.Time{})
			execSQL(t, w.pool, change, kept.ID)
			person := w.ada
			if name == "another person" {
				execSQL(t, w.pool, `UPDATE kept_secrets SET for_grn = $2 WHERE id = $1`, kept.ID, w.bob.String())
				person = w.bob
			}
			_, err := w.store.Take(ctx, w.org, person, kept.ID)
			require.Error(t, err)
			assert.NotErrorIs(t, err, keptsecret.ErrNotFound)
		})
	}
}

func TestKeptSecret_OpensAfterTheSpaceKeyIsRotated(t *testing.T) {
	ctx := context.Background()
	w := newKeptWorld(t)
	keys := spaceKeys(t)
	w.store = keptsecretpg.New(w.pool, sealpg.NewKeySpace(w.pool, keys))
	pages := documentpg.New(w.pool, yjsEngine(t), keys)
	kept := w.keep(t, w.ada, secret, time.Time{})

	held, err := pages.SpaceKeys(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, held)
	for _, k := range held {
		_, err := pages.Rotate(ctx, k)
		require.NoError(t, err)
	}
	require.NoError(t, pages.Seal(ctx))
	assert.Zero(t, unopened(t, pages)["kept_secrets"])
	assert.Zero(t, underVersion(t, w.pool, "kept_secrets", 1))

	answer, err := w.store.Take(ctx, w.org, w.ada, kept.ID)
	require.NoError(t, err)
	assert.JSONEq(t, invitationOf(secret), string(answer))
}

func TestKeptSecret_GoesWithItsOrganization(t *testing.T) {
	w := newKeptWorld(t)
	w.keep(t, w.ada, "a", time.Time{})
	require.NoError(t, deleteOrg(context.Background(), orgpg.New(w.pool).WithKeys(keySpace(t, w.pool)), w.org))
	var rows int
	require.NoError(t, w.pool.QueryRow(context.Background(), `SELECT count(*) FROM kept_secrets`).Scan(&rows))
	assert.Zero(t, rows)
}

// A kept registration token is shown only while the instance still
// takes it.
func TestKeptSecret_ARegistrationTokenIsLiveUntilItIsSpentReplacedOrExpired(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	g := connectedActors(t, p, 1)[0].g
	s := apppg.New(p)
	live := func(hash string) bool {
		t.Helper()
		ok, err := s.RegistrationTokenLive(ctx, g, hash)
		require.NoError(t, err)
		return ok
	}
	issue := func(hash string, ttl time.Duration) {
		t.Helper()
		_, err := s.IssueRegistrationToken(ctx, g, hash, ttl)
		require.NoError(t, err)
	}

	issue("first", time.Hour)
	assert.True(t, live("first"))
	assert.True(t, live("first"), "asking spends nothing")
	issue("second", time.Hour)
	assert.False(t, live("first"), "replaced")
	_, err := s.SpendRegistrationToken(ctx, "second")
	require.NoError(t, err)
	assert.False(t, live("second"), "spent")
	issue("third", time.Hour)
	execSQL(t, p, `UPDATE instance_registration_tokens SET expires_at = now() - interval '1 second'`)
	assert.False(t, live("third"), "expired")
}
