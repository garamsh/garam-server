package integration_test

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/letter"
	"github.com/garamsh/garam-server/platform/internal/agentemail/source"
	"github.com/garamsh/garam-server/platform/internal/seal"
	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
	"github.com/garamsh/garam-server/platform/internal/task"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// A source may hand over late what it received long ago, which counts in
// the hour it is kept in.
func TestAgentEmailTake_CountsTheHoursEmailByWhenItIsKept(t *testing.T) {
	w := newTakeWorld(t)
	w.taker.Limits.PerAddress = 1
	received := w.clock
	w.clock = w.clock.Add(3 * time.Hour)
	for _, id := range []string{"one", "two"} {
		w.deliver(rawEmail(id, "s", "t"), func(t *source.Taken) { t.ReceivedAt = received })
		w.take()
	}
	assert.Equal(t, 1, w.count(`emails`))
}

// What could not be read was worked on all the same.
func TestAgentEmailTake_CountsInTheHoursBoundWhatItCouldNotRead(t *testing.T) {
	w := newTakeWorld(t)
	w.taker.Limits.PerOrg = 1
	w.deliver([]byte("no header here\r\n\r\n"))
	w.take()
	w.deliver(rawEmail("one", "s", "t"))
	w.take()
	assert.Zero(t, w.count(`emails`))
}

// Past email's share of the storage a text is cut too.
func TestAgentEmailTake_CutsATextOnceEmailsShareIsFull(t *testing.T) {
	long := strings.Repeat("a line of the text\r\n", 10_000)
	for name, tc := range map[string]struct {
		room  room
		isCut int
	}{
		"room": {room{left: 1 << 30, limit: 1 << 30}, 0},
		"full": {room{left: 1 << 30, limit: 1000}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			w := newTakeWorld(t)
			*w.room = tc.room
			w.deliver(rawEmail("one", "s", long))
			w.take()
			assert.Equal(t, tc.isCut, w.count(`emails WHERE cut`))
			assert.Equal(t, tc.isCut == 1, w.sealedSize() < 100<<10, "%d", w.sealedSize())
		})
	}
}

// keepAfter keeps an email to support@ with what change did between
// finding the recipient and keeping.
func (w *takeWorld) keepAfter(bot string, change func()) {
	w.t.Helper()
	to, found, err := w.inbox.Recipient(w.t.Context(), bot+"@acme.example", w.clock)
	require.NoError(w.t, err)
	require.True(w.t, found)
	change()
	read, err := letter.Read(rawEmail("one", "s", "t"))
	require.NoError(w.t, err)
	require.NoError(w.t, w.inbox.Keep(w.t.Context(), to, agentemail.Arrival{
		SourceID: "one", ReceivedAt: w.clock, KeptAt: w.clock, Letter: read,
	}))
}

func (w *takeWorld) rowsOf(owner grn.GRN) int {
	w.t.Helper()
	return w.count(`inbox_rows WHERE owner_grn = '` + owner.String() + `'`)
}

// Who is responsible is read as the email is kept, and only an active
// member has an Inbox row of it.
func TestAgentEmailTake_TellsWhoIsResponsibleAsItKeeps(t *testing.T) {
	t.Run("named meanwhile", func(t *testing.T) {
		w := newTakeWorld(t)
		w.keepAfter("support", func() {
			execSQL(t, w.pool, `UPDATE bot_answerers SET person_grn = $1 WHERE bot_grn = $2`, w.owen.String(), w.cluster.String())
		})
		assert.Equal(t, 1, w.rowsOf(w.owen))
		assert.Zero(t, w.rowsOf(w.ada))
	})
	t.Run("suspended", func(t *testing.T) {
		w := newTakeWorld(t)
		_, err := w.set(w.private, agentemail.Request{On: true, Address: w.address("reviewer"), Responsible: w.owen})
		require.NoError(t, err)
		w.keepAfter("reviewer", func() {
			execSQL(t, w.pool, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.owen.String())
		})
		assert.Equal(t, 1, w.rowsOf(w.private))
		assert.Zero(t, w.rowsOf(w.owen))
	})
}

