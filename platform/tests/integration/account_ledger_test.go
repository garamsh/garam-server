package integration_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/account"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/product"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// accountDeletion runs `garam account-deletion` as an operator does.
func accountDeletion(t *testing.T, args ...string) (string, error) {
	t.Helper()
	t.Setenv("GARAM_DATABASE_URL", os.Getenv("GARAM_TEST_DATABASE_URL"))
	root := cli.NewRootCommand()
	var out strings.Builder
	root.SetArgs(append([]string{"account-deletion"}, args...))
	root.SetOut(&out)
	root.SetErr(io.Discard)
	err := root.Execute()
	return out.String(), err
}

// savedLedger saves the ledger of the database.
func savedLedger(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "deletions.json")
	_, err := accountDeletion(t, "save", file)
	require.NoError(t, err)
	return file
}

// restoredWorld is the database as the backup has it: ada had asked, bob
// and sol had not, and sol owned an organization alone.
func restoredWorld(t *testing.T) (erasingWorld, grn.GRN, grn.GRN) {
	t.Helper()
	w := newErasingWorld(t)
	sol, theirs := grnOf("user", "sol"), grn.Org("sols")
	require.NoError(t, userpg.New(w.p).Create(t.Context(), user.New(sol, "The name of sol")))
	require.NoError(t, w.orgs.CreateOrg(t.Context(), org.NewOrganization(theirs, "Sol's"), org.NewMembership(theirs, sol, org.RoleOwner)))
	_, _, err := w.accounts.Request(t.Context(), w.ada)
	require.NoError(t, err)
	return w, sol, theirs
}

// backup has the database be as a backup of a fixed day holds it: of the
// same accounts and organizations each time, and with no ledger saved
// from it yet.
func (w erasingWorld) backup(t *testing.T) {
	t.Helper()
	execSQL(t, w.p, `UPDATE users SET created_at = '2026-01-01T00:00:00Z'`)
	execSQL(t, w.p, `UPDATE orgs SET created_at = '2026-01-01T00:00:00Z'`)
	execSQL(t, w.p, `TRUNCATE account_deletion_ledgers`)
}

