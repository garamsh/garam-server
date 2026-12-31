package api_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// heldRuns keeps what the routes asked of the runs, and answers run and
// err.
type heldRuns struct {
	begun map[string]bool
	fault error
	since map[grn.GRN]time.Time

	run      botrun.Standing
	err      error
	began    []botrun.Beginning
	renewed  []bool
	ended    []botrun.Ending
	sessions []string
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

func (r *heldRuns) End(_ context.Context, _ string, _ grn.GRN, session string, how botrun.Ending) error {
	r.ended, r.sessions = append(r.ended, how), append(r.sessions, session)
	return r.err
}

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

	for _, cookie := range []*http.Cookie{f.admin, f.reader} {
		assert.Equal(t, http.StatusNotFound, f.do(t, "POST", path, `{"id":"`+id+`","owner":true}`, cookie).Code)
	}
	for body, want := range map[string]int{
		`{"id":"` + id + `"}`:                                      http.StatusBadRequest,
		`{"id":"` + id + `","owner":false}`:                        http.StatusBadRequest,
		`{"owner":true}`:                                           http.StatusBadRequest,
		`{"id":"` + id + `","owner":true,"after":"` + after + `"}`: http.StatusBadRequest,
		`{"id":"` + id + `","owner":true,"rows":["a"]}`:            http.StatusBadRequest,
		`{"id":"` + id + `","rows":[]}`:                            http.StatusBadRequest,
		`{"id":"` + id + `","rows":["a"]}`:                         http.StatusNotFound,
	} {
		assert.Equal(t, want, f.do(t, "POST", path, body, f.member).Code, body)
	}
	assert.Len(t, runs.began, 2, "nothing refused began one")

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

// TestRegistration_TheCredentialOpensNothingOnceTheOwnerBeganARun holds
// ADR-0475 decision 3 for the bot's own credential, which names no run:
// it opens what it opened for a desktop that never began one, is refused
// with the reason from the first run on, and is refused where that
// cannot be read.
func TestRegistration_TheCredentialOpensNothingOnceTheOwnerBeganARun(t *testing.T) {
	f := newRegistrationFixture(t)
	runs := &heldRuns{begun: map[string]bool{}}
	f.server.WithBotRuns(runs)
	bot, token := f.activeBot(t)
	require.Equal(t, http.StatusOK, f.bearerDo(t, "GET", f.botPath(bot, "/mail"), "", token).Code)

	runs.begun[bot.Grn] = true
	for _, call := range [][2]string{{"GET", "/mail"}, {"POST", "/mail/any/taking"}} {
		rec := f.bearerDo(t, call[0], f.botPath(bot, call[1]), "", token)
		assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "bot.no_run")
	}
	assert.NotEqual(t, http.StatusOK, f.bearerDo(t, "POST", f.botPath(bot, "/runs"),
		`{"id":"`+uuid.NewString()+`","owner":true}`, token).Code, "the credential begins no run")

	runs.begun[bot.Grn], runs.fault = false, errorx.New(errorx.KindUnavailable, "down")
	assert.Equal(t, http.StatusServiceUnavailable, f.bearerDo(t, "GET", f.botPath(bot, "/mail"), "", token).Code)
}
