package integration_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/source"
	"github.com/garamsh/garam-server/platform/internal/seal"
	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
	"github.com/garamsh/garam-server/platform/internal/task"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// stopDomain is the world's domain as two looks without its value leave
// it.
func (w *takeWorld) stopDomain() {
	w.t.Helper()
	execSQL(w.t, w.pool, `UPDATE email_domains SET state = 'stopped',
		changes = changes || jsonb_build_array(jsonb_build_object('state', 'stopped', 'at', $1::timestamptz))`, w.clock)
	w.clock = w.clock.Add(time.Second)
}

func (w *takeWorld) passHeld() {
	w.t.Helper()
	held := &agentemail.Held{Repo: w.inbox, Clear: w.inbox.ClearObjects}
	require.NoError(w.t, held.Pass(w.t.Context()))
}

// What was held is delivered once its domain goes on (garam ADR-0482
// decision 3), and not before.
func TestAgentEmailHeld_IsDeliveredOnceItsDomainGoesOn(t *testing.T) {
	w := newTakeWorld(t)
	w.stopDomain()
	w.deliver(rawEmail("one", "s", "t"))
	w.take()
	w.deliver(rawEmail("two", "s", "t"), func(t *source.Taken) { t.Spam = source.Failed })
	w.take()

	w.passHeld()
	assert.Equal(t, 2, w.count(`emails WHERE held`), "the domain is still stopped")

	execSQL(t, w.pool, `UPDATE email_domains SET state = 'connected'`)
	w.passHeld()
	assert.Equal(t, 2, w.count(`emails WHERE NOT held AND thread_id IS NOT NULL`))
	assert.Equal(t, 2, w.count(`email_threads`))
	assert.Equal(t, 1, w.rowsOf(w.ada), "spam tells nobody")
	assert.Equal(t, 1, w.rowsOf(w.cluster))

	w.passHeld()
	assert.Equal(t, 1, w.rowsOf(w.ada))
}

// What was held is deleted where the connection ends, and a name connected
// again does not bring it back.
func TestAgentEmailHeld_IsDeletedWhereTheConnectionEnds(t *testing.T) {
	for name, again := range map[string]bool{"ended": false, "connected again": true} {
		t.Run(name, func(t *testing.T) {
			w := newTakeWorld(t)
			w.stopDomain()
			w.deliver(withAttachment("one", "content"))
			w.take()
			require.Equal(t, 1, w.count(`emails WHERE held`))
			require.NotZero(t, w.count(`email_attachments`))

			require.NoError(t, w.service.Disconnect(t.Context(), w.a, w.domain.ID))
			if again {
				w.now = w.clock.Add(time.Minute)
				w.connected("acme.example")
			}
			w.passHeld()
			assert.Zero(t, w.count(`emails`))
			assert.Zero(t, w.count(`email_attachments`))
			assert.Zero(t, w.count(`email_object_deletions WHERE due_from <= now()`))
			assert.Zero(t, w.count(`inbox_rows WHERE of_type = 'email'`))
		})
	}
}

