package integration_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	botswitchpg "github.com/garamsh/garam-server/platform/internal/botswitch/postgres"
	"github.com/garamsh/garam-server/platform/internal/connection"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/givenwork"
	"github.com/garamsh/garam-server/platform/internal/outside"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
)

// chosenGivers is the policy service as it answers who may give a bot
// work: everybody but those a test names.
type chosenGivers struct {
	policydecision.Service
	mu      sync.Mutex
	refused map[string]bool
}

func (c *chosenGivers) Evaluate(_ context.Context, q policydecision.Question) (policydecision.Decision, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return policydecision.Decision{Allowed: !c.refused[q.Subject.String()]}, nil
}

func (c *chosenGivers) refuse(who grn.GRN, refused bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refused[who.String()] = refused
}

// deskWorld is a row world with a registered bot, the server its owner's
// computer asks, and a session of that computer.
type deskWorld struct {
	rowWorld
	t       *testing.T
	bot     grn.GRN
	name    string
	givers  *chosenGivers
	server  *httptest.Server
	runs    *botrunpg.Store
	token   string
	session string
	// asks are what the bot asked of its connections, nil for none.
	asks *connection.Asks
}

func newDeskWorld(t *testing.T, name string, limits botrun.Limits) deskWorld {
	t.Helper()
	w := deskWorld{rowWorld: newRowWorld(t, name), t: t, givers: &chosenGivers{refused: map[string]bool{}}}
	registered := activeRegistration(t, w.registrationWorld, w.owner)
	w.bot, w.name = registered.GRN, registered.GRN.Identifier
	// The organization's tasks are moved, as every one's are where the
	// Inbox is read.
	execSQL(t, w.pool, `INSERT INTO task_moving (org_grn, moved_at) VALUES ($1, now())
		ON CONFLICT (org_grn) DO UPDATE SET moved_at = now()`, w.org.String())
	w.runs = botrunpg.New(w.pool)
	w.serve(w.givers, limits)
	w.token, w.session = w.signIn(name + "-pc")
	return w
}

// serve puts up the server the computer asks, which decides who may
// give work by decisions.
func (w *deskWorld) serve(decisions policydecision.Service, limits botrun.Limits) {
	t := w.t
	t.Helper()
	documents := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	bots := botpg.New(w.pool, keySpace(t, w.pool))
	apps := apppg.New(w.pool)
	srv := api.NewServer(w.users, w.orgs, botpg.NewExecutionStore(w.pool), nil, nil, authnpg.NewSessionStore(w.pool),
		nil, nil, nil, nil, decisions, nil, api.Config{SessionTTL: time.Hour}).
		WithApps(apps, apps, bots, bots, bots).
		WithRegistrations(registrationpg.New(w.pool, documents)).
		WithBotRecords(botrecordpg.New(w.pool), bots).
		WithCowork(documents).
		WithTasks(w.tasks).
		WithBotRuns(w.runs).
		WithDeskWork(givenwork.NewDesk(w.runs, w.tasks, limits)).
		WithConnectionAsks(w.asks)
	w.server = httptest.NewServer(apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{ErrorHandlerFunc: api.BindingError}))
	t.Cleanup(w.server.Close)
}

func (w deskWorld) signIn(token string) (string, string) {
	w.t.Helper()
	return token, botRunWorld{registrationWorld: w.registrationWorld, t: w.t}.signIn(token)
}

// call sends the computer's request and answers what came back.
func (w deskWorld) call(token, method, path string, body any) (int, http.Header, string) {
	w.t.Helper()
	sent, err := json.Marshal(body)
	require.NoError(w.t, err)
	req, err := http.NewRequest(method, w.server.URL+"/v1/orgs/"+w.org.Identifier+"/registered-bots/"+path, strings.NewReader(string(sent)))
	require.NoError(w.t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := w.server.Client().Do(req)
	require.NoError(w.t, err)
	defer func() { _ = resp.Body.Close() }()
	read, err := io.ReadAll(resp.Body)
	require.NoError(w.t, err)
	return resp.StatusCode, resp.Header, string(read)
}

// beginWith is beginBotRun of the session token holds.
func (w deskWorld) beginWith(token string, body map[string]any) (int, http.Header, apigen.BotRunHeld, string) {
	w.t.Helper()
	status, header, read := w.call(token, http.MethodPost, w.name+"/runs", body)
	var out apigen.BotRunHeld
	if status == http.StatusOK {
		require.NoError(w.t, json.Unmarshal([]byte(read), &out), read)
	}
	return status, header, out, read
}

func (w deskWorld) begin(rows ...string) apigen.BotRunHeld {
	w.t.Helper()
	status, _, held, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "rows": rows})
	require.Equal(w.t, http.StatusOK, status, body)
	return held
}

