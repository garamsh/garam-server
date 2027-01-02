package integration_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/blob/memory"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/directmessage"
	directmessagepg "github.com/garamsh/garam-server/platform/internal/directmessage/postgres"
	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	messagepg "github.com/garamsh/garam-server/platform/internal/message/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/outside"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam-server/platform/internal/teammail"
	teammailpg "github.com/garamsh/garam-server/platform/internal/teammail/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// markWorld is a world of runs with a store of pages.
type markWorld struct {
	botRunWorld
	docs *documentpg.Store
}

func newMarkWorld(t *testing.T, name string) markWorld {
	t.Helper()
	w := newBotRunWorld(t, name)
	return markWorld{botRunWorld: w, docs: documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))}
}

// person is a request person writes in with their own session.
func (w markWorld) person(who grn.GRN) context.Context {
	ctx := outside.WithWriter(w.t.Context())
	outside.ByPerson(ctx, who)
	return ctx
}

// run is a request run writes in.
func (w markWorld) run(id string) context.Context {
	ctx := outside.WithWriter(w.t.Context())
	outside.ByRun(ctx, id)
	return ctx
}

// clean and marked are requests of a run nothing outside reached and of
// one that something did.
func (w markWorld) clean() context.Context { return w.run(w.begin(w.beginning()).ID) }

func (w markWorld) marked() context.Context {
	id := w.begin(w.beginning()).ID
	require.NoError(w.t, w.runs.Mark(w.t.Context(), id))
	return w.run(id)
}

func (w markWorld) page(ctx context.Context, d document.NodeDraft) document.Node {
	w.t.Helper()
	if d.Title == "" && d.FromTemplate == "" && d.TemplateOf == "" {
		d.Title, d.Kind, d.Body = "Plan", document.NodePage, text("one\n")
	}
	n, err := w.docs.CreateNode(ctx, w.org, w.owner.String(), d)
	require.NoError(w.t, err)
	return n
}

// mark is what is stored of the page id: false, true or nil where it is
// not known.
func (w markWorld) mark(id string) *bool {
	w.t.Helper()
	var out *bool
	require.NoError(w.t, w.pool.QueryRow(w.t.Context(), `SELECT outside FROM cowork_nodes WHERE id = $1`, id).Scan(&out))
	return out
}

func TestOutsideWords_WhoWritesSetsTheMark(t *testing.T) {
	w := newMarkWorld(t, "markwho")
	other, elsewhere := grnOf("org", "markother"), uuid.NewString()
	require.NoError(t, w.orgs.CreateOrg(t.Context(), org.NewOrganization(other, "Other")))
	execSQL(t, w.pool, `INSERT INTO bot_runs (id, org_grn, bot_grn, kind) VALUES ($1, $2, $3, 'chat')`,
		elsewhere, other.String(), grnOf("bot", "markother-b").String())
	stranger, suspended := grnOf("user", "markwho-eve"), grnOf("user", "markwho-kim")
	require.NoError(t, w.users.Create(t.Context(), user.New(stranger, "Eve")))
	require.NoError(t, w.users.Create(t.Context(), user.New(suspended, "Kim")))
	require.NoError(t, w.orgs.AddMember(t.Context(), org.NewMembership(w.org, suspended, org.RoleMember)))
	execSQL(t, w.pool, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, suspended.String())
	over := w.begin(w.beginning()).ID
	require.NoError(t, w.runs.End(t.Context(), over, w.bot, w.session, botrun.EndedDone))

	no, yes := new(false), new(true)
	for name, c := range map[string]struct {
		ctx  context.Context
		want *bool
	}{
		"a person of the organization":  {w.person(w.sender), no},
		"a run nothing outside is in":   {w.clean(), no},
		"a run something outside is in": {w.marked(), yes},
		"a person of another one":       {w.person(stranger), nil},
		"a person who is suspended":     {w.person(suspended), nil},
		"a run that is over":            {w.run(over), nil},
		"a run of another one":          {w.run(elsewhere), nil},
		"a run never made":              {w.run(uuid.NewString()), nil},
		"a bot that names no run":       {w.run(""), nil},
		"nobody named":                  {outside.WithWriter(t.Context()), nil},
		"no place for a name":           {t.Context(), nil},
	} {
		n := w.page(c.ctx, document.NodeDraft{})
		assert.Equal(t, c.want, w.mark(n.ID), name)
		assert.Equal(t, c.want == nil || *c.want, n.Outside, "%s: it is read as", name)
	}
}

