package api_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/garamsh/garam-server/platform/internal/task"
	rules "github.com/garamsh/garam/lib/task"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// scoutLook is how Scout was drawn when it was picked.
var scoutLook = botlook.Look{Color: "mint", Head: "beret"}

func drawnAsScout(t *testing.T, got *apigen.BotLook) {
	t.Helper()
	head := "beret"
	assert.Equal(t, &apigen.BotLook{Color: "mint", Head: &head}, got)
}

func (s *botCowork) AssignErrand(_ context.Context, of grn.GRN, owner, page string, d document.ErrandDraft) error {
	s.errands[page] = &document.Errand{
		ID: d.ID, Org: of, Page: page, Owner: owner, Bot: d.Bot, BotName: "Scout", BotLook: scoutLook, State: cowork.ErrandWaiting, Since: s.at,
	}
	return nil
}

func (s *botCowork) ReleaseErrand(_ context.Context, _ grn.GRN, _, page string) error {
	delete(s.errands, page)
	return nil
}

func (s *botCowork) Errand(_ context.Context, owner, id string) (document.Errand, error) {
	for _, e := range s.errands {
		if e.ID == id && e.Owner == owner {
			return *e, nil
		}
	}
	return document.Errand{}, document.ErrUnknownErrand
}

func (s *botCowork) RestartErrand(_ context.Context, _ string, e document.Errand, run int) error {
	if held := s.errands[e.Page]; held.State == cowork.ErrandStopped && held.Runs == run {
		held.State = cowork.ErrandWaiting
	}
	return nil
}

// TestCoworkErrand_IsAskedOfThePersonAndSaysAStatusOnlyToWhoSeesOne
// holds ADR-0395 decisions 9 and 11 at the routes.
func TestCoworkErrand_IsAskedOfThePersonAndSaysAStatusOnlyToWhoSeesOne(t *testing.T) {
	f, store, _, bot := newBotCoworkFixture(t)
	member, reader := userGRNOf("member-sub"), userGRNOf("reader-sub")
	made := f.task(t, "POST", "/cowork/tasks", `{"title":"Ship","assignee":"`+member.String()+`"}`, f.member, http.StatusCreated)
	path := "/cowork/tasks/" + made.Page + "/errand"
	id := uuid.NewString()
	body := `{"id":"` + id + `","bot":"grn:garam/iam/bot/scout","over":"` + made.Last.Id + `"}`

	f.allowed[permission{member, org.ActionDocumentErrand}] = false
	refused(t, f.do(t, "PUT", f.path(path), body, f.member), http.StatusForbidden, "cowork.errand_forbidden")
	refused(t, f.bearerDo(t, "PUT", f.path(path), body, bot), http.StatusForbidden, "cowork.task_party")
	assert.Empty(t, store.errands)

	f.allowed[permission{member, org.ActionDocumentErrand}] = true
	f.allowed[permission{member, org.ActionDocumentWrite}] = false
	assert.Equal(t, http.StatusForbidden, f.do(t, "PUT", f.path(path), body, f.member).Code, "who may only read the page")
	assert.Empty(t, store.errands)
	f.allowed[permission{member, org.ActionDocumentWrite}] = true
	f.allowed[permission{member, org.ActionPresenceRead}] = false
	given := f.task(t, "PUT", path, body, f.member, http.StatusOK)
	require.NotNil(t, given.Errand)
	require.NotNil(t, given.MayErrand)
	assert.Equal(t, apigen.CoworkMayErrandYes, *given.MayErrand)
	assert.Equal(t, apigen.CoworkErrandGiven, given.Errand.State)
	assert.Equal(t, "Scout", given.Errand.Bot.Name)
	assert.True(t, given.Errand.Bot.Bot)
	drawnAsScout(t, given.Errand.Bot.Look)
	assert.Nil(t, given.Errand.Owner.Look, "a person has none")
	require.NotNil(t, given.Errand.Since)
	require.NotNil(t, given.Errand.Run)

	f.allowed[permission{reader, org.ActionPresenceRead}] = true
	theirs := f.task(t, "GET", "/cowork/pages/"+made.Page+"/task", "", f.reader, http.StatusOK)
	assert.Equal(t, apigen.CoworkErrandWaiting, theirs.Errand.State)
	assert.Nil(t, theirs.Errand.Since)
	assert.Nil(t, theirs.Errand.Run)

	store.errands[made.Page].State = cowork.ErrandStopped
	restart := func(who *http.Cookie) int {
		return f.do(t, "POST", "/me/errands/"+id+"/restart", `{"run":0}`, who).Code
	}
	assert.Equal(t, http.StatusNotFound, restart(f.reader), "another person's errand is none")
	f.allowed[permission{member, org.ActionDocumentErrand}] = false
	assert.Equal(t, http.StatusForbidden, restart(f.member))
	assert.Equal(t, cowork.ErrandStopped, store.errands[made.Page].State)
	f.allowed[permission{member, org.ActionDocumentErrand}] = true
	f.allowed[permission{member, org.ActionDocumentWrite}] = false
	assert.Equal(t, http.StatusForbidden, restart(f.member), "who may write the page no more")
	assert.Equal(t, cowork.ErrandStopped, store.errands[made.Page].State)
	f.allowed[permission{member, org.ActionDocumentWrite}] = true
	require.Equal(t, http.StatusOK, restart(f.member))
	assert.Equal(t, cowork.ErrandWaiting, store.errands[made.Page].State)

	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", f.path(path), "", f.member).Code)
	assert.Empty(t, store.errands)
}

