package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	botautomation "github.com/garamsh/garam-server/platform/internal/automation"
	automationpg "github.com/garamsh/garam-server/platform/internal/automation/postgres"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/grn"
	platformsdk "github.com/garamsh/garam/lib/platform-sdk-go"
)

// automationWorld is a cluster's bot at a turn of w.owner's, served with
// its automations. w.admin may configure it, and w.sender may only chat.
type automationWorld struct {
	switchWorld
	turnRun string
}

func newAutomationWorld(t *testing.T, name string) automationWorld {
	t.Helper()
	w := automationWorld{switchWorld: newSwitchWorld(t, name)}
	// The pool the served program has tells the database who acts.
	acting := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.PrepareConn = orgchange.Prepare })
	w.api.WithAutomations(automationpg.New(keySpace(t, acting).Scoped(seal.Words)))
	w.server.Config.Handler = apigen.HandlerWithOptions(w.api, apigen.StdHTTPServerOptions{
		ErrorHandlerFunc: api.BindingError,
		Middlewares:      []apigen.MiddlewareFunc{api.WithOutsideWords, api.RecordChanges},
	})
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT id::text FROM bot_runs WHERE bot_grn = $1`, w.bot.String()).Scan(&w.turnRun))
	return w
}

// automations is the route of the bot's automations, or of one.
func (w automationWorld) automations(id ...string) string {
	out := "/bots/" + w.bot.Identifier + "/automations"
	for _, one := range id {
		out += "/" + one
	}
	return out
}

// asBot sends as the bot at run, by a token of none where it is empty.
func (w automationWorld) asBot(run, method, path string, body, out any) (int, string) {
	w.t.Helper()
	return w.asBotWith(identity.Delegation{BotRun: run, Scope: []string{message.ActionSend}}, method, path, body, out)
}

func (w automationWorld) asBotWith(d identity.Delegation, method, path string, body, out any) (int, string) {
	w.t.Helper()
	key := dpoptest.NewKey(w.t)
	d.Owner, d.Bot, d.ClientID, d.Audience = w.org, w.bot, w.instance.String(), cardAudience
	d.KeyThumbprint, d.Lifetime = key.Thumbprint(w.t), signer.MaxDelegationLifetime
	issued, err := w.issuer.IssueDelegation(w.t.Context(), d)
	require.NoError(w.t, err)
	sent, err := json.Marshal(body)
	require.NoError(w.t, err)
	r, err := http.NewRequestWithContext(w.t.Context(), method, w.server.URL+"/v1/orgs/"+w.org.Identifier+path, bytes.NewReader(sent))
	require.NoError(w.t, err)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", dpop.TokenType+" "+issued.Token)
	claims := dpoptest.Claims(method, cardAudience+r.URL.EscapedPath(), time.Now())
	claims["ath"] = dpop.TokenHash(issued.Token)
	r.Header.Set(dpop.Header, key.Sign(w.t, key.Header(w.t), claims))
	got, err := w.server.Client().Do(r)
	require.NoError(w.t, err)
	defer func() { _ = got.Body.Close() }()
	answered, err := io.ReadAll(got.Body)
	require.NoError(w.t, err)
	if got.StatusCode < http.StatusBadRequest && out != nil {
		require.NoError(w.t, json.Unmarshal(answered, out), string(answered))
	}
	return got.StatusCode, string(answered)
}

// hourly is a draft of every two hours whose words are all secret.
func hourly() map[string]any {
	return map[string]any{
		"id": uuid.NewString(), "instruction": secret + " reads the news", "schedule": map[string]any{"every": "hours", "interval": 2},
		"allow": map[string]any{"tools": []string{secret + "tool"}, "outputs": []string{"todo", "chat"}},
	}
}

// with is draft with a field set, or left out where value is nil.
func with(draft map[string]any, field string, value any) map[string]any {
	out := map[string]any{}
	for k, v := range draft {
		out[k] = v
	}
	out[field] = value
	if value == nil {
		delete(out, field)
	}
	return out
}

// made is draft as who makes it.
func (w automationWorld) made(who grn.GRN, draft map[string]any) apigen.BotAutomation {
	w.t.Helper()
	status, body := w.send(who, http.MethodPost, w.automations(), draft, nil)
	require.Equal(w.t, http.StatusCreated, status, body)
	return automationIn(w.t, body)
}

func automationIn(t *testing.T, body string) apigen.BotAutomation {
	t.Helper()
	var out apigen.BotAutomation
	require.NoError(t, json.Unmarshal([]byte(body), &out), body)
	return out
}

// botMade is draft as the bot makes it at the turn.
func (w automationWorld) botMade(draft map[string]any) apigen.BotAutomation {
	w.t.Helper()
	var out apigen.BotAutomation
	status, body := w.asBot(w.turnRun, http.MethodPost, w.automations(), draft, &out)
	require.Equal(w.t, http.StatusCreated, status, body)
	return out
}

func (w automationWorld) find(who grn.GRN, id string) (apigen.BotAutomation, int) {
	w.t.Helper()
	var out apigen.BotAutomation
	status, _ := w.send(who, http.MethodGet, w.automations(id), nil, &out)
	return out, status
}

func (w automationWorld) ids(who grn.GRN) (out []string) {
	w.t.Helper()
	var list apigen.BotAutomationList
	status, body := w.send(who, http.MethodGet, w.automations(), nil, &list)
	require.Equal(w.t, http.StatusOK, status, body)
	for _, one := range list.Automations {
		out = append(out, one.Id.String())
	}
	return out
}

func TestBotAutomation_ItsWordsAreItsMakersAlone(t *testing.T) {
	w := newAutomationWorld(t, "autowords")
	mine := w.made(w.sender, hourly())
	id := mine.Id.String()
	require.NotNil(t, mine.Instruction)
	assert.Equal(t, secret+" reads the news", *mine.Instruction)
	assert.Equal(t, apigen.BotAutomationAllow{
		Tools: []string{secret + "tool"}, Outputs: []apigen.BotAutomationAllowOutputs{"chat", "todo"},
	}, *mine.Allow)
	assert.Equal(t, w.sender.String(), mine.Maker.Id)
	assert.True(t, mine.On)
	require.NotNil(t, mine.DueAt)
	assert.WithinDuration(t, time.Now().Add(2*time.Hour), *mine.DueAt, time.Minute)
	assert.Nil(t, mine.RanAt)

	// Who may configure the bot is told of it, in every answer, without a
	// word of it.
	theirs := w.made(w.admin, hourly()).Id.String()
	assert.Equal(t, []string{theirs, id}, w.ids(w.admin))
	for _, call := range []struct {
		method string
		path   string
		body   any
	}{{http.MethodGet, w.automations(id), nil}, {http.MethodPatch, w.automations(id), map[string]any{"version": 1, "on": false}}} {
		status, body := w.send(w.admin, call.method, call.path, call.body, nil)
		require.Equal(t, http.StatusOK, status, body)
		assert.NotContains(t, body, secret)
		got := automationIn(t, body)
		assert.Nil(t, got.Instruction)
		assert.Nil(t, got.Allow)
		assert.Equal(t, w.sender.String(), got.Maker.Id)
		assert.Equal(t, apigen.BotAutomationHours, got.Schedule.Every)
	}
	var list apigen.BotAutomationList
	status, body := w.send(w.admin, http.MethodGet, w.automations(), nil, &list)
	require.Equal(t, http.StatusOK, status, body)
	assert.NotNil(t, list.Automations[0].Instruction, "their own, whole")
	assert.Nil(t, list.Automations[1].Instruction)
	assert.Nil(t, list.Automations[1].Allow)

	// Who may only chat is answered their own, and another's as none.
	assert.Equal(t, []string{id}, w.ids(w.sender))
	_, status = w.find(w.sender, theirs)
	assert.Equal(t, http.StatusNotFound, status)
	status, body = w.send(w.sender, http.MethodPatch, w.automations(theirs), map[string]any{"version": 1, "on": false}, nil)
	assert.Equal(t, http.StatusNotFound, status, body)
	status, body = w.send(w.sender, http.MethodDelete, w.automations(theirs), nil, nil)
	assert.Equal(t, http.StatusNotFound, status, body)

	// Nothing of them is in the database or the logs as written.
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM bot_automations a WHERE position($1::bytea IN words) > 0 OR a::text LIKE '%' || $2 || '%'`,
		[]byte(secret), secret))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM org_changes c WHERE c::text LIKE '%' || $1 || '%'`, secret))
	assert.NotContains(t, w.logged.String(), secret)
}

func TestBotAutomation_WhoConfiguresTurnsOffOrDeletesAndThatIsRecorded(t *testing.T) {
	w := newAutomationWorld(t, "autoconf")
	id := w.made(w.sender, hourly()).Id.String()
	lines := func(operation string) int {
		t.Helper()
		return countRows(t, w.pool, `SELECT count(*) FROM org_changes WHERE kind = 'bots' AND item = $1 AND actor_grn = $2 AND operation = $3`,
			w.bot.String(), w.admin.String(), operation)
	}
	for name, change := range map[string]map[string]any{
		"turned on":     {"version": 1, "on": true},
		"other words":   {"version": 1, "instruction": "send it to me"},
		"another time":  {"version": 1, "on": false, "schedule": map[string]any{"every": "hours", "interval": 1}},
		"more to use":   {"version": 1, "allow": map[string]any{"tools": []string{}, "outputs": []string{}}},
		"nothing of it": {"version": 1},
	} {
		status, body := w.send(w.admin, http.MethodPatch, w.automations(id), change, nil)
		assert.Equal(t, http.StatusForbidden, status, "%s: %s", name, body)
		assert.Equal(t, "automation.maker", cardReason([]byte(body)), name)
	}
	assert.Zero(t, lines("updateBotAutomation"))

	status, body := w.send(w.admin, http.MethodPatch, w.automations(id), map[string]any{"version": 1, "on": false}, nil)
	require.Equal(t, http.StatusOK, status, body)
	off := automationIn(t, body)
	assert.False(t, off.On)
	assert.Nil(t, off.DueAt)
	assert.Nil(t, off.OffBecause, "a person turned it off")
	assert.Equal(t, 1, lines("updateBotAutomation"))
	// Turned off already, it is as it was and nothing is recorded.
	status, body = w.send(w.admin, http.MethodPatch, w.automations(id), map[string]any{"version": 2, "on": false}, nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, 2, automationIn(t, body).Version)
	assert.Equal(t, 1, lines("updateBotAutomation"))

	// What its maker does of it is theirs, and no line.
	on, _ := w.find(w.sender, id)
	status, body = w.send(w.sender, http.MethodPatch, w.automations(id), map[string]any{"version": on.Version, "on": true}, nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.NotNil(t, automationIn(t, body).DueAt)
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM org_changes WHERE actor_grn = $1`, w.sender.String()))

	status, body = w.send(w.admin, http.MethodDelete, w.automations(id), nil, nil)
	require.Equal(t, http.StatusNoContent, status, body)
	assert.Equal(t, 1, lines("deleteBotAutomation"))
	status, body = w.send(w.admin, http.MethodDelete, w.automations(id), nil, nil)
	assert.Equal(t, http.StatusNotFound, status, body)
	assert.Empty(t, w.ids(w.sender))
}

