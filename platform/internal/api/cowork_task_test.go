package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// taskFake is what botCowork keeps beside its pages of their tasks. It
// moves them by the domain's own functions, as the database's store
// does, and shares nothing: it records what it was given.
type taskFake struct {
	moves     map[string][]document.Moved
	questions map[string][]document.Asked
	later     map[string]time.Time
	doneAt    map[string]time.Time
	errands   map[string]*document.Errand
	run       errandFake
	// owners are the owners of the bots a page may name, and outside who
	// it may not.
	owners  map[string]grn.GRN
	outside map[string]bool
	origins map[string]bool
	// stale is how many writes that share find who reaches the page
	// changed.
	stale  int
	drafts []document.TaskDraft
	given  []document.Given
	opened []string
	at     time.Time
	org    grn.GRN
}

func newTaskFake() taskFake {
	return taskFake{
		moves: map[string][]document.Moved{}, questions: map[string][]document.Asked{}, later: map[string]time.Time{}, doneAt: map[string]time.Time{}, errands: map[string]*document.Errand{},
		run: errandFake{beneath: map[string]bool{}}, owners: map[string]grn.GRN{}, outside: map[string]bool{}, origins: map[string]bool{}, at: noticeAt,
	}
}

func (s *botCowork) Reach(context.Context, grn.GRN, string) (string, error) { return "reach", nil }

func (s *botCowork) Names(_ context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		out[id] = "name of " + id
	}
	return out, nil
}

func (s *botCowork) Party(_ context.Context, _ grn.GRN, id string) (document.Party, bool, error) {
	g, err := grn.Parse(id)
	if err != nil || s.outside[id] {
		return document.Party{}, false, nil
	}
	p := document.Party{ID: g, Bot: g.ServiceType == registration.ServiceType}
	if p.Bot {
		p.Owner = userGRNOf("member-sub")
		if o, ok := s.owners[id]; ok {
			p.Owner = o
		}
	}
	return p, true, nil
}

func (s *botCowork) share(g document.Given) error {
	if len(g.Shares) > 0 && s.stale > 0 {
		s.stale--
		return document.ErrGrant
	}
	s.taskFake.given = append(s.taskFake.given, g)
	return nil
}

func (s *botCowork) record(n document.Node, w *document.TaskWrite) {
	if w == nil {
		return
	}
	s.at = s.at.Add(time.Minute)
	for i, q := range s.questions[n.ID] {
		if q.Open() && w.Was.Withdraws(w.Now, q.By) {
			s.questions[n.ID][i].WithdrawnAt = &s.at
		}
	}
	if w.Ask != nil {
		a := *w.Ask
		a.At, a.Page = s.at, n.ID
		s.questions[n.ID] = append(s.questions[n.ID], a)
	}
	m := w.Move
	m.ID, m.At, m.Status = fmt.Sprintf("m%d", len(s.moves[n.ID])+1), s.at, document.StatusOf(w.Now)
	s.moves[n.ID] = append(s.moves[n.ID], m)
	if delete(s.doneAt, n.ID); w.Now.Status == cowork.StatusDone {
		s.doneAt[n.ID] = s.at
	}
	s.nodes[n.ID] = n
}

func (s *botCowork) AssignPage(ctx context.Context, org grn.GRN, editor, id string, version int, patch map[string]json.RawMessage, g document.Given) (document.Node, error) {
	if err := document.CheckNamed(patch); err != nil {
		return document.Node{}, err
	}
	if err := s.share(g); err != nil {
		return document.Node{}, err
	}
	return s.SetProperties(ctx, org, editor, id, version, patch)
}

func (s *botCowork) ChangeLegacy(ctx context.Context, org grn.GRN, editor, id string, c document.LegacyChange) (document.Node, error) {
	return s.AssignPage(ctx, org, editor, id, c.Version, c.Patch, c.Given)
}

func (s *botCowork) MakeTask(_ context.Context, org grn.GRN, author string, d document.TaskDraft) (document.Node, error) {
	s.org = org
	if err := s.share(d.Page.Given); err != nil {
		return document.Node{}, err
	}
	n := document.Node{ID: fmt.Sprintf("00000000-0000-4000-8000-%012d", len(s.nodes)+1), Title: d.Page.Title, Kind: document.NodePage,
		Parent: d.Page.Parent, Body: *d.Page.Body, Properties: d.Page.Properties, Author: author, Editor: author, Version: 1, CreatedAt: s.at}
	n, w, err := n.Start(d)
	if err == nil && d.Ask != nil {
		n, err = n.Asking(w, "q1", *d.Ask)
	}
	if err != nil {
		return document.Node{}, err
	}
	s.drafts = append(s.drafts, d)
	s.record(n, w)
	return n, nil
}

func (s *botCowork) last(id string) document.Moved {
	if m := s.moves[id]; len(m) > 0 {
		return m[len(m)-1]
	}
	return document.Moved{ID: id}
}

func (s *botCowork) MoveTask(_ context.Context, _ grn.GRN, who, id string, step document.TaskStep) error {
	n, w, err := s.nodes[id].Step(who, s.last(id).ID, step)
	if err == nil && step.Ask != nil {
		n, err = n.Asking(w, fmt.Sprintf("q%d", len(s.questions[id])+1), *step.Ask)
	}
	if err != nil {
		return err
	}
	if err := s.share(step.Given); err != nil {
		return err
	}
	s.record(n, w)
	return nil
}

func (s *botCowork) ask(id, question string) (*document.Asked, error) {
	for i := range s.questions[id] {
		if s.questions[id][i].ID == question {
			return &s.questions[id][i], nil
		}
	}
	return nil, document.ErrUnknownQuestion
}

