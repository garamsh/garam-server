package integration_test

import (
	"context"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/document/seal"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
)

// TestCoworkSealing_AServerFromBeforeItWritesNothingOverASealedRow
// sends the writes of the release before the sealing, as its queries
// spell them, to sealed rows. Each ends in an error and leaves the row,
// rather than plaintext kept beside the sealed value, which nobody
// would read or count. The same writes stand on rows not sealed yet.
func TestCoworkSealing_AServerFromBeforeItWritesNothingOverASealedRow(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "sealoldwrites")
	copyID := func() string {
		var id string
		require.NoError(t, w.pool.QueryRow(ctx, `SELECT id::text FROM cowork_copies WHERE owner_grn = $1`, w.owner.String()).Scan(&id))
		return id
	}()
	const node = `UPDATE cowork_nodes SET title = $2, body = $3, properties = $4::jsonb, sheet = $5::jsonb, links = $6::text[],
		editor_grn = editor_grn, version = version + 1, changed_at = now() WHERE id = $1`
	old := map[string]struct {
		sql  string
		args []any
	}{
		"a title":      {node, []any{w.page, "old", "", "{}", nil, []string{}}},
		"a body":       {node, []any{w.page, "", "old", "{}", nil, []string{}}},
		"properties":   {node, []any{w.page, "", "", `{"area":"old"}`, nil, []string{}}},
		"a sheet":      {node, []any{w.page, "", "", "{}", `{}`, []string{}}},
		"links":        {node, []any{w.page, "", "", "{}", nil, []string{w.child}}},
		"its values":   {`UPDATE cowork_nodes SET properties = $2::jsonb WHERE id = $1`, []any{w.child, `{"area":"old"}`}},
		"a file":       {`INSERT INTO cowork_files (node_id, media_type, data) VALUES ($1, $2, $3) ON CONFLICT (node_id) DO UPDATE SET media_type = EXCLUDED.media_type, data = EXCLUDED.data`, []any{w.file, "text/plain", []byte("old")}},
		"an empty one": {`INSERT INTO cowork_files (node_id, media_type, data) VALUES ($1, $2, $3) ON CONFLICT (node_id) DO UPDATE SET media_type = EXCLUDED.media_type, data = EXCLUDED.data`, []any{w.file, "text/plain", []byte{}}},
		"a fold":       {`UPDATE cowork_live_states SET state = $2, revision = $3 WHERE node_id = $1`, []any{w.page, []byte("old"), 99}},
		"an empty fold, which moves the revision alone": {`UPDATE cowork_live_states SET state = $2, revision = $3 WHERE node_id = $1`, []any{w.page, []byte{}, 99}},
		"a copy": {`UPDATE cowork_copies SET name = $2, body = $3, editor_grn = owner_grn, version = version + 1, changed_at = now() WHERE id = $1`, []any{copyID, "old", ""}},
		// 000185's own columns, by a server of that migration.
		"a version's name": {`UPDATE cowork_node_versions SET name = $2 WHERE node_id = $1`, []any{w.page, []byte("a name longer than what sealing adds to one")}},
		"a kept state":     {`UPDATE cowork_live_checkpoints SET state = $2 WHERE node_id = $1`, []any{w.page, []byte("a state longer than what sealing adds to one")}},
		"a note":           {`UPDATE cowork_changes SET note = $2 WHERE node_id = $1`, []any{w.page, []byte("short")}},
		// And a sealed value lost.
		"no value": {`UPDATE cowork_nodes SET title_sealed = NULL WHERE id = $1`, []any{w.page}},
	}
	read := w.everything(w.store)
	for name, c := range old {
		_, err := w.pool.Exec(ctx, c.sql, c.args...)
		var refused *pgconn.PgError
		require.ErrorAs(t, err, &refused, name)
		assert.Equal(t, "23514", refused.Code, name)
	}
	// The tables no statement of that release changes hold it too.
	for table, column := range map[string]string{
		"cowork_live_updates": "data", "cowork_comments": "body", "cowork_room_messages": "body", "cowork_runs": "note",
		"cowork_wakes": "who", "cowork_node_versions": "body",
	} {
		_, err := w.pool.Exec(ctx, `UPDATE `+table+` SET `+column+` = 'old'`)
		require.Error(t, err, table)
		assert.Contains(t, err.Error(), table+"_sealed_check")
	}
	assert.JSONEq(t, read, w.everything(w.store), "every row is as it was")

	require.NoError(t, w.store.Unseal(ctx))
	delete(old, "no value")
	for name, c := range old {
		_, err := w.pool.Exec(ctx, c.sql, c.args...)
		require.NoError(t, err, "on a plaintext row: %s", name)
	}
}

