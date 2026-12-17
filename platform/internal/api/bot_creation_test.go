package api_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrequest"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam/lib/grn"
)

// memoryBotRequests holds what the Postgres store holds, in the same
// terms, so the routes are held against the store's contract. The
// store's own tests hold the contract against Postgres.
type memoryBotRequests struct {
	rows []botrequest.Request
}

func (m *memoryBotRequests) find(id string) *botrequest.Request {
	for i := range m.rows {
		if m.rows[i].ID == id {
			return &m.rows[i]
		}
	}
	return nil
}

func (m *memoryBotRequests) Ask(_ context.Context, o, by, person grn.GRN, name, soul string) (botrequest.Request, error) {
	r := botrequest.Request{
		ID: "req-" + strconv.Itoa(len(m.rows)+1), Organization: o, Person: person, PersonName: "Person",
		RequestedBy: by, RequestedByName: "Admin", Name: name, Soul: soul, State: botrequest.StateAsked,
		CreatedAt: time.Unix(0, 0).UTC(),
	}
	m.rows = append(m.rows, r)
	return r, nil
}

func (m *memoryBotRequests) ListByOrg(_ context.Context, o grn.GRN) ([]botrequest.Request, error) {
	var out []botrequest.Request
	for _, r := range m.rows {
		if r.Organization == o {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memoryBotRequests) ListByPerson(_ context.Context, p grn.GRN) ([]botrequest.Request, error) {
	var out []botrequest.Request
	for _, r := range m.rows {
		if r.Person == p {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memoryBotRequests) decide(id string, ok func(botrequest.Request) bool, to botrequest.State) (botrequest.Request, error) {
	r := m.find(id)
	if r == nil || !ok(*r) {
		return botrequest.Request{}, botrequest.ErrRequestNotFound
	}
	if r.State != botrequest.StateAsked {
		return botrequest.Request{}, botrequest.ErrNotAsked
	}
	r.State, r.DecidedAt = to, time.Unix(1, 0).UTC()
	if to == botrequest.StateAccepted {
		r.Bot = grn.New(r.Organization.Identifier, "bot", "made-"+r.ID)
	}
	return *r, nil
}

func (m *memoryBotRequests) Withdraw(_ context.Context, o grn.GRN, id string) (botrequest.Request, error) {
	return m.decide(id, func(r botrequest.Request) bool { return r.Organization == o }, botrequest.StateWithdrawn)
}

func (m *memoryBotRequests) Accept(_ context.Context, p grn.GRN, id string) (botrequest.Request, error) {
	return m.decide(id, func(r botrequest.Request) bool { return r.Person == p }, botrequest.StateAccepted)
}

func (m *memoryBotRequests) Refuse(_ context.Context, p grn.GRN, id string) (botrequest.Request, error) {
	return m.decide(id, func(r botrequest.Request) bool { return r.Person == p }, botrequest.StateRefused)
}

func newBotRequestFixture(t *testing.T) *registrationFixture {
	t.Helper()
	f := newRegistrationFixture(t)
	f.server.WithBotRequests(&memoryBotRequests{})
	f.allowed[permission{userGRNOf("admin-sub"), org.ActionBotRequest}] = true
	f.answers(func(q policydecision.Question) (bool, error) { return f.allowed[permission{q.Subject, q.Action}], nil })
	return f
}

func (f *registrationFixture) ask(t *testing.T, sub string) apigen.BotCreationRequest {
	t.Helper()
	body := `{"user":"` + userGRNOf(sub).String() + `","name":"Release helper","soul":"You keep the release notes."}`
	rec := f.do(t, "POST", f.path("/bot-creation-requests"), body, f.admin)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	return decodeBody[apigen.BotCreationRequest](t, rec)
}

// TestBotCreation_AnAdministratorAsksAndThePersonAccepts holds the whole
// handshake: the SOUL the organization wrote is what the person reads,
// accepting makes the bot, the bot is listed as the organization's, and
// an answer is final.
func TestBotCreation_AnAdministratorAsksAndThePersonAccepts(t *testing.T) {
	f := newBotRequestFixture(t)

	asked := f.ask(t, "member-sub")
	assert.Equal(t, apigen.BotCreationRequestStateAsked, asked.State)
	assert.Equal(t, apigen.BotCreationRequestOwnedByOrganization, asked.OwnedBy)
	assert.Nil(t, asked.Bot, "nothing exists before the person accepts")

	mine := decodeBody[apigen.BotCreationRequestList](t, f.do(t, "GET", "/me/bot-creation-requests", "", f.member)).Requests
	require.Len(t, mine, 1)
	assert.Equal(t, "You keep the release notes.", mine[0].Soul, "the person reads the SOUL the organization wrote")
	assert.Equal(t, f.slug, mine[0].Org)
	assert.Empty(t, decodeBody[apigen.BotCreationRequestList](t, f.do(t, "GET", "/me/bot-creation-requests", "", f.reader)).Requests,
		"another member reads nothing of it")
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", "/me/bot-creation-requests/"+asked.Id+"/accept", "", f.reader).Code,
		"another member cannot answer it")

	rec := f.do(t, "POST", "/me/bot-creation-requests/"+asked.Id+"/accept", "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	done := decodeBody[apigen.BotCreationRequest](t, rec)
	assert.Equal(t, apigen.BotCreationRequestStateAccepted, done.State)
	require.NotNil(t, done.Bot)
	assert.Contains(t, *done.Bot, "grn:"+f.slug+"/", "the bot is an identity of the organization, not of the person")
	assert.Equal(t, apigen.BotCreationRequestOwnedByOrganization, done.OwnedBy)

	listed := decodeBody[apigen.BotCreationRequestList](t, f.do(t, "GET", f.path("/bot-creation-requests"), "", f.admin)).Requests
	require.Len(t, listed, 1)
	require.NotNil(t, listed[0].Bot, "the organization lists the bot as its own")
	assert.Equal(t, apigen.BotCreationRequestOwnedByOrganization, listed[0].OwnedBy)

	assert.Equal(t, http.StatusConflict, f.do(t, "POST", "/me/bot-creation-requests/"+asked.Id+"/accept", "", f.member).Code, "not accepted twice")
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", "/me/bot-creation-requests/"+asked.Id+"/refuse", "", f.member).Code, "nor refused after")
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.path("/bot-creation-requests/"+asked.Id+"/withdraw"), "", f.admin).Code, "nor withdrawn after")
}

func TestBotCreation_TheAnswerIsRefusedOrWithdrawnAndCreatesNothing(t *testing.T) {
	f := newBotRequestFixture(t)

	refused := f.ask(t, "member-sub")
	rec := f.do(t, "POST", "/me/bot-creation-requests/"+refused.Id+"/refuse", "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.BotCreationRequest](t, rec)
	assert.Equal(t, apigen.BotCreationRequestStateRefused, got.State)
	assert.Nil(t, got.Bot)
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", "/me/bot-creation-requests/"+refused.Id+"/accept", "", f.member).Code,
		"a refused request is not accepted afterwards")

	withdrawn := f.ask(t, "member-sub")
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/bot-creation-requests/"+withdrawn.Id+"/withdraw"), "", f.member).Code,
		"the person cannot withdraw the organization's request")
	rec = f.do(t, "POST", f.path("/bot-creation-requests/"+withdrawn.Id+"/withdraw"), "", f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, apigen.BotCreationRequestStateWithdrawn, decodeBody[apigen.BotCreationRequest](t, rec).State)
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", "/me/bot-creation-requests/"+withdrawn.Id+"/accept", "", f.member).Code,
		"a withdrawn request is not accepted")
}