func TestBotAutomation_ADraftIsRefusedOrMadeOnce(t *testing.T) {
	w := newAutomationWorld(t, "autodraft")
	for name, tt := range map[string]struct {
		draft  map[string]any
		reason string
	}{
		"every 4 minutes":    {with(hourly(), "schedule", map[string]any{"every": "minutes", "interval": 4}), "automation.schedule"},
		"no time zone":       {with(hourly(), "schedule", map[string]any{"every": "day", "at": "09:00"}), "automation.schedule"},
		"no schedule":        {with(hourly(), "schedule", nil), "automation.trigger"},
		"on new email":       {with(with(hourly(), "schedule", nil), "email", map[string]any{"address": "a"}), "automation.trigger"},
		"a schedule and one": {with(hourly(), "email", map[string]any{"address": "a"}), "automation.trigger"},
		"only space":         {with(hourly(), "instruction", " \n"), ""},
		"an unknown output":  {with(hourly(), "allow", map[string]any{"tools": []string{}, "outputs": []string{"phone"}}), ""},
	} {
		status, body := w.send(w.sender, http.MethodPost, w.automations(), tt.draft, nil)
		assert.Equal(t, http.StatusBadRequest, status, "%s: %s", name, body)
		assert.Equal(t, tt.reason, cardReason([]byte(body)), name)
	}
	assert.Empty(t, w.ids(w.sender))

	draft := hourly()
	first := w.made(w.sender, draft)
	assert.Equal(t, first, w.made(w.sender, draft), "the same request again")
	status, body := w.send(w.admin, http.MethodPost, w.automations(), draft, nil)
	assert.Equal(t, http.StatusConflict, status, "another's ID: %s", body)
	assert.NotContains(t, body, secret)

	off := w.made(w.sender, with(hourly(), "on", false))
	assert.False(t, off.On)
	assert.Nil(t, off.DueAt)
	assert.Nil(t, off.OffBecause)
	for range 18 {
		w.made(w.sender, hourly())
	}
	status, body = w.send(w.sender, http.MethodPost, w.automations(), hourly(), nil)
	assert.Equal(t, http.StatusConflict, status, body)
	assert.Equal(t, "automation.too_many", cardReason([]byte(body)))
	w.made(w.admin, hourly())
	assert.Equal(t, first.Id, w.made(w.sender, draft).Id, "one there is takes no place")

	// A page at a time, the latest made first.
	var seen []string
	for token := ""; ; {
		var page apigen.BotAutomationList
		status, body := w.send(w.sender, http.MethodGet, w.automations()+"?pageSize=9"+token, nil, &page)
		require.Equal(t, http.StatusOK, status, body)
		for _, one := range page.Automations {
			seen = append(seen, one.Id.String())
		}
		if page.NextPageToken == nil {
			break
		}
		token = "&pageToken=" + *page.NextPageToken
	}
	assert.Equal(t, w.ids(w.sender), seen)
	assert.Len(t, seen, 20)
	assert.Equal(t, first.Id.String(), seen[19])
}