func TestErrand_AWaitEndsByTheClock(t *testing.T) {
	since := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	e := document.Errand{State: cowork.ErrandWaiting, Since: since}
	end := since.Add(document.MaxErrandWait)
	assert.Equal(t, e, e.At(end.Add(-time.Second)))
	assert.Equal(t, document.Errand{State: cowork.ErrandStopped, Since: end}, e.At(end))
	e.State = cowork.ErrandAsking
	assert.Equal(t, e, e.At(end), "a question waits for as long as it takes")
}

func (s *botCowork) HearErrand(_ context.Context, w document.ErrandWord) (document.Errand, error) {
	s.heard = append(s.heard, w)
	for _, e := range s.errands {
		if e.ID == w.ID && e.Owner == w.Owner && e.Bot == w.Bot && e.Runs == w.Run && e.State == cowork.ErrandWorking {
			return *e, nil
		}
	}
	return document.Errand{}, document.ErrErrandState
}

func (s *botCowork) LiveErrands(_ context.Context, owner string) ([]document.Errand, error) {
	var out []document.Errand
	for _, e := range s.errands {
		if e.Owner == owner {
			out = append(out, *e)
		}
	}
	return out, nil
}

func (s *botCowork) EndErrand(_ context.Context, owner, id string, _ document.ErrandEnd) error {
	for page, e := range s.errands {
		if e.ID == id && e.Owner == owner {
			delete(s.errands, page)
		}
	}
	return nil
}

func (s *botCowork) Comments(context.Context, document.CommentsOn, document.CommentQuery) (document.CommentList, error) {
	return document.CommentList{}, nil
}

func (s *botCowork) TakeErrand(_ context.Context, _ string, e document.Errand, by document.ErrandTaker) (document.ErrandRun, error) {
	held := s.errands[e.Page]
	held.State, held.Runs = cowork.ErrandWorking, held.Runs+1
	s.takers = append(s.takers, by)
	return document.ErrandRun{Errand: *held, Conversation: 1, Fresh: true}, nil
}

func (s *botCowork) StopErrand(_ context.Context, _, id, session string, run int, _ document.ErrandStop) error {
	for _, e := range s.errands {
		if e.ID == id && e.Runs == run && session == s.takers[len(s.takers)-1].Session {
			e.State = cowork.ErrandStopped
		}
	}
	return nil
}

func (s *botCowork) ErrandsOf(ctx context.Context, owner, _, _ string) ([]document.Errand, error) {
	return s.LiveErrands(ctx, owner)
}

func (s *botCowork) ErrandClosed(_ context.Context, e document.Errand) (document.ErrandClosed, error) {
	if e.State != cowork.ErrandStopped {
		return document.ErrandClosed{}, nil
	}
	return document.ErrandClosed{Why: document.ErrandTaskDone, At: s.at}, nil
}