// refusedRows is the status and reason that rows are refused with.
func (w deskWorld) refusedRows(rows ...string) (int, string) {
	w.t.Helper()
	status, _, _, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "rows": rows})
	return status, problemReason(w.t, body)
}

func problemReason(t *testing.T, body string) string {
	t.Helper()
	var problem apigen.Error
	require.NoError(t, json.Unmarshal([]byte(body), &problem), body)
	if problem.Reason == nil {
		return ""
	}
	return *problem.Reason
}

func (w deskWorld) end(run apigen.BotRunHeld, how string) {
	w.t.Helper()
	status, _, body := w.call(w.token, http.MethodPost, w.name+"/runs/"+run.Run.String()+"/end", map[string]any{"how": how})
	require.Equal(w.t, http.StatusNoContent, status, body)
}

func (w deskWorld) renew(run apigen.BotRunHeld) (int, apigen.BotRunHeld) {
	w.t.Helper()
	status, _, body := w.call(w.token, http.MethodPost, w.name+"/runs/"+run.Run.String()+"/renew", map[string]any{})
	var out apigen.BotRunHeld
	if status == http.StatusOK {
		require.NoError(w.t, json.Unmarshal([]byte(body), &out))
	}
	return status, out
}

// give is a task who gives the bot, as their own request.
func (w deskWorld) give(who task.Actor) task.State {
	w.t.Helper()
	by, err := grn.Parse(who.ID)
	require.NoError(w.t, err)
	ctx := outside.WithWriter(w.t.Context())
	outside.ByPerson(ctx, by)
	got, err := w.tasks.Make(ctx, w.org, who, task.Draft{
		ID: uuid.NewString(), Title: "Count the parcels", Text: "All of them.", Assignee: w.bot.String(),
	})
	require.NoError(w.t, err)
	return got
}

func (w deskWorld) comment(who task.Actor, on task.State) {
	w.t.Helper()
	by, err := grn.Parse(who.ID)
	require.NoError(w.t, err)
	ctx := outside.WithWriter(w.t.Context())
	outside.ByPerson(ctx, by)
	_, err = w.tasks.Comment(ctx, w.org, who, on.ID, uuid.NewString(), "and the crates")
	require.NoError(w.t, err)
}

// list is listBotInbox of the computer, with query.
func (w deskWorld) list(query string) apigen.Inbox {
	w.t.Helper()
	req, err := http.NewRequest(http.MethodGet, w.server.URL+"/v1/orgs/"+w.org.Identifier+"/bots/"+w.name+"/inbox"+query, nil)
	require.NoError(w.t, err)
	req.Header.Set("Authorization", "Bearer "+w.token)
	resp, err := w.server.Client().Do(req)
	require.NoError(w.t, err)
	defer func() { _ = resp.Body.Close() }()
	read, err := io.ReadAll(resp.Body)
	require.NoError(w.t, err)
	require.Equal(w.t, http.StatusOK, resp.StatusCode, string(read))
	var out apigen.Inbox
	require.NoError(w.t, json.Unmarshal(read, &out), string(read))
	return out
}

// rows are those the computer reads of the bot's Inbox that started no
// run, the oldest first.
func (w deskWorld) rows() []string {
	w.t.Helper()
	found := w.list("?started=false").Rows
	slices.SortStableFunc(found, func(a, b apigen.InboxRow) int { return a.At.Compare(b.At) })
	out := []string{}
	for _, r := range found {
		require.NotNil(w.t, r.Started)
		require.False(w.t, *r.Started)
		out = append(out, r.Id)
	}
	return out
}

func (w deskWorld) quiet(run apigen.BotRunHeld) {
	w.t.Helper()
	execSQL(w.t, w.pool, `UPDATE bot_runs SET renewed_at = now() - interval '121 seconds' WHERE id = $1`, run.Run)
}

func (w deskWorld) sweep() { require.NoError(w.t, w.runs.EndQuiet(w.t.Context())) }

func askedOfRun(run apigen.BotRunHeld) (out []string) {
	if run.Askers != nil {
		for _, p := range *run.Askers {
			out = append(out, p.Id)
		}
	}
	return out
}

