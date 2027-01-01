package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ownPolicies is the policy service as far as it says whether the
// organization wrote policies.
type ownPolicies struct {
	policyrelay.Service
	wrote bool
	down  error
}

func (p *ownPolicies) WroteAny(context.Context, grn.GRN) (bool, error) { return p.wrote, p.down }

// errandFake is what the fake keeps of a run's reads and writes.
type errandFake struct {
	// beneath are the pages a run may read by their shares, beside the
	// task's own, kept those it read, and readers the organization's.
	beneath map[string]bool
	kept    []string
	readers []string
	// owners are whom the bots among readers answer to, and stamped the
	// pages whose stamp was read.
	owners  map[string]string
	stamped [][]string
	// wrote are the writes made in a run and by whom; more is how many
	// find that the run read more meanwhile.
	wrote []document.ErrandWrite
	by    []string
	more  int
	asked []askedOwner
}

// underErrand is the store of a run's write.
type underErrand struct {
	*botCowork
	w document.ErrandWrite
}

func (s *botCowork) Under(w document.ErrandWrite) document.NodeStore { return underErrand{s, w} }

func (s *botCowork) MayReadOnErrand(_ context.Context, _ document.ErrandWord, ids []string, covered func([]string) (map[string]bool, error)) (map[string]bool, error) {
	var may []string
	for _, id := range ids {
		if s.errands[id] != nil || s.run.beneath[id] {
			may = append(may, id)
		}
	}
	return covered(may)
}

func (s *botCowork) KeepErrandReads(_ context.Context, _ document.ErrandWord, ids []string) error {
	for _, id := range ids {
		if !slices.Contains(s.run.kept, id) {
			s.run.kept = append(s.run.kept, id)
		}
	}
	return nil
}

func (s *botCowork) ReadOnErrand(ctx context.Context, w document.ErrandWord, ids []string, covered func([]string) (map[string]bool, error)) (map[string]bool, error) {
	out, err := s.MayReadOnErrand(ctx, w, ids, covered)
	for _, id := range ids {
		if err == nil && out[id] {
			err = s.KeepErrandReads(ctx, w, []string{id})
		}
	}
	return out, err
}

func (s *botCowork) ErrandRead(context.Context, grn.GRN, string, string) ([]string, error) {
	return s.run.kept, nil
}

func (s *botCowork) ErrandStamp(_ context.Context, _ grn.GRN, ids []string) (string, error) {
	s.run.stamped = append(s.run.stamped, ids)
	return "as it stands", nil
}

func (s *botCowork) OrgReaders(_ context.Context, _ grn.GRN, most int) ([]document.ErrandReader, error) {
	var out []document.ErrandReader
	for _, who := range s.run.readers[:min(most, len(s.run.readers))] {
		out = append(out, document.ErrandReader{ID: who, Owner: s.run.owners[who]})
	}
	return out, nil
}

func (s *botCowork) Children(_ context.Context, _ grn.GRN, parent string, _ document.Without, _ document.Cursor, _ int) ([]document.Node, error) {
	var out []document.Node
	for _, n := range s.nodes {
		if n.Parent == parent {
			out = append(out, n)
		}
	}
	return out, nil
}

func (u underErrand) hold(who string) error {
	if u.run.more > 0 {
		u.run.more--
		return document.ErrErrandReadMore
	}
	for _, id := range u.run.kept {
		if !u.w.Asked.Lets[id] {
			return document.ErrErrandReaders
		}
	}
	u.run.wrote, u.run.by = append(u.run.wrote, u.w), append(u.run.by, who)
	return nil
}

func (u underErrand) CreateNode(ctx context.Context, org grn.GRN, author string, d document.NodeDraft) (document.Node, error) {
	if err := u.hold(author); err != nil {
		return document.Node{}, err
	}
	n, err := u.botCowork.CreateNode(ctx, org, author, d)
	u.run.beneath[n.ID] = true
	return n, err
}

func (u underErrand) EditBlocks(_ context.Context, _ grn.GRN, editor, _, _ string, _ bool, edits []document.PageEdit) ([]document.EditAnswer, time.Duration, error) {
	if err := u.hold(editor); err != nil {
		return nil, 0, err
	}
	u.edited = append(u.edited, edits...)
	return []document.EditAnswer{{Version: 2}}, 0, nil
}