func (s *botCowork) AnswerQuestion(_ context.Context, _ grn.GRN, who, id, question string, button *int, words string) (*document.Asked, error) {
	q, err := s.ask(id, question)
	if err != nil {
		return nil, err
	}
	n, w, err := s.nodes[id].Answer(who, *q, s.questions[id], button, words)
	if err != nil {
		return q, err
	}
	q.Answer = &document.Answered{Button: button, Words: words, By: who, At: s.at}
	s.record(n, w)
	return nil, nil
}

func (s *botCowork) WithdrawQuestion(_ context.Context, _ grn.GRN, who, id, question string) (*document.Asked, error) {
	q, err := s.ask(id, question)
	if err != nil {
		return nil, err
	}
	n, w, err := s.nodes[id].Withdraw(who, *q)
	if err != nil {
		return q, err
	}
	if w != nil {
		q.WithdrawnAt = &s.at
		s.record(n, w)
	}
	return nil, nil
}

func (s *botCowork) DeferTask(_ context.Context, _ grn.GRN, _, id string, until time.Time) error {
	if delete(s.later, id); !until.IsZero() {
		s.later[id] = until
	}
	return nil
}

func (s *botCowork) Tasks(_ context.Context, org grn.GRN, _ string, ids []string) ([]document.TaskPage, error) {
	out := []document.TaskPage{}
	for _, id := range ids {
		s.logs.Lock()
		s.opened = append(s.opened, id)
		s.logs.Unlock()
		n, ok := s.nodes[id]
		if !ok || !document.TaskOf(n).Is() || n.TrashedAt != nil {
			continue
		}
		p := document.TaskPage{Org: org, Node: n, Task: document.TaskOf(n), Last: s.last(id), Questions: s.questions[id], Errand: s.errands[id]}
		if until, ok := s.later[id]; ok {
			p.Later = &until
		}
		if at, ok := s.doneAt[id]; ok {
			p.DoneAt = &at
		}
		out = append(out, p)
	}
	return out, nil
}

func (s *botCowork) Named(_ context.Context, q document.TaskQuery) ([]document.NamedTask, error) {
	if err := s.downIn[q.Org]; err != nil {
		return nil, err
	}
	out := []document.NamedTask{}
	for id, n := range s.nodes {
		t := document.TaskOf(n)
		at, done := s.doneAt[id]
		if !slices.Contains(document.InboxesOf(t), q.Who.String()) || done != q.Done ||
			!q.From.IsZero() && at.Before(q.From) || !q.To.IsZero() && !at.Before(q.To) || q.After.ID != "" && !at.Before(q.After.At) {
			continue
		}
		in := s.org
		if s.inOrg != nil {
			if in = s.inOrg[id]; in != q.Org {
				continue
			}
		}
		out = append(out, document.NamedTask{Org: in, Page: id, DoneAt: at})
	}
	slices.SortFunc(out, func(a, b document.NamedTask) int { return b.DoneAt.Compare(a.DoneAt) })
	if q.Max > 0 {
		out = out[:min(len(out), q.Max)]
	}
	return out, nil
}

func (s *botCowork) Moves(_ context.Context, _ grn.GRN, id, after string, max int) ([]document.Moved, error) {
	out := slices.Clone(s.moves[id])
	slices.Reverse(out)
	if i := slices.IndexFunc(out, func(m document.Moved) bool { return m.ID == after }); i >= 0 {
		out = out[i+1:]
	}
	return out[:min(len(out), max)], nil
}

func (s *botCowork) Questions(_ context.Context, _ grn.GRN, id string) ([]document.Asked, error) {
	return s.questions[id], nil
}

func (s *botCowork) HoldsOrigin(_ context.Context, _ grn.GRN, _ string, o cowork.Origin) (bool, error) {
	return s.origins[o.String()], nil
}

const askWhich = `"ask":{"text":"Which?","buttons":[{"label":"A","kind":"primary"},{"label":"B","kind":"default","note":"the old one"}]}`

func (f *registrationFixture) task(t *testing.T, method, path, body string, who *http.Cookie, status int) apigen.CoworkTask {
	t.Helper()
	rec := f.do(t, method, f.path(path), body, who)
	require.Equal(t, status, rec.Code, rec.Body.String())
	return decodeBody[apigen.CoworkTask](t, rec)
}

func refused(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	assert.Equal(t, status, rec.Code, rec.Body.String())
	p := decodeBody[apigen.Error](t, rec)
	require.NotNil(t, p.Reason, rec.Body.String())
	assert.Equal(t, code, *p.Reason)
}

// movesOf are the moves a task offers its reader.
func movesOf(t apigen.CoworkTask) string {
	out := make([]string, 0, len(t.Moves))
	for _, m := range t.Moves {
		out = append(out, string(m))
	}
	return strings.Join(out, " ")
}