func TestAgentEmailTake_KeepsWhatTheChecksAndTheSignatureSaid(t *testing.T) {
	w := newTakeWorld(t)
	key := newDomainKey(t)
	w.taker.Lookup = func(string) ([]string, error) { return []string{key.txt}, nil }
	w.deliver(rawEmail("unchecked", "s", "t"))
	w.take()
	assert.Equal(t, 1, w.count(`emails WHERE NOT virus_checked AND NOT subject_signed`))
	w.deliver(key.sign(t, rawEmail("checked", "s", "t")), func(t *source.Taken) { t.Virus = source.Passed })
	w.take()
	assert.Equal(t, 1, w.count(`emails WHERE virus_checked AND subject_signed`))
}

func TestAgentEmailTake_HoldsBoundedRowsAndCountsOfWhatItCannotRead(t *testing.T) {
	w := newTakeWorld(t)
	to, found, err := w.inbox.Recipient(t.Context(), "support@acme.example", w.clock)
	require.NoError(t, err)
	require.True(t, found)
	for i := range 25 {
		_, err := w.inbox.Failed(t.Context(), "broken-"+strconv.Itoa(i), to, 1)
		require.NoError(t, err)
	}
	assert.Equal(t, 20, w.rowsOf(w.ada))

	require.NoError(t, w.inbox.ForgetOldFailures(t.Context(), time.Now().Add(13*24*time.Hour)))
	assert.Equal(t, 25, w.count(`email_take_failures`), "the source may still have them")
	require.NoError(t, w.inbox.ForgetOldFailures(t.Context(), time.Now().Add(15*24*time.Hour)))
	assert.Zero(t, w.count(`email_take_failures`))
}

// One that waits for its sender's key was worked on too, though it is
// neither kept nor counted as failed.
func TestAgentEmailTake_CountsInTheHoursBoundWhatWaits(t *testing.T) {
	w := newTakeWorld(t)
	w.taker.Limits.PerOrg = 1
	key := newDomainKey(t)
	w.taker.Lookup = func(string) ([]string, error) { return nil, &net.DNSError{IsTimeout: true, IsTemporary: true} }
	w.deliver(key.sign(t, rawEmail("one", "s", "t")))
	w.take()
	w.deliver(rawEmail("two", "s", "t"))
	w.take()
	assert.Zero(t, w.count(`emails`))
}

// The Inbox that is listed is of tasks: a row of an email is in none of
// its lists, counts or marks.
func TestAgentEmailTake_LeavesTheInboxOfTasksAsItWas(t *testing.T) {
	w := newTakeWorld(t)
	w.deliver(rawEmail("one", "s", "t"))
	w.take()
	require.Equal(t, 1, w.rowsOf(w.ada))
	var row uuid.UUID
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT id FROM inbox_rows WHERE owner_grn = $1`, w.ada.String()).Scan(&row))
	store := taskpg.New(sealpg.NewKeySpace(w.pool, spaceKeys(t)).Scoped(seal.Tasks))

	page, err := store.Inbox(t.Context(), w.a, task.InboxListing{Who: w.ada.String(), Max: 10, PerTask: 10})
	require.NoError(t, err)
	assert.Empty(t, page.Groups)
	assert.Zero(t, page.Unread)
	named, err := store.InboxOrgs(t.Context(), w.ada.String(), []string{row.String()})
	require.NoError(t, err)
	assert.Empty(t, named)
	done := true
	require.NoError(t, store.Mark(t.Context(), w.a, w.ada.String(), []string{row.String()}, task.InboxMarks{Done: &done}))
	assert.Equal(t, 1, w.count(`inbox_rows WHERE done_at IS NULL AND owner_grn = '`+w.ada.String()+`'`))
}