func TestOutsideWords_AMarkIsNeverTakenBack(t *testing.T) {
	w := newMarkWorld(t, "markrise")
	ada := w.owner.String()
	change := func(ctx context.Context, n document.Node, body string) document.Node {
		t.Helper()
		got, err := w.docs.ChangeNode(ctx, w.org, ada, n.ID, document.NodeChange{Version: n.Version, Body: text(body)})
		require.NoError(t, err)
		return got
	}
	n := w.page(w.person(w.owner), document.NodeDraft{})
	n = change(w.clean(), n, "two\n")
	assert.False(t, n.Outside)
	n = change(w.run(""), n, "three\n")
	assert.Nil(t, w.mark(n.ID), "it is not known who wrote")
	assert.True(t, n.Outside)
	n = change(w.person(w.owner), n, "four\n")
	assert.Nil(t, w.mark(n.ID), "a person's edit does not take it back")
	n = change(w.marked(), n, "five\n")
	n = change(w.person(w.owner), n, "six\n")
	assert.Equal(t, new(true), w.mark(n.ID))

	unknown := w.page(t.Context(), document.NodeDraft{})
	for _, id := range []string{n.ID, unknown.ID} {
		_, err := w.pool.Exec(t.Context(), `UPDATE cowork_nodes SET outside = false WHERE id = $1`, id)
		assert.ErrorContains(t, err, "not taken back")
	}
}

func TestOutsideWords_ACopyBearsTheMarkOfWhatItIsMadeFrom(t *testing.T) {
	w := newMarkWorld(t, "markcopy")
	mine := w.person(w.owner)
	for want, source := range map[bool]document.Node{
		false: w.page(mine, document.NodeDraft{}),
		true:  w.page(w.marked(), document.NodeDraft{}),
	} {
		saved := w.page(mine, document.NodeDraft{TemplateOf: source.ID})
		assert.Equal(t, want, saved.Outside, "the template saved from it")
		assert.Equal(t, want, w.page(mine, document.NodeDraft{FromTemplate: saved.ID}).Outside, "the page started from that")
	}
}

// A page started under one whose sheet gives its body bears that page's
// mark, and one with a body of its own does not.
func TestOutsideWords_APageBearsTheMarkOfTheSheetThatFillsIt(t *testing.T) {
	w := newMarkWorld(t, "marksheet")
	mine := w.person(w.owner)
	sheet := cowork.NewSheet()
	sheet.Template = "to do\n"
	for want, ctx := range map[bool]context.Context{false: mine, true: w.marked()} {
		board := w.page(ctx, document.NodeDraft{Title: "Work", Kind: document.NodePage, Sheet: &sheet})
		filled := w.page(mine, document.NodeDraft{Title: "Plan", Kind: document.NodePage, Parent: board.ID})
		assert.Equal(t, want, filled.Outside)
		assert.False(t, w.page(mine, document.NodeDraft{Title: "Plan", Kind: document.NodePage, Parent: board.ID, Body: text("one\n")}).Outside)
	}
}

// What is written into a page beside its own row marks the page.
func TestOutsideWords_WhatIsWrittenIntoAPageMarksIt(t *testing.T) {
	w := newMarkWorld(t, "markinto")
	ada := w.owner.String()
	sheet := cowork.NewSheet()
	board := w.page(w.person(w.owner), document.NodeDraft{Title: "Work", Sheet: &sheet})
	for name, write := range map[string]func(ctx context.Context, id string) error{
		"live": func(ctx context.Context, id string) error {
			joined, err := w.docs.JoinLive(ctx, w.org, id)
			require.NoError(t, err)
			doc, err := yjsEngine(t).Open(joined.Update)
			require.NoError(t, err)
			defer doc.Close()
			update, err := doc.Edit([]document.Op{{Retain: 3}, {Insert: " more"}})
			require.NoError(t, err)
			_, err = w.docs.PushLive(ctx, w.org, ada, id, update)
			return err
		},
		"a version's name": func(ctx context.Context, id string) error {
			_, err := w.docs.NameVersion(ctx, w.org, id, "", 1, "first")
			return err
		},
		"a value": func(ctx context.Context, id string) error {
			_, err := w.docs.SetProperties(ctx, w.org, ada, id, 0, map[string]json.RawMessage{"status": json.RawMessage(`"doing"`)})
			return err
		},
	} {
		for who, c := range map[string]struct {
			ctx  context.Context
			want *bool
		}{"a person": {w.person(w.owner), new(false)}, "a marked run": {w.marked(), new(true)}, "a bot that names no run": {w.run(""), nil}} {
			n := w.page(w.person(w.owner), document.NodeDraft{Title: "Plan", Parent: board.ID, Body: text("one\n")})
			require.NoError(t, write(c.ctx, n.ID), "%s by %s", name, who)
			assert.Equal(t, c.want, w.mark(n.ID), "%s by %s", name, who)
		}
	}
}