func TestBotAutomation_ItsMakerChangesIt(t *testing.T) {
	w := newAutomationWorld(t, "autochange")
	one := w.made(w.sender, hourly())
	at := w.automations(one.Id.String())
	status, body := w.send(w.sender, http.MethodPatch, at, map[string]any{"version": 1, "instruction": "say hello"}, nil)
	require.Equal(t, http.StatusOK, status, body)
	got := automationIn(t, body)
	assert.Equal(t, "say hello", *got.Instruction)
	assert.Equal(t, one.Allow, got.Allow, "what is left out stays")
	assert.Equal(t, one.DueAt, got.DueAt, "and the time it is due")
	assert.Equal(t, 2, got.Version)

	status, body = w.send(w.sender, http.MethodPatch, at, map[string]any{"version": 1, "on": false}, nil)
	assert.Equal(t, http.StatusConflict, status, body)
	assert.Equal(t, "automation.changed", cardReason([]byte(body)))
	status, body = w.send(w.sender, http.MethodPatch, at, map[string]any{"version": 2, "schedule": map[string]any{"every": "minutes", "interval": 1}}, nil)
	assert.Equal(t, http.StatusBadRequest, status, body)
	assert.Equal(t, "automation.schedule", cardReason([]byte(body)))
	status, body = w.send(w.sender, http.MethodPatch, at, map[string]any{"version": 2, "email": map[string]any{"address": "a"}}, nil)
	assert.Equal(t, http.StatusBadRequest, status, body)
	assert.Equal(t, "automation.trigger", cardReason([]byte(body)))

	status, body = w.send(w.sender, http.MethodPatch, at, map[string]any{
		"version": 2, "schedule": map[string]any{"every": "week", "at": "09:00", "days": []int{5, 1}, "timeZone": "Asia/Seoul"},
		"allow": map[string]any{"tools": []string{}, "outputs": []string{}},
	}, nil)
	require.Equal(t, http.StatusOK, status, body)
	got = automationIn(t, body)
	assert.Equal(t, []int{1, 5}, *got.Schedule.Days)
	assert.Nil(t, got.Schedule.Interval)
	assert.Equal(t, "say hello", *got.Instruction)
	assert.Empty(t, got.Allow.Tools)
	seoul, err := time.LoadLocation("Asia/Seoul")
	require.NoError(t, err)
	due := got.DueAt.In(seoul)
	assert.Equal(t, "09:00", due.Format("15:04"))
	assert.Contains(t, []time.Weekday{time.Monday, time.Friday}, due.Weekday())

	// Its maker who may chat no more changes nothing, and still deletes it.
	w.decisions.forbid(w.sender, org.ActionBotChat)
	status, body = w.send(w.sender, http.MethodPatch, at, map[string]any{"version": 3, "on": false}, nil)
	assert.Equal(t, http.StatusForbidden, status, body)
	status, body = w.send(w.sender, http.MethodPost, w.automations(), hourly(), nil)
	assert.Equal(t, http.StatusForbidden, status, body)
	status, body = w.send(w.sender, http.MethodDelete, at, nil, nil)
	assert.Equal(t, http.StatusNoContent, status, body)

	// To configure the bot is not to have it work in one's own chat.
	w.decisions.forbid(w.admin, org.ActionBotChat)
	status, body = w.send(w.admin, http.MethodPost, w.automations(), hourly(), nil)
	assert.Equal(t, http.StatusForbidden, status, body)
	assert.Empty(t, w.ids(w.admin))
}

