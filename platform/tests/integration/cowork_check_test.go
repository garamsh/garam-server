package integration_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/cli"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam/lib/errorx"
)

// coworkCommand runs `garam cowork` over the suite's database, or over
// url, and answers what it printed.
func coworkCommand(t *testing.T, url string) func(args ...string) (string, error) {
	t.Helper()
	kek := t.TempDir() + "/kek.hex"
	require.NoError(t, os.WriteFile(kek, []byte(strings.Repeat("07", ca.KeySize)), 0o600))
	t.Setenv("GARAM_DATABASE_URL", url)
	t.Setenv("GARAM_COWORK_DEV_KEY_FILE", kek)
	return func(args ...string) (string, error) {
		root := cli.NewRootCommand()
		var out strings.Builder
		root.SetArgs(append([]string{"cowork"}, args...))
		root.SetOut(&out)
		root.SetErr(io.Discard)
		err := root.Execute()
		return out.String(), err
	}
}

// TestCoworkCheck_FailsForARowGoneInPlaintextOrThatDoesNotOpen checks a
// world where every row is sealed, the control, and the same one with a
// row changed, a key broken, a row gone and every row in plaintext. No
// text shows in any.
func TestCoworkCheck_FailsForARowGoneInPlaintextOrThatDoesNotOpen(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "sealcheck")
	run := coworkCommand(t, os.Getenv("GARAM_TEST_DATABASE_URL"))
	check := func(args ...string) (string, error) {
		out, err := run(append([]string{"check"}, args...)...)
		assert.NotContains(t, out, secret)
		return out, err
	}
	refused := func(err error) {
		t.Helper()
		assert.True(t, errorx.IsKind(err, errorx.KindFailedPrecondition), "%v", err)
	}
	rows := func(table string) int { return countRows(t, w.pool, `SELECT count(*) FROM `+table) }

	counted, err := check("--count")
	require.NoError(t, err)
	before := strings.TrimSpace(counted)
	out, err := check("--before", before)
	require.NoError(t, err, out)
	for _, table := range sealedTables {
		n := rows(table)
		assert.Contains(t, strings.Split(before, ","), fmt.Sprintf("%s=%d", table, n))
		assert.Contains(t, out, fmt.Sprintf("%s: %d rows, 0 in plaintext, 0 do not open, %d before\n", table, n, n))
	}

	execSQL(t, w.pool, `CREATE TABLE sealing_kept AS SELECT id, title_sealed FROM cowork_nodes WHERE id = $1::uuid`, w.page)
	t.Cleanup(func() { execSQL(t, w.pool, `DROP TABLE IF EXISTS sealing_kept`) })
	execSQL(t, w.pool, `UPDATE cowork_nodes SET title_sealed = set_byte(title_sealed, 20, get_byte(title_sealed, 20) # 1) WHERE id = $1`, w.page)
	out, err = check()
	refused(err)
	assert.Contains(t, out, fmt.Sprintf("cowork_nodes: %d rows, 0 in plaintext, 1 do not open: FAILED\n", rows("cowork_nodes")))
	assert.Equal(t, 1, strings.Count(out, "FAILED"), out)
	execSQL(t, w.pool, `UPDATE cowork_nodes n SET title_sealed = k.title_sealed FROM sealing_kept k WHERE k.id = n.id`)
	_, err = check()
	require.NoError(t, err)

	const swap = `UPDATE cowork_space_keys SET wrapped = $2 WHERE owner_grn = $1`
	var good string
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT wrapped FROM cowork_space_keys WHERE owner_grn = $1`, w.org.String()).Scan(&good))
	execSQL(t, w.pool, swap, w.org.String(), good[:len(good)-8]+"AAAAAAA=")
	out, err = check()
	refused(err)
	assert.Contains(t, out, fmt.Sprintf("cowork_nodes: %[1]d rows, 0 in plaintext, %[1]d do not open: FAILED\n", rows("cowork_nodes")))
	assert.Contains(t, out, "cowork_copies: 1 rows, 0 in plaintext, 0 do not open\n", "a person's key is another")
	execSQL(t, w.pool, swap, w.org.String(), good)

	execSQL(t, w.pool, `DELETE FROM cowork_room_messages`)
	out, err = check("--before", before)
	refused(err)
	assert.Contains(t, out, "cowork_room_messages: 0 rows, 0 in plaintext, 0 do not open, 1 before: FAILED\n")
	assert.Equal(t, 1, strings.Count(out, "FAILED"), out)
	_, err = check()
	require.NoError(t, err, "nobody said there was one")

	require.NoError(t, w.store.Unseal(ctx))
	out, err = check()
	refused(err)
	assert.Contains(t, out, fmt.Sprintf("cowork_nodes: %[1]d rows, %[1]d in plaintext, 0 do not open: FAILED\n", rows("cowork_nodes")))
	assert.Contains(t, out, fmt.Sprintf("cowork_blobs: %d rows, 0 in plaintext, 0 do not open\n", rows("cowork_blobs")))

	for _, line := range []string{"cowork_nodes", "cowork_nodes=many", "users=1"} {
		_, err = check("--before", line)
		assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "%s: %v", line, err)
	}
}

// TestCoworkCheck_CountsOverAnEarlierSchema counts where one table has
// no key version yet and another is not there.
func TestCoworkCheck_CountsOverAnEarlierSchema(t *testing.T) {
	url := isolatedSchema(t, pool(t), "cowork_check")
	m, err := migrate.New("file://"+migrationsDir(t), url)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(180))
	p, err := pgxpool.New(t.Context(), url)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	execSQL(t, p, `ALTER TABLE cowork_comments DROP COLUMN key_version CASCADE`)
	acme := orgRootGRN("checked")
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'checked', now(), now())`, acme.String())
	execSQL(t, p, `INSERT INTO cowork_nodes (id, org_grn, title, kind, author_grn, editor_grn, size, position)
		VALUES (gen_random_uuid(), $1, 'Before', 'page', $2, $2, 0, 'a')`, acme.String(), "grn:root/iam/user/ada")
	out, err := coworkCommand(t, url)("check", "--count")
	require.NoError(t, err)
	assert.Contains(t, out, "cowork_nodes=1")
	assert.Contains(t, out, "cowork_comments=0")
	assert.NotContains(t, out, "cowork_blobs")
}

