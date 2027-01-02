package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// heldRuns keeps what the routes asked of the runs, and answers run and
// err.
type heldRuns struct {
	begun  map[string]bool
	fault  error
	starts []botrun.Start
	since  map[grn.GRN]time.Time

	run      botrun.Standing
	askers   []string
	err      error
	began    []botrun.Beginning
	renewed  []bool
	ended    []botrun.Ending
	sessions []string
	marked   []string
	// forgot is what was asked to be forgotten, each with whose it is.
	forgot [][]grn.GRN
}

// The board of runs is the integration suite's to hold.
func (h *heldRuns) Shown(context.Context, botrun.ShownQuery) ([]botrun.Shown, error) {
	return nil, h.fault
}

func (h *heldRuns) Starts(context.Context, grn.GRN, []string) ([]botrun.Start, error) {
	return h.starts, h.fault
}

func (h *heldRuns) One(context.Context, grn.GRN, grn.GRN, string, botrun.Viewer) (botrun.Shown, error) {
	return botrun.Shown{}, botrun.ErrNotFound
}

func (h *heldRuns) ForStop(context.Context, grn.GRN, grn.GRN, string, grn.GRN) (botrun.ToStop, error) {
	return botrun.ToStop{}, h.fault
}

func (h *heldRuns) Stop(context.Context, string) error { return h.fault }

func (h *heldRuns) Restart(context.Context, string) error { return h.fault }

func (r *heldRuns) Askers(context.Context, string) ([]string, error) { return r.askers, r.err }

func (r *heldRuns) ForgetInstance(_ context.Context, org, instance grn.GRN) error {
	r.forgot = append(r.forgot, []grn.GRN{org, instance})
	return r.err
}

func (r *heldRuns) ForgetBot(_ context.Context, org, bot, owner grn.GRN) error {
	r.forgot = append(r.forgot, []grn.GRN{org, bot, owner})
	return r.err
}

func (r *heldRuns) Begun(_ context.Context, bot grn.GRN) (bool, error) {
	return r.begun[bot.String()], r.fault
}

func (r *heldRuns) Since(context.Context, []grn.GRN) (map[grn.GRN]time.Time, error) {
	return r.since, r.fault
}

func (r *heldRuns) Begin(_ context.Context, b botrun.Beginning) (botrun.Standing, error) {
	r.began = append(r.began, b)
	return r.run, r.err
}

func (r *heldRuns) Renew(_ context.Context, _ string, _ grn.GRN, session string, outside bool) (botrun.Standing, error) {
	r.renewed, r.sessions = append(r.renewed, outside), append(r.sessions, session)
	return r.run, r.err
}

func (r *heldRuns) Mark(_ context.Context, id string) error {
	r.marked = append(r.marked, id)
	return r.err
}

func (r *heldRuns) End(_ context.Context, _ string, _ grn.GRN, session string, how botrun.Ending) error {
	r.ended, r.sessions = append(r.ended, how), append(r.sessions, session)
	return r.err
}

// standingRuns is the runs the issuer reads, by their IDs.
type standingRuns struct {
	askers []string
	botrun.Runs
	mu       sync.Mutex
	standing map[string]botrun.Standing
	// names has every place be one that names its runs.
	names bool
}

// Asked names whom the test says asked.
func (r *standingRuns) Asked(context.Context, string, grn.GRN, grn.GRN) ([]botrun.Asker, error) {
	var asked []botrun.Asker
	for _, who := range r.askers {
		// The bot of the tests is member-sub's.
		asked = append(asked, botrun.Asker{Who: who, Subject: who, Owns: who == userGRNOf("member-sub").String()})
	}
	return asked, nil
}

func (r *standingRuns) Standing(_ context.Context, id string, _ grn.GRN, _ botrun.Place) (botrun.Standing, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	held, ok := r.standing[id]
	if !ok {
		return botrun.Standing{}, botrun.ErrOver
	}
	return held, nil
}

// end has the run id stand no more.
func (r *standingRuns) end(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.standing, id)
}

func (r *standingRuns) Names(context.Context, botrun.Place) (bool, error) { return r.names, nil }
func (r *standingRuns) Named(context.Context, botrun.Place) error         { return nil }

// runFixture is a registered bot whose owner is the member, and the
// runs.
func runFixture(t *testing.T) (*registrationFixture, *heldRuns, apigen.RegisteredBot) {
	t.Helper()
	f := newRegistrationFixture(t)
	runs := &heldRuns{begun: map[string]bool{}, run: botrun.Standing{ID: uuid.NewString(), Kind: botrun.KindOwner, Outside: true}}
	f.server.WithBotRuns(runs)
	bot, _ := f.activeBot(t)
	return f, runs, bot
}

