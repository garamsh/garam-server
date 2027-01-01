package integration_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/account"
	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// atOnce runs every one of do together and answers what each did.
func atOnce(do ...func() error) []error {
	errs := make([]error, len(do))
	start := make(chan struct{})
	var all sync.WaitGroup
	for i, f := range do {
		all.Go(func() {
			<-start
			errs[i] = f()
		})
	}
	close(start)
	all.Wait()
	return errs
}

func deletionOf(t *testing.T, p *pgxpool.Pool, who grn.GRN) user.Deletion {
	t.Helper()
	standing, err := accountpg.New(p, keySpace(t, p)).Standing(context.Background(), who)
	require.NoError(t, err)
	return standing.Deletion
}

// suspendedAt is when who's membership of organization was suspended, nil
// for one that is active.
func suspendedAt(t *testing.T, orgs *orgpg.Store, organization, who grn.GRN) *time.Time {
	t.Helper()
	m, err := orgs.GetMember(context.Background(), organization, who)
	require.NoError(t, err)
	return m.SuspendedAt
}

// beginErasing records that the erasing of who's account has begun.
func beginErasing(t *testing.T, p *pgxpool.Pool, who grn.GRN) {
	t.Helper()
	execSQL(t, p, `UPDATE users SET deletion_started_at = now() WHERE grn = $1`, who.String())
}

// closingWorld is membersWorld with the database it is in.
func closingWorld(t *testing.T) (context.Context, *pgxpool.Pool, *orgpg.Store, map[string]grn.GRN) {
	t.Helper()
	ctx, orgs, ids := membersWorld(t)
	return ctx, connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil), orgs, ids
}