// The computer's order: it reads the Inbox, begins, renews, ends, and
// after a run that was cut off starts the work again.
func TestBotRunRows_AComputerStartsItsBotOnWhatWasGiven(t *testing.T) {
	w := newDeskWorld(t, "deskgiven", botrun.Limits{})
	made := w.give(w.bob)
	rows := w.rows()
	require.Len(t, rows, 1)

	id := uuid.NewString()
	status, _, run, body := w.beginWith(w.token, map[string]any{"id": id, "rows": rows})
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, apigen.BotRunKind(botrun.KindGiven), run.Kind)
	assert.False(t, run.Stop)
	require.NotNil(t, run.Rows)
	assert.Equal(t, rows, *run.Rows)
	assert.Equal(t, []string{w.bob.ID}, askedOfRun(run))
	assert.NotEmpty(t, (*run.Askers)[0].Name)
	require.NotNil(t, run.Conversation)
	assert.Empty(t, w.rows(), "the row started its run")

	_, _, again, body := w.beginWith(w.token, map[string]any{"id": id, "rows": rows})
	assert.Equal(t, run, again, "the same request answers the same run: %s", body)
	status, _, _, body = w.beginWith(w.token, map[string]any{"id": id, "owner": true})
	assert.Equal(t, http.StatusConflict, status, body)
	status, _, _, body = w.beginWith(w.token, map[string]any{"id": id, "rows": []string{uuid.NewString()}})
	assert.Equal(t, http.StatusConflict, status, body)
	status, reason := w.refusedRows(rows...)
	assert.Equal(t, [2]any{http.StatusConflict, "bot.started"}, [2]any{status, reason})

	status, renewed := w.renew(run)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, run.Run, renewed.Run)
	w.end(run, "done")
	assert.Empty(t, w.rows(), "a run that was done leaves its rows")
	require.Len(t, w.list("").Rows, 1)
	assert.True(t, *w.list("").Rows[0].Started)
	require.Len(t, w.list("?started=true").Rows, 1)

	// The next work of the task goes on in the same conversation.
	w.comment(w.bob, made)
	assert.Len(t, w.list("?started=true").Rows, 1, "the row that waits is not among them")
	assert.Len(t, w.list("").Rows, 2)
	next := w.begin(w.rows()...)
	assert.Equal(t, run.Conversation, next.Conversation)

	// It is cut off, and another goes on in its place.
	w.quiet(next)
	status, _, after, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": next.Run})
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, apigen.BotRunKind(botrun.KindGiven), after.Kind)
	assert.Equal(t, next.Rows, after.Rows)
	assert.Equal(t, next.Conversation, after.Conversation)
	assert.Equal(t, []string{w.bob.ID}, askedOfRun(after), "the owner did not ask")
	assert.Equal(t, "cut_off", runEnded(t, w.registrationWorld, next.Run.String()))
	status, _, _, body = w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": next.Run})
	assert.Equal(t, http.StatusConflict, status, "once: %s", body)
}

func TestBotRunRows_OnlyTheOwnersComputerOfThatBot(t *testing.T) {
	w := newDeskWorld(t, "deskwho", botrun.Limits{})
	w.give(w.bob)
	rows := w.rows()
	other := activeRegistration(t, w.registrationWorld, w.sender)

	status, _, body := w.call(w.token, http.MethodPost, other.GRN.Identifier+"/runs", map[string]any{"id": uuid.NewString(), "rows": rows})
	assert.Equal(t, http.StatusNotFound, status, "another's bot: %s", body)
	theirs := deskToken(t, w.registrationWorld, w.sender, "deskwho-sender")
	status, _, _, body = w.beginWith(theirs, map[string]any{"id": uuid.NewString(), "rows": rows})
	assert.Equal(t, http.StatusNotFound, status, "another's session: %s", body)
	status, _, body = w.call(theirs, http.MethodPost, other.GRN.Identifier+"/runs", map[string]any{"id": uuid.NewString(), "rows": rows})
	assert.Equal(t, http.StatusNotFound, status, "a row of another bot's Inbox: %s", body)
	assert.Equal(t, rows, w.rows())

	// Another computer of the owner does not touch the run of this one.
	run := w.begin(rows...)
	second, _ := w.signIn("deskwho-second")
	status, _, body = w.call(second, http.MethodPost, w.name+"/runs/"+run.Run.String()+"/end", map[string]any{"how": "not_begun"})
	assert.Equal(t, http.StatusNotFound, status, body)
	w.quiet(run)
	status, _, _, body = w.beginWith(second, map[string]any{"id": uuid.NewString(), "after": run.Run})
	assert.Equal(t, http.StatusNotFound, status, body)
	assert.Empty(t, w.rows())
}