func (u underErrand) MoveTask(ctx context.Context, org grn.GRN, who, id string, step document.TaskStep) error {
	if err := u.hold(u.w.Word.Bot); err != nil {
		return err
	}
	if err := u.botCowork.MoveTask(ctx, org, who, id, step); err != nil {
		return err
	}
	last := &u.moves[id][len(u.moves[id])-1]
	last.By, last.On = u.w.Word.Bot, &document.ErrandAuthor{Bot: u.w.Word.Bot, BotName: "Scout", Owner: who, BotLook: scoutLook}
	return nil
}

func (u underErrand) Comment(_ context.Context, _ document.CommentsOn, author string, d document.CommentDraft, t document.CommentTelling) (document.Comment, error) {
	for _, err := range t.Refused {
		return document.Comment{}, err
	}
	if err := u.hold(author); err != nil {
		return document.Comment{}, err
	}
	return document.Comment{ID: uuid.NewString(), Author: author, Name: "Scout", Bot: true, Body: d.Body,
		On: &document.ErrandAuthor{Bot: author, BotName: "Scout", Owner: u.w.Word.Owner, OwnerName: "Bob", BotLook: scoutLook}}, nil
}

func (e errandFixture) post(t *testing.T, route, body string) *httptest.ResponseRecorder {
	t.Helper()
	return e.send(t, "POST", e.f.path(route), body, e.token, e.proving)
}

// beneath makes a page under the task that every reader of the task
// reads.
func (e errandFixture) beneath(t *testing.T, title string) string {
	t.Helper()
	n, err := e.store.CreateNode(context.Background(), orgGRNOf(e.f.slug), userGRNOf("member-sub").String(), document.NodeDraft{Parent: e.page, Title: title})
	require.NoError(t, err)
	e.store.run.beneath[n.ID] = true
	return n.ID
}

// TestErrandWrites_AreTheBotsAndSayWhose holds ADR-0395 decision 19:
// the request speaks for the owner, and what it writes is the bot's.
func TestErrandWrites_AreTheBotsAndSayWhose(t *testing.T) {
	e := newErrandFixture(t)
	owner, bot := userGRNOf("member-sub").String(), e.scout.String()
	for route, write := range errandWrites {
		rec := e.post(t, strings.NewReplacer("{page}", e.page, "{node}", e.page).Replace(route), e.body(write, e.page))
		require.Less(t, rec.Code, 300, "%s: %s", route, rec.Body)
	}
	require.Len(t, e.store.run.by, len(errandWrites))
	for i, w := range e.store.run.wrote {
		assert.Equal(t, bot, e.store.run.by[i])
		assert.Equal(t, e.page, w.Target)
		assert.Equal(t, document.ErrandWord{Owner: owner, Bot: bot, ID: e.errand, Run: 1, Session: w.Word.Session, Key: e.proving.Thumbprint(t)}, w.Word)
		assert.NotEmpty(t, w.Word.Session)
	}
	assert.Equal(t, len(errandWrites), e.store.writes, "each is counted as a bot's write, once")

	moves := decodeBody[apigen.CoworkTaskMoveList](t, e.ask(t, "GET", e.at("/cowork/pages/{page}/task/moves", e.page))).Moves
	i := slices.IndexFunc(moves, func(m apigen.CoworkTaskMove) bool { return m.Move == "progress" })
	require.GreaterOrEqual(t, i, 0)
	assert.Equal(t, bot, moves[i].By.Id)
	assert.Equal(t, "Scout", moves[i].By.Name)
	drawnAsScout(t, moves[i].By.Look)
	require.NotNil(t, moves[i].For)
	assert.Nil(t, moves[i].For.Look)
	assert.Equal(t, owner, moves[i].For.Id)

	said := decodeBody[apigen.CoworkComment](t, e.post(t, "/cowork/nodes/"+e.page+"/comments", `{"body":"noted"}`))
	assert.Equal(t, bot, said.Author)
	drawnAsScout(t, said.Look)
	require.NotNil(t, said.For)
	assert.Equal(t, owner, said.For.Id)

	e.store.versions = []document.NodeVersion{{Version: 1, Kind: "edit", On: []document.ErrandAuthor{
		{Bot: bot, BotName: "Scout", Owner: owner, OwnerName: "Bob", BotLook: scoutLook}}}}
	versions := decodeBody[apigen.CoworkPageVersionList](t, e.f.do(t, "GET", e.at("/cowork/pages/{page}/versions", e.page), "", e.f.member)).Versions
	require.Len(t, versions, 1)
	require.NotNil(t, versions[0].Errands)
	drawnAsScout(t, (*versions[0].Errands)[0].Bot.Look)
	assert.Nil(t, (*versions[0].Errands)[0].For.Look)
}