// TestCoworkSealing_APassNotTurnedOnOnlyCounts holds what a rolling
// release from before the sealing rests on: rows in plaintext stay so
// and are reported while the sealing is off, and a write is sealed.
func TestCoworkSealing_APassNotTurnedOnOnlyCounts(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "sealoff")
	require.NoError(t, w.store.Unseal(ctx))
	kept, err := w.store.Unsealed(ctx)
	require.NoError(t, err)
	once, cancel := context.WithCancel(ctx)
	var told map[string]int64
	w.store.RunSealing(once, time.Hour, false, func(left map[string]int64) { told = left; cancel() })
	assert.Equal(t, kept, told)
	left, err := w.store.Unsealed(ctx)
	require.NoError(t, err)
	assert.Equal(t, kept, left, "nothing was sealed")
	_, err = w.store.CommentNode(ctx, w.org, w.owner.String(), w.page, "written meanwhile")
	require.NoError(t, err)
	assert.Empty(t, found(t, w.pool, "written meanwhile"))
}

// TestCoworkSealing_AnOwnerWhoseKeyDoesNotOpenStopsNobodyElse breaks
// one organization's wrapped key. The sealing, a rotation and a rewrap
// go past it and reach every other owner, `status` names it, and once
// the key is back so are its rows.
func TestCoworkSealing_AnOwnerWhoseKeyDoesNotOpenStopsNobodyElse(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "sealbroken")
	// Two more, so that one is met after the broken one in any order.
	others := []string{"sealbrokena", "sealbrokenz"}
	for _, name := range others {
		o := grnOf("org", name)
		require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(o, name)))
		_, err := w.store.CreateNode(ctx, o, w.owner.String(), document.NodeDraft{Title: secret})
		require.NoError(t, err)
	}
	read := w.everything(w.store)
	require.NoError(t, w.store.Unseal(ctx))
	const swap = `UPDATE cowork_space_keys SET wrapped = $2 WHERE owner_grn = $1 AND version = 1`
	var good string
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT wrapped FROM cowork_space_keys WHERE owner_grn = $1`, w.org.String()).Scan(&good))
	execSQL(t, w.pool, swap, w.org.String(), good[:len(good)-8]+"AAAAAAA=")

	fresh := func() *documentpg.Store { return documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)) }
	plain := func(owner string) int {
		return countRows(t, w.pool, `SELECT count(*) FROM cowork_nodes WHERE org_grn = $1 AND key_version = 0`, owner)
	}
	require.NoError(t, fresh().Seal(ctx))
	assert.NotZero(t, plain(w.org.String()), "its rows stay as they are")
	for _, name := range others {
		assert.Zero(t, plain(grnOf("org", name).String()), "%s is sealed", name)
	}
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM cowork_copies WHERE key_version = 0`), "so is a person's copy")

	// Out of reach, the root key stops the pass instead.
	root := &watchedRoot{Root: fileRoot(t)}
	root.down.Store(true)
	err := documentpg.New(w.pool, yjsEngine(t), seal.NewKeyring(root)).Seal(ctx)
	assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)

	kek := t.TempDir() + "/kek.hex"
	require.NoError(t, os.WriteFile(kek, []byte(strings.Repeat("07", ca.KeySize)), 0o600))
	t.Setenv("GARAM_DATABASE_URL", os.Getenv("GARAM_TEST_DATABASE_URL"))
	t.Setenv("GARAM_COWORK_DEV_KEY_FILE", kek)
	run := func(args ...string) (string, error) {
		cmd := cli.NewRootCommand()
		var out strings.Builder
		cmd.SetArgs(append([]string{"cowork"}, args...))
		cmd.SetOut(&out)
		cmd.SetErr(io.Discard)
		err := cmd.Execute()
		return out.String(), err
	}
	out, err := run("status")
	require.NoError(t, err)
	assert.Contains(t, out, w.org.String()+": version 1 seals new writes, and does not open: data_loss\n")
	assert.Equal(t, 1, strings.Count(out, "does not open"), out)
	out, err = run("rewrap")
	assert.True(t, errorx.IsKind(err, errorx.KindDataLoss), "%v", err)
	assert.Contains(t, out, w.org.String()+": version 1 is not rewrapped: data_loss\n")
	assert.Contains(t, out, "rewrapped 3 space keys\n", "the others are")

	// Sealed under a key that then breaks, a rotation passes it too.
	execSQL(t, w.pool, swap, w.org.String(), good)
	require.NoError(t, fresh().Seal(ctx))
	require.Zero(t, plain(w.org.String()))
	execSQL(t, w.pool, swap, w.org.String(), good[:len(good)-8]+"AAAAAAA=")
	_, err = run("rotate")
	require.NoError(t, err)
	require.NoError(t, fresh().Seal(ctx))
	under := func(owner string, version int) int {
		return countRows(t, w.pool, `SELECT count(*) FROM cowork_nodes WHERE org_grn = $1 AND key_version = $2`, owner, version)
	}
	assert.NotZero(t, under(w.org.String(), 1))
	for _, name := range others {
		assert.Zero(t, under(grnOf("org", name).String(), 1), name)
	}
	execSQL(t, w.pool, swap, w.org.String(), good)
	require.NoError(t, fresh().Seal(ctx))
	assert.Zero(t, under(w.org.String(), 1))
	assert.JSONEq(t, read, w.everything(fresh()), "nothing was lost")
}

