package integration_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// eventServiceEvents is the version of the migration that adds the events.
const eventServiceEvents = 281

// newMovedWorld is an eventWorld whose notices are events.
func newMovedWorld(t *testing.T) eventWorld {
	t.Helper()
	w := newEventWorld(t)
	w.moveTasks(true)
	w.exec(`UPDATE notice_moving SET moved_at = now()`)
	return w
}

func (w eventWorld) exec(q string, args ...any) {
	w.t.Helper()
	execSQL(w.t, w.db, q, args...)
}

// copyOf is a copy of owner's page shared with whom.
func (w eventWorld) copyOf(owner, source string, whom ...string) document.Copy {
	w.t.Helper()
	ctx := context.Background()
	kept, err := w.store.PutCopy(ctx, owner, source, document.CopyWrite{Name: "Diary", Body: "x"})
	require.NoError(w.t, err)
	shares := make([]document.ShareDraft, len(whom))
	for i, who := range whom {
		shares[i] = document.ShareDraft{Recipient: who, Role: document.RoleComment}
	}
	_, err = w.store.SetCopyShares(ctx, owner, source, shares)
	require.NoError(w.t, err)
	return kept
}

func (w eventWorld) sayOnCopy(owner, source, who, body string) document.Comment {
	w.t.Helper()
	c, err := toEveryone(func(t document.CommentTelling) (document.Comment, error) {
		return w.store.Comment(context.Background(), onCopy(owner, source), who, document.CommentDraft{Body: body}, t)
	})
	require.NoError(w.t, err)
	return c
}

func (w eventWorld) answer(who, page, to, body string) document.Comment {
	w.t.Helper()
	c, err := toEveryone(func(t document.CommentTelling) (document.Comment, error) {
		return w.store.Comment(context.Background(), onPage(w.acme, page), who, document.CommentDraft{Thread: to, Body: body}, t)
	})
	require.NoError(w.t, err)
	return c
}

// live is the rows of events of who that were not taken back, by kind.
func (w eventWorld) live(who string) int {
	w.t.Helper()
	return countRows(w.t, w.db, `SELECT count(*) FROM inbox_rows
		WHERE of_type = 'event' AND gone_at IS NULL AND owner_grn = $1`, who)
}

// add writes an event of the organization as a service would.
func (w eventWorld) add(kind, who, link string) {
	w.t.Helper()
	w.exec(`INSERT INTO cowork_events (org_grn, kind, reader_grn, link) VALUES ($1, $2, $3, $4)`,
		w.acme.String(), kind, who, link)
}

// A copy's words are of no known writer, so its preview says they are
// from outside.
func TestCoworkEvents_ACopysPreviewIsFromOutside(t *testing.T) {
	w := newEventWorld(t)
	kept := w.copyOf(w.ada, "n-1")
	got, err := w.store.CopyPreviews(context.Background(), w.ada, []string{kept.ID})
	require.NoError(t, err)
	assert.True(t, got[kept.ID].Outside)
}

// No answer from the policy service never sets an event aside, and one
// pass asks it no more once it did not answer.
func TestCoworkEvents_NoAnswerIsNotCountedAndIsAskedOnceAPass(t *testing.T) {
	ctx := context.Background()
	w := newMovedWorld(t)
	page := w.page("Menu", "page")["id"].(string)
	other := w.page("Pay", "page")["id"].(string)
	w.bodyOf(page, mention(w.bob))
	w.bodyOf(other, mention(w.bob))

	w.decisions.failWith(errorx.New(errorx.KindUnavailable, "the policy service is away"))
	for range 12 {
		w.due()
		w.taker.Take(ctx)
	}
	assert.Equal(t, 2, countRows(t, w.db, `SELECT count(*) FROM cowork_events
		WHERE taken_at IS NULL AND set_aside_at IS NULL AND tries = 0`))
	w.decisions.failWith(nil)

	w.due()
	asked := 0
	w.taker.Admit = func(_ context.Context, e orgservice.Event) (bool, error) {
		if !e.MustBeAsked() {
			return true, nil
		}
		asked++
		return false, orgservice.ErrUnanswered
	}
	w.say(w.ada, w.page("Log", "page")["id"].(string), mention(w.bob))
	w.taker.Take(ctx)
	assert.Equal(t, 1, asked, "the second waits for the next pass")
	assert.Equal(t, 1, w.rows(), "what need not be asked is taken")
}

// One set aside holds back what follows on its link for its reader alone.
func TestCoworkEvents_ASetAsideEventHoldsBackItsReaderAlone(t *testing.T) {
	ctx := context.Background()
	w := newMovedWorld(t)
	link := pageLink(w.page("Menu", "page")["id"].(string))
	w.add("replied", w.bob, link)
	w.exec(`UPDATE cowork_events SET set_aside_at = now()`)
	w.add("replied", w.bob, link)
	w.add("replied", w.ada, link)
	w.taker.Take(ctx)
	assert.Zero(t, w.live(w.bob))
	assert.Equal(t, 1, w.live(w.ada))
}

