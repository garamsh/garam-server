package api_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// limitedCalls refuses each call as one past the bot's calls a minute.
type limitedCalls struct{ answeredCalls }

func (s *limitedCalls) ByRequest(context.Context, grn.GRN, grn.GRN, uuid.UUID) (connection.Call, bool, error) {
	return connection.Call{}, false, &operator.Exceeded{}
}

type botCalling struct {
	runReading
	marker *heldRuns
}

func newBotCalling(t *testing.T) botCalling {
	t.Helper()
	d := newRunReading(t)
	d.f.server.WithConnectionCalls(callsOver(&answeredCalls{}, d.held))
	return botCalling{runReading: d, marker: d.held}
}

func (d botCalling) route(rest string) string { return "/bots/" + d.bot.Identifier + rest }

func aCall(why string) string {
	return `{"requestId":"` + uuid.NewString() + `","connection":"drive","tool":"search","arguments":{},"why":"` +
		why + `"}`
}

// TestBotConnectionCall_OnlyARunThatMayReachesTheRoutes holds ADR-0477
// decision 6: the bot of the path, its token naming the scope and a run,
// and the run of a kind that may use connections.
func TestBotConnectionCall_OnlyARunThatMayReachesTheRoutes(t *testing.T) {
	d := newBotCalling(t)
	tools, calls := d.route("/connection-tools"), d.route("/connection-calls")
	one := calls + "/" + uuid.NewString()
	routes := []struct{ method, path, body string }{
		{http.MethodPost, calls, aCall("")},
		{http.MethodGet, one, ""},
	}
	for _, kind := range []botrun.Kind{botrun.KindChat, botrun.KindOwner, botrun.KindGiven,
		botrun.KindAutomation, botrun.KindWait, botrun.KindSlack} {
		rec := d.as(t, botrun.Standing{Kind: kind}, http.MethodPost, calls, aCall(""))
		assert.Equal(t, http.StatusOK, rec.Code, "%s: %s", kind, rec.Body)
	}
	for _, r := range append(routes, struct{ method, path, body string }{http.MethodGet, tools, ""}) {
		rec := d.as(t, botrun.Standing{Kind: "a-kind-added-later"}, r.method, r.path, r.body)
		assert.Equal(t, http.StatusForbidden, rec.Code, "%s: %s", r.path, rec.Body)
		assert.Contains(t, rec.Body.String(), "bot.run_restricted", r.path)

		unnamed := d.send(t, r.method, d.f.path(r.path), r.body, d.issueFor(t, d.bot, "iam:bot.tool-call"), d.proving)
		assert.Contains(t, unnamed.Body.String(), "bot.no_run", r.path)

		// A run that may, and a token that names no scope of the routes.
		run := uuid.NewString()
		d.runs.standing[run] = botrun.Standing{Kind: botrun.KindOwner, ID: run}
		unscoped := d.send(t, r.method, d.f.path(r.path), r.body, d.issueRun(t, run, "iam:document.read"), d.proving)
		assert.Equal(t, http.StatusForbidden, unscoped.Code, "%s: %s", r.path, unscoped.Body)
		assert.NotContains(t, unscoped.Body.String(), "bot.", r.path)

		others := strings.Replace(r.path, d.bot.Identifier, "another", 1)
		rec = d.as(t, byPerson, r.method, others, r.body)
		assert.Equal(t, http.StatusNotFound, rec.Code, "%s: %s", others, rec.Body)
	}
}

func TestBotConnectionCall_ACallIsHeldToItsShape(t *testing.T) {
	d := newBotCalling(t)
	calls := d.route("/connection-calls")
	post := func(body string) int { return d.as(t, byPerson, http.MethodPost, calls, body).Code }

	assert.Equal(t, http.StatusOK, post(aCall(strings.Repeat("가", 500))))
	assert.Equal(t, http.StatusBadRequest, post(aCall(strings.Repeat("a", 501))))
	assert.Equal(t, http.StatusBadRequest, post(strings.Replace(aCall(""), `"drive"`, `"dri ve"`, 1)))
	assert.Equal(t, http.StatusBadRequest, post(strings.Replace(aCall(""), `"search"`,
		`"`+strings.Repeat("s", 129)+`"`, 1)))
	assert.Equal(t, http.StatusBadRequest, post(`{"connection":"drive","tool":"search","arguments":{}}`))
}