// idleRoot is a root key that finds, each time it is asked, whether the
// pool it watches has a connection in use.
type idleRoot struct {
	seal.Root
	pool        *pgxpool.Pool
	calls, busy atomic.Int32
}

func (r *idleRoot) see() {
	r.calls.Add(1)
	if r.pool.Stat().AcquiredConns() > 0 {
		r.busy.Add(1)
	}
}

func (r *idleRoot) Wrap(ctx context.Context, plaintext []byte) (string, error) {
	r.see()
	return r.Root.Wrap(ctx, plaintext)
}

func (r *idleRoot) Unwrap(ctx context.Context, wrapped string) ([]byte, error) {
	r.see()
	return r.Root.Unwrap(ctx, wrapped)
}

// TestCoworkSealing_TheRootKeyIsAskedOutsideEveryTransaction goes over
// the paths that first need a key, each in a process that opened none,
// on one connection: none holds a connection, and so a transaction or a
// lock, while the root key is asked.
func TestCoworkSealing_TheRootKeyIsAskedOutsideEveryTransaction(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "sealidle")
	ada := w.owner.String()
	one := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.MaxConns = 1 })
	fresh := grnOf("org", "sealidlenew")
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(fresh, "sealidlenew")))
	title := "changed"
	for name, call := range map[string]func(*documentpg.Store) error{
		"a read":    func(s *documentpg.Store) error { _, err := s.Node(ctx, w.org, w.page); return err },
		"a search":  func(s *documentpg.Store) error { _, err := s.Scan(ctx, w.org, document.Cursor{}, 10); return err },
		"the tree":  func(s *documentpg.Store) error { _, err := s.Tree(ctx, w.org); return err },
		"live":      func(s *documentpg.Store) error { _, err := s.JoinLive(ctx, w.org, w.page); return err },
		"a comment": func(s *documentpg.Store) error { _, err := s.CommentNode(ctx, w.org, ada, w.page, "hi"); return err },
		"a memory":  func(s *documentpg.Store) error { _, err := s.SearchMemory(ctx, w.org, w.keeper, secret); return err },
		"the first page of an organization": func(s *documentpg.Store) error {
			_, err := s.CreateNode(ctx, fresh, ada, document.NodeDraft{Title: "x"})
			return err
		},
		"the first copy of a person": func(s *documentpg.Store) error {
			_, err := s.PutCopy(ctx, w.sender.String(), "n-9", document.CopyWrite{Name: "x", Body: "y"})
			return err
		},
		"a change": func(s *documentpg.Store) error {
			n, err := w.store.Node(ctx, w.org, w.child)
			if err != nil {
				return err
			}
			_, err = s.ChangeNode(ctx, w.org, ada, w.child, document.NodeChange{Title: &title, Version: n.Version})
			return err
		},
		"a revert": func(s *documentpg.Store) error {
			_, err := liveWorld{w: w.registrationWorld, store: s}.revert(t, ada, w.page, document.Revert{Version: 1, Note: "back"})
			return err
		},
		"due wakes": func(s *documentpg.Store) error {
			execSQL(t, w.pool, `UPDATE cowork_wakes SET at = now() - interval '1 second'`)
			due, err := s.TakeWakes(ctx, 10)
			assert.Len(t, due, 2, "each is taken once")
			return err
		},
		"the past": func(s *documentpg.Store) error {
			execSQL(t, w.pool, `UPDATE cowork_live_updates SET at = at - interval '31 days'`)
			return s.ForgetPast(ctx)
		},
		"a rotation": func(s *documentpg.Store) error {
			keys, err := w.store.SpaceKeys(ctx)
			require.NoError(t, err)
			for _, k := range keys {
				if k.Latest {
					_, err := w.store.Rotate(ctx, k)
					require.NoError(t, err)
				}
			}
			return s.Seal(ctx)
		},
	} {
		root := &idleRoot{Root: fileRoot(t), pool: one}
		require.NoError(t, call(documentpg.New(one, yjsEngine(t), seal.NewKeyring(root))), name)
		assert.NotZero(t, root.calls.Load(), name)
		assert.Zero(t, root.busy.Load(), "%s asks the root key while it holds a connection", name)
	}
}

