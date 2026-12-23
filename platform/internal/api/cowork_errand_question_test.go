package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// askedOwner is a question a run asked and what the policy service had
// answered of the page it is about.
type askedOwner struct {
	q       document.ErrandQuestion
	readers *document.ErrandAsked
}

func (u underErrand) AskOwner(_ context.Context, _ grn.GRN, q document.ErrandQuestion, readers *document.ErrandAsked) error {
	if err := u.hold(u.w.Word.Bot); err != nil {
		return err
	}
	u.run.asked = append(u.run.asked, askedOwner{q, readers})
	return nil
}

func (s *botCowork) ErrandQuestion(_ context.Context, e document.Errand, id string) (document.ErrandQuestion, error) {
	if q := s.errands[e.Page].Question; q != nil && q.ID == id {
		return *q, nil
	}
	return document.ErrandQuestion{}, document.ErrUnknownErrandQuestion
}

func (s *botCowork) AnswerOwner(_ context.Context, e document.Errand, _, _ string, a document.ErrandAnswer) error {
	held := s.errands[e.Page]
	if held.Question.Answer != nil {
		return document.ErrAnswered
	}
	held.Question.Answer, held.State = &a, cowork.ErrandWaiting
	return nil
}

func (s *botCowork) PageTitles(_ context.Context, _ grn.GRN, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		if n, there := s.nodes[id]; there {
			out[id] = n.Title
		}
	}
	return out, nil
}

func (*botCowork) ReadErrandQuestions(context.Context, grn.GRN, []document.TaskPage) error {
	return nil
}

// asking has the errand ask its owner q.
func (e errandFixture) asking(q document.ErrandQuestion) string {
	q.ID = uuid.NewString()
	held := e.store.errands[e.page]
	held.State, held.Question = cowork.ErrandAsking, &q
	return "/me/errands/" + e.errand + "/questions/" + q.ID + "/answer"
}

func (e errandFixture) says(t *testing.T, path, body string, who *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	return e.f.do(t, "POST", path, body, who)
}

// TestErrandAsk_ThatAPageIsNotTheOwnersIsToldToNoBot holds ADR-0395
// decision 15: the bot learns nothing of a page from asking for it.
func TestErrandAsk_ThatAPageIsNotTheOwnersIsToldToNoBot(t *testing.T) {
	e := newErrandFixture(t)
	hidden := e.beneath(t, "Hidden")
	resource := docGRN(e.f.slug, hidden)
	e.f.probe = func(q policydecision.Question) bool { return q.Resource != resource }
	ask := func(page string) *httptest.ResponseRecorder {
		return e.send(t, "POST", "/me/errands/"+e.errand+"/ask", `{"kind":"read","text":"May I?","page":"`+page+`"}`, e.token, e.proving)
	}
	for name, page := range map[string]string{"one its owner may not read": hidden, "none": "no page at all", "one it may": e.other} {
		e.store.run.asked = nil
		rec := ask(page)
		assert.Equal(t, http.StatusNoContent, rec.Code, "%s: %s", name, rec.Body)
		assert.Empty(t, rec.Body.String(), name)
		require.Len(t, e.store.run.asked, 1, name)
		assert.Equal(t, page, e.store.run.asked[0].q.Pages[0].Page, name)
		assert.Equal(t, page == e.other, e.store.run.asked[0].readers != nil, name)
	}
	assert.Equal(t, 3, e.store.writes, "each is counted as a bot's write")
	e.policies.down = errorx.New(errorx.KindUnavailable, "down")
	e.store.run.asked = nil
	assert.Equal(t, http.StatusNoContent, ask(e.other).Code, "nor that the policy service does not say who would read it")
	require.Len(t, e.store.run.asked, 1)
	assert.Equal(t, &document.ErrandAsked{}, e.store.run.asked[0].readers)
	e.policies.down, e.store.run.asked = nil, nil
	require.Equal(t, http.StatusNoContent, ask(e.other).Code)

	for name, body := range map[string]string{
		"garam's own kind": `{"kind":"readers"}`, "a kind nobody knows": `{"kind":"all","text":"May I?"}`,
		"no page": `{"kind":"read","text":"May I?"}`, "no words": `{"kind":"question"}`, "no length": `{"kind":"copy","skill":"review"}`,
	} {
		rec := e.send(t, "POST", "/me/errands/"+e.errand+"/ask", body, e.token, e.proving)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "%s: %s", name, rec.Body)
	}
	read := e.issueErrand(t, e.scout, e.errand, 1, org.ActionDocumentRead)
	assert.Equal(t, http.StatusForbidden, e.send(t, "POST", "/me/errands/"+e.errand+"/ask", `{"kind":"copy","length":3}`, read, e.proving).Code,
		"a token for reading asks nothing")
	assert.Equal(t, http.StatusUnauthorized, e.says(t, "/me/errands/"+e.errand+"/ask", `{"kind":"copy","length":3}`, e.f.member).Code, "a session asks nothing")
	e.f.allowed[permission{userGRNOf("member-sub"), org.ActionDocumentErrand}] = false
	refused(t, ask(e.other), http.StatusForbidden, "cowork.errand_forbidden")
	assert.Len(t, e.store.run.asked, 1)
}