// TestBotConnectionCall_WordsOfAServiceGoToAMarkedRunAlone holds ADR-0475
// decision 5 for what a service answered.
func TestBotConnectionCall_WordsOfAServiceGoToAMarkedRunAlone(t *testing.T) {
	d := newBotCalling(t)
	rec := d.as(t, byPerson, http.MethodPost, d.route("/connection-calls"), aCall(""))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "their words")
	assert.NotEmpty(t, d.marker.marked)
	assert.NotContains(t, rec.Body.String(), `"presses"`)
	assert.NotContains(t, rec.Body.String(), `"arguments"`)
}

func TestBotConnectionCall_PastItsCallsABotIsToldSo(t *testing.T) {
	d := newBotCalling(t)
	d.f.server.WithConnectionCalls(callsOver(&limitedCalls{}, d.held))

	rec := d.as(t, byPerson, http.MethodPost, d.route("/connection-calls"), aCall(""))

	assert.Equal(t, http.StatusTooManyRequests, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "connection.call_limit")
}

// personsAlone refuses every request as a connection for a person's work.
type personsAlone struct{ answeredCalls }

func (s *personsAlone) ByRequest(context.Context, grn.GRN, grn.GRN, uuid.UUID) (connection.Call, bool, error) {
	return connection.Call{}, false, connection.ErrPersonOnly
}

func TestBotConnectionCall_AConnectionForAPersonsWorkIsForbidden(t *testing.T) {
	d := newBotCalling(t)
	d.f.server.WithConnectionCalls(callsOver(&personsAlone{}, d.held))

	rec := d.as(t, byPerson, http.MethodPost, d.route("/connection-calls"), aCall(""))

	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "connection.person_only")
}

// unanswered refuses every request as one nobody answers for.
type unanswered struct{ answeredCalls }

func (s *unanswered) ByRequest(context.Context, grn.GRN, grn.GRN, uuid.UUID) (connection.Call, bool, error) {
	return connection.Call{}, false, connection.ErrNobody
}

// TestBotConnectionCall_ThatNobodyAnswersIsToldToWhoMayConfigureTheBot
// holds ADR-0483 decision 7: the call is refused whether or not they
// could be told.
func TestBotConnectionCall_ThatNobodyAnswersIsToldToWhoMayConfigureTheBot(t *testing.T) {
	d := newBotCalling(t)
	store := newMemConnections()
	d.f.server.WithConnections(connection.NewService(store, connection.Config{})).
		WithConnectionCalls(callsOver(&unanswered{}, d.held))
	call := func() {
		t.Helper()
		rec := d.as(t, byPerson, http.MethodPost, d.route("/connection-calls"), aCall(""))
		assert.Contains(t, rec.Body.String(), "connection.nobody_answers", "%d", rec.Code)
	}

	call()
	require.NotEmpty(t, store.unanswered)
	for _, told := range store.unanswered {
		assert.Equal(t, d.bot, told.Bot)
	}

	asked := 0
	d.f.grants = func(q policydecision.Question) bool {
		if q.Action == org.ActionBotConfigure {
			asked++
		}
		return true
	}
	d.f.probe = d.f.grants
	call()
	assert.Zero(t, asked, "once told, who may configure is asked no more")

	store.unanswered, store.telling = nil, errors.New("no inbox")
	call()
	assert.Positive(t, asked)

	store.unanswered = nil
	d.f.grants = func(q policydecision.Question) bool { return q.Action != org.ActionBotConfigure }
	d.f.probe = d.f.grants
	call()
	assert.Empty(t, store.unanswered, "nobody may configure the bot")
}

// brokenMarker marks no run.
type brokenMarker struct{}

func (brokenMarker) Mark(context.Context, string) error { return errors.New("no mark") }

func TestBotConnectionCall_ARunThatCannotBeMarkedIsToldNoWords(t *testing.T) {
	d := newBotCalling(t)
	d.f.server.WithConnectionCalls(callsOver(&answeredCalls{}, brokenMarker{}))

	rec := d.as(t, byPerson, http.MethodPost, d.route("/connection-calls"), aCall(""))

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "their words")
}
