package api_test

import (
	"context"
	"encoding/json"
	"iter"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/outside"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/spectest"
	"github.com/garamsh/garam-server/platform/internal/task"
	garamapi "github.com/garamsh/garam/api"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// TestBotOperations_NamesEachThatTakesABotsToken holds ADR-0475 decision
// 5: whatever takes a bot's token says in one table what it gives, and
// the table names nothing else.
func TestBotOperations_NamesEachThatTakesABotsToken(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	allowEverything := func(policydecision.Question) bool { return true }
	d.f.probe, d.f.grants = allowEverything, allowEverything
	d.f.withEveryStore()
	unbuilt := unbuiltOperations(t)
	var taking []string
	for _, op := range spectest.Operations(t, garamapi.OpenAPI, map[string]string{
		"org": d.f.slug, "bot": d.slug, "Garam-Contract-Version": operator.ContractVersion,
	}) {
		if op.Open || slices.Contains(unbuilt, op.ID) {
			continue
		}
		rec := d.sendWith(t, op.Method, op.Path, "{}", d.issueFor(t, d.bot, scopeOfNoRoute), d.proving, op.Header)
		if rec.Code == http.StatusForbidden && refusedForScope(rec.Body.Bytes()) {
			taking = append(taking, op.Method+" "+versioned(op.Route))
		}
	}
	require.NotEmpty(t, taking)
	named := api.BotOperations()
	slices.Sort(named)
	slices.Sort(taking)
	assert.Equal(t, taking, named)
}

// The pages of the fixture of a run: one with outside words and one
// without, under a page with them.
const (
	cleanPage  = "0e5f6a10-0000-4000-8000-0000000000a1"
	markedPage = "0e5f6a10-0000-4000-8000-0000000000a2"
	topPage    = "0e5f6a10-0000-4000-8000-0000000000a3"
	cleanMemo  = "0e5f6a10-0000-4000-8000-0000000000a4"
	markedMemo = "0e5f6a10-0000-4000-8000-0000000000a5"
)

// runCowork is a botCowork that answers more of what a run reads, and
// keeps who wrote.
type runCowork struct {
	*botCowork
	comments document.CommentList
	changed  document.Comment
	writers  []string
}

func (s *runCowork) Tree(ctx context.Context, org grn.GRN, _ document.Without) ([]document.Node, error) {
	return s.Scan(ctx, org, document.Cursor{}, 0)
}

func (s *runCowork) Recent(ctx context.Context, org grn.GRN, _ []string, _ document.Cursor, _ int) ([]document.Node, error) {
	return s.Scan(ctx, org, document.Cursor{}, 0)
}

func (s *runCowork) Drawers(context.Context, grn.GRN) ([]string, error) { return nil, nil }

func (s *runCowork) PageTitles(_ context.Context, _ grn.GRN, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		out[id] = s.nodes[id].Title
	}
	return out, nil
}

func (s *runCowork) MarkedPages(_ context.Context, _ grn.GRN, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range ids {
		if n, there := s.nodes[id]; there {
			out[id] = n.Outside
		}
	}
	return out, nil
}

func (s *runCowork) Comments(context.Context, document.CommentsOn, document.CommentQuery) (document.CommentList, error) {
	l := s.comments
	l.Comments, l.Threads = slices.Clone(l.Comments), slices.Clone(l.Threads)
	return l, nil
}

func (s *runCowork) ChangeComment(context.Context, document.CommentsOn, string, string, document.CommentChange, document.CommentTelling) (document.Comment, error) {
	return s.changed, nil
}

func (s *runCowork) Comment(_ context.Context, _ document.CommentsOn, author string, d document.CommentDraft, _ document.CommentTelling) (document.Comment, error) {
	return document.Comment{ID: "c9", Author: author, Body: d.Body}, nil
}

func (s *runCowork) ChangeNode(ctx context.Context, org grn.GRN, editor, id string, c document.NodeChange) (document.Node, error) {
	s.writers = append(s.writers, outside.Writer(ctx))
	return s.botCowork.ChangeNode(ctx, org, editor, id, c)
}

func (s *runCowork) Children(_ context.Context, _ grn.GRN, parent string, _ document.Without, after document.Cursor, limit int) ([]document.Node, error) {
	var out []document.Node
	for _, n := range s.nodes {
		if n.Parent == parent && n.Position > after.Position {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b document.Node) int { return strings.Compare(a.Position, b.Position) })
	return out[:min(len(out), limit)], nil
}

func (s *runCowork) RecordRun(_ context.Context, _ grn.GRN, _, id string, _ document.Run) (document.Node, error) {
	return s.nodes[id], nil
}

func (s *runCowork) Upload(context.Context, grn.GRN, string, string) (document.Upload, error) {
	return document.Upload{ID: "u1", Page: markedPage}, nil
}

func (s *runCowork) HoldPiece(document.Way, grn.GRN, string, string) (func(), error) {
	return func() {}, nil
}

func (s *runCowork) File(_ context.Context, _ grn.GRN, id, _ string, _ int) (document.File, error) {
	return document.File{Name: "plan.txt", MediaType: "text/plain", Size: 4, Tag: "t", Outside: s.nodes[id].Outside,
		Read: func(context.Context, int64, int64) iter.Seq2[[]byte, error] {
			return func(yield func([]byte, error) bool) { yield([]byte("plan"), nil) }
		}}, nil
}

