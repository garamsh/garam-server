package integration_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/connection"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	slackpg "github.com/garamsh/garam-server/platform/internal/slackapp/postgres"
	"github.com/garamsh/garam/lib/grn"
)

const slackChannelsPath = "/v1/orgs/slackacme/slack/channels"

// slackGivingWorld is slackPostWorld over HTTP, where bea, who is linked, and
// dan, who is not, may configure every bot, and cal, who is linked, none.
type slackGivingWorld struct {
	*slackPostWorld
	handler   http.Handler
	sessions  *authnpg.SessionStore
	decisions *currentDecisions
	browsers  map[grn.GRN]*http.Cookie
}

func newSlackGivingWorld(t *testing.T) *slackGivingWorld {
	t.Helper()
	w := &slackGivingWorld{slackPostWorld: newSlackPostWorld(t, connection.ValueAllow), browsers: map[grn.GRN]*http.Cookie{}}
	execSQL(t, w.pool, `UPDATE org_members SET role = 'admin' WHERE user_grn = $1`, w.bea.String())
	w.decisions = newCurrentDecisions(w.pool)
	var srv *api.Server
	srv, w.sessions = apiServerWith(t, w.pool, w.decisions)
	w.handler = apigen.HandlerWithOptions(srv.WithConnections(w.service).WithSlackChannels(w.channels),
		apigen.StdHTTPServerOptions{ErrorHandlerFunc: api.BindingError, Middlewares: []apigen.MiddlewareFunc{api.RecordChanges}})
	for _, who := range []grn.GRN{w.bea, w.cal, w.dan} {
		w.browsers[who] = (&slackLinkWorld{sessions: w.sessions}).browser(t, who)
	}
	return w
}

func (w *slackGivingWorld) as(who grn.GRN, method, path, body string) (int, []byte) {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.AddCookie(w.browsers[who])
	out := httptest.NewRecorder()
	w.handler.ServeHTTP(out, r)
	return out.Code, bytes.Clone(out.Body.Bytes())
}

// another is another bot of the organization's, with the connection or not.
func (w *slackGivingWorld) another(t *testing.T, name string, given bool) grn.GRN {
	t.Helper()
	b := seedBot(t, botpg.NewExecutionStore(w.pool), w.acme)
	execSQL(t, w.pool, `UPDATE bots SET name = $2 WHERE grn = $1`, b.String(), name)
	if given {
		w.give(t, b, connection.ValueAllow)
	}
	return b
}

// known is garam's ID of a channel of Slack's nobody was given yet.
func (w *slackGivingWorld) known(t *testing.T, slack string) string {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, w.pool.QueryRow(t.Context(), `INSERT INTO slack_channels (team_id, channel) VALUES ('T1', $1)
		ON CONFLICT (team_id, channel) DO UPDATE SET channel = EXCLUDED.channel RETURNING id`, slack).Scan(&id))
	return id.String()
}

func botPath(channel string, bot grn.GRN) string {
	return slackChannelsPath + "/" + channel + "/bots/" + bot.Identifier
}

func (w *slackGivingWorld) gives(t *testing.T, who grn.GRN, channel string, bot grn.GRN) apigen.SlackChannel {
	t.Helper()
	status, body := w.as(who, http.MethodPut, botPath(channel, bot), "")
	return channelSaid(t, status, body)
}

func channelSaid(t *testing.T, status int, body []byte) apigen.SlackChannel {
	t.Helper()
	require.Equal(t, http.StatusOK, status, string(body))
	var out apigen.SlackChannel
	require.NoError(t, json.Unmarshal(body, &out))
	return out
}

