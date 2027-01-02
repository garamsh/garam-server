package api_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/botwait"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/product"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// rowsCowork answers a run whatever else an operation asks for.
type rowsCowork struct{ *runCowork }

func (rowsCowork) Templates(context.Context, grn.GRN) ([]document.Node, error) { return nil, nil }

func (rowsCowork) InRoom(context.Context, grn.GRN, string, string) (bool, error) { return true, nil }

func (rowsCowork) RoomMessages(context.Context, grn.GRN, string, listfilter.Page) (document.RoomMessagePage, error) {
	return document.RoomMessagePage{}, nil
}

func (rowsCowork) SharedWith(context.Context, string) ([]document.SharedPage, error) { return nil, nil }

func (s rowsCowork) ShareOn(context.Context, string, string) (document.CommentsOn, error) {
	return document.CommentsOn{Owner: "grn:root/iam/user/ada", Source: cleanPage}, nil
}

func (s rowsCowork) ChangeMemory(_ context.Context, _, _ grn.GRN, id string, _ document.NodeChange) (document.Node, error) {
	return s.nodes[id], nil
}

func (rowsCowork) Unfitted(context.Context, grn.GRN, string, func(*cowork.Sheet) cowork.Sheet) (map[string]string, error) {
	return nil, nil
}

func (s rowsCowork) ChangeSheet(_ context.Context, _ grn.GRN, _, id string, _ cowork.Sheet, _ int, _ map[string]string) (document.Node, error) {
	return s.nodes[id], nil
}

func (s rowsCowork) SetProperties(_ context.Context, _ grn.GRN, _, id string, _ int, _ map[string]json.RawMessage) (document.Node, error) {
	return s.nodes[id], nil
}

func (rowsCowork) MoveTask(context.Context, grn.GRN, string, string, document.TaskStep) error {
	return nil
}

func (rowsCowork) AnswerQuestion(context.Context, grn.GRN, string, string, string, *int, string) (*document.Asked, error) {
	return nil, nil
}

func (rowsCowork) WithdrawQuestion(context.Context, grn.GRN, string, string, string) (*document.Asked, error) {
	return nil, nil
}

type rowsWaits struct{ botwait.Store }

func (rowsWaits) List(context.Context, grn.GRN, grn.GRN, string, listfilter.Filter) ([]botwait.Wait, error) {
	return []botwait.Wait{{ID: uuid.NewString(), Outside: true}}, nil
}

type rowsChats struct{ chat.Store }

func (rowsChats) Participant(context.Context, grn.GRN, string) (bool, error) { return true, nil }

func (rowsChats) Parties(context.Context, grn.GRN, []string) (map[string]chat.Party, error) {
	return nil, nil
}

func (rowsChats) Conversations(context.Context, grn.GRN, string, listfilter.Page) (chat.ConversationPage, error) {
	return chat.ConversationPage{}, nil
}

func (rowsChats) Messages(context.Context, grn.GRN, string, string, bool, listfilter.Page) (chat.MessagePage, error) {
	return chat.MessagePage{}, nil
}

type rowsProducts struct{ product.Store }

func (rowsProducts) List(context.Context, grn.GRN) ([]product.Product, error) { return nil, nil }

type rowsReaders struct{ agentemail.Mailboxes }

func (rowsReaders) PolicyKnows(context.Context, grn.GRN) (bool, error) { return true, nil }

func (rowsReaders) MayRead(context.Context, grn.GRN, grn.GRN, grn.GRN) (bool, error) {
	return true, nil
}

type rowsEmail struct{}

func (rowsEmail) Threads(context.Context, grn.GRN, grn.GRN, agentemail.Folder, listfilter.Filter) ([]agentemail.Thread, error) {
	return []agentemail.Thread{{ID: uuid.New()}}, nil
}

func (rowsEmail) Thread(context.Context, grn.GRN, grn.GRN, uuid.UUID, listfilter.Filter) (agentemail.Thread, []agentemail.Message, *listfilter.Cursor, error) {
	return agentemail.Thread{ID: uuid.New()}, nil, nil, nil
}