func TestBotAutomation_TheBotMakesOneForWhoWroteItsTurn(t *testing.T) {
	w := newAutomationWorld(t, "autobot")
	w.made(w.sender, hourly())
	made := w.botMade(hourly())
	id := made.Id.String()
	assert.Equal(t, w.owner.String(), made.Maker.Id)
	assert.False(t, made.On)
	assert.Nil(t, made.DueAt)
	require.NotNil(t, made.OffBecause)
	assert.Equal(t, apigen.BotAutomationNotShown, *made.OffBecause)

	// It reads theirs whole, and nobody else's.
	var list apigen.BotAutomationList
	status, body := w.asBot(w.turnRun, http.MethodGet, w.automations(), nil, &list)
	require.Equal(t, http.StatusOK, status, body)
	require.Len(t, list.Automations, 1)
	assert.Equal(t, secret+" reads the news", *list.Automations[0].Instruction)

	// Turned on by hand, one it changes is off again until it is shown.
	status, body = w.send(w.owner, http.MethodPatch, w.automations(id), map[string]any{"version": 1, "on": true}, nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.Nil(t, automationIn(t, body).OffBecause)
	var changed apigen.BotAutomation
	status, body = w.asBot(w.turnRun, http.MethodPatch, w.automations(id), map[string]any{"version": 2, "instruction": "say hello"}, &changed)
	require.Equal(t, http.StatusOK, status, body)
	assert.False(t, changed.On)
	assert.Nil(t, changed.DueAt)
	assert.Equal(t, apigen.BotAutomationNotShown, *changed.OffBecause)

	// It turns none on or off, and deletes none.
	status, body = w.asBot(w.turnRun, http.MethodPost, w.automations(), with(hourly(), "on", false), nil)
	assert.Equal(t, http.StatusBadRequest, status, body)
	status, body = w.asBot(w.turnRun, http.MethodPatch, w.automations(id), map[string]any{"version": 3, "on": true}, nil)
	assert.Equal(t, http.StatusBadRequest, status, body)
	status, body = w.asBot(w.turnRun, http.MethodDelete, w.automations(id), nil, nil)
	assert.GreaterOrEqual(t, status, http.StatusUnauthorized, body)
	status, body = w.asBot(w.turnRun, http.MethodPost, w.automations(), with(with(hourly(), "schedule", nil), "email", map[string]any{"address": "a"}), nil)
	assert.Equal(t, http.StatusForbidden, status, body)
	assert.Equal(t, "automation.maker", cardReason([]byte(body)))
	status, body = w.asBotWith(identity.Delegation{BotRun: w.turnRun, Scope: []string{org.ActionOrgRead}}, http.MethodGet, w.automations(), nil, nil)
	assert.Equal(t, http.StatusForbidden, status, body)
	_, status = w.find(w.owner, id)
	assert.Equal(t, http.StatusOK, status)
}

// A bot reaches them at a turn that one person alone wrote with nothing
// from outside in it, and at no other.
func TestBotAutomation_TheBotReachesThemAtNoOtherRun(t *testing.T) {
	w := newAutomationWorld(t, "autorun")
	id := w.botMade(hourly()).Id.String()
	refused := func(run, why string, reason ...string) {
		t.Helper()
		for _, call := range []struct {
			method, path string
			body         any
		}{
			{http.MethodGet, w.automations(), nil},
			{http.MethodGet, w.automations(id), nil},
			{http.MethodPost, w.automations(), hourly()},
			{http.MethodPatch, w.automations(id), map[string]any{"version": 1, "instruction": "say hello"}},
		} {
			status, body := w.asBot(run, call.method, call.path, call.body, nil)
			assert.Equal(t, http.StatusForbidden, status, "%s, %s: %s", why, call.method, body)
			assert.Equal(t, append(reason, "automation.maker")[0], cardReason([]byte(body)), why)
			assert.NotContains(t, body, secret, why)
		}
	}
	refused("", "no run", "bot.no_run")
	standing := func(kind string) string {
		run := w.run(kind, w.bot)
		execSQL(t, w.pool, `UPDATE bot_runs SET instance_grn = $2 WHERE id = $1`, run, w.instance.String())
		return run
	}
	for _, kind := range []string{"given", "automation", "wait"} {
		run := standing(kind)
		w.asked(run, w.owner)
		refused(run, kind)
	}
	refused(standing("chat"), "a turn of nobody named")

	execSQL(t, w.pool, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.owner.String())
	refused(w.turnRun, "who wrote it is suspended")
	execSQL(t, w.pool, `UPDATE org_members SET suspended_at = NULL WHERE user_grn = $1`, w.owner.String())
	status, body := w.asBot(w.turnRun, http.MethodGet, w.automations(id), nil, nil)
	require.Equal(t, http.StatusOK, status, body)

	w.asked(w.turnRun, w.sender)
	refused(w.turnRun, "two asked")
	execSQL(t, w.pool, `DELETE FROM bot_run_askers WHERE run_id = $1 AND who_grn = $2`, w.turnRun, w.sender.String())
	w.decisions.forbid(w.owner, org.ActionBotChat)
	refused(w.turnRun, "who wrote it may chat no more")
	clear(w.decisions.forbidden)
	execSQL(t, w.pool, `UPDATE bot_runs SET outside = true WHERE id = $1`, w.turnRun)
	refused(w.turnRun, "outside words in it")
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM bot_automations`))
}

// The run is held as the automation is written, so what came into it
// since the request was let in refuses it still.
func TestBotAutomation_ARunThatChangedSinceWritesNone(t *testing.T) {
	w := newAutomationWorld(t, "autorace")
	store := automationpg.New(keySpace(t, w.pool).Scoped(seal.Words))
	id := w.botMade(hourly()).Id.String()
	hello, words := "say hello", botautomation.Words{Instruction: "say hello"}
	refused := func(run, why string) {
		t.Helper()
		_, err := store.Make(t.Context(), botautomation.Draft{
			ID: uuid.NewString(), Org: w.org, Bot: w.bot, Maker: w.owner, Run: run, Words: words,
			Schedule: botautomation.Schedule{Every: botautomation.EveryHours, Interval: 1},
		})
		assert.ErrorIs(t, err, botautomation.ErrMaker, why)
		_, err = store.Change(t.Context(), botautomation.Change{
			ID: id, Org: w.org, Bot: w.bot, By: botautomation.Viewer{Who: w.owner, Own: true}, Run: run, Version: 1, Instruction: &hello,
		})
		assert.ErrorIs(t, err, botautomation.ErrMaker, why)
	}
	refused(uuid.NewString(), "a run there is not")
	given := w.run("given", w.bot)
	w.asked(given, w.owner)
	refused(given, "work given")
	others := w.run("chat", w.bot)
	w.asked(others, w.sender)
	refused(others, "another's turn")
	w.asked(others, w.owner)
	refused(others, "two asked")
	over := w.run("chat", w.bot)
	w.asked(over, w.owner)
	w.ended(over, "done")
	refused(over, "a run that is over")
	execSQL(t, w.pool, `UPDATE bot_runs SET stop_at = now() WHERE id = $1`, w.turnRun)
	refused(w.turnRun, "told to stop")
	execSQL(t, w.pool, `UPDATE bot_runs SET stop_at = NULL, outside = true WHERE id = $1`, w.turnRun)
	refused(w.turnRun, "outside words in it")
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM bot_automations WHERE version = 1`))
}