// TestCoworkSealing_AVersionWithNothingToDoIsNotLookedForEachPass
// counts the statements that look for an older version's rows, which
// read whole tables.
func TestCoworkSealing_AVersionWithNothingToDoIsNotLookedForEachPass(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "sealrest")
	keys, err := w.store.SpaceKeys(ctx)
	require.NoError(t, err)
	for _, k := range keys {
		_, err := w.store.Rotate(ctx, k)
		require.NoError(t, err)
	}
	require.NoError(t, w.store.Seal(ctx))
	var looked atomic.Int32
	watching := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) {
		cfg.ConnConfig.Tracer = statementsNaming{"t.key_version = 1 ", &looked}
	})
	store := documentpg.New(watching, yjsEngine(t), spaceKeys(t))
	for range 3 {
		require.NoError(t, store.Seal(ctx))
	}
	assert.Zero(t, looked.Load(), "an emptied version is left until it is deleted")

	// One whose row does not open is looked at once, not every pass.
	execSQL(t, w.pool, `UPDATE cowork_space_keys SET emptied_at = NULL WHERE version = 1`)
	execSQL(t, w.pool, `UPDATE cowork_runs SET key_version = 1`)
	require.NoError(t, store.Seal(ctx))
	first := looked.Load()
	assert.NotZero(t, first)
	require.NoError(t, store.Seal(ctx))
	assert.Equal(t, first, looked.Load())
}

// TestCoworkSealing_TheBytesCountedAreThoseKeptAtEveryStep compares
// what a page is counted to hold with what its rows hold sealed, in
// plaintext, with a pass cut on the way, and sealed again.
func TestCoworkSealing_TheBytesCountedAreThoseKeptAtEveryStep(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "sealbytes")
	l := liveWorld{w: w.registrationWorld, store: w.store}
	for range 120 {
		_, err := w.store.CommentNode(ctx, w.org, w.owner.String(), w.page, "noted")
		require.NoError(t, err)
	}
	sum := func() int { return countRows(t, w.pool, `SELECT sum(bytes) FROM cowork_page_bytes`) }
	countedBytes(t, l, "sealed as written")
	require.NoError(t, w.store.Unseal(ctx))
	countedBytes(t, l, "in plaintext")
	plain := sum()
	for _, statement := range []string{
		"UPDATE cowork_nodes", "UPDATE cowork_node_versions", "UPDATE cowork_changes", "UPDATE cowork_files",
		"UPDATE cowork_live_states", "UPDATE cowork_live_updates", "UPDATE cowork_live_checkpoints", "UPDATE cowork_comments",
		"UPDATE cowork_room_messages",
	} {
		stopped, cancel := context.WithCancel(ctx)
		n := 1
		if statement == "UPDATE cowork_comments" {
			n = 110
		}
		cut := &cutAfter{statement: statement, left: n, cancel: cancel}
		cutting := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.ConnConfig.Tracer = cut })
		require.Error(t, documentpg.New(cutting, yjsEngine(t), spaceKeys(t)).Seal(stopped), statement)
		cancel()
		countedBytes(t, l, "a pass cut at "+statement)
	}
	require.NoError(t, w.store.Seal(ctx))
	countedBytes(t, l, "sealed by the pass")
	assert.Greater(t, sum(), plain)
}