func TestBotRunRows_ItTakesTheRowsOfTheSameAskers(t *testing.T) {
	w := newDeskWorld(t, "deskmixed", botrun.Limits{})
	first := w.give(w.bob)
	second := w.give(w.cara)
	rows := w.rows()
	require.Len(t, rows, 2)
	w.comment(w.bob, first)
	w.comment(w.cara, second)
	all := w.rows()
	require.Len(t, all, 4)

	run := w.begin(all[0], all[1], all[2], all[3])
	assert.Equal(t, []string{all[0], all[2]}, inOrderOf(*run.Rows, all), "bob's rows of the first task")
	assert.Equal(t, []string{w.bob.ID}, askedOfRun(run))
	assert.Equal(t, []string{all[1], all[3]}, w.rows(), "the others go on waiting")

	cara, err := grn.Parse(w.cara.ID)
	require.NoError(t, err)
	w.givers.refuse(cara, true)
	status, reason := w.refusedRows(all[3])
	assert.Equal(t, [2]any{http.StatusForbidden, "bot.no_asker"}, [2]any{status, reason})
	assert.Equal(t, []string{all[1], all[3]}, w.rows())
	status, reason = w.refusedRows(uuid.NewString())
	assert.Equal(t, [2]any{http.StatusNotFound, ""}, [2]any{status, reason})
}

// inOrderOf is taken in the order of all.
func inOrderOf(taken, all []string) (out []string) {
	for _, row := range all {
		for _, one := range taken {
			if one == row {
				out = append(out, row)
			}
		}
	}
	return out
}

func TestBotRunRows_WhatDidNotBeginWaitsAgain(t *testing.T) {
	w := newDeskWorld(t, "deskunbegun", botrun.Limits{})
	w.give(w.bob)
	rows := w.rows()

	for range 2 {
		run := w.begin(rows...)
		w.end(run, "not_chosen")
		assert.Equal(t, rows, w.rows(), "not choosing is no attempt")
	}
	// One the sweep ended as cut off turns out not to have begun.
	run := w.begin(rows...)
	w.quiet(run)
	w.sweep()
	assert.Empty(t, w.rows())
	w.end(run, "not_begun")
	assert.Equal(t, rows, w.rows())
	status, _, _, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": run.Run})
	assert.Equal(t, http.StatusConflict, status, "nothing goes on in place of it: %s", body)

	// That was the first attempt of the three.
	for range botrun.GivenAttempts - 2 {
		one := w.begin(rows...)
		w.end(one, "not_begun")
		assert.Equal(t, rows, w.rows())
	}
	last := w.begin(rows...)
	w.end(last, "not_begun")
	assert.Empty(t, w.rows(), "set aside")
	assert.Equal(t, "set_aside", runEnded(t, w.registrationWorld, last.Run.String()))
	require.NoError(t, w.runs.Restart(t.Context(), last.Run.String()))
	assert.Equal(t, rows, w.rows(), "and restarted by a person")
}

func TestBotRunRows_ARunToldToStopKeepsItsRows(t *testing.T) {
	w := newDeskWorld(t, "deskstop", botrun.Limits{})
	w.give(w.bob)
	run := w.begin(w.rows()...)
	require.NoError(t, w.runs.Stop(t.Context(), run.Run.String()))
	status, renewed := w.renew(run)
	require.Equal(t, http.StatusOK, status)
	assert.True(t, renewed.Stop)
	w.end(run, "not_begun")
	assert.Empty(t, w.rows(), "it does not start again by itself")
	assert.Equal(t, "set_aside", runEnded(t, w.registrationWorld, run.Run.String()))
	require.NoError(t, w.runs.Restart(t.Context(), run.Run.String()))
	require.Len(t, w.rows(), 1)

	// Nor is it lost where the sweep ended it first.
	swept := w.begin(w.rows()...)
	require.NoError(t, w.runs.Stop(t.Context(), swept.Run.String()))
	execSQL(t, w.pool, `UPDATE bot_runs SET stop_at = now() - interval '31 seconds' WHERE id = $1`, swept.Run)
	w.sweep()
	assert.Equal(t, "set_aside", runEnded(t, w.registrationWorld, swept.Run.String()))
	w.end(swept, "not_chosen")
	assert.Equal(t, "set_aside", runEnded(t, w.registrationWorld, swept.Run.String()))
	require.NoError(t, w.runs.Restart(t.Context(), swept.Run.String()))
	assert.Len(t, w.rows(), 1)

	// One the computer itself stopped stays stopped.
	own := w.begin(w.rows()...)
	w.end(own, "stopped")
	w.end(own, "not_begun")
	assert.Equal(t, "stopped", runEnded(t, w.registrationWorld, own.Run.String()))
}