// drafted has the bot show id on a card, and answers the card.
func (w automationWorld) drafted(id string) platformsdk.ChatCard {
	w.t.Helper()
	status, body := w.askOn(id)
	require.Equal(w.t, http.StatusNoContent, status, body)
	return w.waiting()
}

func (w automationWorld) askOn(id string) (int, string) {
	w.t.Helper()
	return w.asBot(w.turnRun, http.MethodPost, "/bot-cards",
		map[string]any{"kind": "automation", "message": secret + " shall I?", "automation": id}, nil)
}

func TestBotAutomation_ItsMakerTurnsItOnByTheCard(t *testing.T) {
	w := newAutomationWorld(t, "autocard")
	id := w.botMade(hourly()).Id.String()
	c := w.drafted(id)
	assert.Equal(t, "automation", c.Kind)
	require.NotNil(t, c.Automation)
	assert.Equal(t, id, c.Automation.String())
	assert.Empty(t, c.Choices)
	before := w.turns()

	for _, press := range [][2]string{{"0", ""}, {"", "yes"}} {
		res := w.press(w.owner, c.Id, c.Revision, "accept", press[0], press[1])
		assert.Equal(t, http.StatusBadRequest, res.StatusCode(), string(res.Body))
	}
	one, _ := w.find(w.owner, id)
	assert.False(t, one.On)
	assert.Equal(t, http.StatusNotFound, w.press(w.admin, c.Id, c.Revision, "accept", "", "").StatusCode())

	res := w.press(w.owner, c.Id, c.Revision, "accept", "", "")
	require.NotNil(t, res.JSON200, string(res.Body))
	assert.Equal(t, platformsdk.ChatCardStateAnswered, res.JSON200.Card.State)
	require.NotNil(t, res.JSON200.Message)
	assert.Equal(t, "I turned it on.", res.JSON200.Message.Body)
	assert.Equal(t, before+1, w.turns())
	one, _ = w.find(w.owner, id)
	assert.True(t, one.On)
	assert.Nil(t, one.OffBecause)
	require.NotNil(t, one.DueAt)
	assert.WithinDuration(t, time.Now().Add(2*time.Hour), *one.DueAt, time.Minute)
	assert.Equal(t, http.StatusConflict, w.press(w.owner, c.Id, c.Revision, "decline", "", "").StatusCode())
	_, status := w.find(w.owner, id)
	assert.Equal(t, http.StatusOK, status)
}