// TestCoworkSealing_ForgettingThePastAndWritesGoOnBesideAPass runs the
// thirty-day deletion, writes and two sealing passes over the same
// pages at once: none waits for another for good, and every row ends
// sealed and counted.
func TestCoworkSealing_ForgettingThePastAndWritesGoOnBesideAPass(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	l := newLiveWorld(t, "sealforget")
	ada := l.w.owner.String()
	pages := []string{l.page.ID}
	for range 5 {
		pages = append(pages, l.make(t, "Page", "", "0\n").ID)
	}
	for round := range 6 {
		for _, id := range pages {
			for range 4 {
				l.write(t, ada, id, l.read(t, id).Body+"more\n")
			}
			l.old(t, id, document.HistoryLasts+time.Hour)
			l.write(t, ada, id, l.read(t, id).Body+"recent\n")
		}
		require.NoError(t, l.store.Unseal(ctx))
		work := []func() error{
			func() error { return documentpg.New(l.w.pool, yjsEngine(t), spaceKeys(t)).Seal(ctx) },
			func() error { return documentpg.New(l.w.pool, yjsEngine(t), spaceKeys(t)).Seal(ctx) },
			func() error { return l.store.ForgetPast(ctx) },
			func() error {
				for _, id := range pages {
					if _, err := l.store.CommentNode(ctx, l.w.org, ada, id, "beside"); err != nil {
						return err
					}
				}
				return nil
			},
		}
		errs := make(chan error, len(work))
		for _, do := range work {
			go func() { errs <- do() }()
		}
		for range work {
			require.NoError(t, <-errs, "round %d", round)
		}
	}
	require.NoError(t, l.store.ForgetPast(ctx), "a page a write held is the next time's")
	require.NoError(t, l.store.Seal(ctx))
	left, err := l.store.Unsealed(ctx)
	require.NoError(t, err)
	assert.Zero(t, total(left))
	countedBytes(t, l, "after all of it")
	for _, id := range pages {
		assert.Contains(t, l.read(t, id).Body, "recent\n")
		assert.Equal(t, 1, countRows(t, l.w.pool, `SELECT count(*) FROM cowork_live_updates WHERE node_id = $1`, id), "the recent update is left")
	}
}

// TestMigration000186_TheWayBackWaitsForAWriteAndCountsIt holds that a
// row sealed while the migration is taken back is not lost: the way
// back waits for the writer in hand and then refuses.
func TestMigration000186_TheWayBackWaitsForAWriteAndCountsIt(t *testing.T) {
	ctx := context.Background()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000186_lock")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(186))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	acme := orgRootGRN("mig186lock").String()
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'mig186lock', now(), now())`, acme)
	tx, err := p.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `INSERT INTO cowork_nodes (id, org_grn, title, body, kind, author_grn, editor_grn, size, position, key_version,
			title_sealed, body_sealed, properties_sealed, sheet_sealed, links_sealed)
		VALUES (gen_random_uuid(), $1, '', '', 'page', 'a', 'a', 0, 'a', 1, 't', 'b', 'p', 's', 'l')`, acme)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- m.Steps(-1) }()
	require.Eventually(t, func() bool {
		return countRows(t, p, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%IN ACCESS EXCLUSIVE MODE%' AND pid <> pg_backend_pid()`) > 0
	}, 10*time.Second, 20*time.Millisecond, "the way back waits for the writer")
	require.NoError(t, tx.Commit(ctx))
	err = <-done
	require.Error(t, err)
	assert.Contains(t, err.Error(), "garam cowork unseal")
}

// statementsNaming counts the statements that hold text.
type statementsNaming struct {
	text string
	n    *atomic.Int32
}

func (s statementsNaming) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if strings.Contains(q.SQL, s.text) {
		s.n.Add(1)
	}
	return ctx
}

func (statementsNaming) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