// TestMyErrand_ThePCTakesARunInItsSessionAndSaysHowItEnded holds the
// routes a PC asks in its session.
func TestMyErrand_ThePCTakesARunInItsSessionAndSaysHowItEnded(t *testing.T) {
	e := newErrandFixture(t)
	member := userGRNOf("member-sub")
	held := e.store.errands[e.page]
	held.State, held.Runs = cowork.ErrandWaiting, 0
	path, key := "/me/errands/"+e.errand, strings.Repeat("k", 43)
	take := func(key string, who *http.Cookie) *httptest.ResponseRecorder {
		return e.f.do(t, "POST", path+"/take", `{"pc":"desk-0123456789abcdef","key":"`+key+`"}`, who)
	}
	assert.Equal(t, http.StatusBadRequest, take("short", e.f.member).Code)
	assert.Equal(t, http.StatusNotFound, take(key, e.f.reader).Code, "another person's errand")
	assert.Equal(t, http.StatusUnauthorized, e.ask(t, "POST", path+"/take").Code, "a run's token takes none")
	for _, action := range []string{org.ActionDocumentErrand, org.ActionDocumentWrite} {
		e.f.allowed[permission{member, action}] = false
		assert.Equal(t, http.StatusForbidden, take(key, e.f.member).Code, action)
		e.f.allowed[permission{member, action}] = true
	}
	require.Empty(t, e.store.takers)

	rec := take(key, e.f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	run := decodeBody[apigen.ErrandRun](t, rec)
	assert.Equal(t, 1, run.Run)
	assert.True(t, run.Fresh)
	assert.Equal(t, apigen.MyErrandWorking, run.Errand.State)
	assert.Equal(t, e.f.slug, run.Errand.Org)
	require.Len(t, e.store.takers, 1)
	assert.Equal(t, key, e.store.takers[0].Key)

	list := func() []apigen.MyErrand {
		rec := e.f.do(t, "GET", "/me/errands?pc=desk-0123456789abcdef", "", e.f.member)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeBody[apigen.MyErrandList](t, rec).Errands
	}
	require.Len(t, list(), 1)
	end := func(body string) *httptest.ResponseRecorder { return e.f.do(t, "POST", path+"/end", body, e.f.member) }
	assert.Equal(t, http.StatusBadRequest, end(`{"run":1,"why":"bored"}`).Code)
	assert.Equal(t, http.StatusBadRequest, end(`{"run":0,"why":"failed"}`).Code)
	ended := decodeBody[apigen.MyErrand](t, end(`{"run":1,"why":"cut_off"}`))
	assert.Equal(t, apigen.MyErrandStopped, ended.State)
	require.NotNil(t, ended.Closed)
	assert.Equal(t, apigen.ErrandTaskDone, ended.Closed.Why)
	assert.Equal(t, ended, decodeBody[apigen.MyErrand](t, e.f.do(t, "GET", path, "", e.f.member)))

}

// TestMyErrands_TheListLeavesOutWhatIsNotReadAndEndsNothing holds that
// one refusal, or one failure of the policy service, costs a PC that
// errand's line and no more.
func TestMyErrands_TheListLeavesOutWhatIsNotReadAndEndsNothing(t *testing.T) {
	e := newErrandFixture(t)
	second := *e.store.errands[e.page]
	second.ID, second.Page = uuid.NewString(), e.other
	e.store.errands[e.other] = &second
	list := func() []string {
		rec := e.f.do(t, "GET", "/me/errands?pc=desk-0123456789abcdef", "", e.f.member)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		ids := []string{}
		for _, one := range decodeBody[apigen.MyErrandList](t, rec).Errands {
			ids = append(ids, one.Id)
		}
		return ids
	}
	require.ElementsMatch(t, []string{e.errand, second.ID}, list(), "control")

	e.f.probe = func(q policydecision.Question) bool { return !strings.HasSuffix(q.Resource.String(), e.page) }
	assert.Equal(t, []string{second.ID}, list(), "refused")
	e.f.probe = nil
	assert.Len(t, list(), 2, "a refusal that was withdrawn")
	page, err := grn.Parse("grn:" + e.f.slug + "/iam/document/" + e.page)
	require.NoError(t, err)
	e.f.faultOn = map[grn.GRN]error{page: errors.New("the policy service is away")}
	assert.Equal(t, []string{second.ID}, list(), "not answered for")
	assert.Len(t, e.store.errands, 2)
}

// TestErrandUser_IsHeldToItsOrganizationAndToPages holds the two checks
// that stand behind the closed list of routes.
func TestErrandUser_IsHeldToItsOrganizationAndToPages(t *testing.T) {
	e := newErrandFixture(t)
	member := userGRNOf("member-sub")
	other := orgGRNOf("elsewhere")
	require.NoError(t, e.f.orgs.AddMember(testCtx(t), org.NewMembership(other, member, org.RoleMember)))
	home := orgGRNOf(e.f.slug)
	person := &user.User{GRN: member}
	run := &user.User{GRN: member, Scope: []string{org.ActionDocumentRead},
		Errand: &user.Errand{ID: e.errand, Org: home, Page: e.page, Bot: e.scout}}
	r := httptest.NewRequest(http.MethodGet, "/", nil)

	require.NoError(t, e.f.server.CallerIn(r, home, run))
	require.NoError(t, e.f.server.CallerIn(r, other, person), "control: its owner is a member there")
	require.ErrorIs(t, e.f.server.CallerIn(r, other, run), identity.ErrInsufficientScope)

	require.NoError(t, e.f.server.AuthorizedCaller(r, home, home, person, org.ActionDocumentRead), "control: its owner may")
	require.ErrorIs(t, e.f.server.AuthorizedCaller(r, home, home, run, org.ActionDocumentRead), identity.ErrInsufficientScope)
}

// patterns are the routes the API registers.
type patterns struct {
	*http.ServeMux
	all []string
}

func (p *patterns) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	p.all = append(p.all, pattern)
	p.ServeMux.HandleFunc(pattern, h)
}