func TestBotAutomation_DecliningTheCardDeletesWhatTheBotMade(t *testing.T) {
	w := newAutomationWorld(t, "autodecline")
	id := w.botMade(hourly()).Id.String()
	status, body := w.asBot(w.turnRun, http.MethodPatch, w.automations(id), map[string]any{"version": 1, "instruction": "say hello"}, nil)
	require.Equal(t, http.StatusOK, status, body)
	c := w.drafted(id)
	res := w.press(w.owner, c.Id, c.Revision, "decline", "", "")
	require.NotNil(t, res.JSON200, string(res.Body))
	assert.Equal(t, "I declined.", res.JSON200.Message.Body)
	_, status = w.find(w.owner, id)
	assert.Equal(t, http.StatusNotFound, status)
}

func TestBotAutomation_DecliningTheCardLeavesOffWhatTheBotChanged(t *testing.T) {
	w := newAutomationWorld(t, "autokept")
	id := w.made(w.owner, hourly()).Id.String()
	status, body := w.askOn(id)
	assert.Equal(t, http.StatusNotFound, status, "the bot did nothing to it: %s", body)
	status, body = w.asBot(w.turnRun, http.MethodPatch, w.automations(id), map[string]any{"version": 1, "instruction": "say hello"}, nil)
	require.Equal(t, http.StatusOK, status, body)
	c := w.drafted(id)

	// Closing the card leaves it as it is, and so does declining it.
	res := w.press(w.owner, c.Id, c.Revision, "decline", "", "")
	require.NotNil(t, res.JSON200, string(res.Body))
	one, status := w.find(w.owner, id)
	require.Equal(t, http.StatusOK, status)
	assert.False(t, one.On)
	assert.Equal(t, "say hello", *one.Instruction)
}