// TestErrandAnswer_IsTheOwnersInTheirOwnSessionAlone holds that no
// bot's token answers for its owner: not the run's, nor another bot's
// of the same person, nor a registered bot of theirs.
func TestErrandAnswer_IsTheOwnersInTheirOwnSessionAlone(t *testing.T) {
	e := newErrandFixture(t)
	member := userGRNOf("member-sub").String()
	quills := uuid.NewString()
	e.store.errands[e.other] = &document.Errand{
		ID: quills, Org: orgGRNOf(e.f.slug), Page: e.other, Owner: member, Bot: quill.String(), BotName: "Quill",
		State: cowork.ErrandWorking, Since: e.store.errands[e.page].Since, Heard: e.store.errands[e.page].Heard, Runs: 1,
	}
	path := e.asking(document.ErrandQuestion{Kind: document.ErrandAsksRead, Asks: cowork.Question{Text: "May I?"}, Pages: []document.ErrandPage{{Page: e.other}}})
	scopes := []string{org.ActionDocumentRead, org.ActionDocumentWrite}
	theirs := e.issueErrand(t, quill, quills, 1, scopes...)
	require.Equal(t, http.StatusOK, e.send(t, "GET", e.at("/cowork/pages/{page}", e.other), "", theirs, e.proving).Code, "control: the other bot's token is good")
	for name, token := range map[string]string{
		"the run's own": e.token, "another bot's of the owner": theirs,
		"another bot's that names this errand": e.issueErrand(t, quill, e.errand, 1, scopes...),
		"a registered bot's of the owner":      e.issueFor(t, e.bot, scopes...),
	} {
		rec := e.send(t, "POST", path, `{"press":"let"}`, token, e.proving)
		assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, rec.Code, "%s: %s", name, rec.Body)
		bearer := e.f.bearerDo(t, "POST", path, `{"press":"let"}`, token)
		assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, bearer.Code, "%s, as a session", name)
	}
	assert.Equal(t, http.StatusNotFound, e.says(t, path, `{"press":"let"}`, e.f.reader).Code, "another member")
	assert.Nil(t, e.store.errands[e.page].Question.Answer)
	assert.Equal(t, cowork.ErrandAsking, e.store.errands[e.page].State)

	require.Equal(t, http.StatusOK, e.says(t, path, `{"press":"let"}`, e.f.member).Code, "control: the owner")
	assert.Equal(t, document.ErrandLet, e.store.errands[e.page].Question.Answer.Press)
	refused(t, e.says(t, path, `{"words":"no"}`, e.f.member), http.StatusConflict, "cowork.answered")
}