// errandReads are the routes a run reaches besides its own word: the
// closed list of ADR-0395 decision 13 as far as it is built.
var errandReads = []string{
	"/cowork/pages/{page}", "/cowork/pages/{page}/blocks", "/cowork/pages/{page}/task", "/cowork/pages/{page}/task/moves",
	"/cowork/pages/{page}/questions", "/cowork/nodes/{node}/comments", "/cowork/pages?parent={page}",
}

// errandWrites are the routes a run writes by, with a write of each.
var errandWrites = map[string]string{
	"/cowork/pages":                   `{"parent":"{page}","title":"Notes","body":"found"}`,
	"/cowork/pages/{page}/edits":      `{"version":1,"blocks":[{"text":"done"}]}`,
	"/cowork/pages/{page}/task/moves": `{"move":"progress","over":"{last}","note":"half"}`,
	"/cowork/nodes/{node}/comments":   `{"body":"noted"}`,
}

// runWords are the routes a run says something of itself by, with what
// each says.
var runWords = map[string]string{
	"/keep": `{}`, "/ask": `{"kind":"question","text":"Which?"}`, "/hand-back": `{"done":"","left":"all","why":"no key"}`,
}

// quill is another personal bot of the member's.
var quill = grn.New(grn.RootOwner, "bot", "pb-quill")

// ownedPersonalBots are the root's bots, each with its owner.
type ownedPersonalBots map[grn.GRN]grn.GRN

func (p ownedPersonalBots) GetPersonal(ctx context.Context, g grn.GRN) (botrecord.PersonalBot, error) {
	return ownedPersonalBot{bot: g, owner: p[g]}.GetPersonal(ctx, g)
}

func (p ownedPersonalBots) SwitchedOff(ctx context.Context, owner, g grn.GRN) (bool, error) {
	return ownedPersonalBot{}.SwitchedOff(ctx, owner, g)
}

// errandFixture is a task of the member's that Scout is at work on, and
// a token of its first run.
type errandFixture struct {
	delegatedRead
	store       *botCowork
	policies    *ownPolicies
	scout       grn.GRN
	page, other string
	errand      string
	token       string
}