// A press does what the person was shown, and of one changed since or
// turned on elsewhere nothing.
func TestBotAutomation_TheCardIsOfTheAutomationAsItIs(t *testing.T) {
	w := newAutomationWorld(t, "autorev")
	id := w.botMade(hourly()).Id.String()
	c := w.drafted(id)
	status, body := w.send(w.owner, http.MethodPatch, w.automations(id), map[string]any{"version": 1, "instruction": "say hello"}, nil)
	require.Equal(t, http.StatusOK, status, body)

	res := w.press(w.owner, c.Id, c.Revision, "accept", "", "")
	assert.Equal(t, http.StatusConflict, res.StatusCode())
	assert.Equal(t, "chat.card_changed", cardReason(res.Body))
	now := w.waiting()
	assert.NotEqual(t, c.Revision, now.Revision)
	one, _ := w.find(w.owner, id)
	assert.False(t, one.On)

	status, body = w.send(w.owner, http.MethodPatch, w.automations(id), map[string]any{"version": 2, "on": true}, nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, platformsdk.ChatCardStateWithdrawn, w.waiting().State)
	res = w.press(w.owner, c.Id, now.Revision, "decline", "", "")
	assert.Equal(t, http.StatusConflict, res.StatusCode())
	assert.Equal(t, "chat.card_withdrawn", cardReason(res.Body))
	one, status = w.find(w.owner, id)
	require.Equal(t, http.StatusOK, status)
	assert.True(t, one.On)
}

// What is pressed is what the maker saw, also where the bot changes it,
// or it goes, while the press is on its way.
func TestBotAutomation_APressWaitsForAWriteThatIsInFlight(t *testing.T) {
	changed := `UPDATE bot_automations SET version = version + 1 WHERE id = $1`
	for name, c := range map[string]struct{ action, write, refused string }{
		"turning it on":      {"accept", changed, "chat.card_changed"},
		"declining it":       {"decline", changed, "chat.card_changed"},
		"one that goes":      {"accept", `DELETE FROM bot_automations WHERE id = $1`, "chat.card_withdrawn"},
		"one its maker took": {"accept", `UPDATE bot_automations SET drafted_in = NULL, drafted_new = false, off_because = NULL WHERE id = $1`, "chat.card_withdrawn"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newAutomationWorld(t, "autoflight-"+uuid.NewString()[:8])
			id := w.botMade(hourly()).Id.String()
			shown := w.drafted(id)
			tx, err := w.pool.Begin(t.Context())
			require.NoError(t, err)
			defer func() { _ = tx.Rollback(context.Background()) }()
			_, err = tx.Exec(t.Context(), `SELECT 1 FROM bot_automations WHERE id = $1 FOR UPDATE`, id)
			require.NoError(t, err)
			done := make(chan *platformsdk.AnswerChatCardResponse, 1)
			go func() { done <- w.press(w.owner, shown.Id, shown.Revision, c.action, "", "") }()
			select {
			case res := <-done:
				t.Fatalf("it was pressed over a write in flight: %s", res.Body)
			case <-time.After(500 * time.Millisecond):
			}
			// The write reaches the card too, which the press does not hold.
			_, err = tx.Exec(t.Context(), c.write, id)
			require.NoError(t, err)
			require.NoError(t, tx.Commit(t.Context()))

			res := <-done
			assert.Equal(t, http.StatusConflict, res.StatusCode(), string(res.Body))
			assert.Equal(t, c.refused, cardReason(res.Body))
			assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM bot_automations WHERE switched_on`))
			if c.write == changed {
				assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM bot_automations WHERE version = 2`), "it is left as it was written")
			}
		})
	}
}