// rowsAsked is a request for each operation that says itself what of its
// answer is marked: its route, with what is asked of it, and the body.
var rowsAsked = map[string]string{
	"GET /bots/{bot}/waits":                                                 ``,
	"GET /cowork/pages":                                                     ``,
	"POST /cowork/pages":                                                    `{"title":"Plan","parent":"PAGE"}`,
	"GET /cowork/pages/{page}":                                              ``,
	"PATCH /cowork/pages/{page}":                                            `{"version":1,"title":"Plan"}`,
	"PATCH /cowork/pages/{page}/properties":                                 `{"version":1,"properties":{"status":"doing"}}`,
	"PUT /cowork/pages/{page}/sheet":                                        `{"version":1,"properties":[],"views":[]}`,
	"POST /cowork/pages/{page}/views/{view}/query":                          `{"timeZone":"Asia/Seoul"}`,
	"GET /cowork/pages/{page}/blocks":                                       ``,
	"GET /cowork/pages/{page}/backlinks":                                    ``,
	"GET /cowork/page-search?q=plan":                                        ``,
	"GET /cowork/page-tree":                                                 ``,
	"GET /cowork/templates":                                                 ``,
	"GET /cowork/nodes/{node}/file":                                         ``,
	"GET /cowork/nodes/{node}/comments":                                     ``,
	"POST /cowork/nodes/{node}/comments":                                    `{"body":"said"}`,
	"PATCH /cowork/nodes/{node}/comments/{comment}":                         `{"body":"said"}`,
	"POST /cowork/uploads/{upload}/finish":                                  ``,
	"GET /cowork/memory-pages/{bot}":                                        ``,
	"POST /cowork/memory-pages/{bot}":                                       `{"title":"Memo"}`,
	"GET /cowork/memory-pages/{bot}/{page}":                                 ``,
	"PATCH /cowork/memory-pages/{bot}/{page}":                               `{"version":1,"title":"Memo"}`,
	"POST /registered-bots/{bot}/cowork/pages/{page}/runs":                  `{"outcome":"done"}`,
	"GET /cowork/nodes":                                                     ``,
	"POST /cowork/nodes":                                                    `{"name":"Plan","parent":"/","type":"page"}`,
	"GET /cowork/nodes/{node}":                                              ``,
	"PATCH /cowork/nodes/{node}":                                            `{"name":"Plan"}`,
	"GET /cowork/nodes/{node}/backlinks":                                    ``,
	"GET /cowork/search?q=plan":                                             ``,
	"GET /cowork/tree":                                                      ``,
	"GET /cowork/memory/{bot}":                                              ``,
	"POST /cowork/memory/{bot}":                                             `{"name":"Memo","parent":"/","type":"page"}`,
	"GET /cowork/memory/{bot}/{node}":                                       ``,
	"PATCH /cowork/memory/{bot}/{node}":                                     `{"body":"Memo"}`,
	"POST /registered-bots/{bot}/cowork/nodes/{node}/runs":                  `{"outcome":"done"}`,
	"GET /tasks?link=PERSON":                                                ``,
	"GET /bots/{bot}/tasks":                                                 ``,
	"GET /work/waiting":                                                     ``,
	"GET /bots/{bot}/finished-tasks":                                        ``,
	"GET /bots/{bot}/inbox":                                                 ``,
	"POST /links/preview":                                                   `{"links":["grn:ORG/iam/document/PAGE"]}`,
	"GET /page-tasks?page=PAGE":                                             ``,
	"GET /tasks/{task}":                                                     ``,
	"PATCH /tasks/{task}":                                                   `{"version":1,"title":"Count"}`,
	"POST /tasks":                                                           `{"id":"NEW","title":"Count","assignee":"PERSON"}`,
	"PUT /tasks/{task}/readers":                                             `{"version":1,"readers":[]}`,
	"PUT /tasks/{task}/helpers":                                             `{"version":1,"helpers":[]}`,
	"POST /tasks/{task}/links":                                              `{"version":1,"link":"grn:ORG/iam/document/PAGE"}`,
	"DELETE /tasks/{task}/links?version=1&link=grn:ORG/iam/document/PAGE":   ``,
	"GET /tasks/{task}/moves":                                               ``,
	"POST /tasks/{task}/moves":                                              `{"move":"finish","over":"x"}`,
	"GET /tasks/{task}/questions":                                           ``,
	"POST /tasks/{task}/questions/{question}/answer":                        `{"words":"Yes"}`,
	"POST /tasks/{task}/questions/{question}/withdraw":                      ``,
	"GET /tasks/{task}/comments":                                            ``,
	"POST /tasks/{task}/comments":                                           `{"id":"NEW","body":"said"}`,
	"PATCH /tasks/{task}/comments/{comment}":                                `{"body":"said"}`,
	"GET /registered-bots/{bot}/mail":                                       ``,
	"GET /registered-bots/{bot}/chat":                                       ``,
	"GET /registered-bots/{bot}/chat/messages?with=PERSON":                  ``,
	"GET /registered-bots/{bot}/cowork/nodes/{node}/room/messages":          ``,
	"GET /registered-bots/{bot}/cowork/shared":                              ``,
	"GET /registered-bots/{bot}/cowork/shared/{share}/comments":             ``,
	"POST /registered-bots/{bot}/cowork/shared/{share}/comments":            `{"body":"said"}`,
	"PATCH /registered-bots/{bot}/cowork/shared/{share}/comments/{comment}": `{"body":"said"}`,
	"GET /products":                                                         ``,
	"POST /bots/{bot}/connection-calls":                                     `{"requestId":"NEW","connection":"drive","tool":"search","arguments":{}}`,
	"GET /bots/{bot}/connection-calls/{call}":                               ``,
	"GET /bots/{bot}/email/threads":                                         ``,
	"GET /bots/{bot}/email/threads/{thread}":                                ``,
	"GET /bots/{bot}/email/sends":                                           ``,
	"GET /bots/{bot}/email/sends/{send}":                                    ``,
	"GET /bots/{bot}/email/sends/{send}/attachments/{attachment}":           ``,
	"POST /cowork/nodes/{node}/live/updates":                                `{"update":"AAA="}`,
	"POST /cowork/pages/{page}/live/updates":                                `{"update":"AAA="}`,
	"PUT /cowork/pages/{page}/versions/{version}/name":                      `{"name":"first"}`,
}