// A stop and an end are each in the access log and in every
// administrator's Inbox, once (ADR-0476 decision 4), and in no list of
// tasks.
func TestAgentEmailHeld_TellsAdministratorsOfAStopAndAnEnd(t *testing.T) {
	w := newAddressWorld(t)
	delete(w.dns.txt, w.domain.ProofRecord().Name)
	link := "grn:acme/iam/email-domain/" + w.domain.ID.String()
	told := func() int {
		t.Helper()
		var n int
		require.NoError(t, w.pool.QueryRow(t.Context(),
			`SELECT count(*) FROM inbox_rows WHERE of_type = 'email_domain' AND owner_grn = $1 AND link = $2`,
			w.ada.String(), link).Scan(&n))
		return n
	}
	logged := func(event string) int {
		t.Helper()
		var n int
		require.NoError(t, w.pool.QueryRow(t.Context(),
			`SELECT count(*) FROM org_changes WHERE event = $1 AND item = 'acme.example' AND actor_kind = 'garam'`,
			event).Scan(&n))
		return n
	}

	w.sweep(time.Hour)
	require.Equal(t, agentemail.StateDoubted, w.state(w.domain))
	assert.Zero(t, told(), "a domain in doubt only waits")

	w.sweep(10 * time.Minute)
	require.Equal(t, agentemail.StateStopped, w.state(w.domain))
	w.sweep(time.Hour)
	assert.Equal(t, 1, told())
	assert.Equal(t, 1, logged("email.domain_stopped"))

	w.sweep(8 * 24 * time.Hour)
	require.Equal(t, agentemail.StateEnded, w.state(w.domain))
	assert.Equal(t, 2, told())
	rows, err := w.pool.Query(t.Context(),
		`SELECT notice FROM inbox_rows WHERE of_type = 'email_domain' AND owner_grn = $1`, w.ada.String())
	require.NoError(t, err)
	notices, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"email_domain_stopped", "email_domain_ended"}, notices)
	assert.Equal(t, 1, logged("email.domain_ended"))

	tasks := w.inboxOf()
	listing := task.InboxListing{Who: w.ada.String(), Max: 10, PerTask: 10}
	page, err := tasks.Inbox(t.Context(), w.a, listing)
	require.NoError(t, err)
	require.Len(t, page.Groups, 1)
	assert.Equal(t, link, page.Groups[0].Link)
	assert.Equal(t, w.domain.ID.String(), page.Groups[0].Key())
	require.Len(t, page.Groups[0].Rows, 2)
	var what []string
	var ids []string
	for _, r := range page.Groups[0].Rows {
		assert.Equal(t, task.OfCompany, r.OfType)
		require.NotNil(t, r.Company)
		assert.Empty(t, r.Company.By, "garam decided it")
		what = append(what, r.Company.What)
		ids = append(ids, r.ID)
	}
	assert.ElementsMatch(t, notices, what)
	assert.Equal(t, 2, page.Unread)
	named, err := tasks.InboxOrgs(t.Context(), w.ada.String(), ids)
	require.NoError(t, err)
	assert.Equal(t, []grn.GRN{w.a}, named)

	// A link's own list is the same rows.
	of := listing
	of.Link = link
	page, err = tasks.Inbox(t.Context(), w.a, of)
	require.NoError(t, err)
	require.Len(t, page.Groups, 1)
	require.Len(t, page.Groups[0].Rows, 2)
	require.NotNil(t, page.Groups[0].Rows[0].Company)

	done := true
	marked := func() (n int) {
		require.NoError(t, w.pool.QueryRow(t.Context(),
			`SELECT count(*) FROM inbox_rows WHERE of_type = 'email_domain' AND done_at IS NOT NULL`).Scan(&n))
		return n
	}
	// They are the organization's data: nothing of them is for one who
	// no longer runs it.
	execSQL(t, w.pool, `UPDATE org_members SET role = 'member' WHERE user_grn = '`+w.ada.String()+`'`)
	page, err = tasks.Inbox(t.Context(), w.a, listing)
	require.NoError(t, err)
	assert.Empty(t, page.Groups)
	assert.Zero(t, page.Unread)
	require.NoError(t, tasks.Mark(t.Context(), w.a, w.ada.String(), ids, task.InboxMarks{Done: &done}))
	assert.Zero(t, marked())

	execSQL(t, w.pool, `UPDATE org_members SET role = 'owner' WHERE user_grn = '`+w.ada.String()+`'`)
	require.NoError(t, tasks.Mark(t.Context(), w.a, w.ada.String(), ids, task.InboxMarks{Done: &done}))
	assert.Equal(t, 2, marked())
}

// inboxOf is the Inbox as its readers ask it.
func (w *addressWorld) inboxOf() *taskpg.Store {
	return taskpg.New(sealpg.NewKeySpace(w.pool, spaceKeys(w.t)).Scoped(seal.Tasks))
}

// heldWorld is a world with an email of each id held for a domain that
// has gone on.
func heldWorld(t *testing.T, ids ...string) (*takeWorld, []string) {
	t.Helper()
	w := newTakeWorld(t)
	w.stopDomain()
	var taken []string
	for _, id := range ids {
		taken = append(taken, w.deliver(rawEmail(id, "s", "t")))
		w.take()
	}
	execSQL(t, w.pool, `UPDATE email_domains SET state = 'connected'`)
	return w, taken
}

// Two servers that release at once put each email in once.
func TestAgentEmailHeld_TwoPassesPutEachInOnce(t *testing.T) {
	w, _ := heldWorld(t, "a", "b", "c", "d", "e", "f", "g", "h")
	held := &agentemail.Held{Repo: w.inbox, Clear: w.inbox.ClearObjects}
	failed := make(chan error, 2)
	for range 2 {
		go func() { failed <- held.Pass(t.Context()) }()
	}
	require.NoError(t, <-failed)
	require.NoError(t, <-failed)
	assert.Zero(t, w.count(`emails WHERE held`))
	assert.Equal(t, 8, w.count(`email_threads`))
	assert.Equal(t, 8, w.rowsOf(w.ada))
	assert.Equal(t, 8, w.rowsOf(w.cluster))
}