func newErrandFixture(t *testing.T) errandFixture {
	t.Helper()
	member, scout := userGRNOf("member-sub"), grn.New(grn.RootOwner, "bot", "pb-scout")
	d := newDelegatedReadHolding(t, deskSession{}, ownedPersonalBots{scout: member, quill: member})
	e := errandFixture{delegatedRead: d, store: newBotCowork(), scout: scout, errand: uuid.NewString()}
	e.policies = &ownPolicies{}
	d.f.server.WithCowork(e.store).WithPolicyRelay(e.policies)
	for _, action := range []string{org.ActionDocumentRead, org.ActionDocumentWrite, org.ActionDocumentErrand, org.ActionDocumentComment} {
		d.f.allowed[permission{member, action}] = true
	}
	d.f.probe = nil
	made := d.f.task(t, "POST", "/cowork/tasks", `{"title":"Ship","assignee":"`+member.String()+`"}`, d.f.member, http.StatusCreated)
	other := d.f.task(t, "POST", "/cowork/tasks", `{"title":"Another","assignee":"`+member.String()+`"}`, d.f.member, http.StatusCreated)
	e.page, e.other = made.Page, other.Page
	d.f.task(t, "POST", "/cowork/pages/"+e.page+"/task/moves", `{"move":"take","over":"`+made.Last.Id+`"}`, d.f.member, http.StatusOK)
	e.store.errands[e.page] = &document.Errand{
		ID: e.errand, Org: orgGRNOf(d.f.slug), Page: e.page, Owner: member.String(), Bot: scout.String(), BotName: "Scout", BotLook: scoutLook,
		State: cowork.ErrandWorking, Since: time.Now(), Heard: time.Now(), Runs: 1,
	}
	e.token = d.issueErrand(t, scout, e.errand, 1, org.ActionDocumentRead, org.ActionDocumentWrite)
	return e
}

func (e errandFixture) ask(t *testing.T, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	return e.send(t, method, path, "{}", e.token, e.proving)
}

// at is a route of the organization on the page id.
func (e errandFixture) at(route, id string) string {
	return e.f.path(strings.NewReplacer("{page}", id, "{node}", id).Replace(route))
}

// body is a write of errandWrites on the page id.
func (e errandFixture) body(write, id string) string {
	return strings.NewReplacer("{page}", id, "{last}", e.store.last(e.page).ID).Replace(write)
}

// A run's token and a delegated one reach nothing of Cowork while it is
// off, and a run still says its own word (garam ADR-0475 decision 16).
func TestOrgService_ARunsTokenAndADelegatedOneAreShutWithCoworkOff(t *testing.T) {
	e := newErrandFixture(t)
	read := e.at("/cowork/pages/{page}", e.page)
	require.Equal(t, http.StatusOK, e.ask(t, "GET", read).Code)
	off := &switchStub{}
	off.off.Store(true)
	e.f.server.WithServices(off)
	for _, route := range errandReads {
		refused(t, e.ask(t, "GET", e.at(route, e.page)), http.StatusForbidden, "service.off")
	}
	for route, write := range errandWrites {
		rec := e.send(t, "POST", e.at(route, e.page), e.body(write, e.page), e.token, e.proving)
		refused(t, rec, http.StatusForbidden, "service.off")
	}
	refused(t, e.delegatedRead.post(t, e.issue(t), e.proving), http.StatusForbidden, "service.off")
	assert.Less(t, e.ask(t, "POST", "/me/errands/"+e.errand+"/keep").Code, 300)
}