// TestRun_EveryOperationThatGivesRowsAnswersARun holds that no route
// which says itself what is marked forgets to: an answer it said nothing
// of is held back.
func TestRun_EveryOperationThatGivesRowsAnswersARun(t *testing.T) {
	d, tasks := newRunTasks(t)
	d.declared(t, d.slug)
	tasks.now, tasks.written = taskOf(4, false), taskOf(5, false)
	d.store.versions = []document.NodeVersion{{Version: 1}}
	board := d.store.nodes[cleanPage]
	board.Sheet = &cowork.Sheet{Views: []cowork.View{{ID: "all", Name: "All", Layout: cowork.LayoutTable}}}
	d.store.nodes[cleanPage] = board
	d.f.server.WithCowork(rowsCowork{d.store}).WithChat(rowsChats{}).WithProducts(rowsProducts{}).WithWaits(rowsWaits{}).
		WithLive(&liveStub{}, feedStub{events: make(chan document.LiveEvent)}).
		WithConnectionCalls(callsOver(&answeredCalls{}, d.held)).
		WithAgentEmail(agentemail.NewRecipients(rowsReaders{}), nil).WithEmailReading(rowsEmail{}).
		WithEmailSends(&agentemail.Outbound{Sends: listedSends{read: new(int)}, Logger: slog.New(slog.DiscardHandler)})
	// A bot's email is read only where who asked in its run may read it.
	d.held.askers = []string{userGRNOf("member-sub").String()}

	var named []string
	for _, route := range api.RowOperations() {
		// A new organization's tasks have moved, so the old paths give no
		// rows; each has its new one in the list.
		if _, path, _ := strings.Cut(route, " "); api.IsOldTaskPath(path) {
			continue
		}
		named = append(named, strings.Replace(route, "/v1/orgs/{org}", "", 1))
	}
	var asked []string
	for route := range rowsAsked {
		route, _, _ = strings.Cut(route, "?")
		asked = append(asked, route)
	}
	assert.ElementsMatch(t, named, asked)

	for route, body := range rowsAsked {
		method, path, said := d.asked(route, body)
		for who, run := range map[string]botrun.Standing{"by itself": byItself, "by a person": byPerson} {
			rec := d.as(t, run, method, path, said)
			// Every email bears the mark, which such a run is refused.
			one := route == "GET /bots/{bot}/email/threads/{thread}" || strings.HasPrefix(route, "GET /bots/{bot}/email/sends/")
			if one && run.Kind.ByItself() {
				assert.Equal(t, http.StatusForbidden, rec.Code, "%s %s: %s", route, who, rec.Body.String())
				continue
			}
			assert.Contains(t, []int{http.StatusOK, http.StatusCreated}, rec.Code, "%s %s: %s", route, who, rec.Body.String())
		}
	}
}