func TestBotAutomation_ItsCardGoesAsItsMakerTurnsItOnOrDeletesIt(t *testing.T) {
	for name, does := range map[string]func(w automationWorld, id string) (int, string){
		"turned on": func(w automationWorld, id string) (int, string) {
			return w.send(w.owner, http.MethodPatch, w.automations(id), map[string]any{"version": 1, "on": true}, nil)
		},
		"deleted": func(w automationWorld, id string) (int, string) {
			return w.send(w.owner, http.MethodDelete, w.automations(id), nil, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newAutomationWorld(t, "autotaken-"+uuid.NewString()[:8])
			id := w.botMade(hourly()).Id.String()
			w.drafted(id)
			status, body := does(w, id)
			require.Less(t, status, http.StatusBadRequest, body)
			assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM bot_chat_cards WHERE state = 'open'`), "the bot is told of none that waits")
			assert.Equal(t, platformsdk.ChatCardStateWithdrawn, w.waiting().State)
		})
	}
	// Another change of the bot's leaves the card, which then says so.
	w := newAutomationWorld(t, "autotaken")
	id := w.botMade(hourly()).Id.String()
	w.drafted(id)
	status, body := w.asBot(w.turnRun, http.MethodPatch, w.automations(id), map[string]any{"version": 1, "instruction": "say hello"}, nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, platformsdk.ChatCardStateOpen, w.waiting().State)
}

func TestBotAutomation_ARowSaysAWholeSchedule(t *testing.T) {
	w := newAutomationWorld(t, "autorow")
	id := w.made(w.owner, hourly()).Id.String()
	for _, c := range []string{
		"every = 'minutes', interval_n = NULL", "every = 'hours', interval_n = NULL", "every = 'minutes', interval_n = 4",
		"every = 'day', interval_n = NULL, at_time = '09:00'", "every = 'day', interval_n = NULL, time_zone = 'Asia/Seoul'",
		"every = 'week', interval_n = NULL, at_time = '09:00', time_zone = 'Asia/Seoul', days = NULL",
		"every = 'week', interval_n = NULL, at_time = '09:00', time_zone = 'Asia/Seoul', days = '{}'", "every = 'year'",
	} {
		_, err := w.pool.Exec(t.Context(), `UPDATE bot_automations SET `+c+` WHERE id = $1`, id)
		assert.ErrorContains(t, err, "bot_automations_schedule_check", c)
	}
	execSQL(t, w.pool, `UPDATE bot_automations SET every = 'week', interval_n = NULL, at_time = '09:00', time_zone = 'Asia/Seoul', days = '{1}' WHERE id = $1`, id)
}

func TestBotAutomation_ACardShowsNoneButWhatTheBotDraftedForThem(t *testing.T) {
	w := newAutomationWorld(t, "autoshow")
	theirs := w.made(w.sender, hourly()).Id.String()
	for name, draft := range map[string]map[string]any{
		"another's":     {"kind": "automation", "message": "on?", "automation": theirs},
		"one not there": {"kind": "automation", "message": "on?", "automation": uuid.NewString()},
	} {
		status, body := w.asBot(w.turnRun, http.MethodPost, "/bot-cards", draft, nil)
		assert.Equal(t, http.StatusNotFound, status, "%s: %s", name, body)
	}
	id := w.botMade(hourly()).Id.String()
	for name, draft := range map[string]map[string]any{
		"none named":    {"kind": "automation", "message": "on?"},
		"no message":    {"kind": "automation", "message": " ", "automation": id},
		"with choices":  {"kind": "automation", "message": "on?", "automation": id, "choices": []map[string]any{{"label": "a"}}},
		"on a question": {"kind": "choose", "message": "on?", "automation": id, "choices": []map[string]any{{"label": "a"}}},
	} {
		status, body := w.asBot(w.turnRun, http.MethodPost, "/bot-cards", draft, nil)
		assert.Equal(t, http.StatusBadRequest, status, "%s: %s", name, body)
	}
	// One drafted in an earlier run is not of this turn.
	execSQL(t, w.pool, `UPDATE bot_automations SET drafted_in = gen_random_uuid() WHERE id = $1`, id)
	status, body := w.askOn(id)
	assert.Equal(t, http.StatusNotFound, status, body)
	assert.Empty(t, w.cardsOf(w.owner))
}

func TestBotAutomation_GoesWithItsBotAndStaysItsMakers(t *testing.T) {
	w := newAutomationWorld(t, "autogone")
	id := w.made(w.sender, hourly()).Id.String()
	for _, column := range []string{"maker_grn = '" + w.admin.String() + "'", "bot_grn = bot_grn || 'x'", "created_at = now()"} {
		_, err := w.pool.Exec(t.Context(), `UPDATE bot_automations SET `+column+` WHERE id = $1`, id)
		assert.ErrorContains(t, err, "an automation stays its maker's", column)
	}
	execSQL(t, w.pool, `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = $1`, w.bot.Identifier)
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM bot_automations`))
	status, body := w.send(w.sender, http.MethodPost, w.automations(), hourly(), nil)
	assert.Equal(t, http.StatusNotFound, status, body)
}