// Each of these tables holds words of a page beside the page's own row.
func TestOutsideWords_EveryTableAPageIsMadeOfMarksIt(t *testing.T) {
	w := newMarkWorld(t, "marktables")
	var held []string
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT array_agg(c.relname::text ORDER BY c.relname)
		FROM pg_trigger g JOIN pg_class c ON c.oid = g.tgrelid JOIN pg_proc p ON p.oid = g.tgfoid
		WHERE p.proname = 'page_marked' AND g.tgenabled <> 'D'`).Scan(&held))
	assert.Equal(t, []string{
		"cowork_answers", "cowork_changes", "cowork_errand_answers", "cowork_errand_questions", "cowork_files",
		"cowork_live_updates", "cowork_node_versions", "cowork_questions", "cowork_runs", "cowork_task_moves",
	}, held)
}

func TestOutsideWords_EveryTableWithAMarkSetsItAndHoldsIt(t *testing.T) {
	w := newMarkWorld(t, "markall")
	rows, err := w.pool.Query(t.Context(), `SELECT c.relname::text, coalesce((
			SELECT array_agg(p.proname::text ORDER BY p.proname) FROM pg_trigger g JOIN pg_proc p ON p.oid = g.tgfoid
			WHERE g.tgrelid = c.oid AND g.tgenabled <> 'D' AND p.proname IN ('words_marked', 'words_mark_rises')
		), '{}')
		FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid
		WHERE a.attname = 'outside' AND NOT a.attisdropped AND c.relkind = 'r' AND c.relname <> 'bot_runs'
		  AND c.relnamespace = 'public'::regnamespace`)
	require.NoError(t, err)
	defer rows.Close()
	var seen int
	for rows.Next() {
		var table string
		var triggers []string
		require.NoError(t, rows.Scan(&table, &triggers))
		assert.Equal(t, []string{"words_mark_rises", "words_marked"}, triggers, table)
		seen++
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, 14, seen)
}

func TestOutsideWords_CommentsAndMailBearTheMark(t *testing.T) {
	w := newMarkWorld(t, "markmail")
	n := w.page(w.person(w.owner), document.NodeDraft{})
	on, team := onPage(w.org, n.ID), grn.New(w.org.Identifier, "group", "markmail-team")
	require.NoError(t, w.orgs.CreateGroup(t.Context(), org.NewGroup(team, "Team", w.org)))
	mail := teammailpg.New(w.pool, keySpace(t, w.pool))
	admins := func(teammail.Chart) (teammail.Receiver, error) {
		return teammail.Receiver{Received: teammail.ByAdmins}, nil
	}
	bob := teammail.Party{GRN: w.sender.String(), Owner: w.sender.String()}

	for want, ctx := range map[bool]context.Context{false: w.person(w.sender), true: w.marked()} {
		c, err := w.docs.Comment(ctx, on, w.sender.String(), document.CommentDraft{Body: "said"}, document.CommentTelling{})
		require.NoError(t, err)
		assert.Equal(t, want, c.Outside, "a comment")

		in, err := w.store.Send(ctx, w.bot, w.sender, "a letter")
		require.NoError(t, err)
		assert.Equal(t, want, in.Outside, "a letter")
		told, err := w.store.Send(outside.ByGaram(t.Context()), w.bot, w.sender, "The meeting starts now.")
		require.NoError(t, err)
		assert.False(t, told.Outside, "what garam says itself")
		back, err := w.store.Reply(ctx, w.bot, in.ID, "a reply")
		require.NoError(t, err)
		assert.Equal(t, want, back.Outside, "a reply to it")

		m, err := message.New(w.bot, grnOf("bot", "markmail-x"), uuid.NewString(), "told")
		require.NoError(t, err)
		stored, err := messagepg.New(w.pool, keySpace(t, w.pool)).Enqueue(ctx, m, nil)
		require.NoError(t, err)
		assert.Equal(t, want, stored.Outside, "a message")

		piece, err := mail.Send(ctx, w.org, teammail.Draft{Team: team.String(), Writer: bob, Body: "to a team"}, admins)
		require.NoError(t, err)
		answer, err := mail.Reply(ctx, w.org, piece.ID, w.owner.String(), teammail.Party{GRN: w.owner.String(), Owner: w.owner.String()}, "answered",
			func(teammail.Chart, teammail.Piece) error { return nil })
		require.NoError(t, err)
		assert.Equal(t, want, piece.Outside, "a team's mail")
		assert.Equal(t, want, answer.Outside, "the answer to it")
	}
}

// A message one of a marked run wrote reaches its recipient marked, and
// what a send answers is what is stored.
func TestOutsideWords_ADirectMessageBearsTheMarkOfWhoWroteIt(t *testing.T) {
	w := newMarkWorld(t, "markdirect")
	messages := directmessagepg.New(w.pool, keySpace(t, w.pool))
	person := grn.New(grn.RootOwner, user.ServiceType, "markdirect-dee")
	require.NoError(t, w.users.Create(t.Context(), user.New(person, "Dee")))
	require.NoError(t, w.orgs.AddMember(t.Context(), org.NewMembership(w.org, person, org.RoleMember)))

	for _, sent := range []struct {
		ctx     context.Context
		from    grn.GRN
		outside bool
		who     string
	}{
		{w.person(w.owner), w.owner, false, "a member"},
		{w.clean(), w.bot, false, "a run nothing reached"},
		{w.marked(), w.bot, true, "a marked run"},
		{t.Context(), w.owner, true, "one who is not known"},
	} {
		out, err := messages.Send(sent.ctx, w.org, directmessage.Draft{
			RequestID: uuid.NewString(), From: sent.from, To: person, Body: sent.who,
		})
		require.NoError(t, err, sent.who)
		assert.Equal(t, sent.outside, out.Outside, sent.who)
		read, err := messages.Conversation(t.Context(), w.org, person, sent.from, listfilter.Filter{Limit: 1})
		require.NoError(t, err, sent.who)
		require.Len(t, read, 1, sent.who)
		assert.Equal(t, sent.outside, read[0].Outside, sent.who)
	}

	_, err := w.pool.Exec(t.Context(), `UPDATE direct_messages SET outside = false WHERE outside`)
	assert.ErrorContains(t, err, "is not taken back")
}

// Each write of a task marks it, so that the mark of a task holds for its
// moves, and a question, an answer and a comment have their own besides.
func TestOutsideWords_WhatIsSaidInATaskBearsTheMark(t *testing.T) {
	w := newMarkWorld(t, "marktask")
	tasks := taskpg.New(keySpace(t, w.pool).Scoped(seal.Tasks))
	ada, bob := task.Actor{ID: w.owner.String()}, task.Actor{ID: w.sender.String()}
	made := func() task.State {
		t.Helper()
		s, err := tasks.Make(w.person(w.owner), w.org, ada, task.Draft{ID: uuid.NewString(), Title: "Count", Assignee: bob.ID,
			Ask: &rules.Question{Text: "How many?"}})
		require.NoError(t, err)
		require.False(t, s.Outside)
		require.Len(t, s.Questions, 1)
		require.False(t, s.Questions[0].Marked())
		return s
	}
	for who, c := range map[string]struct {
		ctx  context.Context
		want bool
	}{
		"a person": {w.person(w.sender), false}, "a run nothing outside is in": {w.clean(), false},
		"a run something outside is in": {w.marked(), true}, "a bot that names no run": {w.run(""), true},
	} {
		s := made()
		title := "Count again"
		s, err := tasks.Edit(c.ctx, w.org, ada, s.ID, task.Edit{Version: s.Version, Title: &title})
		require.NoError(t, err, who)
		assert.Equal(t, c.want, s.Outside, "an edit by %s", who)
		moves, err := tasks.Moves(t.Context(), w.org, ada.ID, s.ID, "", 10)
		require.NoError(t, err)
		require.NotEmpty(t, moves)
		assert.Equal(t, c.want, moves[0].Outside, "its moves have the task's mark")

		s = made()
		s, err = tasks.Answer(c.ctx, w.org, bob, s.ID, s.Questions[0].ID, nil, nil, "Ten")
		require.NoError(t, err, who)
		assert.Equal(t, c.want, s.Outside, "a move by %s", who)
		assert.False(t, s.Questions[0].Outside, "the question is as it was sent")
		assert.Equal(t, c.want, s.Questions[0].Marked(), "an answer by %s", who)

		s = made()
		said, err := tasks.Comment(c.ctx, w.org, bob, s.ID, uuid.NewString(), "said")
		require.NoError(t, err, who)
		assert.Equal(t, c.want, said.Outside, "a comment by %s", who)
		listed, err := tasks.Comments(t.Context(), w.org, ada.ID, s.ID, "", 10)
		require.NoError(t, err)
		require.Len(t, listed, 1)
		assert.Equal(t, c.want, listed[0].Outside)
		inbox, err := tasks.Inbox(t.Context(), w.org, task.InboxListing{Who: ada.ID, Max: 1, PerTask: 1})
		require.NoError(t, err)
		require.Len(t, inbox.Groups, 1)
		assert.Equal(t, c.want, inbox.Groups[0].Rows[0].Comment.Outside, "its row of the Inbox")
		s, err = tasks.Read(t.Context(), w.org, ada.ID, s.ID)
		require.NoError(t, err)
		assert.False(t, s.Outside, "a comment marks itself alone")

		asked, err := tasks.Make(c.ctx, w.org, ada, task.Draft{ID: uuid.NewString(), Title: "Count", Assignee: bob.ID,
			Ask: &rules.Question{Text: "How many?"}})
		require.NoError(t, err, who)
		assert.Equal(t, c.want, asked.Outside, "a task made by %s", who)
		assert.Equal(t, c.want, asked.Questions[0].Outside, "a question by %s", who)
	}
}

// A comment's own mark is its own, so one a person wrote stays unmarked
// under a page that is, and a later edit of it raises it alone.
func TestOutsideWords_AChangedCommentIsMarked(t *testing.T) {
	w := newMarkWorld(t, "markcomment")
	n := w.page(w.person(w.owner), document.NodeDraft{})
	c, err := w.docs.Comment(w.clean(), onPage(w.org, n.ID), w.bot.String(), document.CommentDraft{Body: "said"}, document.CommentTelling{})
	require.NoError(t, err)
	require.False(t, c.Outside)
	c, err = w.docs.ChangeComment(w.marked(), onPage(w.org, n.ID), w.bot.String(), c.ID,
		document.CommentChange{Body: text("said again")}, document.CommentTelling{})
	require.NoError(t, err)
	assert.True(t, c.Outside)
	assert.Equal(t, new(false), w.mark(n.ID), "the page is not")
}

// A new key seals every row again. The pass writes no words, so it
// neither marks what is not marked nor is refused.
func TestOutsideWords_ANewKeyLeavesTheMarkAsItIs(t *testing.T) {
	w := newMarkWorld(t, "markkey")
	want := map[string]*bool{
		w.page(w.person(w.owner), document.NodeDraft{}).ID: new(false),
		w.page(w.marked(), document.NodeDraft{}).ID:        new(true),
		w.page(w.t.Context(), document.NodeDraft{}).ID:     nil,
	}
	all, err := w.docs.SpaceKeys(t.Context())
	require.NoError(t, err)
	var turned int
	for _, k := range all {
		if strings.Contains(k.Owner, w.org.String()) {
			_, err = w.docs.Rotate(t.Context(), k)
			require.NoError(t, err)
			turned++
		}
	}
	require.NotZero(t, turned)
	require.NoError(t, w.docs.Seal(t.Context()))
	for id, mark := range want {
		assert.Equal(t, 2, countRows(t, w.pool, `SELECT key_version FROM cowork_nodes WHERE id = $1`, id), "it is sealed again")
		assert.Equal(t, mark, w.mark(id))
	}
}

func TestBotRun_OnlyAnOpenRunIsMarked(t *testing.T) {
	w := newMarkWorld(t, "markrun")
	run := w.begin(w.beginning()).ID
	require.NoError(t, w.runs.Mark(t.Context(), run))
	at, err := w.standing(run)
	require.NoError(t, err)
	assert.True(t, at.Outside)

	over := w.begin(w.beginning()).ID
	require.NoError(t, w.runs.End(t.Context(), over, w.bot, w.session, botrun.EndedDone))
	for _, id := range []string{over, uuid.NewString(), "run"} {
		assert.ErrorIs(t, w.runs.Mark(t.Context(), id), botrun.ErrOver, id)
	}
}

// A run is marked while a write of it commits, or after: never between
// the reading of its mark and the commit.
func TestOutsideWords_ARunIsNotMarkedUnderAWriteOfIt(t *testing.T) {
	w := newMarkWorld(t, "markrace")
	run := w.begin(w.beginning()).ID
	tx, err := w.pool.Begin(t.Context())
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	_, err = tx.Exec(t.Context(), `SELECT set_config('garam.writer', $1, true)`, run)
	require.NoError(t, err)
	var mark *bool
	require.NoError(t, tx.QueryRow(t.Context(), `SELECT words_mark($1)`, w.org.String()).Scan(&mark))
	require.Equal(t, new(false), mark)

	wait, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	require.Error(t, w.runs.Mark(wait, run), "it waits for the write")
	require.NoError(t, tx.Commit(t.Context()))
	assert.NoError(t, w.runs.Mark(t.Context(), run))
}

// TestOutsideWords_AFileBearsTheMarkOfEveryOneThatSentIt: an upload is
// sent by several calls, which may be of several runs.
func TestOutsideWords_AFileBearsTheMarkOfEveryOneThatSentIt(t *testing.T) {
	w := newMarkWorld(t, "markfile")
	w.docs = w.docs.WithFiles(filesIn(memory.New()))
	bot := w.bot.String()
	send := func(start, part, finish context.Context, d document.UploadDraft) document.Node {
		t.Helper()
		data := randomBytes(9)
		d.Size = int64(len(data))
		u, err := w.docs.StartUpload(start, w.org, bot, d)
		require.NoError(t, err)
		require.NoError(t, w.docs.PutUploadPart(part, w.org, bot, u.ID, 0, data))
		n, err := w.docs.FinishUpload(finish, w.org, bot, u.ID)
		require.NoError(t, err)
		return n
	}
	clean, marked, unknown := w.clean(), w.marked(), w.run("")
	for name, c := range map[string]struct {
		start, part, finish context.Context
		want                *bool
	}{
		"clean runs":               {clean, w.clean(), clean, new(false)},
		"a marked run started it":  {marked, clean, clean, new(true)},
		"a marked run sent a part": {clean, marked, clean, new(true)},
		"a marked run finished it": {clean, clean, marked, new(true)},
		"nobody knows who sent it": {clean, unknown, clean, nil},
	} {
		n := send(c.start, c.part, c.finish, document.UploadDraft{Name: "plan.txt"})
		assert.Equal(t, c.want, w.mark(n.ID), name)
		read := c.want == nil || *c.want
		assert.Equal(t, read, n.Outside, "%s: it is read as", name)
		f, err := w.docs.File(t.Context(), w.org, n.ID, "", 0)
		require.NoError(t, err)
		assert.Equal(t, read, f.Outside, "%s: its file is read as", name)
	}

	first := send(clean, clean, clean, document.UploadDraft{Name: "plan.txt"})
	second := send(clean, marked, clean, document.UploadDraft{Name: "plan.txt", Page: first.ID, Version: first.Version})
	assert.True(t, second.Outside, "a file put in the place of one")
	assert.Equal(t, new(true), w.mark(first.ID))
}

// TestOutsideWords_MailLeftAtASeatKeepsItsMark: a person puts the bot in
// the seat, and has written none of what waited there.
func TestOutsideWords_MailLeftAtASeatKeepsItsMark(t *testing.T) {
	w := newSeatWorld(t, "markseat")
	runs := botRunWorld{registrationWorld: w.registrationWorld, t: t, runs: botrunpg.New(w.pool)}
	runs.bot = activeRegistration(t, w.registrationWorld, w.sender).GRN
	runs.session = runs.signIn("markseat")
	m := markWorld{botRunWorld: runs}
	made := w.make(t)
	want := map[string]*bool{}
	for body, c := range map[string]struct {
		ctx  context.Context
		mark *bool
	}{"clean": {m.person(w.sender), new(false)}, "marked": {m.marked(), new(true)}, "unknown": {m.run(""), nil}} {
		left, err := w.seats.Leave(c.ctx, w.org, made.GRN, w.sender, body)
		require.NoError(t, err)
		want[left.ID] = c.mark
	}
	asked := w.ask(t, made, w.owner)
	mine, err := w.seats.Accept(m.person(w.owner), w.org, w.owner, asked.Request.ID, acceptance(asked.Last.Number, laptop))
	require.NoError(t, err)

	got := map[string]*bool{}
	rows, err := w.pool.Query(t.Context(), `SELECT id, outside FROM registered_bot_mail WHERE bot_grn = $1`, mine.Bot.String())
	require.NoError(t, err)
	var id string
	var mark *bool
	_, err = pgx.ForEachRow(rows, []any{&id, &mark}, func() error { got[id] = mark; return nil })
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

// TestOutsideWords_WhatWasThereIsReadByWhoWroteIt runs the migration that
// fills the marks over rows of before.
func TestOutsideWords_WhatWasThereIsReadByWhoWroteIt(t *testing.T) {
	w := newMarkWorld(t, "markold")
	step := func(name string) {
		t.Helper()
		sql, err := os.ReadFile(migrationsDir(t) + "/000268_outside_words_of_before." + name + ".sql")
		require.NoError(t, err)
		execSQL(t, w.pool, string(sql))
	}
	left := grnOf("user", "markold-gone")
	require.NoError(t, w.users.Create(t.Context(), user.New(left, "Gone")))
	made := func(author string) string {
		t.Helper()
		n, err := w.docs.CreateNode(t.Context(), w.org, author, document.NodeDraft{Title: "Plan", Kind: document.NodePage, Body: text("one\n")})
		require.NoError(t, err)
		return n.ID
	}
	member, gone, bots, edited := made(w.owner.String()), made(left.String()), made(w.bot.String()), made(w.owner.String())
	_, err := w.docs.ChangeNode(t.Context(), w.org, w.bot.String(), edited, document.NodeChange{Version: 1, Body: text("two\n")})
	require.NoError(t, err)
	_, err = w.docs.ChangeNode(t.Context(), w.org, w.owner.String(), edited, document.NodeChange{Version: 2, Body: text("three\n")})
	require.NoError(t, err)
	marked := w.page(w.marked(), document.NodeDraft{}).ID
	letter, err := w.store.Send(t.Context(), w.bot, w.sender, "a letter")
	require.NoError(t, err)

	// What stands on the marks' functions goes first, as it does on the
	// way back.
	later := func(migration, name string) {
		t.Helper()
		found := strings.Replace(downOf(t, migration), ".down.sql", "."+name+".sql", 1)
		sql, err := os.ReadFile(found)
		require.NoError(t, err)
		execSQL(t, w.pool, string(sql))
	}
	later("direct_messages", "down")
	later("task_errands", "down")
	step("down")
	step("up")
	later("task_errands", "up")
	later("direct_messages", "up")

	for id, want := range map[string]*bool{member: new(false), gone: new(false), bots: nil, edited: nil, marked: new(true)} {
		assert.Equal(t, want, w.mark(id), map[string]string{
			member: "a member's", gone: "one who has left", bots: "a bot's", edited: "one that a bot changed", marked: "one with a mark",
		}[id])
	}
	var mail *bool
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT outside FROM registered_bot_mail WHERE id = $1`, letter.ID).Scan(&mail))
	assert.Equal(t, new(false), mail)
	_, err = w.pool.Exec(t.Context(), `UPDATE cowork_nodes SET outside = false WHERE id = $1`, marked)
	assert.ErrorContains(t, err, "not taken back")
}
