package integration_test

import (
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// accountDeletion runs `garam account-deletion` as an operator does.
func accountDeletion(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	t.Setenv("GARAM_DATABASE_URL", os.Getenv("GARAM_TEST_DATABASE_URL"))
	root := cli.NewRootCommand()
	var out strings.Builder
	root.SetArgs(append([]string{"account-deletion"}, args...))
	root.SetIn(strings.NewReader(stdin))
	root.SetOut(&out)
	root.SetErr(io.Discard)
	err := root.Execute()
	return out.String(), err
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

// TestAccountLedger_CarriesTheDeletionsOverToABackup: since the backup ada
// kept her account, whose date has passed, bob asked, and sol's was
// erased, his organization having gone to ina.
func TestAccountLedger_CarriesTheDeletionsOverToABackup(t *testing.T) {
	w, sol, theirs := restoredWorld(t)
	ctx := t.Context()
	require.NoError(t, w.accounts.Cancel(ctx, w.ada))
	bobs, _, err := w.accounts.Request(ctx, w.bob)
	require.NoError(t, err)
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(theirs, w.ina, org.RoleOwner)))
	w.ask(t, sol)
	require.NoError(t, w.accounts.Erase(ctx, sol))
	saved, err := accountDeletion(t, "", "save")
	require.NoError(t, err)
	assert.NotContains(t, saved, "The name of", "the file names accounts by GRN alone")

	w, _, _ = restoredWorld(t)
	w.pass(t, w.ada)
	execSQL(t, w.p, `INSERT INTO sessions (token_hash, user_grn, created_at, expires_at) VALUES ('\x01', $1, now(), now() + interval '1 day')`, w.bob.String())
	for range 2 {
		out, err := accountDeletion(t, saved, "restore")
		require.NoError(t, err)
		assert.Contains(t, out, " 1 waiting for their date, 0 left")

		assert.False(t, deletionOf(t, w.p, w.ada).Requested(), "ada kept the account")
		assert.Nil(t, suspendedAt(t, w.orgs, w.acme, w.ada))
		assert.WithinDuration(t, bobs.DueAt, deletionOf(t, w.p, w.bob).DueAt, time.Millisecond)
		assert.NotNil(t, suspendedAt(t, w.orgs, w.acme, w.bob))
		assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM sessions WHERE user_grn = $1`, w.bob.String()))
		assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM users WHERE grn = $1`, sol.String()))
		assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM org_members WHERE org_grn = $1 AND user_grn = $2 AND role = 'owner'`,
			theirs.String(), w.ina.String()))
		assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM audit_account_events WHERE subject_grn = $1`, sol.String()))
		assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM audit_account_events WHERE subject_grn = $1 AND change = 'deletion_cancelled'`, w.ada.String()))
	}
	again, err := accountDeletion(t, "", "save")
	require.NoError(t, err)
	assert.Contains(t, again, `{"account":"`+sol.String()+`","change":"deleted"`, "the next restore knows of sol too")
}

// TestAccountLedger_WaitsForAnOwner: an erased account that alone owns an
// organization in the backup, which nobody is known to have owned since,
// is left cut off and with no way back until an owner is named.
func TestAccountLedger_WaitsForAnOwner(t *testing.T) {
	w, sol, theirs := restoredWorld(t)
	saved := `{"waiting":[],"events":[{"account":"` + sol.String() + `","change":"deleted","at":"2026-01-01T00:00:00Z"}],"owners":{}}`

	out, err := accountDeletion(t, saved, "restore")

	require.Error(t, err)
	assert.Contains(t, out, "left: "+sol.String()+": alone owns "+theirs.String())
	assert.True(t, deletionOf(t, w.p, sol).Started())
	assert.ErrorIs(t, w.accounts.Cancel(t.Context(), sol), user.ErrAccountErasing)

	_, err = accountDeletion(t, saved, "restore", "--owner", theirs.String()+"="+w.ina.String())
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

	_, err := accountDeletion(t, "", "restore", "--erased", sol.String())
	require.Error(t, err, "only what was not saved is named")
	out, err := accountDeletion(t, "", "restore", "--lost", "--erased", sol.String(), "--owner", theirs.String()+"="+w.ina.String())

	require.NoError(t, err)
	assert.Contains(t, out, "2 erased, 1 waiting for their date, 0 left")
	assert.WithinDuration(t, time.Now().Add(user.DeletionWait), deletionOf(t, w.p, w.ada).DueAt, time.Minute)
	assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM users WHERE grn = ANY ($1)`, []string{w.bob.String(), sol.String()}))
}