func (s *runCowork) FinishUpload(context.Context, grn.GRN, string, string) (document.Node, error) {
	n := s.nodes[markedPage]
	n.File = &document.FileInfo{ID: "u1", Name: "mine.txt"}
	return n, nil
}

// runReading is a bot whose tokens name runs, with the pages above.
type runReading struct {
	delegatedRead
	store *runCowork
	held  *heldRuns
}

func newRunReading(t *testing.T) runReading {
	t.Helper()
	d := newDelegatedRead(t, deskSession{})
	allow := func(policydecision.Question) bool { return true }
	d.f.probe, d.f.grants = allow, allow
	base := newBotCowork()
	for _, n := range []document.Node{
		{ID: cleanPage, Title: "Clean", Parent: topPage}, {ID: markedPage, Title: "Theirs", Body: "their words", Outside: true},
		{ID: topPage, Title: "Above", Outside: true, Sheet: &cowork.Sheet{Properties: []cowork.Definition{{ID: "p1", Name: "Their field", Kind: cowork.KindText}}}},
		{ID: cleanMemo, Title: "Memo"}, {ID: markedMemo, Title: "Their memo", Outside: true},
	} {
		n.Kind, n.Version = document.NodePage, 1
		base.nodes[n.ID] = n
	}
	base.memory[cleanMemo], base.memory[markedMemo] = d.bot.String(), d.bot.String()
	base.nodes[cleanPage] = withValue(base.nodes[cleanPage], "p1", `"mine"`)
	store := &runCowork{botCowork: base}
	held := &heldRuns{begun: map[string]bool{}}
	// A run that goes by itself is allowed what who asked in it is.
	d.runs.askers = []string{userGRNOf("member-sub").String()}
	d.f.server.WithCowork(store).WithBotRuns(held)
	return runReading{delegatedRead: d, store: store, held: held}
}

func withValue(n document.Node, id, raw string) document.Node {
	n.Properties = document.Properties{id: json.RawMessage(raw)}
	return n
}

// as is a request of the bot in the run.
func (d runReading) as(t *testing.T, run botrun.Standing, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	run.ID = uuid.NewString()
	d.runs.standing[run.ID] = run
	d.held.marked = nil
	return d.send(t, method, d.f.path(path), body,
		d.issueRun(t, run.ID, org.ActionDocumentRead, org.ActionDocumentWrite, org.ActionDocumentComment, message.ActionSend,
			org.ActionTaskRead, org.ActionTaskWrite, org.ActionProductRead, org.ActionBotRead, org.ActionEmailRead, "iam:bot.tool-call"), d.proving)
}

var (
	byItself = botrun.Standing{Kind: botrun.KindGiven}
	byPerson = botrun.Standing{Kind: botrun.KindOwner}
)

const leftOut = "Garam-Outside-Left-Out"

func titlesIn(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	out := []string{}
	for _, p := range decodeBody[apigen.CoworkPageList](t, rec).Pages {
		out = append(out, p.Title)
	}
	slices.Sort(out)
	return out
}

// TestRun_AListLeavesOutWhatIsMarkedOrMarksTheRun holds ADR-0475 decision
// 5 for the lists of pages.
func TestRun_AListLeavesOutWhatIsMarkedOrMarksTheRun(t *testing.T) {
	d := newRunReading(t)
	memory := "/cowork/memory-pages/" + d.slug
	for path, want := range map[string]struct {
		clean, all []string
	}{
		"/cowork/page-tree":           {[]string{"Clean"}, []string{"Above", "Clean", "Theirs"}},
		"/cowork/pages?recent=true":   {[]string{"Clean"}, []string{"Above", "Clean", "Theirs"}},
		"/cowork/page-search?q=their": {[]string{}, []string{"Theirs"}},
		memory:                        {[]string{"Memo"}, []string{"Memo", "Their memo"}},
	} {
		t.Run(path, func(t *testing.T) {
			rec := d.as(t, byItself, http.MethodGet, path, "")
			assert.Equal(t, want.clean, titlesIn(t, rec))
			assert.Equal(t, strconv.Itoa(len(want.all)-len(want.clean)), rec.Header().Get(leftOut))
			assert.Empty(t, d.held.marked, "it was given nothing marked")

			rec = d.as(t, byPerson, http.MethodGet, path, "")
			assert.Equal(t, want.all, titlesIn(t, rec))
			assert.Empty(t, rec.Header().Get(leftOut))
			assert.Len(t, d.held.marked, 1)

			d.as(t, botrun.Standing{Kind: botrun.KindChat, Outside: true}, http.MethodGet, path, "")
			assert.Empty(t, d.held.marked, "it bears the mark already")
		})
	}
}

// TestRun_AListIsFilledPastWhatIsLeftOut holds that a short list is of what
// the run may have, and not of the first pages less those it may not.
func TestRun_AListIsFilledPastWhatIsLeftOut(t *testing.T) {
	d := newRunReading(t)
	list := func(run botrun.Standing) []string {
		return titlesIn(t, d.as(t, run, http.MethodGet, "/cowork/pages?parent="+topPage+"&pageSize=1", ""))
	}
	n := d.store.nodes[markedPage]
	n.Parent, n.Position = topPage, "a"
	d.store.nodes[markedPage] = n
	n = d.store.nodes[cleanPage]
	n.Position = "b"
	d.store.nodes[cleanPage] = n
	assert.Equal(t, []string{"Theirs"}, list(byPerson))
	assert.Equal(t, []string{"Clean"}, list(byItself))
}