// TestAccountLedger_CarriesTheDeletionsOverToABackup: since the backup ada
// kept her account, whose date has passed, bob asked, and sol's was
// erased, his organization having gone to ina.
func TestAccountLedger_CarriesTheDeletionsOverToABackup(t *testing.T) {
	w, sol, theirs := restoredWorld(t)
	w.backup(t)
	ctx := t.Context()
	require.NoError(t, w.accounts.Cancel(ctx, w.ada, ""))
	bobs, _, err := w.accounts.Request(ctx, w.bob)
	require.NoError(t, err)
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(theirs, w.ina, org.RoleOwner)))
	w.ask(t, sol)
	require.NoError(t, w.accounts.Erase(ctx, sol))
	file := savedLedger(t)
	info, err := os.Stat(file)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	saved, err := os.ReadFile(file)
	require.NoError(t, err)
	assert.NotContains(t, string(saved), "The name of", "the file names accounts by GRN alone")
	_, err = accountDeletion(t, "save", file)
	require.Error(t, err, "a file that is there is not written over")

	w, _, _ = restoredWorld(t)
	w.backup(t)
	w.pass(t, w.ada)
	for _, who := range []grn.GRN{w.ada, w.bob, w.ina} {
		execSQL(t, w.p, `INSERT INTO sessions (token_hash, user_grn, created_at, expires_at) VALUES ($1, $2, now(), now() + interval '1 day')`, who.Identifier, who.String())
		execSQL(t, w.p, `INSERT INTO connections (org_grn, name, provider, connected_by, status, sealed_access_token) VALUES ($1, $2, 'x', $3, 'connected', 'x')`,
			w.acme.String(), who.Identifier, who.String())
	}

	// Of what staff may read, one grant stands and one was ended by ada.
	execSQL(t, w.p, `INSERT INTO cowork_space_keys (org_grn, version, wrapped) VALUES ($1, 1, 'wrapped') ON CONFLICT DO NOTHING`, w.acme.String())
	for range 2 {
		execSQL(t, w.p, `INSERT INTO staff_grants (id, org_grn, allowed_by, started_at, ends_at, reason, key_version, made_in)
			VALUES (gen_random_uuid(), $1, $2, now(), now() + interval '24 hours', '\x01'::bytea || int4send(1) || sha256(''), 1, pg_current_xact_id())`, w.acme.String(), w.ada.String())
	}
	execSQL(t, w.p, `UPDATE staff_grants SET ended_at = clock_timestamp(), ended_by = allowed_by WHERE id = (SELECT id FROM staff_grants LIMIT 1)`)

	execSQL(t, w.p, `INSERT INTO chat_sign_outs (value_hash, session_hash, user_grn, expires_at)
		VALUES ('v', 's', $1, now() + interval '1 minute')`, w.ina.String())

	require.NoError(t, authnpg.NewHeldSignInStore(w.p).Hold(ctx, "held", authn.HeldSignIn{SignIn: googleSignIn(t, "1"), ReturnPath: "/console"}))

	out, err := accountDeletion(t, "restore", file)
	require.NoError(t, err)
	assert.Contains(t, out, "this database: 4 accounts, 2 organizations")
	assert.Contains(t, out, "erase 1 accounts\n  "+sol.String()+"\n")
	assert.Contains(t, out, "cut off 1 accounts until their date\n  "+w.bob.String())
	assert.Contains(t, out, "keep 1 accounts, whose deletion was taken back\n  "+w.ada.String()+"\n")
	assert.Contains(t, out, "hand 1 organizations over\n  "+theirs.String()+" to "+w.ina.String()+"\n")
	assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM users WHERE grn = $1`, sol.String()), "nothing is done unconfirmed")
	assert.False(t, deletionOf(t, w.p, w.bob).Requested())
	assert.Equal(t, 3, countRows(t, w.p, `SELECT count(*) FROM sessions`))
	assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM staff_grants WHERE ended_at IS NULL`))

	stands := func() {
		assert.False(t, deletionOf(t, w.p, w.ada).Requested(), "ada kept the account")
		assert.Nil(t, suspendedAt(t, w.orgs, w.acme, w.ada))
		assert.WithinDuration(t, bobs.DueAt.Add(24*time.Hour), deletionOf(t, w.p, w.bob).DueAt, time.Minute)
		assert.NotNil(t, suspendedAt(t, w.orgs, w.acme, w.bob))
		assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM sessions`), "everybody signs in again")
		assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM held_sign_ins`), "from the start")
		assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM chat_sign_outs`))
		assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM connections`), "every app is connected again")
		assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM staff_grants WHERE ended_at IS NULL`), "staff read nothing until an owner allows it again")
		assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM staff_grants WHERE ended_by IS NULL`), "which nobody ended")
		assert.Equal(t, 1, countRows(t, w.p, `SELECT count(DISTINCT i.of_id) FROM inbox_rows i JOIN staff_grants g ON g.id::text = i.of_id::text
			WHERE i.company = 'staff_ended' AND g.ended_by IS NULL AND i.org_grn = g.org_grn`), "and who runs the organization is told")
		assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM users WHERE grn = $1`, sol.String()))
		assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM org_members WHERE org_grn = $1 AND user_grn = $2 AND role = 'owner'`,
			theirs.String(), w.ina.String()))
		assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM audit_account_events WHERE subject_grn = $1`, sol.String()))
		assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM audit_account_events WHERE subject_grn = $1 AND change = 'deletion_cancelled'`, w.ada.String()))
	}
	out, err = accountDeletion(t, "restore", file, "--confirm")
	require.NoError(t, err)
	assert.Contains(t, out, " 0 left")
	stands()
	_, err = accountDeletion(t, "restore", file, "--confirm")
	require.ErrorIs(t, err, account.ErrCarried, "what people chose since stands")
	stands()
	again, err := os.ReadFile(savedLedger(t))
	require.NoError(t, err)
	assert.Contains(t, string(again), `{"account":"`+sol.String()+`","change":"deleted"`, "the next restore knows of sol too")
}

