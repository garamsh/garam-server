package integration_test

import (
	"bytes"
	"context"
	"io"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDumpRestore_KeepsEveryRow writes a migrated schema out with
// pg_dump and reads it back with psql, which restores under an empty
// search path: every table holds as many rows as before.
func TestDumpRestore_KeepsEveryRow(t *testing.T) {
	const schema = "dump_restore_test"
	ctx := t.Context()
	p := pool(t)
	databaseURL := isolatedSchema(t, p, schema)
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	require.NoError(t, m.Up())
	sourceErr, databaseErr := m.Close()
	require.NoError(t, sourceErr)
	require.NoError(t, databaseErr)

	before := rowCounts(t, p, schema)
	require.Positive(t, before["apps"], "the migrations register garam's own apps")

	dump := inPostgres(t, nil, "pg_dump", "--schema="+schema)
	_, err = p.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	require.NoError(t, err)
	require.Empty(t, rowCounts(t, p, schema))
	inPostgres(t, bytes.NewReader(dump), "psql", "--quiet", "--set=ON_ERROR_STOP=1", "--output=/dev/null")

	assert.Equal(t, before, rowCounts(t, p, schema))
}

// rowCounts answers how many rows each table of schema holds.
func rowCounts(t *testing.T, p *pgxpool.Pool, schema string) map[string]int {
	t.Helper()
	ctx := context.Background()
	rows, err := p.Query(ctx, `SELECT tablename::text FROM pg_tables WHERE schemaname = $1`, schema)
	require.NoError(t, err)
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	counts := make(map[string]int, len(tables))
	for _, table := range tables {
		var n int
		require.NoError(t, p.QueryRow(ctx,
			"SELECT count(*) FROM "+pgx.Identifier{schema, table}.Sanitize()).Scan(&n))
		counts[table] = n
	}
	return counts
}

// inPostgres runs one of the server's own client programs on the
// suite's database, in the container GARAM_TEST_POSTGRES_CONTAINER
// names, which `make integration` sets: pg_dump refuses a server newer
// than itself, and the container holds the one of the server's version.
func inPostgres(t *testing.T, stdin io.Reader, program string, args ...string) []byte {
	t.Helper()
	container := os.Getenv("GARAM_TEST_POSTGRES_CONTAINER")
	require.NotEmpty(t, container, "GARAM_TEST_POSTGRES_CONTAINER is not set; run `make db-up integration`")
	database, err := url.Parse(os.Getenv("GARAM_TEST_DATABASE_URL"))
	require.NoError(t, err)

	call := append([]string{"exec", "-i", container, program,
		"--username=" + database.User.Username(), "--dbname=" + strings.TrimPrefix(database.Path, "/")}, args...)
	var stderr bytes.Buffer
	cmd := exec.CommandContext(t.Context(), "docker", call...)
	cmd.Stdin, cmd.Stderr = stdin, &stderr
	out, err := cmd.Output()
	require.NoError(t, err, "%s: %s", program, stderr.String())
	return out
}