// TestRun_OneThingMarkedIsRefusedOrMarksTheRun, and one that is not does
// neither. A run of a kind this server does not know is held as one
// nobody wrote the turn of.
func TestRun_OneThingMarkedIsRefusedOrMarksTheRun(t *testing.T) {
	d := newRunReading(t)
	for clean, marked := range map[string]string{
		"/cowork/pages/" + cleanPage:                         "/cowork/pages/" + markedPage,
		"/cowork/pages/" + cleanPage + "/blocks":             "/cowork/pages/" + markedPage + "/blocks",
		"/cowork/pages/" + cleanMemo + "/blocks":             "/cowork/pages/" + markedMemo + "/blocks",
		"/cowork/memory-pages/" + d.slug + "/" + cleanMemo:   "/cowork/memory-pages/" + d.slug + "/" + markedMemo,
		"/cowork/memory/" + d.slug + "/" + cleanMemo:         "/cowork/memory/" + d.slug + "/" + markedMemo,
		"/cowork/nodes/" + markedPage + "/bot-read-checks/x": "/cowork/nodes/" + markedPage,
		"/cowork/nodes/" + markedPage + "/file/x":            "/cowork/nodes/" + markedPage + "/file",
	} {
		t.Run(marked, func(t *testing.T) {
			for _, kind := range []botrun.Kind{botrun.KindGiven, botrun.KindAutomation, botrun.KindWait, "of tomorrow"} {
				rec := d.as(t, botrun.Standing{Kind: kind}, http.MethodGet, marked, "")
				assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
				assert.Contains(t, rec.Body.String(), "bot.outside_words")
				assert.NotContains(t, rec.Body.String(), "Their")
				assert.Empty(t, d.held.marked)
			}
			if !strings.HasSuffix(marked, "/file") {
				rec := d.as(t, byPerson, http.MethodGet, marked, "")
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				assert.Len(t, d.held.marked, 1)
			}
			if strings.HasSuffix(clean, "/x") {
				return
			}
			for _, run := range []botrun.Standing{byItself, byPerson} {
				rec := d.as(t, run, http.MethodGet, clean, "")
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				assert.Empty(t, d.held.marked)
			}
		})
	}
}

// TestRun_IsAnsweredNothingWhereItsMarkIsNotKept holds that the mark comes
// before the answer.
func TestRun_IsAnsweredNothingWhereItsMarkIsNotKept(t *testing.T) {
	d := newRunReading(t)
	d.held.err = botrun.ErrOver
	for _, path := range []string{"/cowork/pages/" + markedPage, "/cowork/page-tree"} {
		rec := d.as(t, byPerson, http.MethodGet, path, "")
		assert.Equal(t, http.StatusForbidden, rec.Code)
		assert.NotContains(t, rec.Body.String(), "Theirs")
	}
}

// TestRun_TheRightToReadIsAskedFirst: what the run may not read is as if
// it were not there, marked or not.
func TestRun_TheRightToReadIsAskedFirst(t *testing.T) {
	d := newRunReading(t)
	d.f.probe = func(policydecision.Question) bool { return false }
	d.f.grants = d.f.probe
	clear(d.f.allowed)
	codes := map[int]bool{}
	for _, id := range []string{cleanPage, markedPage} {
		rec := d.as(t, byItself, http.MethodGet, "/cowork/pages/"+id, "")
		codes[rec.Code] = true
		assert.NotContains(t, rec.Body.String(), "bot.outside_words")
	}
	assert.Len(t, codes, 1)
}

// TestRun_AWriteToAMarkedPageAnswersWhatWasSent, and takes the run as who
// writes.
func TestRun_AWriteToAMarkedPageAnswersWhatWasSent(t *testing.T) {
	d := newRunReading(t)
	for _, path := range []string{"/cowork/pages/", "/cowork/nodes/"} {
		rec := d.as(t, byItself, http.MethodPatch, path+markedPage, `{"version":1,"body":"mine"}`)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "Theirs")
		assert.Contains(t, rec.Body.String(), "mine")
	}
	for _, path := range []string{"/registered-bots/" + d.slug + "/cowork/pages/" + markedPage + "/runs", "/cowork/uploads/" + uuid.NewString() + "/finish"} {
		rec := d.as(t, byItself, http.MethodPost, path, `{"outcome":"done"}`)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "Theirs", path)
		if strings.HasSuffix(path, "/finish") {
			page := decodeBody[apigen.CoworkPage](t, rec)
			assert.Equal(t, apigen.CoworkPageKind(document.NodeFile), page.Kind)
			assert.Equal(t, "mine.txt", page.Title, "the name is what was sent")
		}
		rec = d.as(t, byPerson, http.MethodPost, path, `{"outcome":"done"}`)
		assert.Contains(t, rec.Body.String(), "Theirs", path)
		assert.Len(t, d.held.marked, 1, path)
	}
	rec := d.as(t, byPerson, http.MethodPatch, "/cowork/pages/"+markedPage, `{"version":1,"body":"mine"}`)
	assert.Contains(t, rec.Body.String(), "Theirs")
	assert.Len(t, d.held.marked, 1)
	require.NotEmpty(t, d.store.writers)
	for _, writer := range d.store.writers {
		assert.Contains(t, d.runs.standing, writer, "the run is who writes")
	}

	d.store.writers = nil
	rec = d.send(t, http.MethodPatch, d.f.path("/cowork/pages/"+cleanPage), `{"version":1,"body":"mine"}`,
		d.issueFor(t, d.bot, org.ActionDocumentRead, org.ActionDocumentWrite), d.proving)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = d.f.do(t, http.MethodPatch, d.f.path("/cowork/pages/"+cleanPage), `{"version":2,"body":"mine"}`, d.f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []string{"", userGRNOf("member-sub").String()}, d.store.writers, "a token without a run is not known, and a session is the person's")
}