// TestErrandToken_ReachesItsListAndNoOtherRoute asks every route the
// API has with a run's token. One that is added later is refused, or
// this fails: a route the token does not reach answers as it does with
// no credential, or that the token is not for it.
func TestErrandToken_ReachesItsListAndNoOtherRoute(t *testing.T) {
	e := newErrandFixture(t)
	mux := &patterns{ServeMux: http.NewServeMux()}
	apigen.HandlerWithOptions(e.f.server, apigen.StdHTTPServerOptions{BaseRouter: mux})
	require.Greater(t, len(mux.all), 200)
	listed := map[string]bool{}
	for route := range runWords {
		listed["POST /v1/me/errands/{errand}"+route] = true
	}
	for _, route := range errandReads {
		route, _, _ = strings.Cut(route, "?")
		listed["GET /v1/orgs/{org}"+route] = true
	}
	for route := range errandWrites {
		listed["POST /v1/orgs/{org}"+route] = true
	}
	fill := regexp.MustCompile(`\{[a-z_A-Z]+\}`)
	reached := 0
	for _, pattern := range mux.all {
		method, path, _ := strings.Cut(pattern, " ")
		path = strings.NewReplacer("{org}", e.f.slug, "{page}", e.page, "{node}", e.page, "{errand}", e.errand).Replace(path)
		path = strings.TrimPrefix(fill.ReplaceAllString(path, uuid.NewString()), "/v1")
		heard, body := len(e.store.heard), "{}"
		if listed[pattern] {
			if write := errandWrites[strings.TrimPrefix(pattern, "POST /v1/orgs/{org}")]; method == "POST" && write != "" {
				body = e.body(write, e.page)
			} else if word := runWords[strings.TrimPrefix(pattern, "POST /v1/me/errands/{errand}")]; word != "" {
				body = word
			} else if strings.HasSuffix(pattern, "/cowork/pages") {
				path += "?parent=" + e.page
			}
		}
		rec := e.send(t, method, path, body, e.token, e.proving)
		if listed[pattern] {
			reached++
			assert.Less(t, rec.Code, 300, "%s: %s", pattern, rec.Body)
			continue
		}
		assert.Len(t, e.store.heard, heard, "%s counts as no word of the run", pattern)
		if rec.Code == http.StatusForbidden || rec.Code == http.StatusUnauthorized {
			continue
		}
		bare := httptest.NewRecorder()
		req := httptest.NewRequest(method, versioned(path), strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		e.f.handler.ServeHTTP(bare, req)
		assert.Equal(t, bare.Code, rec.Code, "%s: %s", pattern, rec.Body)
	}
	assert.Equal(t, len(listed), reached)
}

// TestErrandToken_ReadsTheTasksPageForItsOwnerAndNothingElse holds
// ADR-0395 decisions 11, 12 and 14 as far as a run reads.
func TestErrandToken_ReadsTheTasksPageForItsOwnerAndNothingElse(t *testing.T) {
	e := newErrandFixture(t)
	member := userGRNOf("member-sub")
	for _, route := range errandReads {
		assert.Equal(t, http.StatusOK, e.ask(t, "GET", e.at(route, e.page)).Code, route)
		theirs, none := e.ask(t, "GET", e.at(route, e.other)), e.ask(t, "GET", e.at(route, uuid.NewString()))
		assert.Equal(t, http.StatusForbidden, theirs.Code, "%s of a page its owner may read", route)
		assert.Equal(t, problemDetail(t, none), problemDetail(t, theirs), "a page that is there is refused as one that is not")
	}
	elsewhere := strings.Replace(e.at("/cowork/pages/{page}", e.page), e.f.slug, "elsewhere", 1)
	assert.Equal(t, http.StatusForbidden, e.ask(t, "GET", elsewhere).Code, "another organization")
	assert.Equal(t, http.StatusForbidden, e.ask(t, "POST", "/me/errands/"+uuid.NewString()+"/keep").Code, "another errand")

	page := e.at("/cowork/pages/{page}", e.page)
	for name, token := range map[string]string{
		"an old run":        e.issueErrand(t, e.scout, e.errand, 2, org.ActionDocumentRead),
		"no scope for it":   e.issueErrand(t, e.scout, e.errand, 1, org.ActionDocumentWrite),
		"no errand":         e.issueFor(t, e.scout, org.ActionDocumentRead),
		"an errand unknown": e.issueErrand(t, e.scout, uuid.NewString(), 1, org.ActionDocumentRead),
	} {
		assert.GreaterOrEqual(t, e.send(t, "GET", page, "", token, e.proving).Code, 400, name)
	}
	for _, state := range []cowork.ErrandState{cowork.ErrandWaiting, cowork.ErrandAsking, cowork.ErrandStopped, cowork.ErrandOver} {
		e.store.errands[e.page].State = state
		refused(t, e.ask(t, "GET", page), http.StatusConflict, "cowork.errand_state")
	}
	assert.NotEmpty(t, e.events.events, "a refused use is recorded")
	e.store.errands[e.page].State = cowork.ErrandWorking

	e.f.allowed[permission{member, org.ActionDocumentErrand}] = false
	refused(t, e.ask(t, "GET", page), http.StatusForbidden, "cowork.errand_forbidden")
	refused(t, e.ask(t, "POST", "/me/errands/"+e.errand+"/keep"), http.StatusForbidden, "cowork.errand_forbidden")
	e.f.allowed[permission{member, org.ActionDocumentErrand}] = true
	e.f.allowed[permission{member, org.ActionDocumentRead}] = false
	refused(t, e.ask(t, "GET", page), http.StatusConflict, "cowork.errand_over")
	assert.Empty(t, e.store.errands, "an errand on a page its owner may read no more is ended")
}

func TestErrandKeep_ARunWhoseOwnerReadsThePageNoMoreIsOver(t *testing.T) {
	e := newErrandFixture(t)
	keep := func() *httptest.ResponseRecorder { return e.ask(t, "POST", "/me/errands/"+e.errand+"/keep") }
	require.Equal(t, http.StatusNoContent, keep().Code, "control")
	e.f.allowed[permission{userGRNOf("member-sub"), org.ActionDocumentRead}] = false
	refused(t, keep(), http.StatusConflict, "cowork.errand_over")
	assert.Empty(t, e.store.errands)
}

// TestErrand_AnOwnerWhoReadsThePageNoMoreTakesItBack holds that an
// errand its owner cannot reach is not left among their 50.
func TestErrand_AnOwnerWhoReadsThePageNoMoreTakesItBack(t *testing.T) {
	e := newErrandFixture(t)
	member := userGRNOf("member-sub")
	path := e.at("/cowork/tasks/{page}/errand", e.page)
	e.f.allowed[permission{member, org.ActionDocumentRead}] = false
	theirs := e.f.do(t, "DELETE", e.at("/cowork/tasks/{page}/errand", e.other), "", e.f.member)
	assert.Equal(t, http.StatusNotFound, theirs.Code, "a page with no errand of theirs")
	assert.Equal(t, http.StatusNotFound, e.f.do(t, "DELETE", path, "", e.f.reader).Code)
	require.Len(t, e.store.errands, 1)
	assert.Equal(t, http.StatusNoContent, e.f.do(t, "DELETE", path, "", e.f.member).Code)
	assert.Empty(t, e.store.errands)
}

// problemDetail is what a refusal says.
func problemDetail(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	return *decodeBody[apigen.Error](t, rec).Detail
}

// oneTaskErrand is a task store of one moved organization whose one
// errand waits for the PC.
type oneTaskErrand struct {
	task.Repository
	held task.OwnErrand
}

func (s oneTaskErrand) Open(_ context.Context, org grn.GRN) error {
	if org == s.held.Org {
		return nil
	}
	return task.ErrNotFound
}

func (s oneTaskErrand) ErrandsOfPC(context.Context, string, string, string) ([]task.OwnErrand, error) {
	return []task.OwnErrand{s.held}, nil
}

// TestMyErrands_AreListedTheLongestWaitingFirst holds the order across
// the errands of pages and of tasks.
func TestMyErrands_AreListedTheLongestWaitingFirst(t *testing.T) {
	e := newErrandFixture(t)
	member, elsewhere := userGRNOf("member-sub"), orgGRNOf("elsewhere")
	require.NoError(t, e.f.orgs.AddMember(testCtx(t), org.NewMembership(elsewhere, member, org.RoleMember)))
	e.f.allowed[permission{member, org.ActionTaskRead}] = true
	page := e.store.errands[e.page]
	page.Since = time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	of := task.OwnErrand{Org: elsewhere, Task: uuid.NewString()}
	of.ID, of.State = uuid.NewString(), rules.ErrandWaiting
	list := func(since time.Time) []string {
		of.Since = since
		e.f.server.WithTasks(oneTaskErrand{held: of})
		rec := e.f.do(t, "GET", "/me/errands?pc=desk-0123456789abcdef", "", e.f.member)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		ids := []string{}
		for _, one := range decodeBody[apigen.MyErrandList](t, rec).Errands {
			ids = append(ids, one.Id)
		}
		return ids
	}

	assert.Equal(t, []string{e.errand, of.ID}, list(page.Since.Add(time.Hour)), "the page's has waited longer")
	assert.Equal(t, []string{of.ID, e.errand}, list(page.Since.Add(-time.Hour)), "the task's has")
}