// asked is the request the fixture makes of route, sending body.
func (d runReading) asked(route, body string) (method, path, sent string) {
	said := strings.NewReplacer("PERSON", userGRNOf("member-sub").String(), "NEW", uuid.NewString(), "PAGE", cleanPage, "ORG", d.f.slug)
	method, path, _ = strings.Cut(route, " ")
	page := cleanPage
	if strings.Contains(path, "/memory") {
		page = cleanMemo
	}
	path = said.Replace(strings.NewReplacer("{bot}", d.slug, "{page}", page, "{node}", page, "{task}", uuid.NewString(),
		"{upload}", "u1", "{comment}", "c1", "{question}", "q1", "{share}", "s1", "{version}", "1", "{view}", "all", "{call}", uuid.NewString(), "{thread}", uuid.NewString(), "{send}", uuid.NewString(), "{attachment}", "1").Replace(path))
	return method, path, said.Replace(body)
}

// TestRun_EachOperationSaysWhatKeepsItToWhoAsked: a new operation of a
// bot's says how ADR-0475 decision 6 is kept on it.
func TestRun_EachOperationSaysWhatKeepsItToWhoAsked(t *testing.T) {
	all, own, _ := api.HeldOperations()
	assert.ElementsMatch(t, api.BotOperations(), all)
	assert.NotEmpty(t, own)
}

// TestRun_ARunOthersAskedInIsRefusedWhatIsTheBotsOwn calls each operation
// that is the bot's own in a run somebody beside its owner asked in.
func TestRun_ARunOthersAskedInIsRefusedWhatIsTheBotsOwn(t *testing.T) {
	d := newRunReading(t)
	d.f.withEveryStore()
	d.runs.askers = []string{userGRNOf("member-sub").String(), userGRNOf("outsider-sub").String()}
	_, own, _ := api.HeldOperations()
	// What gives the bot's own mail, chats and what was shared with it is
	// among them, named here so that none leaves them unnoticed.
	bot := "/v1/orgs/{org}/registered-bots/{bot}/"
	for _, read := range []string{"mail", "chat", "chat/messages", "cowork/nodes/{node}/room/messages",
		"cowork/tasks", "cowork/notices", "cowork/shared", "cowork/shared/{share}", "cowork/shared/{share}/comments"} {
		assert.Contains(t, own, "GET "+bot+read)
	}
	assert.Contains(t, own, "GET /v1/orgs/{org}/seat-mail")
	for _, route := range own {
		full, _, _ := strings.Cut(route, "?")
		method, path, body := d.asked(strings.Replace(full, "/v1/orgs/{org}", "", 1), rowsAsked[strings.Replace(route, "/v1/orgs/{org}", "", 1)])
		// Those under no organization take no run.
		if strings.HasPrefix(path, "/v1/") {
			continue
		}
		for _, run := range []botrun.Standing{byItself, byPerson} {
			rec := d.as(t, run, method, path, body)
			assert.GreaterOrEqual(t, rec.Code, http.StatusBadRequest, "%s: %s", route, rec.Body.String())
			if _, there := rowsAsked[strings.Replace(route, "/v1/orgs/{org}", "", 1)]; there {
				assert.Equal(t, http.StatusNotFound, rec.Code, "%s: %s", route, rec.Body.String())
				assert.Contains(t, rec.Body.String(), "who asked", "%s", route)
			}
		}
	}
}