// TestRun_NamesOfMarkedPagesAboveAreHeldToo holds the deprecated answer,
// which names the pages above one and the fields they give it, and the
// title of the page above in a list.
func TestRun_NamesOfMarkedPagesAboveAreHeldToo(t *testing.T) {
	d := newRunReading(t)
	node := "/cowork/nodes/" + cleanPage
	rec := d.as(t, byItself, http.MethodGet, node, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "Above")
	assert.NotContains(t, rec.Body.String(), "Their field")
	assert.Empty(t, d.held.marked)

	rec = d.as(t, byPerson, http.MethodGet, node, "")
	assert.Contains(t, rec.Body.String(), "Above")
	assert.Contains(t, rec.Body.String(), "Their field")
	assert.Len(t, d.held.marked, 1)

	d.held.err = botrun.ErrOver
	rec = d.as(t, byPerson, http.MethodGet, node, "")
	assert.NotContains(t, rec.Body.String(), "Above", "its mark is not kept")
	d.held.err = nil

	delete(d.store.nodes, markedPage)
	rec = d.as(t, byItself, http.MethodGet, "/cowork/pages?recent=true", "")
	assert.NotContains(t, rec.Body.String(), "Above")
	rec = d.as(t, byItself, http.MethodGet, "/cowork/tree", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "Clean")
	assert.NotContains(t, rec.Body.String(), "Above")
	assert.Equal(t, "1", rec.Header().Get(leftOut))
	assert.Len(t, decodeBody[apigen.CoworkNodeList](t, d.as(t, byPerson, http.MethodGet, "/cowork/tree", "")).Nodes, 2)
	assert.Len(t, d.held.marked, 1)
}