func TestBotCreation_OnlyAnAdministratorAsksAndReads(t *testing.T) {
	f := newBotRequestFixture(t)
	body := `{"user":"` + userGRNOf("member-sub").String() + `","name":"Helper","soul":"Helps."}`

	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/bot-creation-requests"), body, f.member).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/bot-creation-requests"), "", f.member).Code)
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "GET", "/me/bot-creation-requests", "", &http.Cookie{Name: "garam_session", Value: "bogus"}).Code)
}

func TestBotCreation_ARequestIsValidated(t *testing.T) {
	f := newBotRequestFixture(t)
	person := userGRNOf("member-sub").String()
	for name, body := range map[string]string{
		"no GRN":     `{"user":"nobody","name":"Helper","soul":"Helps."}`,
		"empty name": `{"user":"` + person + `","name":"  ","soul":"Helps."}`,
		"empty SOUL": `{"user":"` + person + `","name":"Helper","soul":" "}`,
		"NUL SOUL":   `{"user":"` + person + `","name":"Helper","soul":"a\u0000b"}`,
	} {
		assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", f.path("/bot-creation-requests"), body, f.admin).Code, name)
	}
}

func TestBotCreation_AServerWithoutTheStoreAnswersUnavailable(t *testing.T) {
	f := newFixture(t)
	cookie := f.sessionCookieFor(t, "member-sub", "Member")
	assert.Equal(t, http.StatusServiceUnavailable, f.do(t, "GET", "/me/bot-creation-requests", "", cookie).Code)
}

// TestBotCreation_AcceptingWaitsForTheBotsMark holds that the answer to
// an acceptance waits for the policy service to hold the new bot
// (ADR-0165), and that a refusal, which creates none, waits for nothing.
func TestBotCreation_AcceptingWaitsForTheBotsMark(t *testing.T) {
	f := newBotRequestFixture(t)
	gate := &recordingGate{}
	f.server.WithFeed(gate)

	refused := f.ask(t, "member-sub")
	require.Equal(t, http.StatusOK, f.do(t, "POST", "/me/bot-creation-requests/"+refused.Id+"/refuse", "", f.member).Code)
	assert.Empty(t, gate.marked, "a refusal raises no mark")

	asked := f.ask(t, "member-sub")
	rec := f.do(t, "POST", "/me/bot-creation-requests/"+asked.Id+"/accept", "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	bot := decodeBody[apigen.BotCreationRequest](t, rec).Bot
	require.NotNil(t, bot)
	require.Len(t, gate.marked, 1)
	assert.Equal(t, []policyfeed.Entity{{Type: policyfeed.BotType, ID: *bot}}, gate.marked[0])
}