// TestAccountLedger_DeletesWhatWasDeletedSince: sol deleted the
// organization and the account, and ina made another organization of its
// GRN. The one in the backup is deleted again, with the installations of
// its app elsewhere, and ina is given nothing of it.
func TestAccountLedger_DeletesWhatWasDeletedSince(t *testing.T) {
	w, sol, theirs := restoredWorld(t)
	w.backup(t)
	ctx := t.Context()
	require.NoError(t, deleteOrg(ctx, w.orgs, theirs))
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(theirs, "Ina's"), org.NewMembership(theirs, w.ina, org.RoleOwner)))
	w.ask(t, sol)
	require.NoError(t, w.accounts.Erase(ctx, sol))
	file := savedLedger(t)

	w, _, _ = restoredWorld(t)
	w.backup(t)
	execSQL(t, w.p, `INSERT INTO apps (grn, slug, org_grn, name, visibility, instances, delivery) VALUES ('grn:sols/iam/app/tool', 'tool', $1, 'Tool', 'public', 'one', 'pull')`, theirs.String())
	execSQL(t, w.p, `INSERT INTO installations (grn, org_grn, app_grn, scope, created_by, created_at) VALUES ('grn:acme/iam/installation/tool', $1, 'grn:sols/iam/app/tool', 'organization', $2, now())`,
		w.acme.String(), w.ina.String())

	out, err := accountDeletion(t, "restore", file, "--confirm")
	require.NoError(t, err)
	assert.Contains(t, out, "delete 1 organizations, which were deleted after the backup\n  "+theirs.String())
	assert.Contains(t, out, "hand 0 organizations over")
	assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM orgs WHERE grn = $1`, theirs.String()))
	assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM users WHERE grn = $1`, sol.String()))
	assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM installations WHERE app_grn = 'grn:sols/iam/app/tool'`))
	assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM installation_endings WHERE org_grn = $1 AND kind = 'app_owner_deleted'`, w.acme.String()))
	assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM orgs WHERE grn = $1`, w.acme.String()))
}

// TestAccountLedger_LeavesOrdersToTheirMakers deletes again an
// organization whose bot had ordered something. Sealed, the order is
// sealed again for its maker, for which the command is given the key
// settings; in plaintext it needs none.
func TestAccountLedger_LeavesOrdersToTheirMakers(t *testing.T) {
	for name, sealed := range map[string]bool{"sealed": true, "plain": false} {
		t.Run(name, func(t *testing.T) {
			w, _, theirs := restoredWorld(t)
			w.backup(t)
			require.NoError(t, deleteOrg(t.Context(), w.orgs, theirs))
			file := savedLedger(t)

			w, _, _ = restoredWorld(t)
			w.backup(t)
			s := wordServerOver(t, w.p, seal.NewKeyring(fileRoot(t)).SealingWords(sealed))
			by := grn.New(theirs.Identifier, "bot", "reg-sols").String()
			o, err := s.shop.Place(t.Context(), s.sells(t, w.acme, w.ina.String()), by, product.OrderDraft{Title: "A mug", Request: secret, For: product.ForMe}, by)
			require.NoError(t, err)

			_, err = accountDeletion(t, "restore", file, "--confirm")
			if sealed {
				require.ErrorContains(t, err, "GARAM_TRANSIT_ADDR")
				assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM orgs WHERE grn = $1`, theirs.String()))
				coworkCommand(t, os.Getenv("GARAM_TEST_DATABASE_URL"))
				_, err = accountDeletion(t, "restore", file, "--confirm")
			}
			require.NoError(t, err)
			assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM orgs WHERE grn = $1`, theirs.String()))
			got, err := s.shop.Order(t.Context(), o.ID)
			require.NoError(t, err)
			assert.Equal(t, secret, got.Request)
		})
	}
}

// TestAccountLedger_RefusesTheDatabaseItWasSavedFrom: saved after the
// backup was restored, the file would have ada, who kept the account,
// erased. Saved before, the same file is taken.
func TestAccountLedger_RefusesTheDatabaseItWasSavedFrom(t *testing.T) {
	w, _, _ := restoredWorld(t)
	w.backup(t)
	file := savedLedger(t)

	_, err := accountDeletion(t, "restore", file, "--confirm")
	require.ErrorIs(t, err, account.ErrSavedHere)
	t.Setenv("GARAM_IDENTITY_ISSUER", "https://staging.garam.example/api")
	w.backup(t)
	_, err = accountDeletion(t, "restore", file, "--confirm")
	require.ErrorIs(t, err, account.ErrOtherSource)
	assert.False(t, deletionOf(t, w.p, w.ada).Started())

	t.Setenv("GARAM_IDENTITY_ISSUER", "")
	_, err = accountDeletion(t, "restore", file, "--confirm")
	require.NoError(t, err)
}

// TestAccountLedger_WaitsForAnOwner: an erased account that alone owns an
// organization in the backup, whose owner since joined after it, is left
// cut off and with no way back until an owner is named.
func TestAccountLedger_WaitsForAnOwner(t *testing.T) {
	w, sol, theirs := restoredWorld(t)
	w.backup(t)
	ctx := t.Context()
	late := grnOf("user", "late")
	require.NoError(t, userpg.New(w.p).Create(ctx, user.New(late, "The name of late")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(theirs, late, org.RoleOwner)))
	w.ask(t, sol)
	require.NoError(t, w.accounts.Erase(ctx, sol))
	file := savedLedger(t)
	w, _, _ = restoredWorld(t)
	w.backup(t)

	out, err := accountDeletion(t, "restore", file, "--confirm")

	require.Error(t, err)
	assert.Contains(t, out, theirs.String()+": its owners since joined after the backup was made")
	assert.Contains(t, out, "left: "+sol.String()+": alone owns "+theirs.String())
	assert.True(t, deletionOf(t, w.p, sol).Started())
	assert.ErrorIs(t, w.accounts.Cancel(ctx, sol, ""), user.ErrAccountErasing)

	_, err = accountDeletion(t, "restore", file, "--confirm", "--owner", w.acme.String()+"="+w.bob.String())
	require.Error(t, err, "acme has its owner")
	_, err = accountDeletion(t, "restore", file, "--confirm", "--owner", theirs.String()+"="+w.ina.String())
	require.NoError(t, err)
	assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM users WHERE grn = $1`, sol.String()))
}