// TestErrandWrites_AreTheClosedListAndNoMoreOfIt holds decision 13 of
// what a listed route could else do.
func TestErrandWrites_AreTheClosedListAndNoMoreOfIt(t *testing.T) {
	e := newErrandFixture(t)
	member, over := userGRNOf("member-sub").String(), e.store.last(e.page).ID
	under := e.beneath(t, "Another task")
	e.store.moves[under] = append(e.store.moves[under], e.store.last(e.page))
	for name, w := range map[string][2]string{
		"assign":                    {"/cowork/pages/" + e.page + "/task/moves", `{"move":"assign","to":"` + member + `","over":"` + over + `"}`},
		"reopen":                    {"/cowork/pages/" + e.page + "/task/moves", `{"move":"reopen","over":"` + over + `"}`},
		"ask":                       {"/cowork/pages/" + e.page + "/task/moves", `{"move":"ask","to":"` + member + `","over":"` + over + `"}`},
		"a wait for somebody":       {"/cowork/pages/" + e.page + "/task/moves", `{"move":"wait","to":"` + member + `","over":"` + over + `"}`},
		"a move of a task under it": {"/cowork/pages/" + under + "/task/moves", `{"move":"finish","over":"` + e.store.last(under).ID + `"}`},
		"a page at the top":         {"/cowork/pages", `{"title":"Notes"}`},
		"a page with values":        {"/cowork/pages", `{"parent":"` + e.page + `","properties":{"assignee":"` + member + `"}}`},
		"a page with a sheet":       {"/cowork/pages", `{"parent":"` + e.page + `","drawer":true}`},
		"a page elsewhere":          {"/cowork/pages", `{"parent":"` + e.other + `","title":"Notes"}`},
		"an edit elsewhere":         {"/cowork/pages/" + e.other + "/edits", `{"version":1,"blocks":[{"text":"x"}]}`},
		"a comment elsewhere":       {"/cowork/nodes/" + e.other + "/comments", `{"body":"x"}`},
		"a cause elsewhere":         {"/cowork/pages/" + e.page + "/edits", `{"version":1,"cause":"` + e.other + `","blocks":[{"text":"x"}]}`},
		"a mention of someone":      {"/cowork/nodes/" + e.page + "/comments", `{"body":"[@Ann](person:` + userGRNOf("reader-sub").String() + `)"}`},
	} {
		rec := e.post(t, w[0], w[1])
		assert.Equal(t, http.StatusForbidden, rec.Code, "%s: %s", name, rec.Body)
	}
	for _, query := range []string{"", "?trashed=true", "?trashed=true&parent=" + e.page, "?parent=" + e.other} {
		assert.Equal(t, http.StatusForbidden, e.ask(t, "GET", e.f.path("/cowork/pages"+query)).Code, "the list %q", query)
	}
	assert.Empty(t, e.store.run.wrote)

	read := e.issueErrand(t, e.scout, e.errand, 1, org.ActionDocumentRead)
	for route, write := range errandWrites {
		rec := e.send(t, "POST", e.at(route, e.page), e.body(write, e.page), read, e.proving)
		assert.Equal(t, http.StatusForbidden, rec.Code, "%s with a token for reading", route)
	}
	assert.Empty(t, e.store.run.wrote)

	// A token for writing alone is told what it sent and no more.
	write := e.issueErrand(t, e.scout, e.errand, 1, org.ActionDocumentWrite)
	rec := e.send(t, "POST", e.f.path("/cowork/pages"), `{"parent":"`+e.page+`","title":"Notes"}`, write, e.proving)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Empty(t, decodeBody[apigen.CoworkPage](t, rec).Author)
}