// One who may not give work any more is asked again: the run on their
// work is told to stop, and one cut off is not gone on with.
func TestBotRunRows_WhoAskedIsAskedAgain(t *testing.T) {
	w := newDeskWorld(t, "deskrecheck", botrun.Limits{})
	w.give(w.bob)
	run := w.begin(w.rows()...)
	w.givers.refuse(w.sender, true)

	w.quiet(run)
	status, _, _, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": run.Run})
	assert.Equal(t, [2]any{http.StatusForbidden, "bot.no_asker"}, [2]any{status, problemReason(t, body)})

	w.givers.refuse(w.sender, false)
	w.give(w.bob)
	second := w.begin(w.rows()...)
	w.givers.refuse(w.sender, true)
	require.NoError(t, botrun.Recheck(t.Context(), w.runs, givenwork.MayStill(w.givers)))
	status, renewed := w.renew(second)
	require.Equal(t, http.StatusOK, status)
	assert.True(t, renewed.Stop)
}

func TestBotRunRows_PastALimitItSaysWhoseAndUntilWhen(t *testing.T) {
	for name, c := range map[string]struct {
		limits botrun.Limits
		reason string
	}{
		"who asked": {botrun.Limits{Asker: 1}, "bot.asker_limit"},
		"the bot":   {botrun.Limits{Bot: 1}, "bot.limit"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newDeskWorld(t, "desklimit"+c.reason[4:7], c.limits)
			w.give(w.bob)
			w.end(w.begin(w.rows()...), "done")
			w.give(w.bob)
			rows := w.rows()
			status, header, _, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "rows": rows})
			assert.Equal(t, http.StatusTooManyRequests, status, body)
			assert.Equal(t, c.reason, problemReason(t, body))
			assert.NotEmpty(t, header.Get("Retry-After"))
			assert.Equal(t, rows, w.rows(), "the row goes on waiting")
		})
	}
}

// Somebody the owner passes over uses up their own starts and not the
// bot's.
func TestBotRunRows_WhatIsNotChosenCountsForWhoAskedAlone(t *testing.T) {
	w := newDeskWorld(t, "deskpassed", botrun.Limits{Bot: 1, Asker: 2})
	w.give(w.bob)
	rows := w.rows()
	w.end(w.begin(rows...), "not_chosen")
	w.end(w.begin(rows...), "not_chosen")
	status, reason := w.refusedRows(rows...)
	assert.Equal(t, [2]any{http.StatusTooManyRequests, "bot.asker_limit"}, [2]any{status, reason})
	w.give(w.cara)
	w.begin(w.rows()[1])
}

func TestBotRunRows_ItLastsAnHourFromItsFirstRun(t *testing.T) {
	w := newDeskWorld(t, "deskhour", botrun.Limits{})
	w.give(w.bob)
	run := w.begin(w.rows()...)
	execSQL(t, w.pool, `UPDATE bot_runs SET begun_at = now() - interval '59 minutes' WHERE id = $1`, run.Run)
	w.quiet(run)
	status, _, after, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": run.Run})
	require.Equal(t, http.StatusOK, status, body)
	w.sweep()
	_, renewed := w.renew(after)
	assert.False(t, renewed.Stop)
	execSQL(t, w.pool, `UPDATE bot_runs SET begun_at = now() - interval '61 minutes' WHERE id = $1`, run.Run)
	w.sweep()
	_, renewed = w.renew(after)
	assert.True(t, renewed.Stop)

	// Nor does another go on in place of one that began an hour ago.
	w.give(w.bob)
	late := w.begin(w.rows()...)
	execSQL(t, w.pool, `UPDATE bot_runs SET begun_at = now() - interval '61 minutes' WHERE id = $1`, late.Run)
	w.quiet(late)
	status, _, _, body = w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": late.Run})
	assert.Equal(t, http.StatusConflict, status, body)
}

