package integration_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/source"
	"github.com/garamsh/garam-server/platform/internal/seal"
	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
	"github.com/garamsh/garam-server/platform/internal/task"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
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
	told := func() int {
		t.Helper()
		var n int
		require.NoError(t, w.pool.QueryRow(t.Context(),
			`SELECT count(*) FROM inbox_rows WHERE of_type = 'email_domain' AND owner_grn = $1 AND link = $2`,
			w.ada.String(), w.domain.ID.String()).Scan(&n))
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
	assert.Equal(t, 1, logged("email.domain_ended"))

	var row uuid.UUID
	require.NoError(t, w.pool.QueryRow(t.Context(),
		`SELECT id FROM inbox_rows WHERE of_type = 'email_domain' AND owner_grn = $1 LIMIT 1`, w.ada.String()).Scan(&row))
	tasks := taskpg.New(sealpg.NewKeySpace(w.pool, spaceKeys(t)).Scoped(seal.Tasks))
	page, err := tasks.Inbox(t.Context(), w.a, task.InboxListing{Who: w.ada.String(), Max: 10, PerTask: 10})
	require.NoError(t, err)
	assert.Empty(t, page.Groups)
	assert.Zero(t, page.Unread)
	named, err := tasks.InboxOrgs(t.Context(), w.ada.String(), []string{row.String()})
	require.NoError(t, err)
	assert.Empty(t, named)
	done := true
	require.NoError(t, tasks.Mark(t.Context(), w.a, w.ada.String(), []string{row.String()}, task.InboxMarks{Done: &done}))
	var marked bool
	require.NoError(t, w.pool.QueryRow(t.Context(),
		`SELECT done_at IS NOT NULL FROM inbox_rows WHERE id = $1`, row).Scan(&marked))
	assert.False(t, marked)
}