// TestBeginBotRun_IsTheOwnersOwn holds ADR-0475 decision 2: the owner's
// session begins a run of their own bot, for one thing, and nobody else
// does.
func TestBeginBotRun_IsTheOwnersOwn(t *testing.T) {
	f, runs, bot := runFixture(t)
	path, id, after := f.botPath(bot, "/runs"), uuid.NewString(), uuid.NewString()

	rec := f.do(t, "POST", path, `{"id":"`+id+`","owner":true}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.BotRunHeld](t, rec)
	assert.Equal(t, runs.run.ID, got.Run.String())
	assert.Equal(t, apigen.BotRunOwner, got.Kind)
	assert.True(t, got.Outside)
	assert.False(t, got.Stop)
	require.Len(t, runs.began, 1)
	b := runs.began[0]
	session, err := f.sessions.Get(testCtx(t), f.member.Value)
	require.NoError(t, err)
	assert.Equal(t, botrun.Beginning{Org: orgGRNOf(f.slug), Bot: b.Bot, Owner: userGRNOf("member-sub"), Session: session.ID, Request: id}, b)
	assert.Equal(t, bot.Grn, b.Bot.String())

	require.Equal(t, http.StatusOK, f.do(t, "POST", path, `{"id":"`+id+`","after":"`+after+`","outside":true}`, f.member).Code)
	assert.Equal(t, after, runs.began[1].After)
	assert.True(t, runs.began[1].Outside)

	require.Equal(t, http.StatusOK, f.do(t, "POST", path, `{"id":"`+id+`","owner":true,"byPerson":true}`, f.member).Code)
	assert.True(t, runs.began[2].ByPerson)
	require.Equal(t, http.StatusOK, f.do(t, "POST", path, `{"id":"`+id+`","owner":true,"byPerson":false}`, f.member).Code)
	assert.False(t, runs.began[3].ByPerson)

	for _, cookie := range []*http.Cookie{f.admin, f.reader} {
		assert.Equal(t, http.StatusNotFound, f.do(t, "POST", path, `{"id":"`+id+`","owner":true}`, cookie).Code)
	}
	for body, want := range map[string]int{
		`{"id":"` + id + `"}`:                                          http.StatusBadRequest,
		`{"id":"` + id + `","owner":false}`:                            http.StatusBadRequest,
		`{"owner":true}`:                                               http.StatusBadRequest,
		`{"id":"` + id + `","owner":true,"after":"` + after + `"}`:     http.StatusBadRequest,
		`{"id":"` + id + `","owner":true,"rows":["a"]}`:                http.StatusBadRequest,
		`{"id":"` + id + `","rows":[]}`:                                http.StatusBadRequest,
		`{"id":"` + id + `","after":"` + after + `","byPerson":true}`:  http.StatusBadRequest,
		`{"id":"` + id + `","after":"` + after + `","byPerson":false}`: http.StatusBadRequest,
		`{"id":"` + id + `","rows":["a"],"byPerson":true}`:             http.StatusBadRequest,
		`{"id":"` + id + `","rows":["a"]}`:                             http.StatusServiceUnavailable,
	} {
		assert.Equal(t, want, f.do(t, "POST", path, body, f.member).Code, body)
	}
	assert.Len(t, runs.began, 4, "nothing refused began one")

	runs.err = botrun.ErrState
	rec = f.do(t, "POST", path, `{"id":"`+id+`","owner":true}`, f.member)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Contains(t, rec.Body.String(), "bot.run_state")
}

// TestBotRun_ABotSwitchedOffBeginsAndRenewsNone, and its runs are ended
// all the same.
func TestBotRun_ABotSwitchedOffBeginsAndRenewsNone(t *testing.T) {
	f, runs, bot := runFixture(t)
	run := f.botPath(bot, "/runs/"+runs.run.ID)
	g, err := grn.Parse(bot.Grn)
	require.NoError(t, err)
	_, err = f.switches.SetSwitch(testCtx(t), orgGRNOf(f.slug), g, true)
	require.NoError(t, err)

	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.botPath(bot, "/runs"), `{"id":"`+uuid.NewString()+`","owner":true}`, f.member).Code)
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", run+"/renew", `{}`, f.member).Code)
	assert.Empty(t, runs.began)
	assert.Empty(t, runs.renewed)
	assert.Equal(t, http.StatusNoContent, f.do(t, "POST", run+"/end", `{"how":"stopped"}`, f.member).Code)
}

// TestRenewBotRun_SaysHowTheRunStands holds the renewal's answers: the
// mark is passed on, a run that is over is a conflict to its own desktop
// and not a token refused, and another's is not found.
func TestRenewBotRun_SaysHowTheRunStands(t *testing.T) {
	f, runs, bot := runFixture(t)
	path := f.botPath(bot, "/runs/"+runs.run.ID+"/renew")
	runs.run.Stopping = true
	rec := f.do(t, "POST", path, `{"outside":true}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.True(t, decodeBody[apigen.BotRunHeld](t, rec).Stop)
	require.Equal(t, http.StatusOK, f.do(t, "POST", path, `{}`, f.member).Code)
	assert.Equal(t, []bool{true, false}, runs.renewed)
	session, err := f.sessions.Get(testCtx(t), f.member.Value)
	require.NoError(t, err)
	assert.Equal(t, []string{session.ID, session.ID}, runs.sessions)

	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", path, `{}`, f.admin).Code)
	assert.Len(t, runs.renewed, 2)

	runs.err = botrun.ErrOver
	rec = f.do(t, "POST", path, `{}`, f.member)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Contains(t, rec.Body.String(), "bot.run_over")
	runs.err = botrun.ErrNotFound
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", path, `{}`, f.member).Code)
}

func TestEndBotRun_TakesTheEndsOfTheContractAlone(t *testing.T) {
	f, runs, bot := runFixture(t)
	path := f.botPath(bot, "/runs/"+runs.run.ID+"/end")
	want := []botrun.Ending{botrun.EndedDone, botrun.EndedFailed, botrun.EndedStopped, botrun.EndedCutOff, botrun.EndedNotBegun, botrun.EndedNotChosen}
	for _, how := range want {
		assert.Equal(t, http.StatusNoContent, f.do(t, "POST", path, `{"how":"`+string(how)+`"}`, f.member).Code, how)
	}
	for _, body := range []string{`{}`, `{"how":"over"}`} {
		assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", path, body, f.member).Code, body)
	}
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", path, `{"how":"done"}`, f.admin).Code)
	assert.Equal(t, want, runs.ended)
}

// TestRegistration_TheCredentialKeepsFiveRoutesOnceTheOwnerBeganARun holds
// ADR-0475 decision 3 for the bot's own credential, which names no run:
// it opens what it opened for a desktop that never began one, and from
// the first run on, for its own bot, what a hub asks while the bot is at
// no work and for its gateway. It is refused with the reason at every other route, and where
// the runs cannot be read.
func TestRegistration_TheCredentialKeepsFiveRoutesOnceTheOwnerBeganARun(t *testing.T) {
	f := newRegistrationFixture(t)
	f.server.WithPresence(&memoryPresence{})
	runs := &heldRuns{begun: map[string]bool{}}
	f.server.WithBotRuns(runs)
	f.server.WithConnections(connection.NewService(newMemConnections(), connection.Config{}))
	bot, token := f.activeBot(t)
	const noRun = "bot.no_run"
	ask := func(call [3]string) *httptest.ResponseRecorder {
		return f.bearerDo(t, call[0], f.botPath(bot, call[1]), call[2], token)
	}
	between := [][3]string{
		{"GET", "/mail", ""},
		{"POST", "/mail/any/taking", ""},
		{"PUT", "/presence", `{"status":"online"}`},
		{"POST", "/access", `{"actor":"owner","target":"mailbox","openedAt":"` + time.Now().UTC().Format(time.RFC3339) + `"}`},
		{"POST", "/connections/token", `{"connection":"none"}`},
	}
	others := [][3]string{
		{"POST", "/mail/any/reply", `{"body":"x"}`},
	}
	for _, call := range append(between, others...) {
		assert.NotContains(t, ask(call).Body.String(), noRun, "%v before the first run", call)
	}

	runs.begun[bot.Grn] = true
	for _, call := range between {
		rec := ask(call)
		assert.NotContains(t, rec.Body.String(), noRun, call)
		assert.Contains(t, []int{http.StatusOK, http.StatusCreated, http.StatusNoContent, http.StatusNotFound}, rec.Code, "%v: %s", call, rec.Body.String())
	}
	assert.Equal(t, http.StatusNotFound, f.bearerDo(t, "GET", f.path("/registered-bots/reg-another/mail"), "", token).Code, "another bot's")
	for _, call := range others {
		rec := ask(call)
		assert.Equal(t, http.StatusForbidden, rec.Code, "%v: %s", call, rec.Body.String())
		assert.Contains(t, rec.Body.String(), noRun, call)
	}
	assert.NotEqual(t, http.StatusOK, f.bearerDo(t, "POST", f.botPath(bot, "/runs"),
		`{"id":"`+uuid.NewString()+`","owner":true}`, token).Code, "the credential begins no run")

	runs.begun[bot.Grn], runs.fault = false, errorx.New(errorx.KindUnavailable, "down")
	assert.Equal(t, http.StatusServiceUnavailable, ask(others[0]).Code)

	f.server.WithBotRuns(nil)
	for _, call := range append(between, others...) {
		assert.Equal(t, http.StatusServiceUnavailable, ask(call).Code, "%v of a server that reads no runs", call)
	}
}

// TestForgetRegisteredBotRuns_IsTheOwnersOwn holds that the owner of a
// bot alone has it be answered as before its first run, and that neither
// the bot nor what asks in its name does.
func TestForgetRegisteredBotRuns_IsTheOwnersOwn(t *testing.T) {
	f, runs, bot := runFixture(t)
	path := f.botPath(bot, "/bot-runs")
	g, err := grn.Parse(bot.Grn)
	require.NoError(t, err)

	for _, cookie := range []*http.Cookie{f.admin, f.reader} {
		assert.Equal(t, http.StatusNotFound, f.do(t, "DELETE", path, "", cookie).Code)
	}
	assert.Equal(t, http.StatusNotFound, f.do(t, "DELETE", f.path("/registered-bots/none/bot-runs"), "", f.member).Code)
	_, credential := f.activeBotCredential(t, bot)
	assert.Equal(t, http.StatusUnauthorized, f.bearerDo(t, "DELETE", path, "", credential).Code)
	assert.Empty(t, runs.forgot)

	rec := f.do(t, "DELETE", path, "", f.member)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	assert.Equal(t, [][]grn.GRN{{orgGRNOf(f.slug), g, userGRNOf("member-sub")}}, runs.forgot)

	runs.err = errorx.New(errorx.KindUnavailable, "the store is down")
	assert.Equal(t, http.StatusServiceUnavailable, f.do(t, "DELETE", path, "", f.member).Code)
	f.server.WithBotRuns(nil)
	assert.Equal(t, http.StatusServiceUnavailable, f.do(t, "DELETE", path, "", f.member).Code)
}

// TestForgetInstanceBotRuns_TakesAPersonsSession holds that it is asked
// by who may change the instance.
func TestForgetInstanceBotRuns_TakesAPersonsSession(t *testing.T) {
	f := newFixture(t)
	owner, bob := f.sessionCookieFor(t, "owner-sub", "Owner"), f.sessionCookieFor(t, "bob-sub", "Bob")
	slug := createOrg(t, f, owner, "acme")
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRNOf(slug), userGRNOf("bob-sub"), org.RoleMember)))
	f.permit(
		permission{userGRNOf("owner-sub"), org.ActionInstallationCreate},
		permission{userGRNOf("owner-sub"), org.ActionInstanceRegister},
		permission{userGRNOf("owner-sub"), org.ActionInstanceUpdate},
		permission{userGRNOf("bob-sub"), org.ActionInstanceRead},
	)
	installConnector(t, f, slug, owner)
	rec := f.do(t, "POST", connectorPath(slug)+"/instances", `{"name":"prod","kind":"cluster"}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code)
	created := decodeBody[apigen.CreatedInstance](t, rec).Instance
	path := connectorPath(slug) + "/instances/" + created.Grn[len(created.Grn)-16:] + "/bot-runs"
	instance, err := grn.Parse(created.Grn)
	require.NoError(t, err)

	runs := &heldRuns{}
	f.server.WithBotRuns(runs)
	assert.Equal(t, http.StatusForbidden, f.do(t, "DELETE", path, "", bob).Code)
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "DELETE", path, "").Code)
	assert.Empty(t, runs.forgot)
	require.Equal(t, http.StatusNoContent, f.do(t, "DELETE", path, "", owner).Code)
	assert.Equal(t, [][]grn.GRN{{orgGRNOf(slug), instance}}, runs.forgot)

	f.server.WithBotRuns(nil)
	assert.Equal(t, http.StatusServiceUnavailable, f.do(t, "DELETE", path, "", owner).Code)
}

// TestRegisteredBot_SaysSinceWhenItsRunsAreBegun in every answer that
// holds it.
func TestRegisteredBot_SaysSinceWhenItsRunsAreBegun(t *testing.T) {
	f, runs, bot := runFixture(t)
	read := func() []*time.Time {
		var said []*time.Time
		for _, b := range decodeBody[apigen.RegisteredBotList](t, f.do(t, "GET", f.path("/registered-bots"), "", f.admin)).Bots {
			said = append(said, b.NamesRunsSince)
		}
		return append(said, decodeBody[apigen.RegisteredBot](t, f.do(t, "GET", f.botPath(bot, ""), "", f.admin)).NamesRunsSince)
	}
	assert.Equal(t, []*time.Time{nil, nil}, read())
	g, err := grn.Parse(bot.Grn)
	require.NoError(t, err)
	since := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	runs.since = map[grn.GRN]time.Time{g: since}
	assert.Equal(t, []*time.Time{&since, &since}, read())
	runs.fault = errorx.New(errorx.KindUnavailable, "the store is down")
	assert.Equal(t, http.StatusServiceUnavailable, f.do(t, "GET", f.botPath(bot, ""), "", f.admin).Code)
	assert.Equal(t, http.StatusServiceUnavailable, f.do(t, "GET", f.path("/registered-bots"), "", f.admin).Code)
}