// deskToken is the token of a new session of who.
func deskToken(t *testing.T, w registrationWorld, who grn.GRN, token string) string {
	t.Helper()
	require.NoError(t, authnpg.NewSessionStore(w.pool).Create(t.Context(), token, &authn.Session{
		User: who, CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour), Kind: authn.SessionBrowser,
	}))
	return token
}

// The organization's switch is of clusters' bots. A computer has its own.
func TestBotRunRows_TheOrganizationsSwitchLeavesAComputersBotBe(t *testing.T) {
	w := newDeskWorld(t, "deskswitch", botrun.Limits{})
	w.give(w.bob)
	run := w.begin(w.rows()...)
	switches := botswitchpg.New(w.pool)
	require.NoError(t, switches.SetOrg(t.Context(), w.org, false, w.owner))
	status, renewed := w.renew(run)
	require.Equal(t, http.StatusOK, status)
	assert.False(t, renewed.Stop)
	var counted int
	tx, err := w.pool.Begin(t.Context())
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	counted, err = botrunpg.CountByThemselves(t.Context(), tx, w.org, grn.GRN{})
	require.NoError(t, err)
	assert.Zero(t, counted)
	w.give(w.bob)
	w.begin(w.rows()...)
}

// after is the request that goes on in place of run, as the stores read it.
func (w deskWorld) after(run apigen.BotRunHeld) botrun.Beginning {
	return botrun.Beginning{Org: w.org, Bot: w.bot, Owner: w.owner, Session: w.session, Request: uuid.NewString(), After: run.Run.String()}
}

func TestBotRunRows_WorkMarkedSinceIsNotGoneOnWith(t *testing.T) {
	w := newDeskWorld(t, "deskmarked", botrun.Limits{})
	made := w.give(w.bob)
	run := w.begin(w.rows()...)
	now, err := w.tasks.Read(t.Context(), w.org, w.bob.ID, made.ID)
	require.NoError(t, err)
	words := "from elsewhere"
	_, err = w.tasks.Edit(outside.WithWriter(t.Context()), w.org, w.bob, made.ID, task.Edit{Version: now.Version, Text: &words})
	require.NoError(t, err)
	w.quiet(run)
	status, _, _, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": run.Run})
	assert.Equal(t, [2]any{http.StatusForbidden, "bot.outside_words"}, [2]any{status, problemReason(t, body)})
}

// A run of rows goes on only through what asks again what let it start:
// not with askers other than those that were asked, and not as a run of
// no rows does.
func TestBotRunRows_NothingGoesOnPastWhatWasAsked(t *testing.T) {
	w := newDeskWorld(t, "deskpast", botrun.Limits{})
	w.give(w.bob)
	run := w.begin(w.rows()...)
	w.quiet(run)
	b := w.after(run)
	before, err := w.runs.Before(t.Context(), b)
	require.NoError(t, err)
	before.Askers = []string{w.cara.ID}
	_, err = w.tasks.GoOnAt(t.Context(), b, before, botrun.Limits{Org: 100, Bot: 100, Asker: 100})
	require.ErrorIs(t, err, botrun.ErrState)
	_, err = w.runs.Begin(t.Context(), b)
	require.ErrorIs(t, err, botrun.ErrState)
}

// A run that another went on in place of is not one to start again, and
// neither is pressed twice into two starts.
func TestBotRunRows_WhatWasGoneOnWithIsNotRestarted(t *testing.T) {
	w := newDeskWorld(t, "desktwice", botrun.Limits{})
	w.give(w.bob)
	first := w.begin(w.rows()...)
	w.quiet(first)
	status, _, after, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": first.Run})
	require.Equal(t, http.StatusOK, status, body)
	shown := func(run apigen.BotRunHeld) bool {
		listed, err := w.runs.Shown(t.Context(), botrun.ShownQuery{
			Org: w.org, Bot: w.bot, Viewer: botrun.Viewer{Who: w.sender, Configures: true}, Most: 10,
		})
		require.NoError(t, err)
		i := slices.IndexFunc(listed, func(s botrun.Shown) bool { return s.ID == run.Run.String() })
		require.NotEqual(t, -1, i)
		return listed[i].Restartable
	}
	assert.False(t, shown(first))
	require.ErrorIs(t, w.runs.Restart(t.Context(), first.Run.String()), botrun.ErrState)
	w.quiet(after)
	w.sweep()
	assert.True(t, shown(after))
	assert.False(t, shown(first))
}