// TestErrandAnswer_LetsWhatTheOwnerMayReadThemself holds the owner to
// their own reach and to the organization's policies when they answer.
func TestErrandAnswer_LetsWhatTheOwnerMayReadThemself(t *testing.T) {
	e := newErrandFixture(t)
	member := userGRNOf("member-sub")
	about := docGRN(e.f.slug, e.other)
	ask := func(page string) string {
		return e.asking(document.ErrandQuestion{Kind: document.ErrandAsksRead, Asks: cowork.Question{Text: "May I?"}, Pages: []document.ErrandPage{{Page: page}}})
	}
	path := ask(e.other)
	e.f.probe = func(q policydecision.Question) bool { return q.Action != org.ActionDocumentRead || q.Resource != about }
	unread := e.says(t, path, `{"press":"let"}`, e.f.member)
	assert.Equal(t, http.StatusNotFound, unread.Code)
	path = e.asking(document.ErrandQuestion{Kind: document.ErrandAsksReaders, Pages: []document.ErrandPage{{Page: e.page}, {Page: e.other}}})
	assert.Equal(t, http.StatusNotFound, e.says(t, path, `{"press":"let"}`, e.f.member).Code, "nor is more told of one they may not read")
	require.Equal(t, http.StatusOK, e.says(t, path, `{"press":"start_over"}`, e.f.member).Code)
	path = ask(e.other)
	e.f.probe = nil
	e.f.allowed[permission{member, org.ActionDocumentErrand}] = false
	e.f.grants = func(q policydecision.Question) bool {
		return q.Subject == member && q.Action == org.ActionDocumentErrand && q.Resource != about
	}
	refused(t, e.says(t, path, `{"press":"let"}`, e.f.member), http.StatusForbidden, "cowork.errand_forbidden")
	e.f.grants = nil
	e.f.allowed[permission{member, org.ActionDocumentErrand}] = true
	none := e.says(t, ask("no page at all"), `{"press":"let"}`, e.f.member)
	assert.Equal(t, http.StatusNotFound, none.Code)
	assert.Equal(t, problemDetail(t, none), problemDetail(t, unread))
	path = ask(e.other)
	for _, body := range []string{`{}`, `{"press":"let","words":"yes"}`, `{"press":"start_over"}`, `{"button":0}`, `{"press":""}`, `{"words":""}`} {
		refused(t, e.says(t, path, body, e.f.member), http.StatusBadRequest, "cowork.errand_answer")
	}
	assert.Equal(t, http.StatusNotFound, e.says(t, "/me/errands/"+e.errand+"/questions/"+uuid.NewString()+"/answer", `{"words":"x"}`, e.f.member).Code)
	e.f.allowed[permission{member, org.ActionDocumentErrand}] = false
	refused(t, e.says(t, path, `{"words":"no"}`, e.f.member), http.StatusForbidden, "cowork.errand_forbidden")
	e.f.allowed[permission{member, org.ActionDocumentErrand}] = true
	e.store.errands[e.page].State = cowork.ErrandOver
	refused(t, e.says(t, path, `{"words":"no"}`, e.f.member), http.StatusConflict, "cowork.errand_over")
	e.store.errands[e.page].State = cowork.ErrandAsking
	assert.Nil(t, e.store.errands[e.page].Question.Answer)
	require.Equal(t, http.StatusOK, e.says(t, path, `{"words":"no"}`, e.f.member).Code, "control")
}