// TestErrandReads_WhatIsUnderTheTaskIsReadWhereEveryReaderOfItReadsIt
// holds decision 14 as the routes keep to it.
func TestErrandReads_WhatIsUnderTheTaskIsReadWhereEveryReaderOfItReadsIt(t *testing.T) {
	e := newErrandFixture(t)
	open, narrow := e.beneath(t, "Open"), e.beneath(t, "Narrow")
	delete(e.store.run.beneath, narrow)
	list := func() []string {
		rec := e.ask(t, "GET", e.f.path("/cowork/pages?parent="+e.page))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var out []string
		for _, p := range decodeBody[apigen.CoworkPageList](t, rec).Pages {
			out = append(out, p.Id)
		}
		return out
	}
	assert.Equal(t, []string{open}, list())
	assert.ElementsMatch(t, []string{e.page, open}, e.store.run.kept, "a title in a list was read")
	assert.Equal(t, http.StatusOK, e.ask(t, "GET", e.at("/cowork/pages/{page}", open)).Code)
	refused := e.ask(t, "GET", e.at("/cowork/pages/{page}", narrow))
	assert.Equal(t, http.StatusForbidden, refused.Code)
	assert.Equal(t, problemDetail(t, e.ask(t, "GET", e.at("/cowork/pages/{page}", uuid.NewString()))), problemDetail(t, refused))

	// What a policy of the organization's own does to one reader shuts
	// the page for the run.
	reader := userGRNOf("reader-sub")
	e.policies.wrote, e.store.run.readers = true, []string{userGRNOf("member-sub").String(), reader.String()}
	e.f.allowed[permission{reader, org.ActionDocumentRead}] = true
	assert.Equal(t, []string{open}, list())
	hidden := docGRN(e.f.slug, open)
	e.f.probe = func(q policydecision.Question) bool { return q.Subject != reader || q.Resource != hidden }
	assert.Empty(t, list())
	assert.Equal(t, http.StatusForbidden, e.ask(t, "GET", e.at("/cowork/pages/{page}", open)).Code)
	assert.Equal(t, http.StatusOK, e.ask(t, "GET", e.at("/cowork/pages/{page}", e.page)).Code, "the task's own page")

	// Someone who does not read the task is no reader to compare.
	task := docGRN(e.f.slug, e.page)
	e.f.probe = func(q policydecision.Question) bool {
		return q.Subject != reader || q.Resource != hidden && q.Resource != task
	}
	assert.Equal(t, []string{open}, list())

	// Past what is asked at once, no page but the task's is read.
	e.f.probe = nil
	for i := range 1001 {
		e.store.run.readers = append(e.store.run.readers, userGRNOf("m"+strconv.Itoa(i)).String())
	}
	assert.Empty(t, list())
	assert.Equal(t, http.StatusOK, e.ask(t, "GET", e.at("/cowork/pages/{page}", e.page)).Code)

	e.policies.down = errorx.New(errorx.KindUnavailable, "down")
	assert.Equal(t, http.StatusServiceUnavailable, e.ask(t, "GET", e.at("/cowork/pages/{page}", open)).Code)
}

// TestErrandWrites_AreHeldToEveryPageTheRunRead holds the other half of
// decision 14.
func TestErrandWrites_AreHeldToEveryPageTheRunRead(t *testing.T) {
	e := newErrandFixture(t)
	read, reader := e.beneath(t, "Read"), userGRNOf("reader-sub")
	require.Equal(t, http.StatusOK, e.ask(t, "GET", e.at("/cowork/pages/{page}", read)).Code)
	comment := func() *httptest.ResponseRecorder {
		return e.post(t, "/cowork/nodes/"+e.page+"/comments", `{"body":"noted"}`)
	}
	e.store.run.more = 2
	require.Equal(t, http.StatusCreated, comment().Code, "it is asked again where the run read more")
	assert.True(t, e.store.run.wrote[0].Asked.Lets[read])
	e.store.run.more = 3
	later := comment()
	assert.Equal(t, http.StatusConflict, later.Code)
	assert.Zero(t, e.store.run.more)
	assert.NotEmpty(t, later.Header().Get("Retry-After"))
	assert.Contains(t, problemDetail(t, later), "try again in a few seconds")

	e.policies.wrote, e.store.run.readers = true, []string{reader.String()}
	hidden := docGRN(e.f.slug, read)
	e.f.probe = func(q policydecision.Question) bool { return q.Subject != reader || q.Resource != hidden }
	refused(t, comment(), http.StatusConflict, "cowork.errand_readers")

	wrote := len(e.store.run.wrote)
	e.policies.down = errorx.New(errorx.KindUnavailable, "down")
	assert.Equal(t, http.StatusServiceUnavailable, comment().Code, "a service that does not answer is no yes")
	assert.Len(t, e.store.run.wrote, wrote)
	e.policies.down = errorx.New(errorx.KindUnimplemented, "unknown method")
	assert.Equal(t, http.StatusNotImplemented, comment().Code, "nor is one of before that does not know the question")
	assert.Len(t, e.store.run.wrote, wrote)
	assert.Equal(t, cowork.ErrandWorking, e.store.errands[e.page].State, "and the owner is asked nothing for it")
	e.policies.down = errorx.New(errorx.KindUnavailable, "down")

	// The PC's next run is told by the same question.
	held := e.store.errands[e.page]
	take := func() *httptest.ResponseRecorder {
		held.State = cowork.ErrandWaiting
		return e.f.do(t, "POST", "/me/errands/"+e.errand+"/take", `{"pc":"desk-0123456789abcdef","key":"`+strings.Repeat("k", 43)+`"}`, e.f.member)
	}
	assert.Equal(t, http.StatusServiceUnavailable, take().Code)
	e.policies.down = nil
	require.Equal(t, http.StatusOK, take().Code)
	assert.Equal(t, map[string]bool{e.page: true, read: false}, e.store.takers[0].Asked.Lets)
	assert.Equal(t, "as it stands", e.store.takers[0].Asked.Stamp)
}