// A share is asked about where the policy service may be.
func TestCoworkEvents_AShareIsNoRowForWhoMayNotReadThePage(t *testing.T) {
	ctx := context.Background()
	w := newMovedWorld(t)
	page := w.page("Menu", "page")["id"].(string)
	w.decisions.forbidOn(grn.New(grn.RootOwner, user.ServiceType, "bob"), org.ActionDocumentRead, grn.New("acme", "document", page))
	_, err := w.store.SetShares(ctx, w.acme, w.ada, page, []document.ShareDraft{{Recipient: w.bob, Role: document.RoleView}}, nil)
	require.NoError(t, err)
	require.Len(t, w.events(), 1)
	w.taker.Take(ctx)
	assert.Empty(t, w.events())
	assert.Zero(t, w.rows())
}

// A comment keeps one row of one reader, and loses every row it made when
// it goes, of those no longer in the conversation too.
func TestCoworkEvents_AComment_HasOneRowAReaderAndTakesEachWithIt(t *testing.T) {
	ctx := context.Background()
	w := newMovedWorld(t)
	on := onPage(w.acme, w.page("Menu", "page")["id"].(string))

	root := w.say(w.bob, on.Node, "Root")
	reply := w.answer(w.ada, on.Node, root.ID, "Reply")
	w.taker.Take(ctx)
	require.Equal(t, 1, w.live(w.bob))
	body := "Reply " + mention(w.bob)
	_, err := toEveryone(func(tl document.CommentTelling) (document.Comment, error) {
		return w.store.ChangeComment(ctx, on, w.ada, reply.ID, document.CommentChange{Body: &body}, tl)
	})
	require.NoError(t, err)
	w.taker.Take(ctx)
	assert.Equal(t, 1, w.live(w.bob), "mentioned takes the place of replied")

	require.NoError(t, w.store.DeleteComment(ctx, on, w.bob, root.ID, false))
	require.NoError(t, w.store.DeleteComment(ctx, on, w.ada, reply.ID, false))
	w.taker.Take(ctx)
	assert.Zero(t, w.live(w.bob))
}

// A copy that is gone takes every row of it, of its comments too, and what
// was not yet told of it is not told.
func TestCoworkEvents_ACopyGoneTakesEveryRowOfIt(t *testing.T) {
	ctx := context.Background()
	for name, gone := range map[string]func(w eventWorld){
		"stopped": func(w eventWorld) {
			require.NoError(w.t, w.store.DeleteCopy(ctx, w.bob, "n-1", nil))
		},
		"its owner's account erased": func(w eventWorld) {
			erasing := erasingWorld{p: w.db, accounts: accountsOn(t, w.db)}
			who := grn.New(grn.RootOwner, user.ServiceType, "bob")
			erasing.ask(w.t, who)
			require.NoError(w.t, erasing.accounts.Erase(ctx, who))
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newMovedWorld(t)
			w.copyOf(w.bob, "n-1", w.ada)
			w.sayOnCopy(w.bob, "n-1", w.bob, mention(w.ada))
			w.taker.Take(ctx)
			require.Equal(t, 2, w.live(w.ada))
			w.sayOnCopy(w.bob, "n-1", w.bob, "Again "+mention(w.ada))
			require.Len(t, w.events(), 1)

			gone(w)
			assert.Contains(t, w.events(), "gone ")
			if name == "stopped" {
				assert.Equal(t, []string{"gone "}, w.events(), "what waited is dropped")
			}
			w.taker.Take(ctx)
			assert.Zero(t, w.live(w.ada))
		})
	}
}

// One who is no longer there is given no row, and a row made while their
// account is erased goes with it.
func TestCoworkEvents_AnErasedReaderKeepsNoRow(t *testing.T) {
	ctx := context.Background()
	w := newMovedWorld(t)
	w.exec(`INSERT INTO cowork_events (kind, reader_grn, link) VALUES ('shared', $1, $2)`,
		w.user("nobody"), copyLink(uuid.NewString()))
	w.taker.Take(ctx)
	assert.Empty(t, w.events())
	assert.Zero(t, w.rows())

	w.copyOf(w.ada, "n-1", w.bob)
	bob := grn.New(grn.RootOwner, user.ServiceType, "bob")
	erasing := erasingWorld{p: w.db, accounts: accountsOn(t, w.db)}
	erasing.ask(t, bob)
	erased := make(chan error, 1)
	var once sync.Once
	w.taker.Admit = func(context.Context, orgservice.Event) (bool, error) {
		once.Do(func() {
			go func() { erased <- erasing.accounts.Erase(ctx, bob) }()
			time.Sleep(time.Second)
		})
		return true, nil
	}
	w.taker.Take(ctx)
	require.NoError(t, <-erased)
	w.taker.Take(ctx)
	assert.Zero(t, w.rows())
}

