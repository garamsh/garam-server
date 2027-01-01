package integration_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/seal"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// eventWorld is the browser API with Cowork telling its events as serve
// composes it, and the taker run by hand.
type eventWorld struct {
	*coworkHTTP
	taker    *orgservice.Taker
	ada, bob string
}

func newEventWorld(t *testing.T) eventWorld {
	t.Helper()
	h := newPreviewHTTP(t)
	tasks := taskpg.New(keySpace(t, h.db).Scoped(seal.Tasks))
	h.store.WithNotices(tasks)
	return eventWorld{
		coworkHTTP: h, taker: orgservice.NewTaker(orgservice.Cowork, h.store, tasks),
		ada: h.user("ada"), bob: h.user("bob"),
	}
}

func mention(who string) string { return "[@them](person:" + who + ")" }

func (w eventWorld) say(who, page, body string) document.Comment {
	w.t.Helper()
	c, err := toEveryone(func(t document.CommentTelling) (document.Comment, error) {
		return w.store.Comment(context.Background(), onPage(w.acme, page), who, document.CommentDraft{Body: body}, t)
	})
	require.NoError(w.t, err)
	return c
}

// events are those written and not yet taken, as "kind reader".
func (w eventWorld) events() []string {
	w.t.Helper()
	rows, err := w.db.Query(context.Background(),
		`SELECT kind || ' ' || reader_grn FROM cowork_events WHERE taken_at IS NULL ORDER BY number`)
	require.NoError(w.t, err)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(w.t, err)
	return out
}

func (w eventWorld) notices() int {
	w.t.Helper()
	return countRows(w.t, w.db, `SELECT count(*) FROM cowork_notices`)
}

// A notice is kept one way or the other: as the release before reads it
// until the organization's tasks are moved, and as an event after.
func TestCoworkEvents_ANoticeIsKeptInOnePlace(t *testing.T) {
	ctx := context.Background()
	w := newEventWorld(t)
	page := w.page("Menu", "page")["id"].(string)

	w.say(w.ada, page, "Look, "+mention(w.bob))
	assert.Empty(t, w.events())
	before := w.notices()
	assert.Positive(t, before)

	w.moveTasks(true)
	w.say(w.ada, page, "Again, "+mention(w.bob))
	assert.Equal(t, []string{"mentioned " + w.bob}, w.events())
	assert.Equal(t, before, w.notices())

	// A copy is of no organization, and moves on a mark of its own.
	_, err := w.store.PutCopy(ctx, w.ada, "n-1", document.CopyWrite{Name: "Diary", Body: "x"})
	require.NoError(t, err)
	_, err = w.store.SetCopyShares(ctx, w.ada, "n-1", []document.ShareDraft{{Recipient: w.bob}})
	require.NoError(t, err)
	assert.Len(t, w.events(), 1, "not moved yet")
	_, err = w.db.Exec(ctx, `UPDATE notice_moving SET moved_at = now()`)
	require.NoError(t, err)
	before = w.notices()
	_, err = w.store.Comment(ctx, onCopy(w.ada, "n-1"), w.ada, document.CommentDraft{Body: mention(w.bob)}, document.CommentTelling{})
	require.NoError(t, err)
	assert.Equal(t, []string{"mentioned " + w.bob, "mentioned " + w.bob}, w.events())
	assert.Equal(t, before, w.notices())
}

// A notice written while the move copies the last of them waits for the
// move and is then an event: it is in one place, not both or neither.
func TestCoworkEvents_AWriteWaitsForTheMoveOfItsNotices(t *testing.T) {
	ctx := context.Background()
	w := newEventWorld(t)
	page := w.page("Menu", "page")["id"].(string)
	_, err := w.store.PutCopy(ctx, w.ada, "n-1", document.CopyWrite{Name: "Diary", Body: "x"})
	require.NoError(t, err)
	_, err = w.store.SetCopyShares(ctx, w.ada, "n-1", []document.ShareDraft{{Recipient: w.bob}})
	require.NoError(t, err)
	w.moveTasks(false)

	for name, c := range map[string]struct {
		on         document.CommentsOn
		hold, move string
		args       []any
	}{
		"an organization's": {
			onPage(w.acme, page),
			`SELECT pg_advisory_xact_lock(hashtextextended('garam:notices:' || $1, 0))`,
			`UPDATE task_moving SET moved_at = now() WHERE org_grn = $1`,
			[]any{w.acme.String()},
		},
		"of no organization": {
			onCopy(w.ada, "n-1"),
			`SELECT moved_at FROM notice_moving FOR UPDATE`,
			`UPDATE notice_moving SET moved_at = now()`,
			nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			events, notices := len(w.events()), w.notices()
			move, err := w.db.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = move.Rollback(ctx) }()
			_, err = move.Exec(ctx, c.hold, c.args...)
			require.NoError(t, err)

			wrote := make(chan error, 1)
			go func() {
				_, err := w.store.Comment(ctx, c.on, w.ada, document.CommentDraft{Body: mention(w.bob)},
					document.CommentTelling{Readers: map[string]bool{w.bob: true}})
				wrote <- err
			}()
			select {
			case err := <-wrote:
				t.Fatalf("written while the move holds its notices: %v", err)
			case <-time.After(500 * time.Millisecond):
			}
			_, err = move.Exec(ctx, c.move, c.args...)
			require.NoError(t, err)
			require.NoError(t, move.Commit(ctx))
			require.NoError(t, <-wrote)
			assert.Len(t, w.events(), events+1)
			assert.Equal(t, notices, w.notices())
		})
	}
}