// TestCoworkCheck_HoldsAndWaitsForNoRow checks while another
// transaction holds every page, and counts them all.
func TestCoworkCheck_HoldsAndWaitsForNoRow(t *testing.T) {
	w := newSealedWorld(t, "sealcheckheld")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tx, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	_, err = tx.Exec(ctx, `SELECT 1 FROM cowork_nodes FOR UPDATE`)
	require.NoError(t, err)
	got, err := w.store.Check(ctx)
	require.NoError(t, err)
	i := slices.IndexFunc(got, func(s documentpg.TableState) bool { return s.Table == "cowork_nodes" })
	require.GreaterOrEqual(t, i, 0)
	assert.Positive(t, got[i].Rows)
	assert.Zero(t, got[i].Unopened)
}

// TestCoworkCommand_UnsealingTheMessagesLeavesTheCoworkSealed holds
// that a release which seals the Cowork alone finds it as it was.
func TestCoworkCommand_UnsealingTheMessagesLeavesTheCoworkSealed(t *testing.T) {
	w := newSealedWorld(t, "sealmessages")
	out, err := coworkCommand(t, os.Getenv("GARAM_TEST_DATABASE_URL"))("unseal", "--messages")
	require.NoError(t, err)
	assert.Equal(t, "every message is in plaintext\n", out)
	assert.Empty(t, found(t, w.pool, secret))
	for _, table := range plainTables() {
		assert.Zero(t, underVersion(t, w.pool, table, 0), table)
	}
}