// A bot's rows of a copy are read by its owner too, without the words of
// what was said where the owner may not read the copy.
func TestCoworkEvents_ABotsOwnerReadsNoLineOfACopyThatIsTheBots(t *testing.T) {
	ctx := context.Background()
	w := newMovedWorld(t)
	bot := w.serviceBot()
	page := w.page("Menu", "page")["id"].(string)
	w.say(w.ada, page, mention(bot.String()))
	w.copyOf(w.bob, "n-1", bot.String())
	w.sayOnCopy(w.bob, "n-1", w.bob, "Secret "+mention(bot.String()))
	w.taker.Take(ctx)

	path := "/v1/orgs/acme/bots/" + bot.Identifier + "/inbox"
	_, own := w.inbox("bot", path)
	_, owners := w.inbox("ada", path)
	require.Len(t, own, 3)
	require.Len(t, owners, 3)
	lines := func(rows []map[string]any) (n int) {
		for _, r := range rows {
			require.Contains(t, []any{"Diary", "Menu"}, r["title"])
			if r["line"] != nil && r["title"] == "Diary" {
				n++
			}
		}
		return n
	}
	assert.Equal(t, 1, lines(own))
	assert.Zero(t, lines(owners))
	assert.Contains(t, []any{owners[0]["line"], owners[1]["line"], owners[2]["line"]}, own[2]["line"],
		"a page of the organization the owner reads too")
}

// One taker takes at a time.
func TestCoworkEvents_ATakerWaitsForTheOneThatHasTheService(t *testing.T) {
	ctx := context.Background()
	w := newMovedWorld(t)
	w.add("replied", w.bob, pageLink(w.page("Menu", "page")["id"].(string)))
	tx, err := w.db.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('garam:service-events:cowork', 0))`)
	require.NoError(t, err)
	w.taker.Take(ctx)
	assert.Zero(t, w.rows())
	require.NoError(t, tx.Rollback(ctx))
	w.taker.Take(ctx)
	assert.Equal(t, 1, w.rows())
}

// What was taken is kept 7 days, and a row taken back 30.
func TestCoworkEvents_WhatIsDoneWithIsSwept(t *testing.T) {
	ctx := context.Background()
	w := newMovedWorld(t)
	link := pageLink(w.page("Menu", "page")["id"].(string))
	w.add("replied", w.bob, link)
	w.add("replied", w.ada, link)
	w.taker.Take(ctx)
	w.exec(`UPDATE cowork_events SET taken_at = now() - CASE WHEN reader_grn = $1
		THEN interval '8 days' ELSE interval '6 days' END`, w.bob)
	w.exec(`UPDATE inbox_rows SET gone_at = now() - CASE WHEN owner_grn = $1
		THEN interval '31 days' ELSE interval '29 days' END`, w.bob)
	require.NoError(t, w.store.SweepEvents(ctx))
	require.NoError(t, w.taker.Inbox.SweepGone(ctx))
	assert.Equal(t, 1, countRows(t, w.db, `SELECT count(*) FROM cowork_events`))
	assert.Equal(t, 1, countRows(t, w.db, `SELECT count(*) FROM inbox_rows`))
	assert.Zero(t, countRows(t, w.db, `SELECT count(*) FROM inbox_rows WHERE owner_grn = $1`, w.bob))
}

// The migration of the events goes down past the rows it added, keeping
// the rest, and up again.
func TestMigration_ServiceEventsGoDownAndUp(t *testing.T) {
	databaseURL := isolatedSchema(t, pool(t), "migrate_service_events")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(eventServiceEvents))
	p := connect(t, databaseURL, nil)
	acme := orgRootGRN("acme").String()
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'acme', now(), now())`, acme)
	execSQL(t, p, `INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, of_id, company)
		VALUES ('ada', $1, 'company', 'x', 'company', gen_random_uuid(), 'export_asked')`, acme)
	execSQL(t, p, `INSERT INTO inbox_rows (owner_grn, kind, link, of_type, service, event, event_kind, locator)
		VALUES ('ada', 'event', 'x', 'event', 'cowork', 1, 'shared', '')`)
	execSQL(t, p, `INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, of_id, notice)
		VALUES ('ada', $1, 'event', 'x', 'connection_notice', gen_random_uuid(), 'answerer_changed')`, acme)

	require.NoError(t, m.Steps(-1), "down")
	assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM inbox_rows`), "the company's row and the notice stay")
	require.NoError(t, m.Steps(1), "and up again")
	assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM inbox_rows WHERE event IS NULL`))
}