// TestRun_ARunIsGivenNoPageOneWhoAskedMayNotRead calls each operation the
// policy service keeps that gives something, with one who asked whom it
// refuses everything: no answer names a page.
func TestRun_ARunIsGivenNoPageOneWhoAskedMayNotRead(t *testing.T) {
	d := newRunReading(t)
	refused := userGRNOf("outsider-sub")
	d.runs.askers = []string{refused.String()}
	d.f.probe = func(q policydecision.Question) bool { return q.Subject != refused && q.Actor != refused }
	d.f.grants = d.f.probe
	_, _, policy := api.HeldOperations()
	called := 0
	for _, route := range policy {
		short := strings.Replace(route, "/v1/orgs/{org}", "", 1)
		body, there := rowsAsked[short]
		if !there {
			continue
		}
		called++
		method, path, sent := d.asked(short, body)
		rec := d.as(t, byItself, method, path, sent)
		for _, title := range []string{"Clean", "Theirs", "Their memo", "Above", "their words"} {
			assert.NotContains(t, rec.Body.String(), `"`+title+`"`, "%s: %d %s", route, rec.Code, rec.Body.String())
		}
	}
	require.NotZero(t, called)
}

// TestRun_AWriteOfATaskAnswersWhatWasSentAndMarksNoRun holds the writes
// of a page's task, whose words garam keeps no mark of each.
func TestRun_AWriteOfATaskAnswersWhatWasSentAndMarksNoRun(t *testing.T) {
	d := newRunReading(t)
	theirs := d.store.nodes[cleanPage]
	theirs.Title = "Their title"
	d.store.nodes[cleanPage] = theirs
	d.f.server.WithCowork(rowsCowork{d.store})
	one := "/cowork/pages/" + cleanPage
	for path, body := range map[string]string{
		"/cowork/tasks": `{"title":"Count"}`, one + "/task/moves": `{"move":"finish","over":"x"}`,
		one + "/questions/q/answer": `{"words":"Yes"}`, one + "/questions/q/withdraw": "",
	} {
		for who, run := range map[string]botrun.Standing{"by itself": byItself, "by a person": byPerson} {
			rec := d.as(t, run, http.MethodPost, path, body)
			assert.Less(t, rec.Code, http.StatusMultipleChoices, "%s %s: %s", path, who, rec.Body.String())
			assert.NotContains(t, rec.Body.String(), "Their title", "%s %s", path, who)
			assert.Empty(t, d.held.marked, "%s %s", path, who)
		}
	}
}

// TestRun_AQuestionThatIsNotOpenIsNotToldToARun: the refusal of an answer
// tells a person the question and what became of it.
func TestRun_AQuestionThatIsNotOpenIsNotToldToARun(t *testing.T) {
	d := newRunReading(t)
	d.f.server.WithCowork(answeredCowork{rowsCowork{d.store}})
	rec := d.as(t, byPerson, http.MethodPost, "/cowork/pages/"+cleanPage+"/questions/q/answer", `{"words":"Yes"}`)
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "Their question")
	assert.Empty(t, d.held.marked)
}

type answeredCowork struct{ rowsCowork }

func (answeredCowork) AnswerQuestion(context.Context, grn.GRN, string, string, string, *int, string) (*document.Asked, error) {
	return &document.Asked{ID: "q", Question: cowork.Question{Text: "Their question"}, Answer: &document.Answered{Words: "No"}}, document.ErrAnswered
}