// TestAccountLedger_Lost: with nothing saved, ada, whose date has passed,
// may have kept the account and has the whole wait again; bob, whose
// erasing had begun, is erased, and so is who is named.
func TestAccountLedger_Lost(t *testing.T) {
	w, sol, theirs := restoredWorld(t)
	w.pass(t, w.ada)
	w.ask(t, w.bob)
	beginErasing(t, w.p, w.bob)
	owner := theirs.String() + "=" + w.ina.String()

	_, err := accountDeletion(t, "restore", "--confirm", "--erased", sol.String())
	require.Error(t, err, "it is said that nothing was saved")
	_, err = accountDeletion(t, "restore", "--confirm", "--lost", "--erased", grnOf("user", "nobody").String())
	require.Error(t, err, "an account that is not there is a mistake")
	assert.False(t, deletionOf(t, w.p, sol).Requested())
	out, err := accountDeletion(t, "restore", "--confirm", "--lost", "--erased", sol.String(), "--owner", owner)
	require.NoError(t, err)
	assert.Contains(t, out, "done: 0 organizations deleted, 2 accounts erased, 0 left")
	_, err = accountDeletion(t, "restore", "--confirm", "--lost", "--erased", sol.String(), "--owner", owner)
	require.NoError(t, err, "run again, sol is known to be erased")
	assert.WithinDuration(t, time.Now().Add(user.DeletionWait), deletionOf(t, w.p, w.ada).DueAt, time.Minute)
	assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM users WHERE grn = ANY ($1)`, []string{w.bob.String(), sol.String()}))
}