// TestErrandQuestion_ThePagesAndTheirReadersAreToldToTheOwnerAlone
// holds what each reader of the task is told of a question.
func TestErrandQuestion_ThePagesAndTheirReadersAreToldToTheOwnerAlone(t *testing.T) {
	e := newErrandFixture(t)
	reader := userGRNOf("reader-sub")
	e.f.allowed[permission{reader, org.ActionDocumentRead}] = true
	team := grn.New(e.f.slug, "group", "eng").String()
	about := []document.ErrandPage{{Page: e.other, Readers: []string{document.ReadersOrg, document.ReadersLink, team, reader.String()}}}
	see := func(who *http.Cookie) apigen.CoworkErrandQuestion {
		t.Helper()
		got := e.f.task(t, "GET", "/cowork/pages/"+e.page+"/task", "", who, http.StatusOK)
		require.NotNil(t, got.Errand)
		require.NotNil(t, got.Errand.Question)
		return *got.Errand.Question
	}
	for _, kind := range []document.ErrandAsk{document.ErrandAsksRead, document.ErrandAsksReaders} {
		e.asking(document.ErrandQuestion{Kind: kind, Asks: cowork.Question{Text: "May I?"}, Pages: about})
		mine := see(e.f.member)
		require.NotNil(t, mine.Pages)
		assert.Equal(t, []apigen.CoworkErrandPage{{Id: e.other, Title: "Another"}}, *mine.Pages)
		require.NotNil(t, mine.Readers)
		kinds := map[apigen.CoworkErrandReaderKind]string{}
		for _, r := range *mine.Readers {
			kinds[r.Kind] = ""
			if r.Id != nil {
				kinds[r.Kind] = *r.Id
			}
		}
		assert.Equal(t, map[apigen.CoworkErrandReaderKind]string{
			apigen.CoworkErrandReaderOrganization: "", apigen.CoworkErrandReaderLink: "",
			apigen.CoworkErrandReaderTeam: team, apigen.CoworkErrandReaderPerson: reader.String(),
		}, kinds)
		assert.True(t, mine.Yours)
		drawnAsScout(t, mine.By.Look)

		theirs := see(e.f.reader)
		drawnAsScout(t, theirs.By.Look)
		assert.Equal(t, apigen.CoworkErrandQuestionKind(kind), theirs.Kind, "that it was asked, whoever reads the task is told")
		assert.Nil(t, theirs.Pages)
		assert.Nil(t, theirs.Readers)
		assert.False(t, theirs.Yours)
	}
	hidden := docGRN(e.f.slug, e.other)
	e.f.probe = func(q policydecision.Question) bool { return q.Resource != hidden }
	unreadable := []apigen.CoworkErrandPage{{Id: e.other, Unreadable: new(true)}}
	assert.Equal(t, unreadable, *see(e.f.member).Pages, "a page its owner may read no more has no title")
	e.f.probe = nil
	page := e.store.nodes[e.other]
	untitled := page
	untitled.Title = ""
	e.store.nodes[e.other] = untitled
	assert.Equal(t, []apigen.CoworkErrandPage{{Id: e.other}}, *see(e.f.member).Pages, "one with no title is theirs to let")
	delete(e.store.nodes, e.other)
	assert.Equal(t, unreadable, *see(e.f.member).Pages, "one that is gone is not")
	e.store.nodes[e.other] = page

	e.asking(document.ErrandQuestion{Kind: document.ErrandAsksCopy, Skill: "review", Length: 40})
	assert.Equal(t, "review", *see(e.f.member).Skill)
	assert.Nil(t, see(e.f.reader).Skill)
	assert.Nil(t, see(e.f.reader).Length)

	// The run speaks for the owner and is told what any reader is.
	e.asking(document.ErrandQuestion{Kind: document.ErrandAsksRead, Asks: cowork.Question{Text: "May I?"}, Pages: about, Answer: &document.ErrandAnswer{Words: "no"}})
	e.store.errands[e.page].State = cowork.ErrandWorking
	rec := e.ask(t, "GET", e.at("/cowork/pages/{page}/task", e.page))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "Another")
	assert.NotContains(t, rec.Body.String(), e.other)
	bots := decodeBody[apigen.CoworkTask](t, rec)
	require.NotNil(t, bots.Errand.Question.Answer, "control: it reads the answer")
	assert.Equal(t, "no", *bots.Errand.Question.Answer.Words)
	assert.Equal(t, apigen.CoworkMayErrandNotAssignee, *bots.MayErrand)
}