// TestRun_CommentsAreHeldEach: a comment by its own mark, and a
// conversation on words of a page by the page's too.
func TestRun_CommentsAreHeldEach(t *testing.T) {
	d := newRunReading(t)
	c1, c2, c3 := document.Comment{ID: "c1", Body: "ours"}, document.Comment{ID: "c2", Body: "theirs", Outside: true}, document.Comment{ID: "c3", Body: "on words"}
	d.store.comments = document.CommentList{Comments: []document.Comment{c1, c2, c3}, Threads: []document.Thread{
		{First: c1}, {First: c2}, {First: c3, Place: &document.PlaceNow{Quote: "quoted"}}}}
	list := func(run botrun.Standing, page string) (apigen.CoworkCommentList, http.Header) {
		rec := d.as(t, run, http.MethodGet, "/cowork/nodes/"+page+"/comments", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeBody[apigen.CoworkCommentList](t, rec), rec.Header()
	}
	got, header := list(byItself, cleanPage)
	assert.Len(t, got.Comments, 2)
	assert.Len(t, *got.Threads, 2)
	assert.Equal(t, "1", header.Get(leftOut))
	got, header = list(byItself, markedPage)
	assert.Len(t, *got.Threads, 1, "the words it is on are the page's")
	assert.Equal(t, "2", header.Get(leftOut))
	assert.Empty(t, d.held.marked)
	got, _ = list(byPerson, cleanPage)
	assert.Len(t, got.Comments, 3)
	assert.Len(t, d.held.marked, 1)
	d.store.comments.Comments, d.store.comments.Threads = d.store.comments.Comments[:1], d.store.comments.Threads[:1]
	list(byPerson, cleanPage)
	assert.Empty(t, d.held.marked)

	// A comment that opens no conversation, and one that opens one and is
	// not among the comments, are each held by their own mark.
	d.store.comments = document.CommentList{Comments: []document.Comment{c1, {ID: "c4", Thread: "c1", Body: "theirs", Outside: true}},
		Threads: []document.Thread{{First: c1}, {First: document.Comment{ID: "c5", Body: "theirs", Outside: true}}}}
	got, header = list(byItself, cleanPage)
	assert.Len(t, got.Comments, 1)
	assert.Len(t, *got.Threads, 1)
	assert.Equal(t, "2", header.Get(leftOut))

	d.store.changed = document.Comment{ID: "c2", Name: "Somebody", Body: "theirs", Outside: true}
	path := "/cowork/nodes/" + cleanPage + "/comments"
	rec := d.as(t, byItself, http.MethodPatch, path+"/c2", `{"resolved":true}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "theirs")
	assert.NotContains(t, rec.Body.String(), "Somebody")
	rec = d.as(t, byPerson, http.MethodPatch, path+"/c2", `{"resolved":true}`)
	assert.Contains(t, rec.Body.String(), "theirs")
	assert.Len(t, d.held.marked, 1)
	assert.Equal(t, http.StatusCreated, d.as(t, byItself, http.MethodPost, path, `{"body":"mine"}`).Code)
	assert.Empty(t, d.held.marked)
}

// TestRun_MailIsHeldByItsMark holds the bot's mail from a member, from its
// mailbox and from a team.
func TestRun_MailIsHeldByItsMark(t *testing.T) {
	d := newRunReading(t)
	at := time.Now()
	d.f.store.mail = nil
	for i, outside := range []bool{false, true} {
		id := "m" + strconv.Itoa(i)
		d.f.store.mail = append(d.f.store.mail, registration.Mail{ID: id, Bot: d.bot, Person: userGRNOf("member-sub"), Direction: registration.DirectionIn, Body: id, CreatedAt: at, Outside: outside})
	}
	path := "/registered-bots/" + d.slug + "/mail"
	rec := d.as(t, byItself, http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	mail := decodeBody[apigen.BotMailList](t, rec).Mail
	require.Len(t, mail, 1)
	assert.Equal(t, "m0", mail[0].Id)
	assert.False(t, *mail[0].Outside)
	assert.Equal(t, "1", rec.Header().Get(leftOut))
	assert.Empty(t, d.held.marked)
	rec = d.as(t, byPerson, http.MethodGet, path, "")
	assert.Len(t, decodeBody[apigen.BotMailList](t, rec).Mail, 2)
	assert.Len(t, d.held.marked, 1)
}

// TestRun_WordsWithoutAMarkAreMarked holds that what garam keeps no mark
// of is as marked: a list leaves it out, and one thing is refused.
func TestRun_WordsWithoutAMarkAreMarked(t *testing.T) {
	d := newRunReading(t)
	d.store.notices = []document.Notice{{ID: "n1", Org: orgGRNOf(d.f.slug), Page: cleanPage, At: time.Now()}}
	path := "/registered-bots/" + d.slug + "/cowork/notices"
	rec := d.as(t, byItself, http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, decodeBody[apigen.CoworkNoticeList](t, rec).Notices)
	assert.Equal(t, "1", rec.Header().Get(leftOut))
	rec = d.as(t, byPerson, http.MethodGet, path, "")
	assert.Len(t, decodeBody[apigen.CoworkNoticeList](t, rec).Notices, 1)
	assert.Len(t, d.held.marked, 1)

	rec = d.as(t, byItself, http.MethodGet, "/cowork/pages/"+cleanPage+"/task", "")
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "bot.outside_words")
	d.as(t, byPerson, http.MethodGet, "/cowork/pages/"+cleanPage+"/task", "")
	assert.Len(t, d.held.marked, 1)
}

// runTasks answers a run the task as it is, and what each write made of
// it.
type runTasks struct {
	task.Repository
	now, written task.State
	refuses      error
	listed       []task.State
	comments     []task.Comment
	moves        []task.Moved
	work         []task.Worked
	asked        task.WorkListing
	inbox        []task.InboxGroup
	writes       int
}

func (*runTasks) Open(context.Context, grn.GRN) error { return nil }

func (*runTasks) ErrandBots(context.Context, grn.GRN, []string) (map[string]task.ErrandBot, error) {
	return nil, nil
}

func (s *runTasks) Read(context.Context, grn.GRN, string, string) (task.State, error) {
	return s.now, nil
}

func (s *runTasks) Those(context.Context, grn.GRN, string, []string) ([]task.State, error) {
	return s.listed, nil
}

func (s *runTasks) Linking(context.Context, grn.GRN, string, string, *task.Place, int) ([]task.State, error) {
	return s.listed, nil
}

func (s *runTasks) MadeIn(context.Context, grn.GRN, string, string, *task.Place, int) ([]task.State, error) {
	return s.listed, nil
}

func (s *runTasks) List(context.Context, grn.GRN, task.Listing) (task.Listed, error) {
	return task.Listed{Tasks: s.listed}, nil
}

func (s *runTasks) Work(_ context.Context, _ grn.GRN, l task.WorkListing) (task.WorkListed, error) {
	s.asked = l
	return task.WorkListed{Work: slices.Clone(s.work)}, nil
}

func (s *runTasks) Inbox(_ context.Context, org grn.GRN, _ task.InboxListing) (task.InboxPage, error) {
	// The rows of no organization are apart, and this world has none.
	if org.IsZero() {
		return task.InboxPage{}, nil
	}
	return task.InboxPage{Groups: slices.Clone(s.inbox)}, nil
}

func (s *runTasks) Mark(context.Context, grn.GRN, string, []string, task.InboxMarks) error {
	return nil
}

func (s *runTasks) write() (task.State, error) {
	s.writes++
	return s.written, s.refuses
}

func (s *runTasks) Make(context.Context, grn.GRN, task.Actor, task.Draft) (task.State, error) {
	return s.write()
}

func (s *runTasks) Edit(context.Context, grn.GRN, task.Actor, string, task.Edit) (task.State, error) {
	return s.write()
}

func (s *runTasks) SetReaders(context.Context, grn.GRN, task.Actor, string, []string, int64) (task.State, error) {
	return s.write()
}

func (s *runTasks) SetHelpers(context.Context, grn.GRN, task.Actor, string, []string, int64) (task.State, error) {
	return s.write()
}

func (s *runTasks) Link(context.Context, grn.GRN, task.Actor, string, task.Link, int64) (task.State, error) {
	return s.write()
}

func (s *runTasks) Unlink(context.Context, grn.GRN, task.Actor, string, task.Link, int64) (task.State, error) {
	return s.write()
}

func (s *runTasks) Move(context.Context, grn.GRN, task.Actor, string, task.Step) (task.State, error) {
	return s.write()
}

func (s *runTasks) Answer(context.Context, grn.GRN, task.Actor, string, string, *int, string) (task.State, error) {
	return s.write()
}

func (s *runTasks) Withdraw(context.Context, grn.GRN, task.Actor, string, string) (task.State, error) {
	return s.write()
}

func (s *runTasks) Moves(context.Context, grn.GRN, string, string, string, int) ([]task.Moved, error) {
	return slices.Clone(s.moves), nil
}

func (s *runTasks) Comments(context.Context, grn.GRN, string, string, string, int) ([]task.Comment, error) {
	return slices.Clone(s.comments), nil
}

func (s *runTasks) Comment(_ context.Context, _ grn.GRN, by task.Actor, _, id, body string) (task.Comment, error) {
	return task.Comment{ID: id, By: by.ID, Body: body, Outside: true}, nil
}

func (s *runTasks) ChangeComment(_ context.Context, _ grn.GRN, by task.Actor, _, id, body string) (task.Comment, error) {
	return task.Comment{ID: id, By: by.ID, Body: body, Outside: true}, nil
}

func newRunTasks(t *testing.T) (runReading, *runTasks) {
	t.Helper()
	d := newRunReading(t)
	tasks := &runTasks{}
	d.f.server.WithTasks(tasks).WithService(orgservice.Cowork, oneService{})
	return d, tasks
}

func taskOf(version int64, outside bool) task.State {
	who := userGRNOf("member-sub").String()
	return task.State{Record: task.Record{
		ID: "0e5f6a10-0000-4000-8000-0000000000b1", Version: version, Outside: outside,
		Head: task.Head{Title: "Their title", Task: rules.Task{Status: rules.StatusPlanned, Assignee: who, RequestedBy: who}},
	}}
}

// writesOfATask are the writes that answer the task.
func writesOfATask() map[string][3]string {
	one := "/tasks/" + uuid.NewString()
	return map[string][3]string{
		"edit":     {http.MethodPatch, one, `{"version":1,"title":"Count"}`},
		"readers":  {http.MethodPut, one + "/readers", `{"version":1,"readers":[]}`},
		"move":     {http.MethodPost, one + "/moves", `{"move":"finish","over":"x"}`},
		"withdraw": {http.MethodPost, one + "/questions/q/withdraw", ""},
		"answer":   {http.MethodPost, one + "/questions/q/answer", `{"words":"Yes"}`},
		"unlink":   {http.MethodDelete, one + "/links?version=1&link=grn:" + "acme/iam/document/" + cleanPage, ""},
	}
}

// TestRun_ATaskIsHeldByItsMark: one that is marked is neither answered to
// a run nobody wrote the turn of nor written by it, and marks any other
// before it is answered.
func TestRun_ATaskIsHeldByItsMark(t *testing.T) {
	d, tasks := newRunTasks(t)
	routes := writesOfATask()
	routes["read"] = [3]string{http.MethodGet, "/tasks/" + uuid.NewString(), ""}
	for name, r := range routes {
		tasks.now, tasks.written, tasks.writes = taskOf(4, true), taskOf(5, true), 0
		rec := d.as(t, byItself, r[0], r[1], r[2])
		assert.Equal(t, http.StatusForbidden, rec.Code, "%s: %s", name, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "bot.outside_words", name)
		assert.NotContains(t, rec.Body.String(), "Their title", name)
		assert.Zero(t, tasks.writes, "%s: it is refused before it is written", name)
		assert.Empty(t, d.held.marked, name)

		rec = d.as(t, byPerson, r[0], r[1], r[2])
		require.Equal(t, http.StatusOK, rec.Code, "%s: %s", name, rec.Body.String())
		assert.True(t, *decodeBody[apigen.Task](t, rec).Outside, name)
		assert.Len(t, d.held.marked, 1, name)

		tasks.now, tasks.written = taskOf(4, false), taskOf(5, false)
		for _, run := range []botrun.Standing{byItself, byPerson} {
			rec = d.as(t, run, r[0], r[1], r[2])
			require.Equal(t, http.StatusOK, rec.Code, "%s: %s", name, rec.Body.String())
			assert.False(t, *decodeBody[apigen.Task](t, rec).Outside, name)
			assert.Empty(t, d.held.marked, name)
		}
	}
}

// TestRun_AListOfTasksLeavesOutWhatBearsTheMark: those named by ID, those
// that link one thing, and the bot's own.
func TestRun_AListOfTasksLeavesOutWhatBearsTheMark(t *testing.T) {
	d, tasks := newRunTasks(t)
	ours, theirs := taskOf(4, false), taskOf(4, true)
	ours.Head.Title = "Our title"
	tasks.listed = []task.State{ours, theirs}
	link := url.QueryEscape(userGRNOf("member-sub").String())
	for _, path := range []string{"/tasks?id=" + uuid.NewString(), "/tasks?link=" + link, "/bots/" + d.slug + "/tasks"} {
		rec := d.as(t, byItself, http.MethodGet, path, "")
		require.Equal(t, http.StatusOK, rec.Code, "%s: %s", path, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "Our title", path)
		assert.NotContains(t, rec.Body.String(), "Their title", path)
		assert.Equal(t, "1", rec.Header().Get("Garam-Outside-Left-Out"), path)
		assert.Empty(t, d.held.marked, path)

		rec = d.as(t, byPerson, http.MethodGet, path, "")
		require.Equal(t, http.StatusOK, rec.Code, "%s: %s", path, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "Their title", path)
		assert.Len(t, d.held.marked, 1, path)
	}
}

// TestRun_ARowOfTheInboxIsHeldByWhatItSays: a row's task, its comment and
// the question it sent or answers each have a mark.
func TestRun_ARowOfTheInboxIsHeldByWhatItSays(t *testing.T) {
	d, tasks := newRunTasks(t)
	ours, theirs := taskOf(4, false), taskOf(4, true)
	ours.Head.Title = "Our title"
	ours.Questions = []task.Asked{
		{ID: "q1", Question: rules.Question{Text: "Their question"}, Outside: true},
		{ID: "q2", Question: rules.Question{Text: "Ours"}, Answer: &task.Answered{Words: "Their answer", Outside: true}},
	}
	row := func(r task.InboxRow) task.InboxRow { r.ID, r.At = uuid.NewString(), time.Now(); return r }
	tasks.inbox = []task.InboxGroup{
		{TaskID: uuid.NewString(), Task: &ours, Rows: []task.InboxRow{
			row(task.InboxRow{OfType: task.OfComment, Comment: &task.Comment{Body: "Our words"}}),
			row(task.InboxRow{OfType: task.OfComment, Comment: &task.Comment{Body: "Their words", Outside: true}}),
			row(task.InboxRow{OfType: task.OfMove, Move: &task.Moved{Kind: task.MoveKind(rules.MoveAsk), Question: "q1"}}),
			row(task.InboxRow{OfType: task.OfMove, Move: &task.Moved{Kind: task.MovedAnswer, Question: "q2"}}),
		}},
		{TaskID: uuid.NewString(), Task: &theirs, Rows: []task.InboxRow{
			row(task.InboxRow{OfType: task.OfComment, Comment: &task.Comment{Body: "On theirs"}}),
		}},
		{TaskID: uuid.NewString(), Rows: []task.InboxRow{row(task.InboxRow{OfType: task.OfMove})}},
	}
	path := "/bots/" + d.slug + "/inbox"
	rec := d.as(t, byItself, http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, decodeBody[apigen.Inbox](t, rec).Rows, 2, "what says nothing is marked with nothing")
	assert.Contains(t, rec.Body.String(), "Our words")
	assert.NotContains(t, rec.Body.String(), "Their")
	assert.Equal(t, "4", rec.Header().Get(leftOut))
	assert.Empty(t, d.held.marked)

	rec = d.as(t, byPerson, http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, decodeBody[apigen.Inbox](t, rec).Rows, 6)
	assert.Len(t, d.held.marked, 1)
}

// TestRun_ATaskItMarkedItselfIsAnsweredIt, and one that somebody else
// wrote to as it did is not.
func TestRun_ATaskItMarkedItselfIsAnsweredIt(t *testing.T) {
	d, tasks := newRunTasks(t)
	bears := botrun.Standing{Kind: botrun.KindAutomation, Outside: true}
	for name, r := range writesOfATask() {
		tasks.now = taskOf(4, false)
		tasks.written = taskOf(5, true)
		rec := d.as(t, bears, r[0], r[1], r[2])
		assert.Equal(t, http.StatusOK, rec.Code, "%s: %s", name, rec.Body.String())
		tasks.written = taskOf(6, true)
		rec = d.as(t, bears, r[0], r[1], r[2])
		assert.Equal(t, http.StatusForbidden, rec.Code, name)
		assert.NotContains(t, rec.Body.String(), "Their title", name)
	}

	draft := `{"id":"` + uuid.NewString() + `","title":"Count"}`
	tasks.written = taskOf(1, true)
	rec := d.as(t, bears, http.MethodPost, "/tasks", draft)
	assert.Equal(t, http.StatusCreated, rec.Code, "it holds what the run sent: %s", rec.Body.String())
	tasks.written = taskOf(3, true)
	rec = d.as(t, bears, http.MethodPost, "/tasks", draft)
	assert.Equal(t, http.StatusForbidden, rec.Code, "the draft was sent before, and others wrote since")
	rec = d.as(t, byPerson, http.MethodPost, "/tasks", draft)
	assert.Equal(t, http.StatusCreated, rec.Code)
	assert.Len(t, d.held.marked, 1)
}

// TestRun_WhatATaskHoldsIsHeldEach: a question by its own mark and its
// answer's, a comment by its own, and a move by the task's.
func TestRun_WhatATaskHoldsIsHeldEach(t *testing.T) {
	d, tasks := newRunTasks(t)
	one, asker := "/tasks/"+uuid.NewString(), userGRNOf("member-sub").String()
	asked := func(id string, question, answer bool) task.Asked {
		return task.Asked{ID: id, By: asker, Question: rules.Question{Text: id}, Outside: question,
			Answer: &task.Answered{Words: "of " + id, By: asker, Outside: answer}}
	}
	tasks.now.Questions = []task.Asked{asked("q-ours", false, false), asked("q-theirs", true, false), asked("q-answered", false, true)}
	tasks.comments = []task.Comment{{ID: "c1", By: asker, Body: "c-ours"}, {ID: "c2", By: asker, Body: "c-theirs", Outside: true}}
	tasks.moves = []task.Moved{{ID: "m1", Note: "m-theirs", Outside: true}, {ID: "m2", Note: "m-first", Outside: true}}

	for path, want := range map[string]struct {
		given, held []string
	}{
		one + "/questions": {[]string{"q-ours"}, []string{"q-theirs", "q-answered"}},
		one + "/comments":  {[]string{"c-ours"}, []string{"c-theirs"}},
		one + "/moves":     {nil, []string{"m-theirs", "m-first"}},
	} {
		rec := d.as(t, byItself, http.MethodGet, path, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		for _, words := range want.given {
			assert.Contains(t, rec.Body.String(), words)
		}
		for _, words := range want.held {
			assert.NotContains(t, rec.Body.String(), words)
		}
		assert.Equal(t, strconv.Itoa(len(want.held)), rec.Header().Get(leftOut), path)
		assert.Empty(t, d.held.marked)

		rec = d.as(t, byPerson, http.MethodGet, path, "")
		for _, words := range slices.Concat(want.given, want.held) {
			assert.Contains(t, rec.Body.String(), words)
		}
		assert.Len(t, d.held.marked, 1, path)
	}

	for _, r := range [][3]string{
		{http.MethodPost, one + "/comments", `{"id":"` + uuid.NewString() + `","body":"mine"}`},
		{http.MethodPatch, one + "/comments/c1", `{"body":"mine"}`},
	} {
		rec := d.as(t, byItself, r[0], r[1], r[2])
		assert.Contains(t, rec.Body.String(), "mine", "its own words are answered")
		assert.Empty(t, d.held.marked)
	}
}

// TestRun_AConflictTellsAQuestionByItsMark: the refusal of an answer
// holds the question and the answer it has.
func TestRun_AConflictTellsAQuestionByItsMark(t *testing.T) {
	d, tasks := newRunTasks(t)
	asker := userGRNOf("member-sub").String()
	tasks.now, tasks.refuses = taskOf(4, false), task.ErrAnswered
	path := "/tasks/" + uuid.NewString() + "/questions/q/answer"
	for _, outside := range []bool{false, true} {
		tasks.now.Questions = []task.Asked{{ID: "q", By: asker, Question: rules.Question{Text: "their question"},
			Answer: &task.Answered{Words: "their answer", By: asker, Outside: outside}}}
		rec := d.as(t, byItself, http.MethodPost, path, `{"words":"Yes"}`)
		assert.Equal(t, http.StatusConflict, rec.Code)
		assert.Equal(t, !outside, strings.Contains(rec.Body.String(), "their answer"))
		assert.Empty(t, d.held.marked)
		rec = d.as(t, byPerson, http.MethodPost, path, `{"words":"Yes"}`)
		assert.Contains(t, rec.Body.String(), "their answer")
		assert.Len(t, d.held.marked, map[bool]int{true: 1}[outside])
	}
}

// TestRun_ALinkToAMarkedPageCarriesNoneOfItsWords: a link is an ID, so a
// run nobody wrote the turn of links a marked page and reads a task that
// does, and is shown nothing of the page by either.
func TestRun_ALinkToAMarkedPageCarriesNoneOfItsWords(t *testing.T) {
	d, tasks := newRunTasks(t)
	d.f.server.WithService(orgservice.Cowork, oneService{marked: markedPage})
	link := "grn:" + d.f.slug + "/iam/document/" + markedPage
	linked := taskOf(5, false)
	linked.Links = []task.Link{{Service: orgservice.Cowork, Target: link}}
	tasks.now, tasks.written = taskOf(4, false), linked
	one := "/tasks/" + linked.ID

	rec := d.as(t, byItself, http.MethodPost, one+"/links", `{"version":4,"link":"`+link+`"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	tasks.now = linked
	read := d.as(t, byItself, http.MethodGet, one, "")
	require.Equal(t, http.StatusOK, read.Code, read.Body.String())
	for _, body := range []string{rec.Body.String(), read.Body.String()} {
		assert.Contains(t, body, link)
		assert.NotContains(t, body, "Menu", "the page's title")
	}

	shown := d.as(t, byItself, http.MethodPost, "/links/preview", `{"links":["`+link+`"]}`)
	require.Equal(t, http.StatusOK, shown.Code, shown.Body.String())
	assert.NotContains(t, shown.Body.String(), "Menu")
	assert.Equal(t, "1", shown.Header().Get("Garam-Outside-Left-Out"))
}