// A service tells the people of the organization, and nobody of their
// own act, and takes back what it told when the comment or the share
// that was the news goes.
func TestCoworkEvents_AreTakenBackAndNeverToldToTheWriterOrAStranger(t *testing.T) {
	ctx := context.Background()
	w := newEventWorld(t)
	w.moveTasks(true)
	page := w.page("Menu", "page")["id"].(string)
	eve := w.user("eve")

	said := w.say(w.bob, page, mention(w.bob)+" "+mention(eve)+" "+mention(w.ada))
	assert.Equal(t, []string{"mentioned " + w.ada}, w.events())
	w.taker.Take(ctx)
	_, rows := w.inbox("ada", myInbox)
	require.Len(t, rows, 1)
	assert.Equal(t, "event", rows[0]["kind"])
	assert.Equal(t, "Menu", rows[0]["title"])
	assert.Equal(t, "read", rows[0]["preview"])
	assert.Equal(t, "page", rows[0]["reply"])
	assert.Equal(t, pageLink(page)+"#comment="+said.ID, rows[0]["link"])

	require.NoError(t, w.store.DeleteComment(ctx, onPage(w.acme, page), w.bob, said.ID, false))
	w.taker.Take(ctx)
	_, rows = w.inbox("ada", myInbox)
	assert.Empty(t, rows, "the comment's rows go with it")

	_, err := w.store.SetShares(ctx, w.acme, w.ada, page, []document.ShareDraft{{Recipient: w.bob, Role: document.RoleView}}, nil)
	require.NoError(t, err)
	w.taker.Take(ctx)
	_, rows = w.inbox("bob", myInbox)
	require.Len(t, rows, 1)
	assert.Equal(t, "shared", rows[0]["of"].(map[string]any)["event"])
	assert.Equal(t, "none", rows[0]["reply"])
	_, err = w.store.SetShares(ctx, w.acme, w.ada, page, []document.ShareDraft{{Recipient: w.bob, Role: document.RoleEdit}}, nil)
	require.NoError(t, err)
	assert.Empty(t, w.events(), "another role of the same one is no news")
	_, err = w.store.SetShares(ctx, w.acme, w.ada, page, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"gone " + w.bob}, w.events())
	w.taker.Take(ctx)
	_, rows = w.inbox("bob", myInbox)
	assert.Empty(t, rows)
}

// A row says of its page what its reader may read now, and is marked and
// counted as any row is.
func TestCoworkEvents_ARowSaysWhatItsReaderMayReadNow(t *testing.T) {
	ctx := context.Background()
	w := newEventWorld(t)
	w.moveTasks(true)
	page := w.page("Menu", "page")["id"].(string)
	w.say(w.ada, page, "Look, "+mention(w.bob))
	made := w.task("ada", "Count", "bob")
	w.taker.Take(ctx)

	got, rows := w.inbox("bob", myInbox)
	require.Len(t, rows, 2, "beside the task's")
	assert.Equal(t, "task", rows[0]["kind"], "newest first")
	assert.Equal(t, taskLink(made["id"].(string)), rows[0]["link"])
	assert.Equal(t, "event", rows[1]["kind"])
	assert.NotEmpty(t, rows[1]["line"])
	assert.Equal(t, float64(2), got["unread"])

	status, body := w.markRows("bob", myInbox, map[string]any{"read": true}, rows[1])
	require.Equal(t, http.StatusNoContent, status, body)
	got, rows = w.inbox("bob", myInbox)
	assert.Equal(t, true, rows[1]["read"])
	assert.Equal(t, float64(1), got["unread"])

	bob := grn.New(grn.RootOwner, user.ServiceType, "bob")
	w.decisions.forbidOn(bob, org.ActionDocumentRead, grn.New("acme", "document", page))
	_, rows = w.inbox("bob", myInbox)
	require.Len(t, rows, 2)
	assert.Equal(t, "hidden", rows[1]["preview"])
	assert.NotContains(t, rows[1], "title")
	assert.NotContains(t, rows[1], "line")
	clear(w.decisions.forbidden)

	w.turnCowork(false)
	_, rows = w.inbox("bob", myInbox)
	require.Len(t, rows, 2)
	assert.Equal(t, "off", rows[1]["preview"])
	assert.NotContains(t, rows[1], "title")
}