// TestCoworkTask_FromItsGivingToItsEnd follows a task through every
// operation on one: made with a question, answered once, given on and
// finished (garam ADR-0377).
func TestCoworkTask_FromItsGivingToItsEnd(t *testing.T) {
	f, store, _, _ := newBotCoworkFixture(t)
	reader := userGRNOf("reader-sub").String()
	made := f.task(t, "POST", "/cowork/tasks", `{"title":"Ship","body":"one","due":"2026-12-24","assignee":"`+reader+`",`+askWhich+`}`, f.member, http.StatusCreated)
	assert.Equal(t, f.slug, made.Org)
	assert.NotEmpty(t, made.OrgName)
	assert.Equal(t, apigen.CoworkTaskStage("delivered"), made.Stage)
	assert.Equal(t, "2026-12-24", made.Due.Start)
	assert.Equal(t, 1, made.Questions)
	assert.Equal(t, "finish assign", movesOf(made))
	assert.Equal(t, apigen.CoworkTaskPerson{Id: reader, Name: "name of " + reader}, made.Assignee)
	assert.Equal(t, []document.ShareDraft{
		{Recipient: userGRNOf("member-sub").String(), Role: document.RoleManage}, {Recipient: reader, Role: document.RoleEdit},
	}, store.drafts[0].Listed, "one under no page is reached by its maker and its assignee alone")
	assert.Empty(t, store.given[0].Shares)

	path := "/cowork/pages/" + made.Page
	theirs := f.task(t, "GET", path+"/task", "", f.reader, http.StatusOK)
	assert.Equal(t, apigen.CoworkTaskStage("yours"), theirs.Stage)
	assert.Equal(t, "take wait ask return finish assign", movesOf(theirs))

	rec := f.do(t, "GET", f.path(path+"/questions"), "", f.reader)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	asked := decodeBody[apigen.CoworkQuestionList](t, rec).Questions
	require.Len(t, asked, 1)
	assert.True(t, asked[0].Yours)
	assert.Equal(t, "the old one", *asked[0].Buttons[1].Note)

	answer := f.path(path + "/questions/q1/answer")
	refused(t, f.do(t, "POST", answer, `{}`, f.reader), http.StatusBadRequest, "cowork.answer")
	refused(t, f.do(t, "POST", answer, `{"button":1,"words":"x"}`, f.reader), http.StatusBadRequest, "cowork.answer")
	refused(t, f.do(t, "POST", answer, `{"button":1}`, f.member), http.StatusForbidden, "cowork.task_party")
	refused(t, f.do(t, "POST", f.path(path+"/questions/other/answer"), `{"button":1}`, f.reader), http.StatusNotFound, "cowork.unknown_question")
	rec = f.do(t, "POST", answer, `{"button":1}`, f.reader)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	after := decodeBody[apigen.CoworkTask](t, rec)
	assert.Equal(t, apigen.CoworkStatus("review"), after.Status)
	assert.Equal(t, "B", *after.Answered.Answer.Label)
	assert.Zero(t, after.Questions)

	rec = f.do(t, "POST", answer, `{"words":"no, A"}`, f.reader)
	assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))
	refused(t, rec, http.StatusConflict, "cowork.answered")
	stands := decodeBody[apigen.CoworkQuestionConflict](t, rec).Question
	require.NotNil(t, stands)
	assert.Equal(t, "B", *stands.Answer.Label, "the one refused reads the answer that stands")
	assert.False(t, stands.Yours)

	over := f.task(t, "GET", path+"/task", "", f.member, http.StatusOK).Last.Id
	move := func(body string) *httptest.ResponseRecorder {
		return f.do(t, "POST", f.path(path+"/task/moves"), body, f.member)
	}
	refused(t, move(`{"move":"finish","over":"m1"}`), http.StatusConflict, "cowork.task_moved")
	refused(t, move(`{"move":"take","over":"`+over+`"}`), http.StatusForbidden, "cowork.task_party")
	refused(t, move(`{"move":"reopen","over":"`+over+`"}`), http.StatusBadRequest, "cowork.task_move")
	rec = move(`{"move":"finish","over":"` + over + `"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotNil(t, decodeBody[apigen.CoworkTask](t, rec).DoneAt)

	first := f.do(t, "GET", f.path(path+"/task/moves?pageSize=2"), "", f.member)
	require.Equal(t, http.StatusOK, first.Code, first.Body.String())
	page := decodeBody[apigen.CoworkTaskMoveList](t, first)
	require.Len(t, page.Moves, 2)
	assert.Equal(t, []apigen.CoworkTaskMoveMove{"finish", "answer"}, []apigen.CoworkTaskMoveMove{page.Moves[0].Move, page.Moves[1].Move})
	rest := decodeBody[apigen.CoworkTaskMoveList](t, f.do(t, "GET", f.path(path+"/task/moves?pageSize=2&pageToken="+*page.NextPageToken), "", f.member))
	require.Len(t, rest.Moves, 1)
	assert.Equal(t, reader, rest.Moves[0].To.Id)
	assert.Nil(t, rest.NextPageToken)
	assert.Empty(t, f.store.mail, "nobody is mailed of it")
}

func TestCoworkTask_AQuestionIsTakenBackByWhoeverAskedAndThenTakesNoAnswer(t *testing.T) {
	f, _, _, _ := newBotCoworkFixture(t)
	reader := userGRNOf("reader-sub").String()
	made := f.task(t, "POST", "/cowork/tasks", `{"title":"Ship","assignee":"`+reader+`",`+askWhich+`}`, f.member, http.StatusCreated)
	path := f.path("/cowork/pages/" + made.Page + "/questions/q1")
	refused(t, f.do(t, "POST", path+"/withdraw", "", f.reader), http.StatusForbidden, "cowork.task_party")
	for range 2 {
		rec := f.do(t, "POST", path+"/withdraw", "", f.member)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Zero(t, decodeBody[apigen.CoworkTask](t, rec).Questions)
	}
	rec := f.do(t, "POST", path+"/answer", `{"button":0}`, f.reader)
	refused(t, rec, http.StatusConflict, "cowork.question_withdrawn")
	assert.NotNil(t, decodeBody[apigen.CoworkQuestionConflict](t, rec).Question.WithdrawnAt)
}

func TestCoworkTask_APageNobodyIsAssignedToIsNone(t *testing.T) {
	f, store, _, _ := newBotCoworkFixture(t)
	store.nodes[liveID] = document.Node{ID: liveID, Title: "Plan", Kind: document.NodePage, Version: 1}
	refused(t, f.do(t, "GET", f.path("/cowork/pages/"+liveID+"/task"), "", f.member), http.StatusBadRequest, "cowork.task")
	rec := f.do(t, "GET", f.path("/cowork/pages/"+liveID+"/questions"), "", f.member)
	assert.JSONEq(t, `{"questions":[]}`, rec.Body.String())
	rec = f.do(t, "GET", f.path("/cowork/pages/"+liveID+"/task/moves"), "", f.member)
	assert.JSONEq(t, `{"moves":[]}`, rec.Body.String())
}

// TestCoworkTask_WhoeverMayNotOpenThePageIsGivenItAlone holds the
// sharing a task brings: the assignee edits that page alone, a bot's
// owner with it, someone asked reads it, and a caller who may not share
// it is refused before anything is written.
func TestCoworkTask_WhoeverMayNotOpenThePageIsGivenItAlone(t *testing.T) {
	member, reader := userGRNOf("member-sub"), userGRNOf("reader-sub")
	edit := func(who ...string) (out []document.ShareDraft) {
		for _, w := range who {
			out = append(out, document.ShareDraft{Recipient: w, Role: document.RoleEdit, PageOnly: true})
		}
		return out
	}
	setup := func(t *testing.T, manages bool) (*registrationFixture, *botCowork, string) {
		f, store, bot, _ := newBotCoworkFixture(t)
		store.nodes[liveID] = document.Node{ID: liveID, Title: "Plan", Kind: document.NodePage, Version: 1}
		store.owners[bot.Grn] = reader
		f.allowed[permission{member, org.ActionDocumentManage}] = manages
		return f, store, bot.Grn
	}
	shut := func(f *registrationFixture, who ...grn.GRN) {
		f.probe = func(q policydecision.Question) bool {
			return !slices.Contains(who, q.Subject) && f.allowed[permission{q.Subject, q.Action}]
		}
	}
	for name, via := range map[string]struct{ method, path, body string }{
		"a new task":      {"POST", "/cowork/tasks", `{"title":"Ship","parent":"` + liveID + `","assignee":"%s"}`},
		"a move":          {"POST", "/cowork/pages/" + liveID + "/task/moves", `{"move":"assign","over":"` + liveID + `","to":"%s"}`},
		"the properties":  {"PATCH", "/cowork/pages/" + liveID + "/properties", `{"version":1,"properties":{"assignee":"%s"}}`},
		"a page made so":  {"POST", "/cowork/pages", `{"title":"Ship","parent":"` + liveID + `","properties":{"assignee":"%s"}}`},
		"a node made so":  {"POST", "/cowork/nodes", `{"name":"Ship","type":"todo","todo":{"assignee":"%s"}}`},
		"a node's fields": {"PATCH", "/cowork/nodes/" + liveID, `{"version":1,"todo":{"assignee":"%s"}}`},
	} {
		t.Run(name, func(t *testing.T) {
			f, store, bot := setup(t, true)
			shut(f, reader)
			rec := f.do(t, via.method, f.path(via.path), fmt.Sprintf(via.body, reader), f.member)
			require.Less(t, rec.Code, 300, rec.Body.String())
			assert.Equal(t, edit(reader.String()), store.given[len(store.given)-1].Shares)

			f, store, bot = setup(t, true)
			botGRN := mustGRN(t, bot)
			shut(f, reader, botGRN)
			store.stale = 1
			rec = f.do(t, via.method, f.path(via.path), fmt.Sprintf(via.body, bot), f.member)
			require.Less(t, rec.Code, 300, rec.Body.String())
			assert.Equal(t, edit(bot, reader.String()), store.given[len(store.given)-1].Shares, "a bot is given it with its owner, and asked about again where that changed")
			assert.Equal(t, "reach", store.given[len(store.given)-1].Reach)

			f, store, bot = setup(t, true)
			store.owners[bot] = grn.GRN{}
			shut(f, mustGRN(t, bot))
			rec = f.do(t, via.method, f.path(via.path), fmt.Sprintf(via.body, bot), f.member)
			require.Less(t, rec.Code, 300, rec.Body.String())
			assert.Equal(t, edit(bot), store.given[len(store.given)-1].Shares, "a bot the organization runs is given it alone")

			f, store, _ = setup(t, true)
			rec = f.do(t, via.method, f.path(via.path), fmt.Sprintf(via.body, reader), f.member)
			require.Less(t, rec.Code, 300, rec.Body.String())
			assert.Empty(t, store.given[len(store.given)-1].Shares, "control: whoever may write it is given nothing")

			f, store, _ = setup(t, false)
			shut(f, reader)
			before := len(store.nodes)
			refused(t, f.do(t, via.method, f.path(via.path), fmt.Sprintf(via.body, reader), f.member), http.StatusForbidden, "cowork.task_unshared")
			assert.Empty(t, store.given)
			assert.Len(t, store.nodes, before)

			f, store, _ = setup(t, true)
			store.outside[reader.String()] = true
			refused(t, f.do(t, via.method, f.path(via.path), fmt.Sprintf(via.body, reader), f.member), http.StatusBadRequest, "cowork.task_org")
			assert.Empty(t, store.given)
		})
	}
	t.Run("someone asked", func(t *testing.T) {
		f, store, _ := setup(t, true)
		made := f.task(t, "POST", "/cowork/tasks", `{"title":"Mine","parent":"`+liveID+`"}`, f.member, http.StatusCreated)
		shut(f, reader)
		body := `{"move":"ask","over":"m1","to":"` + reader.String() + `",` + askWhich + `}`
		path := f.path("/cowork/pages/" + made.Page + "/task/moves")
		refused(t, f.do(t, "POST", path, strings.Replace(body, "m1", "m0", 1), f.member), http.StatusConflict, "cowork.task_moved")
		rec := f.do(t, "POST", path, body, f.member)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Equal(t, []document.ShareDraft{{Recipient: reader.String(), Role: document.RoleView, PageOnly: true}}, store.given[len(store.given)-1].Shares)
	})
}

// TestCoworkTask_WhatGivesItBackGivesItsPageToo holds that a revert and
// a take-back give a page to the assignee they set as any other write
// does: to who may share it, and with a bot's token for messages.
func TestCoworkTask_WhatGivesItBackGivesItsPageToo(t *testing.T) {
	owner, reader := userGRNOf("member-sub"), userGRNOf("reader-sub")
	for name, via := range map[string]struct{ path, body string }{
		"a revert":    {"/revert", `{"version":1}`},
		"a take-back": {"/take-back", `{"principal":"` + owner.String() + `","since":1}`},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDelegatedRead(t, deskSession{})
			store := newBotCowork()
			d.f.server.WithCowork(store)
			store.nodes[liveID] = document.Node{ID: liveID, Title: "Plan", Kind: document.NodePage, Version: 2}
			store.back = map[string]string{liveID: reader.String()}
			for _, who := range []grn.GRN{owner, d.bot} {
				for _, may := range []string{org.ActionDocumentRead, org.ActionDocumentWrite, org.ActionDocumentManage} {
					d.f.allowed[permission{who, may}] = true
				}
			}
			d.f.probe = nil
			path := d.f.path("/cowork/pages/" + liveID + via.path)
			last := func() document.GivenBack { return store.grants[len(store.grants)-1].Tasks[liveID] }

			rec := d.f.do(t, "POST", path, via.body, d.f.member)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			assert.Equal(t, document.GivenBack{To: reader.String(), Given: document.Given{Reach: "reach", Shares: []document.ShareDraft{
				{Recipient: reader.String(), Role: document.RoleEdit, PageOnly: true},
			}}}, last())

			d.f.allowed[permission{owner, org.ActionDocumentManage}] = false
			refused(t, d.f.do(t, "POST", path, via.body, d.f.member), http.StatusForbidden, "cowork.task_unshared")
			d.f.allowed[permission{reader, org.ActionDocumentWrite}] = true
			rec = d.f.do(t, "POST", path, via.body, d.f.member)
			require.Equal(t, http.StatusOK, rec.Code, "control: one who may write it is given nothing: "+rec.Body.String())
			assert.Empty(t, last().Given.Shares)

			send := func(scope ...string) *httptest.ResponseRecorder {
				return d.send(t, "POST", path, via.body, d.issueFor(t, d.bot, scope...), d.proving)
			}
			refused(t, send(org.ActionDocumentWrite), http.StatusForbidden, "insufficient_scope")
			rec = send(org.ActionDocumentWrite, message.ActionSend)
			assert.Equal(t, http.StatusOK, rec.Code, "control: "+rec.Body.String())

			// No scope names the share: it is asked of the owner and
			// the bot both.
			d.f.allowed[permission{reader, org.ActionDocumentWrite}] = false
			d.f.allowed[permission{owner, org.ActionDocumentManage}] = true
			var manage []policydecision.Question
			d.f.probe = func(q policydecision.Question) bool {
				if q.Action == org.ActionDocumentManage {
					manage = append(manage, q)
				}
				return d.f.allowed[permission{q.Subject, q.Action}]
			}
			rec = send(org.ActionDocumentWrite, message.ActionSend)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Len(t, manage, 1)
			assert.Equal(t, owner, manage[0].Subject)
			assert.Equal(t, d.bot, manage[0].Actor)
		})
	}
}

// TestCoworkTask_AnOriginNobodyMayReadAndOneThatIsNotThereAreOneAnswer
// holds that a task's origin tells nothing: the two answers are the
// same, byte for byte.
func TestCoworkTask_AnOriginNobodyMayReadAndOneThatIsNotThereAreOneAnswer(t *testing.T) {
	const secret, missing = "00000000-0000-4000-8000-00000000beef", "00000000-0000-4000-8000-00000000dead"
	f, store, _, _ := newBotCoworkFixture(t)
	for _, id := range []string{liveID, secret} {
		store.nodes[id] = document.Node{ID: id, Title: "Plan", Kind: document.NodePage, Version: 1}
	}
	store.origins["room/"+secret+"/said"], store.origins["room/"+liveID+"/said"], store.origins["chat/said"] = true, true, true
	f.probe = readsAllBut(f, secret)
	from := func(origin string) *httptest.ResponseRecorder {
		return f.do(t, "POST", f.path("/cowork/tasks"), `{"title":"Ship","origin":"`+origin+`"}`, f.member)
	}
	want := from("page/" + missing)
	refused(t, want, http.StatusNotFound, "cowork.origin")
	for _, origin := range []string{"page/" + secret, "page/" + secret + "/1:2", "room/" + secret + "/said", "comment/" + secret + "/said",
		"room/" + liveID + "/other", "page/" + liveID + "/9:9", "chat/other", "mail/other", "org-mail/other", "page/not-an-id"} {
		rec := from(origin)
		assert.Equal(t, want.Code, rec.Code, origin)
		assert.Equal(t, want.Body.String(), rec.Body.String(), origin)
	}
	assert.Equal(t, http.StatusBadRequest, from("elsewhere/x").Code)
	for _, origin := range []string{"page/" + liveID, "room/" + liveID + "/said", "chat/said"} {
		rec := from(origin)
		require.Equal(t, http.StatusCreated, rec.Code, origin+": "+rec.Body.String())
		assert.Equal(t, origin, *decodeBody[apigen.CoworkTask](t, rec).Origin)
	}
}

// TestCoworkTask_ItsServersValuesAreNobodysToWrite holds that the values
// a task's moves write are refused in every write a page has, whoever
// manages it.
func TestCoworkTask_ItsServersValuesAreNobodysToWrite(t *testing.T) {
	f, store, _, _ := newBotCoworkFixture(t)
	member := userGRNOf("member-sub")
	f.allowed[permission{member, org.ActionDocumentManage}] = true
	store.nodes[liveID] = document.Node{ID: liveID, Title: "Plan", Kind: document.NodePage, Version: 1}
	path := f.path("/cowork/pages/" + liveID)
	for _, id := range []string{"next", "requested_by", "origin"} {
		value := `{"` + id + `":"` + member.String() + `"}`
		refused(t, f.do(t, "PATCH", path+"/properties", `{"version":1,"properties":`+value+`}`, f.member), http.StatusBadRequest, "cowork.server_property")
		refused(t, f.do(t, "PATCH", path+"/properties", `{"version":1,"properties":{"`+id+`":null}}`, f.member), http.StatusBadRequest, "cowork.server_property")
		refused(t, f.do(t, "POST", path+"/edits", `{"version":1,"blocks":[{"text":"x"}],"properties":`+value+`}`, f.member), http.StatusBadRequest, "cowork.server_property")
	}
	assert.Equal(t, 1, store.nodes[liveID].Version)
	rec := f.do(t, "PATCH", path+"/properties", `{"version":1,"properties":{"due":{"start":"2026-12-24"}}}`, f.member)
	assert.Equal(t, http.StatusOK, rec.Code, "control: "+rec.Body.String())
}

// TestListCoworkPageTasks_LeavesOutWhatTheReaderMayNotRead holds that a
// body's line tells nothing of a task its reader may not open, and that
// such a task is not opened for the answer.
func TestListCoworkPageTasks_LeavesOutWhatTheReaderMayNotRead(t *testing.T) {
	f, store, _, _ := newBotCoworkFixture(t)
	secret := f.task(t, "POST", "/cowork/tasks", `{"title":"Hidden budget"}`, f.member, http.StatusCreated).Page
	open := f.task(t, "POST", "/cowork/tasks", `{"title":"Ship"}`, f.member, http.StatusCreated).Page
	plain := "00000000-0000-4000-8000-00000000cafe"
	store.nodes[plain] = document.Node{ID: plain, Title: "No task", Kind: document.NodePage}
	store.nodes[liveID] = document.Node{ID: liveID, Kind: document.NodePage,
		Body: "[](node:" + secret + ")\n[x](node:" + plain + ")\n[](node:" + open + ")\n[](node:" + open + ")\n"}
	f.probe = readsAllBut(f, secret)
	store.opened = nil
	rec := f.do(t, "GET", f.path("/cowork/pages/"+liveID+"/tasks"), "", f.reader)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "Hidden")
	tasks := decodeBody[apigen.CoworkPageTasks](t, rec).Tasks
	require.Len(t, tasks, 1)
	assert.Equal(t, open, tasks[0].Page)
	assert.NotContains(t, store.opened, secret)

	store.nodes[liveID] = document.Node{ID: liveID, Kind: document.NodePage, Body: "none\n"}
	assert.JSONEq(t, `{"tasks":[]}`, f.do(t, "GET", f.path("/cowork/pages/"+liveID+"/tasks"), "", f.reader).Body.String())
}

// TestListMyCoworkTasks_AnswersTheInboxInItsOrderAndCountsAllOfIt holds
// the list of open tasks: its order, its pages, its counts, and that a
// task whose page the caller may not read is in none of them.
func TestListMyCoworkTasks_AnswersTheInboxInItsOrderAndCountsAllOfIt(t *testing.T) {
	f, store, _, _ := newBotCoworkFixture(t)
	reader := userGRNOf("reader-sub").String()
	give := func(title, to string) string {
		return f.task(t, "POST", "/cowork/tasks", `{"title":"`+title+`","assignee":"`+to+`"}`, f.member, http.StatusCreated).Page
	}
	move := func(page, kind string, who *http.Cookie) {
		f.task(t, "POST", "/cowork/pages/"+page+"/task/moves", `{"move":"`+kind+`","over":"`+store.last(page).ID+`"}`, who, http.StatusOK)
	}
	old, hidden, taken, put, done, late := give("Old", reader), give("Hidden budget", reader), give("Taken", reader), give("Put off", reader), give("Done", reader), give("Late", reader)
	own := f.task(t, "POST", "/cowork/tasks", `{"title":"Own"}`, f.reader, http.StatusCreated).Page
	move(taken, "take", f.reader)
	move(done, "finish", f.reader)
	f.probe = readsAllBut(f, hidden)
	later := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	deferred := f.task(t, "PUT", "/cowork/pages/"+put+"/task/later", `{"until":"`+later+`"}`, f.reader, http.StatusOK)
	assert.NotNil(t, deferred.Later)
	refused(t, f.do(t, "PUT", f.path("/cowork/pages/"+put+"/task/later"), `{}`, f.reader), http.StatusBadRequest, "cowork.task_later")

	list := func(query string, who *http.Cookie) apigen.CoworkTaskList {
		rec := f.do(t, "GET", "/me/cowork/tasks"+query, "", who)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "Hidden")
		return decodeBody[apigen.CoworkTaskList](t, rec)
	}
	pages := func(l apigen.CoworkTaskList) (out []string) {
		for _, task := range l.Tasks {
			out = append(out, task.Page)
		}
		return out
	}
	all := list("", f.reader)
	assert.Equal(t, []string{own, late, put, old, taken}, pages(all))
	assert.Equal(t, apigen.CoworkTaskCounts{Yours: 2, Doing: 1, Done: 1}, all.Counts, "one put off and one's own are listed and not counted")

	first := list("?pageSize=2", f.reader)
	assert.Equal(t, []string{own, late}, pages(first))
	assert.Equal(t, all.Counts, first.Counts)
	second := list("?pageSize=2&pageToken="+*first.NextPageToken, f.reader)
	assert.Equal(t, []string{put, old}, pages(second))
	last := list("?pageSize=2&pageToken="+*second.NextPageToken, f.reader)
	assert.Equal(t, []string{taken}, pages(last))
	assert.Nil(t, last.NextPageToken)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "GET", "/me/cowork/tasks?pageToken=WyJ4IiwieSJd", "", f.reader).Code)

	rec := f.do(t, "DELETE", f.path("/cowork/pages/"+put+"/task/later"), "", f.reader)
	require.Equal(t, http.StatusNoContent, rec.Code)
	assert.Equal(t, 3, list("", f.reader).Counts.Yours)

	asked := f.do(t, "GET", "/me/cowork/tasks/done", "", f.reader)
	require.Equal(t, http.StatusOK, asked.Code, asked.Body.String())
	ended := decodeBody[apigen.CoworkTaskList](t, asked)
	assert.Equal(t, []string{done}, pages(ended))
	assert.Equal(t, apigen.CoworkTaskCounts{Done: 1}, ended.Counts)
	past := f.do(t, "GET", "/me/cowork/tasks/done?to=2020-01-01T00:00:00Z", "", f.reader)
	assert.JSONEq(t, `{"tasks":[],"counts":{"yours":0,"delivered":0,"doing":0,"waiting":0,"done":0},"orgs":[{"org":"`+f.slug+`","name":"acme","state":"read"}]}`, past.Body.String())
	assert.Equal(t, http.StatusBadRequest, f.do(t, "GET", "/me/cowork/tasks/done?from=2026-01-02T00:00:00Z&to=2026-01-01T00:00:00Z", "", f.reader).Code)
}

// TestListMyCoworkNotices_LeavesOutAPageWhoseTurnIsTheCallers holds that
// one thing is told once: a page among the caller's tasks to do is not
// among the notices, and a comment on it is.
func TestListMyCoworkNotices_LeavesOutAPageWhoseTurnIsTheCallers(t *testing.T) {
	f, store, bot, _ := newBotCoworkFixture(t)
	acme := tellAll(f, store, bot.Grn)
	mine := f.task(t, "POST", "/cowork/tasks", `{"title":"Ship","assignee":"`+userGRNOf("reader-sub").String()+`"}`, f.member, http.StatusCreated)
	store.notices = append([]document.Notice{
		{ID: "n6", Page: mine.Page, Comment: noticeSaid, Title: "Ship", Org: acme, By: bot.Grn, Kind: document.NoticeReplied, At: noticeAt.Add(6 * time.Hour)},
		{ID: "n5", Page: mine.Page, Title: "Ship", Org: acme, By: bot.Grn, Kind: document.NoticeAssigned, At: noticeAt.Add(5 * time.Hour)},
	}, store.notices...)
	ids := func(who *http.Cookie) (out []string) {
		rec := f.do(t, "GET", "/me/cowork/notices", "", who)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		l := decodeBody[apigen.CoworkNoticeList](t, rec)
		for _, n := range l.Notices {
			out = append(out, n.Id)
		}
		assert.Equal(t, len(out)-1, l.Unread, "and is not counted")
		return out
	}
	assert.Equal(t, []string{"n6", "n4", "n3", "n2", "n1"}, ids(f.reader))
	assert.Equal(t, []string{"n6", "n5", "n4", "n3", "n2", "n1"}, ids(f.member), "control: it is not this one's turn")
}

// TestListMyCoworkNotices_CountsTheLatestUnreadOnly holds that a list
// asks about no more than the latest of what is unread, however much of
// it there is.
func TestListMyCoworkNotices_CountsTheLatestUnreadOnly(t *testing.T) {
	f, store, bot, _ := newBotCoworkFixture(t)
	acme := tellAll(f, store, bot.Grn)
	store.notices = nil
	unread := func(n int) int {
		for i := len(store.notices); i < n; i++ {
			store.notices = append(store.notices, document.Notice{
				ID: fmt.Sprintf("u%d", i), Page: liveID, Comment: noticeSaid, Title: "Plan", Org: acme, By: bot.Grn,
				Kind: document.NoticeReplied, At: noticeAt.Add(-time.Duration(i) * time.Minute),
			})
		}
		rec := f.do(t, "GET", "/me/cowork/notices?pageSize=1", "", f.member)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeBody[apigen.CoworkNoticeList](t, rec).Unread
	}
	assert.Equal(t, 199, unread(199), "control")
	assert.Equal(t, 200, unread(450))
}

// TestListBotCoworkTasks_AreTheBotsAndItsOwnersToRead holds whose a
// bot's Inbox is, and that a task it only answers for is not in it.
func TestListBotCoworkTasks_AreTheBotsAndItsOwnersToRead(t *testing.T) {
	f, store, bot, token := newBotCoworkFixture(t)
	give := func(title string) string {
		return f.task(t, "POST", "/cowork/tasks", `{"title":"`+title+`","assignee":"`+bot.Grn+`"}`, f.reader, http.StatusCreated).Page
	}
	open, hidden := give("Ship"), give("Hidden budget")
	answers := f.task(t, "POST", "/cowork/tasks", `{"title":"Answers for"}`, f.reader, http.StatusCreated).Page
	raw, _ := json.Marshal(bot.Grn)
	store.nodes[answers].Properties["accountable"] = raw
	f.probe = readsAllBut(f, hidden)
	path := f.botPath(bot, "/cowork/tasks")
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"the bot": f.bearerDo(t, "GET", path, "", token), "its owner": f.do(t, "GET", path, "", f.member),
	} {
		require.Equal(t, http.StatusOK, rec.Code, name+": "+rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "Hidden", name)
		l := decodeBody[apigen.CoworkTaskList](t, rec)
		require.Len(t, l.Tasks, 1, name)
		assert.Equal(t, open, l.Tasks[0].Page, name)
		assert.Equal(t, apigen.CoworkTaskStage("yours"), l.Tasks[0].Stage, "%s reads it as it stands for the bot", name)
		assert.Equal(t, 1, l.Counts.Yours, name)
	}
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", path, "", f.reader).Code)
	assert.JSONEq(t, `{"tasks":[],"counts":{"yours":0,"delivered":0,"doing":0,"waiting":0,"done":0}}`, f.bearerDo(t, "GET", path+"?done=true", "", token).Body.String())

	done := give("Done")
	f.task(t, "POST", "/cowork/pages/"+done+"/task/moves", `{"move":"finish","over":"`+store.last(done).ID+`"}`, f.reader, http.StatusOK)
	store.opened = nil
	l := decodeBody[apigen.CoworkTaskList](t, f.bearerDo(t, "GET", path, "", token))
	assert.Equal(t, 1, l.Counts.Done)
	assert.NotContains(t, store.opened, done, "a done task is counted beside the open ones and not opened")
	l = decodeBody[apigen.CoworkTaskList](t, f.bearerDo(t, "GET", path+"?done=true", "", token))
	require.Len(t, l.Tasks, 1, "control: it is on the list of the done ones")
	assert.Empty(t, f.store.mail, "no bot is mailed of a task given to it")
}

// TestCoworkTask_ABotsTokenActsForItselfAlone holds what a bot does
// with a delegated token: it gives a task to another only with a token
// for messages too, for its owner only where the token names one, and it
// never answers what its owner was asked.
func TestCoworkTask_ABotsTokenActsForItselfAlone(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	store := newBotCowork()
	d.f.server.WithCowork(store)
	owner := userGRNOf("member-sub")
	for _, who := range []grn.GRN{owner, d.bot} {
		d.f.allowed[permission{who, org.ActionDocumentRead}], d.f.allowed[permission{who, org.ActionDocumentWrite}] = true, true
	}
	send := func(method, path, body string, scope ...string) *httptest.ResponseRecorder {
		return d.send(t, method, d.f.path(path), body, d.issueFor(t, d.bot, scope...), d.proving)
	}
	toOwner := `{"title":"Ask","assignee":"` + owner.String() + `","forOwner":true,` + askWhich + `}`
	refused(t, send("POST", "/cowork/tasks", toOwner, org.ActionDocumentWrite), http.StatusForbidden, "insufficient_scope")
	rec := send("POST", "/cowork/tasks", `{"title":"Mine"}`, org.ActionDocumentWrite)
	require.Equal(t, http.StatusCreated, rec.Code, "a task of its own takes no more than the write: "+rec.Body.String())
	assert.Equal(t, []document.ShareDraft{
		{Recipient: owner.String(), Role: document.RoleManage}, {Recipient: d.bot.String(), Role: document.RoleEdit},
	}, store.drafts[0].Listed, "its owner manages it, since a bot manages nothing")

	rec = send("POST", "/cowork/tasks", toOwner, org.ActionDocumentWrite, message.ActionSend)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	made := decodeBody[apigen.CoworkTask](t, rec)
	assert.Equal(t, owner.String(), made.RequestedBy.Id)
	assert.Equal(t, d.bot.String(), store.nodes[made.Page].Author)
	refused(t, d.f.do(t, "POST", d.f.path("/cowork/tasks"), `{"title":"x","forOwner":true}`, d.f.member), http.StatusBadRequest, "cowork.for_owner")

	answer := "/cowork/pages/" + made.Page + "/questions/q1/answer"
	refused(t, send("POST", answer, `{"button":0}`, org.ActionDocumentRead), http.StatusForbidden, "cowork.task_party")
	rec = d.f.do(t, "POST", d.f.path(answer), `{"button":0}`, d.f.member)
	assert.Equal(t, http.StatusOK, rec.Code, "control: the owner answers: "+rec.Body.String())
}

// TestCoworkQuestions_AreTextForABotAndAnExportAndNothingForThePublic
// holds what each reader is given of a question.
func TestCoworkQuestions_AreTextForABotAndAnExportAndNothingForThePublic(t *testing.T) {
	f, store, _, token := newBotCoworkFixture(t)
	made := f.task(t, "POST", "/cowork/tasks", `{"title":"Ship","body":"one",`+strings.Replace(askWhich, "Which?", "Which one?", 1)+`,"assignee":"`+userGRNOf("reader-sub").String()+`"}`, f.member, http.StatusCreated)
	const line, asked = "one\n\n[](question:q1)\n", "Which one?"
	path := f.path("/cowork/pages/" + made.Page)
	person := decodeBody[apigen.CoworkPage](t, f.do(t, "GET", path, "", f.member))
	assert.Equal(t, line, *person.Body, "a person's client draws it")
	bot := decodeBody[apigen.CoworkPage](t, f.bearerDo(t, "GET", path, "", token))
	assert.True(t, strings.HasPrefix(*bot.Body, line))
	assert.Contains(t, *bot.Body, asked)
	assert.Contains(t, *bot.Body, "> - B: the old one")

	back, _ := json.Marshal(map[string]any{"version": 1, "body": *bot.Body})
	require.Equal(t, http.StatusOK, f.bearerDo(t, "PATCH", path, string(back), token).Code)
	assert.Equal(t, line, store.nodes[made.Page].Body, "a bot that writes back what it read keeps none of it in the page")

	for _, format := range []string{"markdown", "html"} {
		rec := f.do(t, "GET", f.path("/cowork/nodes/"+made.Page+"/export?format="+format), "", f.member)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), asked, format)
	}

	rec := f.do(t, "GET", "/v1/published/"+made.Page, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "<p>one</p>\n", decodeBody[apigen.CoworkPublishedPage](t, rec).Html, "not the empty line it would be drawn as")
}

// Published answers a page whose link is its ID.
func (s *botCowork) Published(_ context.Context, link string) (document.PublishedPage, error) {
	return document.PublishedPage{Name: s.nodes[link].Title, Body: s.nodes[link].Body}, nil
}