// TestAccountDeletion_CutsOffHoweverThePersonSignsIn: an account of each
// way to sign in is cut off by a request, signs in again only to a session
// that may be closing, and is whole again once the request is taken back.
func TestAccountDeletion_CutsOffHoweverThePersonSignsIn(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	truncate(t, p)
	accounts, sessions, codes := accountpg.New(p, keySpace(t, p)), authnpg.NewSessionStore(p), authnpg.NewAuthorizationCodeStore(p)
	verifier, err := authn.NewVerifier(integrationPassword)
	require.NoError(t, err)

	google := accountToMake(t, googleSignIn(t, "1"))
	require.NoError(t, authnpg.NewSignInStore(p).CreateAccount(ctx, google))
	byPassword, _, err := authn.PasswordSignIn("ada")
	require.NoError(t, err)
	password := accountToMake(t, byPassword)
	password.Verifier = verifier
	require.NoError(t, authnpg.NewSignInStore(p).CreateAccount(ctx, password))

	for name, who := range map[string]grn.GRN{
		"google":   google.User.GRN,
		"password": password.User.GRN,
		"email":    emailAccount(t, p, "ada@example.com", "email-first"),
	} {
		t.Run(name, func(t *testing.T) {
			signIn := func(token string) string {
				token = name + "-" + token
				require.NoError(t, sessions.Create(ctx, token, authn.NewSession(who, time.Hour)))
				return token
			}
			key := "key-a-" + strings.Repeat("a", 37)
			before := signIn("before")
			device, _ := openDevice(t, p, who, key, "PC")
			require.NoError(t, codes.Issue(ctx, before, name+"-code", authn.AuthorizationCode{ClientID: "console"}, time.Minute))

			deletion, taken, err := accounts.Request(ctx, who)
			require.NoError(t, err)
			assert.Empty(t, taken)
			assert.WithinDuration(t, time.Now(), deletion.RequestedAt, time.Minute)
			_, err = sessions.Get(ctx, before)
			require.ErrorIs(t, err, authn.ErrSessionNotFound)
			_, err = codes.Spend(ctx, name+"-code")
			require.ErrorIs(t, err, authn.ErrAuthorizationCodeNotLive)
			next, err := authn.NewDeviceTokens(time.Now())
			require.NoError(t, err)
			_, err = sessions.RefreshDevice(ctx, device.Refresh, "desktop", key, next)
			require.ErrorIs(t, err, authn.ErrRefreshTokenNotLive)

			again := signIn("again")
			_, err = sessions.Get(ctx, again)
			require.ErrorIs(t, err, user.ErrAccountClosing)
			held, err := sessions.GetClosing(ctx, again)
			require.NoError(t, err)
			assert.Equal(t, who, held.User)
			_, err = sessions.GetByID(ctx, held.ID)
			require.ErrorIs(t, err, user.ErrAccountClosing)
			require.ErrorIs(t, codes.Issue(ctx, again, name+"-late", authn.AuthorizationCode{ClientID: "console"}, time.Minute),
				authn.ErrSessionNotFound)
			late, _ := openDevice(t, p, who, key, "PC")
			_, err = sessions.RefreshDevice(ctx, late.Refresh, "desktop", key, next)
			require.ErrorIs(t, err, authn.ErrRefreshTokenNotLive)

			require.NoError(t, accounts.Cancel(ctx, who, ""))
			assert.False(t, deletionOf(t, p, who).Requested())
			_, err = sessions.Get(ctx, again)
			require.NoError(t, err)
			_, err = sessions.RefreshDevice(ctx, late.Refresh, "desktop", key, next)
			require.ErrorIs(t, err, authn.ErrRefreshTokenNotLive, "a device signs in anew")
			assert.Zero(t, countRows(t, p, `SELECT count(*) FROM device_authorizations WHERE user_grn = $1`, who.String()))
			require.NoError(t, accounts.Cancel(ctx, who, ""), "there is nothing left to take back")
			assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM audit_account_events
				WHERE subject_grn = $1 AND change IN ('deletion_requested', 'deletion_cancelled')`, who.String()))
		})
	}
}

// TestSessionStore_TellsWhenThePersonSignedIn: a session opened from a
// sign-in is as old as the sign-in.
func TestSessionStore_TellsWhenThePersonSignedIn(t *testing.T) {
	ctx := context.Background()
	p, sessions, ada := deviceFixture(t)
	require.NoError(t, sessions.Create(ctx, "sign-in", authn.NewSession(ada, time.Hour)))
	execSQL(t, p, `UPDATE sessions SET created_at = now() - interval '11 minutes'`)
	signIn, err := sessions.Get(ctx, "sign-in")
	require.NoError(t, err)
	_, err = authnpg.NewAuthorizationCodeStore(p).OpenOfSignIn(ctx, signIn.ID, "opened")
	require.NoError(t, err)
	opened, err := sessions.GetClosing(ctx, "opened")
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now(), opened.CreatedAt, time.Minute)
	assert.Equal(t, signIn.CreatedAt, opened.SignedInAt)
}

// TestAccountDeletion_IsRefusedToTheOneOwner: whoever is the one active
// owner of an organization is told which, alone in it or not, and nothing
// of theirs changes; an owner beside another, and who owns nothing, is not
// held back.
func TestAccountDeletion_IsRefusedToTheOneOwner(t *testing.T) {
	refused := func(t *testing.T, p *pgxpool.Pool, who grn.GRN, by ...string) {
		t.Helper()
		_, _, err := accountpg.New(p, keySpace(t, p)).Request(context.Background(), who)
		var last *account.LastOwnerError
		require.ErrorAs(t, err, &last)
		require.ErrorIs(t, err, org.ErrLastOwner)
		var slugs []string
		for _, o := range last.Organizations {
			slugs = append(slugs, o.GRN.Identifier)
		}
		assert.Equal(t, by, slugs)
		assert.False(t, deletionOf(t, p, who).Requested())
	}
	acme, other := grn.Org("acme"), grn.Org("other")

	t.Run("the one owner", func(t *testing.T) {
		ctx, p, orgs, ids := closingWorld(t)
		owner := ids["owner"]
		require.NoError(t, orgs.AddMember(ctx, org.NewMembership(other, owner, org.RoleMember)))
		require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(grn.Org("alone"), "Alone"),
			org.NewMembership(grn.Org("alone"), owner, org.RoleOwner)))
		require.NoError(t, authnpg.NewSessionStore(p).Create(ctx, "open", authn.NewSession(owner, time.Hour)))

		refused(t, p, owner, "acme", "alone")

		_, err := authnpg.NewSessionStore(p).Get(ctx, "open")
		require.NoError(t, err)
		assert.Nil(t, suspendedAt(t, orgs, other, owner))
		assert.Zero(t, countRows(t, p, `SELECT count(*) FROM audit_account_events`))
	})
	t.Run("beside a suspended owner", func(t *testing.T) {
		ctx, p, orgs, ids := closingWorld(t)
		_, err := orgs.SetMemberRole(ctx, acme, ids["admin"], org.RoleOwner, "")
		require.NoError(t, err)
		_, err = orgs.SuspendMember(ctx, acme, ids["admin"], org.RoleOwner)
		require.NoError(t, err)
		refused(t, p, ids["owner"], "acme")
	})
	t.Run("beside an active owner", func(t *testing.T) {
		ctx, p, orgs, ids := closingWorld(t)
		_, err := orgs.SetMemberRole(ctx, acme, ids["admin"], org.RoleOwner, "")
		require.NoError(t, err)
		_, _, err = accountpg.New(p, keySpace(t, p)).Request(ctx, ids["owner"])
		require.NoError(t, err)
		// Who is left is the one owner now, for a week and after it.
		require.ErrorIs(t, orgs.RemoveMember(ctx, acme, ids["admin"], ""), org.ErrLastOwner)
		refused(t, p, ids["admin"], "acme")
	})
	t.Run("an owner of nothing", func(t *testing.T) {
		ctx, p, _, ids := closingWorld(t)
		for _, who := range []grn.GRN{ids["admin"], ids["member"]} {
			_, _, err := accountpg.New(p, keySpace(t, p)).Request(ctx, who)
			require.NoError(t, err)
		}
	})
	t.Run("two owners at once", func(t *testing.T) {
		for range 5 {
			ctx, p, orgs, ids := closingWorld(t)
			accounts := accountpg.New(p, keySpace(t, p))
			_, err := orgs.SetMemberRole(ctx, acme, ids["admin"], org.RoleOwner, "")
			require.NoError(t, err)
			ask := func(who grn.GRN) func() error {
				return func() error {
					_, _, err := accounts.Request(ctx, who)
					return err
				}
			}
			errs := atOnce(ask(ids["owner"]), ask(ids["admin"]))
			require.ErrorIs(t, errors.Join(errs...), org.ErrLastOwner)
			assert.True(t, errs[0] == nil || errs[1] == nil, "one of them is let go: %v", errs)
		}
	})
}

// TestAccountDeletion_GivesBackTheMembershipsItTook: a request suspends
// where the person was active, asked twice it keeps its first date, and
// taking it back ends its own suspensions and none an administrator made,
// before the request or since.
func TestAccountDeletion_GivesBackTheMembershipsItTook(t *testing.T) {
	ctx, p, orgs, ids := closingWorld(t)
	who := ids["member"]
	accounts := accountpg.New(p, keySpace(t, p))
	acme, other, third := grn.Org("acme"), grn.Org("other"), grn.Org("third")
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(third, "third"), org.NewMembership(third, who, org.RoleMember)))
	_, err := orgs.SuspendMember(ctx, other, who, org.RoleMember)
	require.NoError(t, err)

	first, _, err := accounts.Request(ctx, who)
	require.NoError(t, err)
	assert.True(t, first.RequestedAt.Equal(*suspendedAt(t, orgs, acme, who)))
	assert.Equal(t, user.DeletionWait, first.DueAt.Sub(first.RequestedAt))
	again, _, err := accounts.Request(ctx, who)
	require.NoError(t, err)
	assert.Equal(t, first, again)

	_, err = orgs.ResumeMember(ctx, acme, who, org.RoleMember)
	require.ErrorIs(t, err, org.ErrMemberStaysSuspended)
	recorded := func() int {
		return countRows(t, p, `SELECT count(*) FROM audit_change_events
			WHERE org_grn = $1 AND subject_grn = $2 AND change = 'member_suspended'`, third.String(), who.String())
	}
	require.Equal(t, 1, recorded(), "the request's own")
	for range 2 {
		_, err = orgs.SuspendMember(ctx, third, who, org.RoleMember)
		require.NoError(t, err)
		assert.Equal(t, 2, recorded(), "an administrator's is recorded, once")
	}

	require.NoError(t, accounts.Cancel(ctx, who, ""))
	assert.Nil(t, suspendedAt(t, orgs, acme, who))
	assert.NotNil(t, suspendedAt(t, orgs, other, who), "suspended before")
	assert.NotNil(t, suspendedAt(t, orgs, third, who), "suspended since")
	_, err = orgs.ResumeMember(ctx, third, who, org.RoleMember)
	require.NoError(t, err)
}

// TestAccountDeletion_IsNotTakenBackOnceErasingBegan: nor is it asked for
// again, and one taken back at the same time as it begins is either.
func TestAccountDeletion_IsNotTakenBackOnceErasingBegan(t *testing.T) {
	ctx, p, orgs, ids := closingWorld(t)
	who := ids["member"]
	accounts := accountpg.New(p, keySpace(t, p))
	_, _, err := accounts.Request(ctx, who)
	require.NoError(t, err)
	beginErasing(t, p, who)
	require.ErrorIs(t, accounts.Cancel(ctx, who, ""), user.ErrAccountErasing)
	_, _, err = accounts.Request(ctx, who)
	require.ErrorIs(t, err, user.ErrAccountErasing)
	assert.NotNil(t, suspendedAt(t, orgs, grn.Org("acme"), who))
}

// TestAccountDeletion_AskedForAndTakenBackAtOnce ends as one of the two,
// whole.
func TestAccountDeletion_AskedForAndTakenBackAtOnce(t *testing.T) {
	ctx, p, orgs, ids := closingWorld(t)
	who := ids["member"]
	accounts := accountpg.New(p, keySpace(t, p))
	for range 20 {
		errs := atOnce(func() error {
			_, _, err := accounts.Request(ctx, who)
			return err
		}, func() error { return accounts.Cancel(ctx, who, "") })
		require.NoError(t, errors.Join(errs...))
		closing := deletionOf(t, p, who).Requested()
		for _, slug := range []string{"acme", "other"} {
			assert.Equal(t, closing, suspendedAt(t, orgs, grn.Org(slug), who) != nil)
		}
	}
}

// TestAccountDeletion_NobodyJoinsMeanwhile runs a request beside each way
// into an organization: an account being deleted owns no organization
// made meanwhile and is active in none it joined.
func TestAccountDeletion_NobodyJoinsMeanwhile(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	truncate(t, p)
	users, orgs, accounts := userpg.New(p), orgpg.New(p).WithKeys(keySpace(t, p)), accountpg.New(p, keySpace(t, p))
	host, inviter := grn.Org("host"), grnOf("user", "inviter")
	require.NoError(t, users.Create(ctx, user.New(inviter, "Ina")))
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(host, "host"), org.NewMembership(host, inviter, org.RoleOwner)))
	for i := range 20 {
		who, made := grnOf("user", fmt.Sprint("ada-", i)), grn.Org(fmt.Sprint("made-", i))
		require.NoError(t, users.Create(ctx, user.New(who, "Ada")))
		ask := func() error {
			_, _, err := accounts.Request(ctx, who)
			return err
		}
		make := func() error {
			return orgs.CreateOrg(ctx, org.NewOrganization(made, "made"), org.NewMembership(made, who, org.RoleOwner))
		}
		errs := atOnce(ask, make)
		if errs[0] == nil {
			require.ErrorIs(t, errs[1], user.ErrAccountClosing)
			_, err := orgs.GetOrg(ctx, made)
			require.ErrorIs(t, err, org.ErrOrgNotFound)
			require.NoError(t, accounts.Cancel(ctx, who, ""))
		} else {
			require.ErrorIs(t, errs[0], org.ErrLastOwner)
			require.NoError(t, errs[1])
			reach, err := orgs.DeletionReach(ctx, made)
			require.NoError(t, err)
			require.NoError(t, orgs.BeginDeletion(ctx, made, org.Confirm(reach, nil)))
			require.NoError(t, orgs.DeleteOrg(ctx, made))
		}

		inv := org.NewInvitation(fmt.Sprint("join-", i), host, org.RoleMember, inviter, time.Now().Add(time.Hour))
		require.NoError(t, orgs.CreateInvitation(ctx, inv))
		errs = atOnce(ask, func() error {
			_, err := orgs.AcceptInvitation(ctx, inv.Token, who)
			return err
		})
		require.NoError(t, errs[0])
		if errs[1] == nil {
			assert.NotNil(t, suspendedAt(t, orgs, host, who))
		} else {
			require.ErrorIs(t, errs[1], user.ErrAccountClosing)
			_, err := orgs.GetMember(ctx, host, who)
			require.ErrorIs(t, err, org.ErrMemberNotFound)
		}
		require.ErrorIs(t, make(), user.ErrAccountClosing)
		require.ErrorIs(t, orgs.CreateInvitation(ctx, org.NewInvitation(fmt.Sprint("by-", i), host, org.RoleMember, who,
			time.Now().Add(time.Hour))), user.ErrAccountClosing)
	}
}

// TestAccountDeletion_EndsWhatTheirBotsPresent: the credential of a bot
// they registered ends, one stored as they asked stands for nothing, and
// another member's bot goes on.
func TestAccountDeletion_EndsWhatTheirBotsPresent(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "closing")
	theirs, others := activeRegistration(t, w, w.owner), activeRegistration(t, w, w.sender)
	held, kept := issue(t, w, theirs), issue(t, w, others)

	_, _, err := accountpg.New(w.pool, keySpace(t, w.pool)).Request(ctx, w.owner)
	require.NoError(t, err)

	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM registered_bot_credentials WHERE bot_grn = $1`, theirs.GRN.String()))
	_, err = w.store.Authenticate(ctx, held.Hash)
	require.ErrorIs(t, err, registration.ErrCredentialInvalid)
	late := issue(t, w, theirs)
	_, err = w.store.Authenticate(ctx, late.Hash)
	require.ErrorIs(t, err, registration.ErrCredentialInvalid)
	_, err = w.store.Authenticate(ctx, kept.Hash)
	require.NoError(t, err)

	require.NoError(t, accountpg.New(w.pool, keySpace(t, w.pool)).Cancel(ctx, w.owner, ""))
	_, err = w.store.Authenticate(ctx, late.Hash)
	require.ErrorIs(t, err, registration.ErrCredentialInvalid)
}

// TestAccountDeletion_WaitsForAConnectionWithNothingHeld: while a renewal
// keeps a connection of the person locked, their organizations are others'
// to change, and the request stands once it is let go.
func TestAccountDeletion_WaitsForAConnectionWithNothingHeld(t *testing.T) {
	ctx := context.Background()
	s := newConnectionStack(t)
	require.NoError(t, userpg.New(s.pool).Create(ctx, user.New(s.ada, "Ada")))
	require.NoError(t, orgpg.New(s.pool).WithKeys(keySpace(t, s.pool)).AddMember(ctx, org.NewMembership(s.acme, s.ada, org.RoleMember)))
	s.connect(t, "tracked", "tracker")
	renewal, err := s.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = renewal.Rollback(ctx) }()
	_, err = renewal.Exec(ctx, `SELECT 1 FROM connections FOR UPDATE`)
	require.NoError(t, err)

	asked := make(chan error, 1)
	go func() {
		_, _, err := accountpg.New(s.pool, keySpace(t, s.pool)).Request(ctx, s.ada)
		asked <- err
	}()
	time.Sleep(200 * time.Millisecond)
	started := time.Now()
	execSQL(t, s.pool, `UPDATE orgs SET name = 'renamed' WHERE grn = $1`, s.acme.String())
	assert.Less(t, time.Since(started), 2*time.Second)
	assert.False(t, deletionOf(t, s.pool, s.ada).Requested())
	require.NoError(t, renewal.Rollback(ctx))
	require.NoError(t, <-asked)
	assert.True(t, deletionOf(t, s.pool, s.ada).Requested())
	assert.Zero(t, countRows(t, s.pool, `SELECT count(*) FROM connections`))
}