// TestRun_AMarkedParentIsReadOnceForAList: a list names the fields of a
// node by the page above it.
func TestRun_AMarkedParentIsReadOnceForAList(t *testing.T) {
	d := newRunReading(t)
	d.store.nodes = map[string]document.Node{topPage: d.store.nodes[topPage]}
	for i := range 5 {
		id := uuid.NewString()
		d.store.nodes[id] = document.Node{ID: id, Title: "Clean", Kind: document.NodePage, Version: 1, Parent: topPage, Position: string(rune('a' + i))}
	}
	counted := &countedCowork{runCowork: d.store}
	d.f.server.WithCowork(counted)
	for who, run := range map[string]botrun.Standing{"by itself": byItself, "by a person": byPerson} {
		counted.read = 0
		rec := d.as(t, run, http.MethodGet, "/cowork/tree", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.GreaterOrEqual(t, len(decodeBody[apigen.CoworkNodeList](t, rec).Nodes), 5, who)
		assert.LessOrEqual(t, counted.read, 1, who)
	}
}

type countedCowork struct {
	*runCowork
	read int
}

func (s *countedCowork) Node(ctx context.Context, org grn.GRN, id string) (document.Node, error) {
	if id == topPage {
		s.read++
	}
	return s.runCowork.Node(ctx, org, id)
}

// elsewhere is a store in which every page is in another bot's memory.
type elsewhere struct{ rowsCowork }

func (elsewhere) MemoryOf(context.Context, grn.GRN, string) (string, string, error) {
	return "post", "", nil
}

// TestRun_ABotReachesItsMemoryInARunWhoAskedCouldNotReadIt: what is in the
// bot's memory is not asked of who asked, and what is not in it is.
func TestRun_ABotReachesItsMemoryInARunWhoAskedCouldNotReadIt(t *testing.T) {
	outsider := userGRNOf("outsider-sub")
	refusing := func(t *testing.T) runReading {
		t.Helper()
		d := newRunReading(t)
		d.runs.askers = []string{outsider.String()}
		refuse := func(q policydecision.Question) bool { return q.Subject != outsider }
		d.f.probe, d.f.grants = refuse, refuse
		d.f.server.WithCowork(rowsCowork{d.store})
		return d
	}
	t.Run("its own", func(t *testing.T) {
		d := refusing(t)
		assert.Equal(t, []string{"Memo"}, titlesIn(t, d.as(t, byItself, http.MethodGet, "/cowork/memory-pages/"+d.slug, "")))
		for route, body := range rowsAsked {
			if !strings.Contains(route, "/cowork/memory") {
				continue
			}
			method, path, sent := d.asked(route, body)
			rec := d.as(t, byItself, method, path, sent)
			assert.Contains(t, []int{http.StatusOK, http.StatusCreated}, rec.Code, "%s: %s", route, rec.Body.String())
		}
		rec := d.as(t, byItself, http.MethodGet, "/cowork/pages/"+cleanPage, "")
		assert.GreaterOrEqual(t, rec.Code, http.StatusBadRequest, rec.Body.String())
	})
	t.Run("a page of another's", func(t *testing.T) {
		d := refusing(t)
		d.f.server.WithCowork(elsewhere{rowsCowork{d.store}})
		assert.Empty(t, titlesIn(t, d.as(t, byItself, http.MethodGet, "/cowork/memory-pages/"+d.slug, "")))
	})
}

// TestRun_ManagingSkillsAnswersABotWhyItMayNot: the routes that say
// themselves why a bot may not are left to say it.
func TestRun_ManagingSkillsAnswersABotWhyItMayNot(t *testing.T) {
	d := newRunReading(t)
	d.f.withEveryStore()
	d.runs.askers = []string{userGRNOf("member-sub").String(), userGRNOf("outsider-sub").String()}
	skill := "/skills/" + uuid.NewString()
	for route, body := range map[string]string{
		"POST " + skill + "/versions": `{}`,
		"PATCH " + skill:              `{}`,
		"DELETE " + skill:             ``,
		"POST /skills/public":         `{}`,
	} {
		method, path, _ := strings.Cut(route, " ")
		run := byPerson
		run.ID = uuid.NewString()
		d.runs.standing[run.ID] = run
		rec := d.send(t, method, d.f.path(path), body, d.issueRun(t, run.ID, org.ActionBotConfigure, org.ActionDocumentRead, org.ActionDocumentWrite), d.proving)
		assert.Equal(t, http.StatusForbidden, rec.Code, "%s: %s", route, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "only a person", route)
	}
}
