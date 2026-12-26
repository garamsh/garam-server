package integration_test

import (
	"context"
	"io"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
)

const bootstrapPassword = "correct horse battery"

// runBootstrapOwner runs `garam bootstrap-owner` as a deployment does,
// with the password on standard input.
func runBootstrapOwner(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	t.Setenv("GARAM_DATABASE_URL", os.Getenv("GARAM_TEST_DATABASE_URL"))
	return bootstrapOwnerCommand(stdin, args...)
}

// bootstrapOwnerCommand runs the command with the environment as it
// stands: t.Setenv is not safe to call from several goroutines, so a
// test that runs the command concurrently sets the variable once before
// it starts them.
func bootstrapOwnerCommand(stdin string, args ...string) (string, error) {
	root := cli.NewRootCommand()
	var out strings.Builder
	root.SetArgs(append([]string{"bootstrap-owner"}, args...))
	root.SetIn(strings.NewReader(stdin))
	root.SetOut(&out)
	root.SetErr(io.Discard)
	err := root.Execute()
	return out.String(), err
}

func bootstrapRows(t *testing.T, table string) int {
	t.Helper()
	var n int
	require.NoError(t, connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil).QueryRow(context.Background(), `SELECT count(*) FROM `+table).Scan(&n))
	return n
}

func TestBootstrapOwner_CreatesTheFirstOwnerOfAnEmptyDatabase(t *testing.T) {
	p := pool(t)

	out, err := runBootstrapOwner(t, bootstrapPassword+"\n", "--username", "first", "--org-name", "Acme")
	require.NoError(t, err)
	assert.Contains(t, out, `first owner "first" created`)
	assert.NotContains(t, out, bootstrapPassword)

	first := accountOf(t, p, "first")
	assert.Regexp(t, `^grn:root/iam/user/usr-[0-9a-f]{32}$`, first)
	signIn, err := authn.UsernameSignIn("first")
	require.NoError(t, err)
	found, err := authnpg.NewSignInStore(p).Find(context.Background(), signIn)
	require.NoError(t, err)
	assert.Equal(t, first, found.String())

	var role, orgName string
	require.NoError(t, p.QueryRow(context.Background(),
		`SELECT m.role, o.name FROM org_members m JOIN orgs o ON o.grn = m.org_grn WHERE m.user_grn = $1`, first).
		Scan(&role, &orgName))
	assert.Equal(t, "owner", role)
	assert.Equal(t, "Acme", orgName)

	v, err := authnpg.NewPasswordCredentialStore(p).Get(context.Background(), found)
	require.NoError(t, err)
	require.NoError(t, v.Match(authn.Password(bootstrapPassword)), "the stored verifier accepts the password")
	assert.Error(t, v.Match(authn.Password("another password!")))
}

func TestBootstrapOwner_RefusesADatabaseThatHoldsAUser(t *testing.T) {
	p := pool(t)
	execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ('grn:root/iam/user/google-1', 'g', now(), now())`)

	_, err := runBootstrapOwner(t, bootstrapPassword+"\n", "--username", "first", "--org-name", "Acme")

	require.ErrorIs(t, err, cli.ErrDatabaseNotEmpty)
	assert.Equal(t, 1, bootstrapRows(t, "users"))
	assert.Equal(t, 0, bootstrapRows(t, "orgs"))
}

func TestBootstrapOwner_RefusesASecondRun(t *testing.T) {
	pool(t)
	_, err := runBootstrapOwner(t, bootstrapPassword+"\n", "--username", "first", "--org-name", "Acme")
	require.NoError(t, err)

	_, err = runBootstrapOwner(t, bootstrapPassword+"\n", "--username", "second", "--org-name", "Other")

	require.ErrorIs(t, err, cli.ErrDatabaseNotEmpty)
	assert.Equal(t, 1, bootstrapRows(t, "users"))
	assert.Equal(t, 1, bootstrapRows(t, "orgs"))
}

// A write that fails after the first leaves nothing of the earlier
// ones: the user, the credential and the organization are written in the
// transaction the owner row's failure rolls back (ADR-0239). The owner
// row is made to fail by a trigger that refuses it, dropped again when
// the test ends so no other test meets it.
func TestBootstrapOwner_AFailureAfterTheFirstWriteRollsEverythingBack(t *testing.T) {
	p := pool(t)
	execSQL(t, p, `CREATE FUNCTION bootstrap_refuse_owner() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'owner row refused for the test'; END $$`)
	execSQL(t, p, `CREATE TRIGGER bootstrap_refuse_owner BEFORE INSERT ON org_members FOR EACH ROW EXECUTE FUNCTION bootstrap_refuse_owner()`)
	dropped := false
	drop := func() {
		if dropped {
			return
		}
		dropped = true
		execSQL(t, p, `DROP TRIGGER bootstrap_refuse_owner ON org_members`)
		execSQL(t, p, `DROP FUNCTION bootstrap_refuse_owner()`)
	}
	t.Cleanup(drop)

	_, err := runBootstrapOwner(t, bootstrapPassword+"\n", "--username", "first", "--org-name", "Acme")

	require.Error(t, err)
	assert.NotErrorIs(t, err, cli.ErrDatabaseNotEmpty)
	for _, table := range []string{"users", "user_sign_ins", "password_credentials", "orgs", "org_members"} {
		assert.Equal(t, 0, bootstrapRows(t, table), table+" holds a row of the failed run")
	}

	// The next run finds the database as it was and succeeds.
	drop()
	_, err = runBootstrapOwner(t, bootstrapPassword+"\n", "--username", "first", "--org-name", "Acme")
	require.NoError(t, err)
	assert.Equal(t, 1, bootstrapRows(t, "users"))
	assert.Equal(t, 1, bootstrapRows(t, "org_members"))
}

func TestBootstrapOwner_WritesNothingForARefusedInput(t *testing.T) {
	pool(t)
	for name, c := range map[string]struct {
		stdin string
		args  []string
	}{
		"short password":     {"short\n", []string{"--username", "first", "--org-name", "Acme"}},
		"no password":        {"", []string{"--username", "first", "--org-name", "Acme"}},
		"bad username":       {bootstrapPassword + "\n", []string{"--username", "Not Valid", "--org-name", "Acme"}},
		"blank org name":     {bootstrapPassword + "\n", []string{"--username", "first", "--org-name", " "}},
		"missing --org-name": {bootstrapPassword + "\n", []string{"--username", "first"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := runBootstrapOwner(t, c.stdin, c.args...)
			require.Error(t, err)
			assert.Equal(t, 0, bootstrapRows(t, "users"))
			assert.Equal(t, 0, bootstrapRows(t, "orgs"))
		})
	}
}

func TestBootstrapOwner_OfTwoConcurrentRunsExactlyOneCreatesTheOwner(t *testing.T) {
	pool(t)
	t.Setenv("GARAM_DATABASE_URL", os.Getenv("GARAM_TEST_DATABASE_URL"))
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, name := range []string{"first", "second"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = bootstrapOwnerCommand(bootstrapPassword+"\n", "--username", name, "--org-name", "Acme")
		}()
	}
	wg.Wait()

	succeeded := 0
	for _, err := range errs {
		if err == nil {
			succeeded++
		}
	}
	assert.Equal(t, 1, succeeded)
	assert.Equal(t, 1, bootstrapRows(t, "users"))
}