// TestAccountDeletion_GivesBackTheAppsTheyConnected: a refused request
// leaves every connection, and one that stands removes the person's alone,
// has each provider asked to revoke it, and waits for none that is
// silent.
func TestAccountDeletion_GivesBackTheAppsTheyConnected(t *testing.T) {
	ctx := context.Background()
	s := newConnectionStack(t)
	orgs, accounts, bob := orgpg.New(s.pool).WithKeys(keySpace(t, s.pool)), accountpg.New(s.pool, keySpace(t, s.pool)), grnOf("user", "bob")
	for _, who := range []grn.GRN{s.ada, bob} {
		require.NoError(t, userpg.New(s.pool).Create(ctx, user.New(who, who.Identifier)))
	}
	require.NoError(t, orgs.AddMember(ctx, org.NewMembership(s.acme, s.ada, org.RoleOwner)))
	refresh := func() string { return s.provider.secrets[len(s.provider.secrets)-1] }
	s.connect(t, "silent", "tracker")
	s.provider.silent = []string{refresh()}
	s.connect(t, "tracked", "tracker")
	revoked := refresh()
	ada := s.ada
	s.ada = bob
	s.connect(t, "bobs", "tracker")
	_, err := s.service.Start(ctx, s.acme, ada, "unfinished", "tracker", nil)
	require.NoError(t, err)

	_, taken, err := accounts.Request(ctx, ada)
	require.ErrorIs(t, err, org.ErrLastOwner)
	assert.Empty(t, taken)
	held, err := s.service.List(ctx, s.acme)
	require.NoError(t, err)
	assert.Len(t, held, 3)

	require.NoError(t, orgs.AddMember(ctx, org.NewMembership(s.acme, bob, org.RoleOwner)))
	_, taken, err = accounts.Request(ctx, ada)
	require.NoError(t, err)
	assert.Len(t, taken, 2)
	held, err = s.service.List(ctx, s.acme)
	require.NoError(t, err)
	require.Len(t, held, 1)
	assert.Equal(t, "bobs", held[0].Name)
	assert.Zero(t, countRows(t, s.pool, `SELECT count(*) FROM connection_flows WHERE user_grn = $1`, ada.String()))
	assert.Equal(t, 2, countRows(t, s.pool, `SELECT count(*) FROM audit_connection_events
		WHERE event = 'disconnected' AND actor = $1`, ada.String()))

	assert.Empty(t, s.provider.revoked, "nothing is asked before the request stands")
	within, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	s.service.RevokeTaken(within, taken)
	assert.Equal(t, []string{revoked}, s.provider.revoked)
}

// TestMigration000220_GoesDownWithWhatWasAskedFor: the memberships a
// request suspended stay suspended, and what was recorded stays.
func TestMigration000220_GoesDownWithWhatWasAskedFor(t *testing.T) {
	databaseURL := isolatedSchema(t, pool(t), "migrate_000220")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(220))
	p, err := pgxpool.New(t.Context(), databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at, deletion_requested_at, deletion_due_at) VALUES ('ada', 'Ada', now(), now(), now(), now())`)
	const record = `INSERT INTO audit_account_events (subject_grn, change) VALUES ('ada', $1)`
	execSQL(t, p, record, "deletion_requested")
	require.NoError(t, m.Migrate(219))
	_, err = p.Exec(t.Context(), record, "deletion_requested")
	require.Error(t, err)
	require.NoError(t, m.Migrate(220))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM audit_account_events`))
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM users WHERE deletion_requested_at IS NOT NULL`))
}