// TestErrandReads_ATitleThatIsNotAnsweredIsNotRead holds that a page
// left for the next page of a list is no page the run has read.
func TestErrandReads_ATitleThatIsNotAnsweredIsNotRead(t *testing.T) {
	e := newErrandFixture(t)
	all := []string{e.beneath(t, "One"), e.beneath(t, "Two"), e.beneath(t, "Three")}
	rec := e.ask(t, "GET", e.f.path("/cowork/pages?pageSize=2&parent="+e.page))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	list := decodeBody[apigen.CoworkPageList](t, rec)
	require.Len(t, list.Pages, 2)
	require.NotNil(t, list.NextPageToken, "control: there is one more")
	var told []string
	for _, p := range list.Pages {
		told = append(told, p.Id)
	}
	assert.Subset(t, all, told)
	assert.ElementsMatch(t, append(told, e.page), e.store.run.kept)
}

// TestErrandReads_TheReadersOfEveryPageAreAskedTogether holds how the
// policy service is asked: once for who reads the task's page and once
// for what they read, a bot with whom it answers to.
func TestErrandReads_TheReadersOfEveryPageAreAskedTogether(t *testing.T) {
	e := newErrandFixture(t)
	member, reader := userGRNOf("member-sub"), userGRNOf("reader-sub")
	hal := grn.New(orgGRNOf(e.f.slug).Identifier, "bot", "hal")
	e.f.allowed[permission{reader, org.ActionDocumentRead}] = true
	e.policies.wrote, e.store.run.readers = true, []string{member.String(), reader.String(), hal.String()}
	e.store.run.owners = map[string]string{hal.String(): reader.String()}
	var pages []string
	for _, title := range []string{"One", "Two", "Three"} {
		pages = append(pages, e.beneath(t, title))
	}
	for _, id := range pages {
		require.Equal(t, http.StatusOK, e.ask(t, "GET", e.at("/cowork/pages/{page}", id)).Code)
	}
	e.store.run.stamped = nil
	var asked []policydecision.Question
	e.f.probe = func(q policydecision.Question) bool {
		if q.Action == org.ActionDocumentRead && (q.Subject != member || q.Actor == hal) {
			asked = append(asked, q)
		}
		return true
	}
	before := e.f.batches.Load()
	require.Equal(t, http.StatusCreated, e.post(t, "/cowork/nodes/"+e.page+"/comments", `{"body":"noted"}`).Code)
	calls := e.f.batches.Load() - before
	require.NotEmpty(t, asked)
	assert.True(t, slices.ContainsFunc(asked, func(q policydecision.Question) bool { return q.Subject == reader && q.Actor == hal }))
	assert.False(t, slices.ContainsFunc(asked, func(q policydecision.Question) bool { return q.Subject == hal }))
	assert.ElementsMatch(t, append(slices.Clone(pages), e.page, e.page), e.store.run.stamped[len(e.store.run.stamped)-1])
	assert.Equal(t, "as it stands", e.store.run.wrote[len(e.store.run.wrote)-1].Asked.Stamp)

	for _, title := range []string{"Four", "Five", "Six"} {
		require.Equal(t, http.StatusOK, e.ask(t, "GET", e.at("/cowork/pages/{page}", e.beneath(t, title))).Code)
	}
	before = e.f.batches.Load()
	require.Equal(t, http.StatusCreated, e.post(t, "/cowork/nodes/"+e.page+"/comments", `{"body":"noted"}`).Code)
	assert.Equal(t, calls, e.f.batches.Load()-before, "more pages are no more calls")
}