// An event of no organization is a row of its reader's own.
func TestCoworkEvents_ACopysEventIsARowOfNoOrganization(t *testing.T) {
	ctx := context.Background()
	w := newEventWorld(t)
	w.moveTasks(true)
	_, err := w.db.Exec(ctx, `UPDATE notice_moving SET moved_at = now()`)
	require.NoError(t, err)
	kept, err := w.store.PutCopy(ctx, w.ada, "n-1", document.CopyWrite{Name: "Diary", Body: "x"})
	require.NoError(t, err)
	_, err = w.store.SetCopyShares(ctx, w.ada, "n-1", []document.ShareDraft{{Recipient: w.bob}})
	require.NoError(t, err)
	w.taker.Take(ctx)

	got, rows := w.inbox("bob", myInbox)
	require.Len(t, rows, 1)
	assert.Equal(t, copyLink(kept.ID), rows[0]["link"])
	assert.NotContains(t, rows[0], "org")
	assert.Equal(t, "Diary", rows[0]["title"])
	assert.Equal(t, float64(1), got["unread"])
	status, body := w.markRows("bob", myInbox, map[string]any{"done": true}, rows[0])
	require.Equal(t, http.StatusNoContent, status, body)
	_, rows = w.inbox("bob", myInbox)
	assert.Empty(t, rows)

	require.NoError(t, w.store.DeleteCopy(ctx, w.ada, "n-1", nil))
	w.taker.Take(ctx)
	assert.Zero(t, countRows(t, w.db, `SELECT count(*) FROM inbox_rows WHERE gone_at IS NULL`))
}

// Each event makes one row, one that fails holds back what follows on its
// link and nothing else, and is set aside after ten tries.
func TestCoworkEvents_AreTakenOnceInOrderAndSetAsideWhenTheyKeepFailing(t *testing.T) {
	ctx := context.Background()
	w := newEventWorld(t)
	w.moveTasks(true)
	page := w.page("Menu", "page")["id"].(string)
	add := func(link string) {
		_, err := w.db.Exec(ctx, `INSERT INTO cowork_events (org_grn, kind, reader_grn, link)
			VALUES ($1, 'mentioned', $2, $3)`, w.acme.String(), w.bob, link)
		require.NoError(t, err)
	}
	const wrong = "grn:other/iam/document/00000000-0000-0000-0000-000000000000"
	add(wrong)
	add(wrong)
	add(pageLink(page))

	w.taker.Take(ctx)
	w.taker.Take(ctx)
	assert.Equal(t, 1, countRows(t, w.db, `SELECT count(*) FROM inbox_rows`), "the other link is taken")
	assert.Equal(t, 2, countRows(t, w.db, `SELECT count(*) FROM cowork_events WHERE taken_at IS NULL`))
	assert.Equal(t, 1, countRows(t, w.db, `SELECT count(*) FROM cowork_events WHERE tries = 1 AND next_at > now()`),
		"tried again later, and the one behind it not yet")

	_, err := w.db.Exec(ctx, `UPDATE cowork_events SET tries = 9, next_at = now() WHERE tries = 1`)
	require.NoError(t, err)
	w.taker.Take(ctx)
	assert.Equal(t, 1, countRows(t, w.db, `SELECT count(*) FROM cowork_events WHERE set_aside_at IS NOT NULL`))
	waiting, err := w.store.EventsWaiting(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, waiting.SetAside)

	// Given again, an event makes no second row.
	_, err = w.db.Exec(ctx, `UPDATE cowork_events SET taken_at = NULL WHERE taken_at IS NOT NULL`)
	require.NoError(t, err)
	w.taker.Take(ctx)
	assert.Equal(t, 1, countRows(t, w.db, `SELECT count(*) FROM inbox_rows`))
}