func TestAgentEmailHeld_OneThatDoesNotOpenKeepsNoOtherWaiting(t *testing.T) {
	w, taken := heldWorld(t, "one", "two")
	execSQL(t, w.pool, `UPDATE emails SET content_sealed = substring(content_sealed FOR 5)
		|| decode(repeat('00', octet_length(content_sealed) - 5), 'hex') WHERE source_id = $1`, taken[0])
	held := &agentemail.Held{Repo: w.inbox, Clear: w.inbox.ClearObjects}
	require.Error(t, held.Pass(t.Context()))
	assert.Equal(t, 1, w.count(`emails WHERE held`))
	assert.Equal(t, 1, w.count(`emails WHERE NOT held`))
	assert.Equal(t, 1, w.rowsOf(w.ada))
}

func TestAgentEmailHeld_TellsNobodyWhoWasSuspended(t *testing.T) {
	w, _ := heldWorld(t, "one")
	execSQL(t, w.pool, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.ada.String())
	w.passHeld()
	assert.Zero(t, w.rowsOf(w.ada))
	assert.Equal(t, 1, w.rowsOf(w.cluster))
}

// A release waits only so long for its organization's mailboxes.
func TestAgentEmailHeld_WaitsOnlySoLongForItsMailboxes(t *testing.T) {
	w, _ := heldWorld(t, "one")
	other, err := w.pool.Begin(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() { _ = other.Rollback(context.Background()) })
	_, err = other.Exec(t.Context(),
		`SELECT pg_advisory_xact_lock(hashtextextended('email mailboxes ' || $1::text, 0))`, w.a.String())
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	due, err := w.inbox.Due(ctx, agentemail.Skipped{}, 1)
	require.NoError(t, err)
	require.Len(t, due, 1)

	assert.ErrorIs(t, w.inbox.Release(ctx, due[0]), agentemail.ErrOrgBusy)
	left, err := w.inbox.Due(ctx, agentemail.Skipped{Orgs: []grn.GRN{w.a}}, 1)
	require.NoError(t, err)
	assert.Empty(t, left)
}

// A deletion of the organization holds its row and then its email's: a
// release, and a change of a domain, wait for the organization before
// they hold either.
func TestAgentEmailHeld_TakesTheOrganizationBeforeWhatGoesWithIt(t *testing.T) {
	for name, c := range map[string]struct {
		held string
		does func(*takeWorld) error
	}{
		"a release": {held: `SELECT 1 FROM emails WHERE held FOR UPDATE NOWAIT`, does: func(w *takeWorld) error {
			due, err := w.inbox.Due(w.t.Context(), agentemail.Skipped{}, 1)
			if err != nil || len(due) != 1 {
				return errors.Join(err, errors.New("nothing due"))
			}
			return w.inbox.Release(w.t.Context(), due[0])
		}},
		"a change of a domain": {held: `SELECT 1 FROM email_domains FOR UPDATE NOWAIT`, does: func(w *takeWorld) error {
			return w.service.Disconnect(w.t.Context(), w.a, w.domain.ID)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			w, _ := heldWorld(t, "one")
			deletion, err := w.pool.Begin(t.Context())
			require.NoError(t, err)
			t.Cleanup(func() { _ = deletion.Rollback(context.Background()) })
			_, err = deletion.Exec(t.Context(), `SELECT 1 FROM orgs WHERE grn = $1 FOR UPDATE`, w.a.String())
			require.NoError(t, err)
			done := make(chan error, 1)
			go func() { done <- c.does(w) }()
			require.Eventually(t, func() bool {
				return w.count(`pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()
					AND query LIKE '%FOR KEY SHARE%'`) > 0
			}, 4*time.Second, 20*time.Millisecond)

			_, err = deletion.Exec(t.Context(), c.held)
			assert.NoError(t, err, "the deletion gets what goes with the organization")

			require.NoError(t, deletion.Rollback(t.Context()))
			require.NoError(t, <-done)
		})
	}
}

func TestAgentEmailHeld_ItsMigrationGoesDownAndUp(t *testing.T) {
	url := isolatedSchema(t, pool(t), "migrate_email_domain_told")
	m, err := migrate.New("file://"+migrationsDir(t), url)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	if err := m.Migrate(313); !errors.Is(err, migrate.ErrNoChange) {
		require.NoError(t, err)
	}
	p := connect(t, url, nil)
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('grn:acme', 'acme', now(), now())`)
	execSQL(t, p, `INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, of_id, notice) VALUES
		('grn:x', 'grn:acme', 'event', 'd', 'email_domain', gen_random_uuid(), 'email_domain_ended'),
		('grn:x', 'grn:acme', 'event', 'd', 'email_stop', gen_random_uuid(), NULL)`)
	assert.Equal(t, 1, countRows(t, p,
		`SELECT count(*) FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'emails_held'`))

	require.NoError(t, m.Steps(-1))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM inbox_rows`))
	require.NoError(t, m.Steps(1))
}