// A run that says late that it did not begin is an attempt too, and a
// person's restart begins the count anew.
func TestBotRunRows_TheAttemptsAreCountedSinceTheLastRestart(t *testing.T) {
	w := newDeskWorld(t, "deskcount", botrun.Limits{})
	w.give(w.bob)
	rows := w.rows()
	var last apigen.BotRunHeld
	for i := range botrun.GivenAttempts {
		last = w.begin(rows...)
		w.quiet(last)
		w.sweep()
		w.end(last, "not_begun")
		assert.Equal(t, "cut_off", runEnded(t, w.registrationWorld, last.Run.String()))
		if i < botrun.GivenAttempts-1 {
			require.Equal(t, rows, w.rows())
		}
	}
	assert.Empty(t, w.rows())
	require.NoError(t, w.runs.Restart(t.Context(), last.Run.String()))
	w.end(w.begin(rows...), "not_begun")
	assert.Equal(t, rows, w.rows())
}

// A marked run was read from: saying it was not chosen takes neither the
// mark off its conversation nor its start off the bot's count.
func TestBotRunRows_AMarkedRunIsCountedThoughNotChosen(t *testing.T) {
	w := newDeskWorld(t, "desknotchosen", botrun.Limits{Bot: 2})
	w.give(w.bob)
	rows := w.rows()
	clean := w.begin(rows...)
	w.end(clean, "not_chosen")
	marked := w.begin(rows...)
	execSQL(t, w.pool, `UPDATE bot_runs SET outside = true WHERE id = $1`, marked.Run)
	w.end(marked, "not_chosen")
	next := w.begin(rows...)
	assert.NotEqual(t, marked.Conversation, next.Conversation)
	w.end(next, "done")
	w.give(w.bob)
	status, reason := w.refusedRows(w.rows()...)
	assert.Equal(t, [2]any{http.StatusTooManyRequests, "bot.limit"}, [2]any{status, reason})
}

// A run that was marked keeps the mark on the conversation it was in,
// though it ended as not chosen.
func TestBotRunRows_AMarkedRunMarksItsConversationThoughNotChosen(t *testing.T) {
	w := newDeskWorld(t, "deskmarkedtalk", botrun.Limits{})
	made := w.give(w.bob)
	first := w.begin(w.rows()...)
	w.end(first, "done")
	w.comment(w.bob, made)
	rows := w.rows()
	marked := w.begin(rows...)
	require.Equal(t, first.Conversation, marked.Conversation, "the control")
	execSQL(t, w.pool, `UPDATE bot_runs SET outside = true WHERE id = $1`, marked.Run)
	w.end(marked, "not_chosen")
	assert.NotEqual(t, first.Conversation, w.begin(rows...).Conversation)
}

func TestBotRunRows_GoingOnIsHeldToTheLimits(t *testing.T) {
	for name, limits := range map[string]botrun.Limits{
		"the organization": {Org: 1}, "the bot": {Bot: 1}, "who asked": {Asker: 1},
	} {
		t.Run(name, func(t *testing.T) {
			w := newDeskWorld(t, "deskgoon"+name[len(name)-3:], limits)
			w.give(w.bob)
			run := w.begin(w.rows()...)
			w.quiet(run)
			status, header, _, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": run.Run})
			assert.Equal(t, http.StatusTooManyRequests, status, body)
			assert.NotEmpty(t, header.Get("Retry-After"))
		})
	}
}

func TestBotRunRows_PastTheOpenRunsItSaysWhen(t *testing.T) {
	w := newDeskWorld(t, "deskopen", botrun.Limits{})
	w.give(w.bob)
	rows := w.rows()
	for range botrun.MaxOpen {
		status, _, _, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "owner": true})
		require.Equal(t, http.StatusOK, status, body)
	}
	for _, sent := range []map[string]any{{"owner": true}, {"rows": rows}} {
		sent["id"] = uuid.NewString()
		status, header, _, body := w.beginWith(w.token, sent)
		assert.Equal(t, http.StatusTooManyRequests, status, body)
		assert.Equal(t, "120", header.Get("Retry-After"))
	}
}