// TestErrandQuestion_SaysWhatItsOwnerMayPressNow holds that no button is
// offered that is then refused.
func TestErrandQuestion_SaysWhatItsOwnerMayPressNow(t *testing.T) {
	e := newErrandFixture(t)
	member := userGRNOf("member-sub")
	other, task := docGRN(e.f.slug, e.other), docGRN(e.f.slug, e.page)
	on := []document.ErrandPage{{Page: e.other, Readers: []string{document.ReadersLink}}}
	type presses = []apigen.CoworkErrandPress
	let, both, over, none := presses{"let"}, presses{"let", "start_over"}, presses{"start_over"}, presses{}
	hides := func(action string, page grn.GRN) func(policydecision.Question) bool {
		return func(q policydecision.Question) bool {
			return q.Subject != member || q.Action != action || q.Resource != page
		}
	}
	for name, c := range map[string]struct {
		q     document.ErrandQuestion
		probe func(policydecision.Question) bool
		want  presses
	}{
		"a page":                         {document.ErrandQuestion{Kind: document.ErrandAsksRead, Pages: on}, nil, let},
		"a page they may not read":       {document.ErrandQuestion{Kind: document.ErrandAsksRead, Pages: on}, hides(org.ActionDocumentRead, other), none},
		"a page errands are forbidden":   {document.ErrandQuestion{Kind: document.ErrandAsksRead, Pages: on}, hides(org.ActionDocumentErrand, other), none},
		"a page for too many":            {document.ErrandQuestion{Kind: document.ErrandAsksRead, Pages: on, Many: true}, nil, none},
		"readers":                        {document.ErrandQuestion{Kind: document.ErrandAsksReaders, Pages: on}, nil, both},
		"readers of one they lost":       {document.ErrandQuestion{Kind: document.ErrandAsksReaders, Pages: on}, hides(org.ActionDocumentRead, other), over},
		"too many readers":               {document.ErrandQuestion{Kind: document.ErrandAsksReaders, Pages: on, Many: true}, nil, over},
		"a copy":                         {document.ErrandQuestion{Kind: document.ErrandAsksCopy, Length: 3}, nil, let},
		"a question":                     {document.ErrandQuestion{Kind: document.ErrandAsksQuestion, Asks: cowork.Question{Text: "Which?"}}, nil, none},
		"nothing, where errands are not": {document.ErrandQuestion{Kind: document.ErrandAsksCopy, Length: 3}, hides(org.ActionDocumentErrand, task), nil},
		"nothing, where they write not":  {document.ErrandQuestion{Kind: document.ErrandAsksCopy, Length: 3}, hides(org.ActionDocumentWrite, task), nil},
	} {
		e.asking(c.q)
		e.f.probe = c.probe
		got := *e.f.task(t, "GET", "/cowork/pages/"+e.page+"/task", "", e.f.member, http.StatusOK).Errand.Question
		assert.Equal(t, c.want != nil, got.Yours, name)
		if c.want == nil {
			assert.Nil(t, got.Presses, name)
			continue
		}
		require.NotNil(t, got.Presses, name)
		assert.Equal(t, c.want, *got.Presses, name)
		assert.Equal(t, len(c.q.Pages) > 0 && !c.q.Many, got.Readers != nil, name)
	}
	e.f.probe = nil
	theirs := e.f.task(t, "GET", "/cowork/pages/"+e.page+"/task", "", e.f.member, http.StatusOK)
	require.NotNil(t, theirs.Errand)
	e.f.allowed[permission{userGRNOf("reader-sub"), org.ActionDocumentRead}] = true
	assert.Nil(t, e.f.task(t, "GET", "/cowork/pages/"+e.page+"/task", "", e.f.reader, http.StatusOK).Errand.Question.Presses, "another reader")
}

// TestTask_SaysWhetherTheReaderMayHaveABotDoIt holds `mayErrand` and
// the organization's switch.
func TestTask_SaysWhetherTheReaderMayHaveABotDoIt(t *testing.T) {
	e := newErrandFixture(t)
	member, reader := userGRNOf("member-sub"), userGRNOf("reader-sub")
	e.f.allowed[permission{reader, org.ActionDocumentRead}] = true
	e.f.allowed[permission{reader, org.ActionDocumentErrand}] = true
	may := func(who *http.Cookie) apigen.CoworkMayErrand {
		t.Helper()
		got := e.f.task(t, "GET", "/cowork/pages/"+e.page+"/task", "", who, http.StatusOK)
		require.NotNil(t, got.MayErrand)
		return *got.MayErrand
	}
	assert.Equal(t, apigen.CoworkMayErrandYes, may(e.f.member))
	assert.Equal(t, apigen.CoworkMayErrandNotAssignee, may(e.f.reader))
	for _, action := range []string{org.ActionDocumentErrand, org.ActionDocumentWrite} {
		e.f.allowed[permission{member, action}] = false
		assert.Equal(t, apigen.CoworkMayErrandForbidden, may(e.f.member), action)
		e.f.allowed[permission{member, action}] = true
	}

	e.f.allowed[permission{userGRNOf("admin-sub"), org.ActionOrgUpdate}] = true
	turn := func(on string) {
		t.Helper()
		rec := e.f.do(t, "PATCH", e.f.path(""), `{"errands":`+on+`}`, e.f.admin)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		changed := decodeBody[apigen.Organization](t, rec)
		require.NotNil(t, changed.Errands)
		require.Equal(t, on == "true", *changed.Errands)
	}
	turn("false")
	assert.Equal(t, apigen.CoworkMayErrandOff, may(e.f.member))
	for _, who := range []grn.GRN{member, reader} {
		e.f.allowed[permission{who, org.ActionDocumentErrand}] = false
	}
	assert.Equal(t, apigen.CoworkMayErrandOff, may(e.f.member), "the switch is said before a policy")
	assert.Equal(t, apigen.CoworkMayErrandNotAssignee, may(e.f.reader), "and that it is not theirs before both")
	turn("true")
	assert.Equal(t, apigen.CoworkMayErrandForbidden, may(e.f.member))
}