func (w *slackGivingWorld) lists(t *testing.T, who grn.GRN, query string) apigen.SlackChannelList {
	t.Helper()
	status, body := w.as(who, http.MethodGet, slackChannelsPath+query, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var out apigen.SlackChannelList
	require.NoError(t, json.Unmarshal(body, &out))
	return out
}

func botsIn(ch apigen.SlackChannel) []string {
	out := []string{}
	for _, b := range ch.Bots {
		said := b.Bot.Name
		if b.Unusable != nil {
			said += " " + *b.Unusable
		}
		if !b.MayChange {
			said += " not mine"
		}
		out = append(out, said)
	}
	return out
}

// drawn is a list as its lines: the name, whether it is private, why it
// cannot be given, and the bots.
func drawn(list apigen.SlackChannelList) []string {
	out := []string{}
	for _, ch := range list.Channels {
		name, why := "-", "open"
		if ch.Channel.Name != nil {
			name = *ch.Channel.Name
		}
		if ch.WhyNot != nil {
			why = *ch.WhyNot
		}
		if ch.MayGive != (ch.WhyNot == nil) {
			why += " and mayGive differs"
		}
		out = append(out, fmt.Sprintf("%s private=%t %s %v", name, ch.Channel.Private, why, botsIn(ch)))
	}
	return out
}

func TestSlackGiving_AMemberWhoMayConfigureTheBotGivesItAChannel(t *testing.T) {
	w := newSlackGivingWorld(t)
	w.rooms.set("C1", "general", false, false)
	general := w.known(t, "C1")

	got := w.gives(t, w.dan, general, w.bot)
	assert.Equal(t, general, got.Id)
	assert.Equal(t, apigen.SlackChannelLabel{Name: new("general")}, got.Channel)
	assert.Equal(t, []string{"roa"}, botsIn(got))
	assert.Equal(t, w.bot.String(), *got.Unnamed, "the one bot of a channel answers a call that names none")
	assert.True(t, got.MayGive)
	assert.Equal(t, connection.CallDid, w.post(t, general, "here").State, "and it posts there")
	assert.Equal(t, got, w.gives(t, w.dan, general, w.bot), "what it has already is answered the same")

	status, body := w.as(w.dan, http.MethodDelete, botPath(general, w.bot), "")
	require.Equal(t, http.StatusNoContent, status, string(body))
	_, err := w.call(w.bot, w.run, "post_message", map[string]any{"channel": general, "text": "again"})
	assert.ErrorIs(t, err, connection.ErrNotGivenThere)
	for _, other := range []string{general, uuid.NewString(), "general"} {
		status, body = w.as(w.dan, http.MethodDelete, botPath(other, w.bot), "")
		assert.Equal(t, http.StatusNoContent, status, string(body))
	}
	assert.Equal(t, []string{
		"giveBotSlackChannel bots " + w.bot.String() + " " + general + " " + w.dan.String(),
		"takeBotSlackChannel bots " + w.bot.String() + " " + general + " " + w.dan.String(),
	}, texts(t, w.pool, `SELECT concat_ws(' ', operation, kind, item, member_grn, actor_grn) FROM org_changes WHERE kind = 'bots' ORDER BY id`),
		"each change is recorded once, by garam's own ID of the channel, and what changed nothing is not")
}

func TestSlackGiving_IsRefusedByWhatSlackSaysOfTheChannel(t *testing.T) {
	w := newSlackGivingWorld(t)
	bare, mine := w.another(t, "bare", false), w.registered(t, w.bea)
	w.rooms.set("C1", "general", false, false)
	w.rooms.set("G1", "secret", true, false, "UBEA")
	w.rooms.set("G2", "others", true, false, "UCAL")
	w.rooms.set("G3", "others-shared", true, true, "UCAL")
	w.rooms.set("C2", "fair", false, true)
	w.rooms.set("C3", "left", false, false)
	w.rooms.channels["C3"]["is_member"] = false
	w.rooms.set("C4", "left-shared", false, true)
	w.rooms.channels["C4"]["is_member"] = false
	const nowhere = "404 slack_channel_not_found"
	for name, c := range map[string]struct {
		who   grn.GRN
		slack string
		bot   grn.GRN
		want  string
	}{
		"who is in it gives a private one":          {w.bea, "G1", w.bot, ""},
		"a private one the caller is not in":        {w.bea, "G2", w.bot, nowhere},
		"one that is shared too":                    {w.bea, "G3", w.bot, nowhere},
		"a private one, by who linked nothing":      {w.dan, "G1", w.bot, nowhere},
		"one the app is not in":                     {w.bea, "C3", w.bot, nowhere},
		"one that is shared, and the app not in it": {w.bea, "C4", w.bot, nowhere},
		"one Slack does not know":                   {w.bea, "C9", w.bot, nowhere},
		"one that is shared":                        {w.bea, "C2", w.bot, "409 slack_channel_shared"},
		"a bot without the connection":              {w.bea, "C1", bare, "409 slack_not_given"},
		"a bot on its owner's computer":             {w.bea, "C1", mine, "409 "},
		"that bot, and a private one not theirs":    {w.bea, "G2", bare, nowhere},
		"who may not configure the bot":             {w.cal, "G2", w.bot, "403 "},
	} {
		t.Run(name, func(t *testing.T) {
			channel := w.known(t, c.slack)
			status, body := w.as(c.who, http.MethodPut, botPath(channel, c.bot), "")
			if c.want == "" {
				assert.Equal(t, http.StatusOK, status, string(body))
				return
			}
			assert.Equal(t, c.want, refusal(t, status, body))
		})
	}
	general := w.known(t, "C1")
	for name, id := range map[string]string{"no ID": "general", "an ID of none": uuid.NewString()} {
		status, body := w.as(w.bea, http.MethodPut, botPath(id, w.bot), "")
		assert.Equal(t, nowhere, refusal(t, status, body), name)
	}
	w.rooms.away = true
	w.now = w.now.Add(2 * time.Minute)
	status, body := w.as(w.bea, http.MethodPut, botPath(general, w.bot), "")
	assert.Equal(t, nowhere, refusal(t, status, body), "no answer is no")
	w.rooms.away = false
	require.NoError(t, slackapp.EndBy(slackpg.New(w.pool, connectionpg.EndByItself))(t.Context(), w.workspace(t)))
	status, body = w.as(w.bea, http.MethodPut, botPath(general, w.bot), "")
	assert.Equal(t, nowhere, refusal(t, status, body), "no workspace has no channel")
	assert.Empty(t, texts(t, w.pool, `SELECT bot_grn FROM slack_channel_bots`))
}

// refusal is a refusal's status and reason.
func refusal(t *testing.T, status int, body []byte) string {
	t.Helper()
	var e struct{ Reason string }
	require.NoError(t, json.Unmarshal(body, &e), string(body))
	return fmt.Sprintf("%d %s", status, e.Reason)
}

func TestSlackGiving_WhoIsNotInAPrivateChannelTakesABotOutOfIt(t *testing.T) {
	w := newSlackGivingWorld(t)
	w.rooms.set("G1", "secret", true, false, "UBEA")
	secret := w.known(t, "G1")
	w.gives(t, w.bea, secret, w.bot)
	status, body := w.as(w.dan, http.MethodDelete, botPath(secret, w.bot), "")
	require.Equal(t, http.StatusNoContent, status, string(body))
	assert.Empty(t, texts(t, w.pool, `SELECT bot_grn FROM slack_channel_bots`))
	w.gives(t, w.bea, secret, w.bot)
	status, _ = w.as(w.cal, http.MethodDelete, botPath(secret, w.bot), "")
	assert.Equal(t, http.StatusForbidden, status)
	assert.Len(t, texts(t, w.pool, `SELECT bot_grn FROM slack_channel_bots`), 1)
}

func (w *slackGivingWorld) picks(who grn.GRN, channel string, bot *grn.GRN) (int, []byte) {
	body := `{}`
	if bot != nil {
		body = `{"bot":"` + bot.String() + `"}`
	}
	return w.as(who, http.MethodPut, slackChannelsPath+"/"+channel+"/unnamed", body)
}

func TestSlackGiving_WhichBotAnswersACallThatNamesNone(t *testing.T) {
	w := newSlackGivingWorld(t)
	w.rooms.set("C1", "general", false, false)
	w.rooms.set("G2", "others", true, false, "UCAL")
	general := w.known(t, "C1")
	sol, tak := w.another(t, "sol", true), w.another(t, "tak", true)

	w.gives(t, w.bea, general, w.bot)
	status, body := w.picks(w.bea, general, nil)
	assert.Equal(t, w.bot.String(), *channelSaid(t, status, body).Unnamed, "the one bot of a channel is it, whatever was picked")
	got := w.gives(t, w.bea, general, sol)
	assert.Equal(t, []string{"roa", "sol"}, botsIn(got))
	assert.Equal(t, w.bot.String(), *got.Unnamed, "the first goes on answering")
	assert.Equal(t, w.bot.String(), *w.gives(t, w.bea, general, tak).Unnamed)

	status, body = w.picks(w.bea, general, &sol)
	assert.Equal(t, sol.String(), *channelSaid(t, status, body).Unnamed)
	assert.Equal(t, []string{"setSlackChannelUnnamed " + sol.String()},
		texts(t, w.pool, `SELECT operation || ' ' || item FROM org_changes WHERE operation = 'setSlackChannelUnnamed'`))
	status, _ = w.as(w.bea, http.MethodDelete, botPath(general, sol), "")
	require.Equal(t, http.StatusNoContent, status)
	assert.Nil(t, w.lists(t, w.bea, "").Channels[0].Unnamed, "the pick ends as the picked one is taken out")
	status, _ = w.as(w.bea, http.MethodDelete, botPath(general, tak), "")
	require.Equal(t, http.StatusNoContent, status)
	assert.Equal(t, w.bot.String(), *w.lists(t, w.bea, "").Channels[0].Unnamed, "the one that is left is it")

	status, body = w.picks(w.bea, general, &sol)
	assert.Equal(t, "409 slack_not_given", refusal(t, status, body), "a bot without the channel")
	status, body = w.picks(w.bea, w.known(t, "G2"), nil)
	assert.Equal(t, "404 slack_channel_not_found", refusal(t, status, body))
	status, _ = w.picks(w.cal, general, nil)
	assert.Equal(t, http.StatusForbidden, status)
	status, _ = w.as(w.bea, http.MethodPut, slackChannelsPath+"/"+general+"/unnamed", `{"bot":"grn:elsewhere/iam/bot/x"}`)
	assert.Equal(t, http.StatusBadRequest, status)

	w.gives(t, w.bea, general, sol)
	w.decisions.forbidOn(w.bea, org.ActionBotConfigure, w.bot)
	for _, to := range []*grn.GRN{&sol, nil} {
		status, _ = w.picks(w.bea, general, to)
		assert.Equal(t, http.StatusForbidden, status, "who answers is put out of its place by who may configure it")
	}
	status, _ = w.picks(w.dan, general, nil)
	assert.Equal(t, http.StatusOK, status)
	status, body = w.picks(w.bea, general, &sol)
	assert.Equal(t, sol.String(), *channelSaid(t, status, body).Unnamed, "where none answers only theirs is asked about")
}

func TestSlackGiving_BotsGivenAtOnceLeaveOnePicked(t *testing.T) {
	w := newSlackGivingWorld(t)
	at, sol := w.workspace(t), w.another(t, "sol", true)
	for i := range 40 {
		channel := uuid.MustParse(w.known(t, fmt.Sprintf("C%d", i)))
		var both sync.WaitGroup
		for _, b := range []grn.GRN{w.bot, sol} {
			both.Go(func() {
				assert.NoError(t, w.channels.Give(t.Context(), slackapp.Giving{Workspace: at, Channel: channel, Bot: b}))
			})
		}
		both.Wait()
	}
	assert.Empty(t, texts(t, w.pool, `SELECT channel FROM slack_channels WHERE unnamed_bot IS NULL`))
}

func TestSlackGiving_TheListSaysWhatEachReaderMayDoWithAChannel(t *testing.T) {
	w := newSlackGivingWorld(t)
	w.rooms.set("C1", "general", false, false)
	w.rooms.set("C2", "fair", false, true)
	w.rooms.set("C3", "Left", false, false)
	w.rooms.set("G1", "secret", true, false, "UBEA")
	w.rooms.set("G2", "deals", true, true, "UBEA", "UCAL")
	mine := w.registered(t, w.cal)
	left := w.known(t, "C3")
	w.gives(t, w.bea, w.known(t, "C1"), w.bot)
	w.channel(t, mine, "G1", false)
	w.gives(t, w.bea, left, w.bot)
	w.rooms.channels["C3"]["is_member"] = false
	w.rooms.in[appItself] = without(w.rooms.in[appItself], "C3")
	w.now = w.now.Add(2 * time.Minute)

	assert.Equal(t, []string{
		"deals private=true shared []",
		"fair private=false shared []",
		"general private=false open [roa]",
		"Left private=false left [roa]",
		"secret private=true open [Mine owner_not_in_it]",
	}, drawn(w.lists(t, w.bea, "")))
	dans := drawn(w.lists(t, w.dan, ""))
	assert.ElementsMatch(t, []string{
		"fair private=false shared []",
		"general private=false open [roa]",
		"Left private=false left [roa]",
		"- private=true not_in_it []",
		"- private=true not_in_it [Mine]",
	}, dans, "an owner who linked nothing is told no name, and not who is not in it")
	assert.Equal(t, []string{"secret private=true open [Mine owner_not_in_it]"}, drawn(w.lists(t, w.bea, "?bot="+mine.String())))

	var paged []string
	token := ""
	for range 5 {
		page := w.lists(t, w.bea, "?pageSize=2&pageToken="+token)
		paged = append(paged, drawn(page)...)
		if page.NextPageToken == nil {
			break
		}
		token = *page.NextPageToken
	}
	assert.Equal(t, drawn(w.lists(t, w.bea, "")), paged)

	execSQL(t, w.pool, `INSERT INTO bot_switch_offs (bot_grn, org_grn) VALUES ($1, $2)`, mine.String(), w.acme.String())
	require.NoError(t, w.service.RemoveBotConnection(t.Context(), w.acme, "slack", w.bot))
	w.decisions.forbidOn(w.bea, org.ActionBotConfigure, mine)
	assert.Contains(t, drawn(w.lists(t, w.bea, "")), "secret private=true open [Mine off not mine]")
	assert.Contains(t, drawn(w.lists(t, w.bea, "")), "general private=false open [roa not_given]")
	w.decisions.forbidOn(w.bea, org.ActionBotRead, mine)
	for _, ch := range w.lists(t, w.bea, "").Channels {
		if ch.Channel.Name != nil && *ch.Channel.Name == "secret" {
			assert.Empty(t, ch.Bots)
			assert.Nil(t, ch.Unnamed, "a bot that is left out is not named as the one that answers")
		}
	}

	w.rooms.away = true
	w.now = w.now.Add(2 * time.Minute)
	assert.Len(t, w.lists(t, w.bea, "").Channels, 3, "what bots have is told where Slack does not answer")
	for _, ch := range w.lists(t, w.bea, "").Channels {
		assert.Equal(t, "no_answer", *ch.WhyNot)
		assert.Equal(t, apigen.SlackChannelLabel{Private: true}, ch.Channel)
	}
	assert.NotContains(t, strings.Join(texts(t, w.pool, `SELECT to_jsonb(c)::text FROM slack_channels c`), " "), "secret")
}

func TestSlackGiving_WhoReadsTheList(t *testing.T) {
	w := newSlackGivingWorld(t)
	w.rooms.set("C1", "general", false, false)
	status, _ := w.as(w.cal, http.MethodGet, slackChannelsPath, "")
	assert.Equal(t, http.StatusForbidden, status)
	status, _ = w.as(w.cal, http.MethodGet, slackChannelsPath+"?bot="+w.bot.String(), "")
	assert.Equal(t, http.StatusForbidden, status)
	for _, bad := range []string{"?bot=roa", "?bot=grn:elsewhere/iam/bot/x", "?pageToken=nonsense"} {
		status, _ = w.as(w.bea, http.MethodGet, slackChannelsPath+bad, "")
		assert.Equal(t, http.StatusBadRequest, status, bad)
	}
	// Cal may now configure one bot, and nothing of the organization.
	sol := w.another(t, "sol", true)
	w.decisions.permit(w.cal, org.ActionBotConfigure)
	w.decisions.forbidOn(w.cal, org.ActionBotConfigure, w.acme)
	w.decisions.forbidOn(w.cal, org.ActionBotConfigure, sol)
	assert.Equal(t, []string{"general private=false open []"}, drawn(w.lists(t, w.cal, "")))
	w.decisions.forbidOn(w.cal, org.ActionBotConfigure, w.bot)
	status, _ = w.as(w.cal, http.MethodGet, slackChannelsPath, "")
	assert.Equal(t, http.StatusForbidden, status)

	require.NoError(t, slackapp.EndBy(slackpg.New(w.pool, connectionpg.EndByItself))(t.Context(), w.workspace(t)))
	status, body := w.as(w.bea, http.MethodGet, slackChannelsPath, "")
	assert.Equal(t, "409 slack_not_connected", refusal(t, status, body))
}