func TestBotRunRows_NeitherOutsideWorkNorTooLongAChainStarts(t *testing.T) {
	w := newDeskWorld(t, "deskrefused", botrun.Limits{})
	w.give(w.bob)
	rows := w.rows()
	execSQL(t, w.pool, `UPDATE tasks SET outside = true`)
	status, reason := w.refusedRows(rows...)
	assert.Equal(t, [2]any{http.StatusForbidden, "bot.outside_words"}, [2]any{status, reason})

	w.give(w.bob)
	newest := w.rows()[1]
	execSQL(t, w.pool, `UPDATE task_changes SET depth = $1`, botrun.MaxDepth+1)
	status, reason = w.refusedRows(newest)
	assert.Equal(t, [2]any{http.StatusForbidden, "bot.too_deep"}, [2]any{status, reason})
}

func TestBotRunRows_NeitherASuspendedAskerNorASuspendedBotStarts(t *testing.T) {
	w := newDeskWorld(t, "desksuspended", botrun.Limits{})
	w.give(w.bob)
	rows := w.rows()
	bob, err := grn.Parse(w.bob.ID)
	require.NoError(t, err)
	_, err = w.orgs.SuspendMember(t.Context(), w.org, bob, "")
	require.NoError(t, err)
	status, reason := w.refusedRows(rows...)
	assert.Equal(t, [2]any{http.StatusForbidden, "bot.no_asker"}, [2]any{status, reason})
	_, err = w.orgs.ResumeMember(t.Context(), w.org, bob, "")
	require.NoError(t, err)
	_, err = w.orgs.SuspendMember(t.Context(), w.org, w.owner, "")
	require.NoError(t, err)
	status, _, _, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "rows": rows})
	assert.NotEqual(t, http.StatusOK, status, body)
	assert.Zero(t, w.runCount())
}

func (w deskWorld) runCount() (n int) {
	require.NoError(w.t, w.pool.QueryRow(w.t.Context(), `SELECT count(*) FROM bot_runs WHERE bot_grn = $1`, w.bot.String()).Scan(&n))
	return n
}

// The same request twice at once makes one run, and of two requests for
// one row at once the second hears that it started.
func TestBotRunRows_TwoAtOnceStartOnce(t *testing.T) {
	w := newDeskWorld(t, "deskatonce", botrun.Limits{})
	for _, same := range []bool{true, false} {
		for range 5 {
			w.give(w.bob)
			rows := w.rows()
			ids := []string{uuid.NewString(), uuid.NewString()}
			if same {
				ids[1] = ids[0]
			}
			var wg sync.WaitGroup
			status, runs, bodies := make([]int, 2), make([]apigen.BotRunHeld, 2), make([]string, 2)
			for i := range ids {
				wg.Go(func() {
					status[i], _, runs[i], bodies[i] = w.beginWith(w.token, map[string]any{"id": ids[i], "rows": rows})
				})
			}
			wg.Wait()
			if same {
				require.Equal(t, []int{http.StatusOK, http.StatusOK}, status, bodies)
				assert.Equal(t, runs[0].Run, runs[1].Run)
				w.end(runs[0], "done")
				continue
			}
			won := slices.Index(status, http.StatusOK)
			require.NotEqual(t, -1, won, bodies)
			assert.Equal(t, http.StatusConflict, status[1-won], bodies)
			assert.Equal(t, "bot.started", problemReason(t, bodies[1-won]))
			w.end(runs[won], "done")
		}
	}
}

// A run whose task was deleted since has nothing to weigh, and nothing
// goes on in its place.
func TestBotRunRows_NothingGoesOnAfterItsTaskWasDeleted(t *testing.T) {
	w := newDeskWorld(t, "deskdeleted", botrun.Limits{})
	w.give(w.bob)
	run := w.begin(w.rows()...)
	execSQL(t, w.pool, `DELETE FROM inbox_rows WHERE task_id IS NOT NULL`)
	w.quiet(run)
	status, _, _, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": run.Run})
	assert.Equal(t, [2]any{http.StatusConflict, "bot.run_state"}, [2]any{status, problemReason(t, body)})
}

// The sweep leaves a run another holds to its next pass, and waits for
// nobody.
func TestBotRunRows_TheHourSweepWaitsForNoRow(t *testing.T) {
	w := newDeskWorld(t, "desksweep", botrun.Limits{})
	w.give(w.bob)
	run := w.begin(w.rows()...)
	execSQL(t, w.pool, `UPDATE bot_runs SET begun_at = now() - interval '61 minutes' WHERE id = $1`, run.Run)
	tx, err := w.pool.Begin(t.Context())
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	_, err = tx.Exec(t.Context(), `SELECT 1 FROM bot_runs WHERE id = $1 FOR UPDATE`, run.Run)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	require.NoError(t, w.runs.EndQuiet(ctx))
}
