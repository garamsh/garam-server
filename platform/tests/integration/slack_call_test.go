package integration_test

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/botswitch"
	botswitchpg "github.com/garamsh/garam-server/platform/internal/botswitch/postgres"
	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam-server/platform/internal/connection"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	"github.com/garamsh/garam-server/platform/internal/givenwork"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	slackcall "github.com/garamsh/garam-server/platform/internal/slackapp/call"
	slackcallpg "github.com/garamsh/garam-server/platform/internal/slackapp/call/postgres"
	slackpost "github.com/garamsh/garam-server/platform/internal/slackapp/post"
	slackpg "github.com/garamsh/garam-server/platform/internal/slackapp/postgres"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// slackCallWorld is slackWordsWorld whose bot is on a cluster that takes
// calls from Slack.
type slackCallWorld struct {
	*slackWordsWorld
	store   *slackcallpg.Work
	work    *givenwork.Service
	answers *slackcall.Answers
	lines   *slackcall.Lines
	// refused are those who may not give the bot work.
	refused map[string]bool
}

func newSlackCallWorld(t *testing.T, limits botrun.Limits) *slackCallWorld {
	t.Helper()
	w := &slackCallWorld{slackWordsWorld: newSlackWordsWorld(t), refused: map[string]bool{}}
	w.onACluster(t, "call-"+uuid.NewString()[:8])
	switches, keys := botswitchpg.New(w.pool), keySpace(t, w.pool)
	holds := func(ctx context.Context, tx pgx.Tx, keys seal.Keys, org, bot grn.GRN) (bool, error) {
		held, err := switches.Held(ctx, tx, keys, org, bot)
		return held != botswitch.HeldNone, err
	}
	w.store = slackcallpg.New(w.pool, keys, holds)
	w.work = givenwork.New(botrunpg.New(w.pool).WithHolds(keys, holds).WithCalls(slackcallpg.Give),
		taskpg.New(keys.Scoped(seal.Tasks)).WithHolds(holds), limits).WithCalls(w.store)
	w.answers = slackcall.NewAnswers(w.store, w.calls, slackpost.ToolPost, w.cfg.Logger)
	own := w.rooms.srv.URL + "/own/"
	w.lines = slackcall.NewLines(w.store, w.channels,
		slackcall.LineMethods{Post: own + "post", Update: own + "update", Delete: own + "delete", Alone: own + "alone"}, w.cfg.Logger)
	w.rooms.set("C1", "general", false, false, "UCAL", "UBEA")
	return w
}

// onACluster has the world's bot be one of a cluster, called roa, with the
// connection and the channel C1, and with whoever answered for it.
func (w *slackCallWorld) onACluster(t *testing.T, id string) {
	t.Helper()
	w.bot = placeClusterBot(t, registrationWorld{pool: w.pool, org: w.acme}, id)
	execSQL(t, w.pool, `INSERT INTO bot_run_places (instance_grn) SELECT instance_grn FROM placed_bots WHERE grn = $1`, w.bot.String())
	execSQL(t, w.pool, `UPDATE bot_declarations SET object = jsonb_build_object('apiVersion', 'bot.garam.sh/v1alpha1', 'kind', 'Bot',
		'metadata', jsonb_build_object('name', id, 'namespace', namespace),
		'spec', jsonb_build_object('persona', jsonb_build_object('role', 'Reviewer'),
			'agent', jsonb_build_object('harness', 'claude-code', 'auth', '"apiKey"'::jsonb))) WHERE id = $1`, w.bot.Identifier)
	execSQL(t, w.pool, `DELETE FROM slack_channel_bots`)
	w.give(t, w.bot, connection.ValueAllow)
	w.channel(t, w.bot, "C1", false)
	_, err := w.service.NameAnswerer(t.Context(), w.acme, w.bot, w.bea)
	require.NoError(t, err)
}

func (w *slackCallWorld) may(_ context.Context, who, _ grn.GRN) (bool, error) {
	return !w.refused[who.String()], nil
}

// another is a second bot of the organization, which has the connection.
func (w *slackCallWorld) another(t *testing.T, name string) grn.GRN {
	t.Helper()
	bot := seedBot(t, botpg.NewExecutionStore(w.pool), w.acme)
	execSQL(t, w.pool, `UPDATE bots SET name = $2 WHERE grn = $1`, bot.String(), name)
	w.give(t, bot, connection.ValueAllow)
	return bot
}

// says has user, by their ID in Slack, write text at the time n.
func (w *slackCallWorld) says(t *testing.T, user, text string, n int, thread string) {
	t.Helper()
	fields := map[string]any{"text": text, "ts": w.at(n), "user": user}
	if thread != "" {
		fields["thread_ts"] = thread
	}
	w.tells(t, fields)
}

// poll is one poll of the bot's process, naming cursor.
func (w *slackCallWorld) poll(t *testing.T, cursor string) (chat.Turn, bool) {
	t.Helper()
	got, err := chat.PollTurn(t.Context(), chatpg.New(w.pool, keySpace(t, w.pool)), w.bot, "key", cursor, 0, chat.TurnPollInterval, admitAll,
		w.work.CallsOf(w.acme, w.bot, "key", w.may))
	if err != nil {
		require.ErrorIs(t, err, chat.ErrNoTurn)
		return chat.Turn{}, false
	}
	return got, true
}

// begun is the turn of the next poll, once the process began it.
func (w *slackCallWorld) begun(t *testing.T) chat.Turn {
	t.Helper()
	turn, there := w.poll(t, "")
	require.True(t, there, "a call waits")
	standing, err := w.work.Begin(t.Context(), w.acme, w.bot, turn.ID, turn.Cursor, w.may)
	require.NoError(t, err)
	require.Equal(t, botrun.GivenStanding{}, standing)
	return turn
}

func (w *slackCallWorld) answered(t *testing.T, turn chat.Turn, said string) {
	t.Helper()
	require.NoError(t, w.work.Answered(t.Context(), w.bot, turn.ID, turn.Cursor, said, false))
	_, _ = w.poll(t, turn.Cursor)
}

// given are the words the run was given, as they open.
func (w *slackCallWorld) givenIn(t *testing.T, run string) []string {
	t.Helper()
	ids := texts(t, w.pool, `SELECT word_id::text FROM slack_words_given WHERE run_id = $1`, run)
	all := texts(t, w.pool, `SELECT id::text FROM slack_words ORDER BY written_at`)
	out := []string{}
	for i, said := range w.kept(t) {
		if slices.Contains(ids, all[i]) {
			out = append(out, said)
		}
	}
	return out
}

func (w *slackCallWorld) forget() {
	w.rooms.mu.Lock()
	defer w.rooms.mu.Unlock()
	w.rooms.wrote = nil
}

// writes has garam write its lines now, in a channel that took no post
// before, and answers what it wrote.
func (w *slackCallWorld) writes(t *testing.T) []string {
	t.Helper()
	w.forget()
	execSQL(t, w.pool, `UPDATE slack_lines SET next_at = now()`)
	execSQL(t, w.pool, `UPDATE slack_channels SET next_post_at = NULL`)
	require.NoError(t, w.lines.Write(t.Context()))
	w.rooms.mu.Lock()
	defer w.rooms.mu.Unlock()
	return append([]string{}, w.rooms.wrote...)
}

func (w *slackCallWorld) ended(t *testing.T, run string) string {
	t.Helper()
	return strings.Join(texts(t, w.pool, `SELECT coalesce(ended, CASE WHEN stop_at IS NULL THEN 'open' ELSE 'told' END) FROM bot_runs WHERE id = $1`, run), " ")
}

// A member's call starts the bot once, as given work of that member, with
// what was typed in the thread and in garam's own words of it (ADR-0478
// decision 8).
func TestSlackCall_StartsTheBotOnceForWhoCalled(t *testing.T) {
	w := newSlackCallWorld(t, botrun.Limits{})
	w.says(t, "UCAL", "<@UT1> the quarterly figures", 0, "")
	w.tells(t, map[string]any{"type": "app_mention", "text": "<@UT1> the quarterly figures", "ts": w.at(0)})
	w.says(t, "UBEA", "the deck", 1, w.at(0))
	w.says(t, "UNOBODY", "an outsider's", 2, w.at(0))

	turn, there := w.poll(t, "")
	require.True(t, there)
	assert.Equal(t, chat.KindSlack, turn.Kind)
	assert.Equal(t, 1, turn.Attempt)
	assert.False(t, turn.Continued)
	assert.NotContains(t, turn.Body, "figures")
	assert.Regexp(t, `^`+w.bot.String()+`/slack-thread/[0-9a-f-]{36}#call=[0-9a-f-]{36}$`, turn.On)
	assert.Equal(t, []string{"slack " + w.cal.String()}, texts(t, w.pool,
		`SELECT r.kind || ' ' || a.who_grn FROM bot_runs r JOIN bot_run_askers a ON a.run_id = r.id WHERE r.id = $1`, turn.Run))
	assert.Empty(t, w.givenIn(t, turn.Run), "nothing is given before its process begins")

	standing, err := w.work.Begin(t.Context(), w.acme, w.bot, turn.ID, turn.Cursor, w.may)
	require.NoError(t, err)
	assert.Equal(t, botrun.GivenStanding{}, standing)
	assert.Equal(t, []string{"<@UT1> the quarterly figures", "the deck"}, w.givenIn(t, turn.Run))
	w.answered(t, turn, "Here they are.")
	assert.Equal(t, "done", w.ended(t, turn.Run))
	_, there = w.poll(t, "")
	assert.False(t, there, "one call is one run")
	assert.Len(t, texts(t, w.pool, `SELECT id::text FROM bot_runs WHERE kind = 'slack'`), 1)
}

func TestSlackCall_NothingStartsForAnybodyElse(t *testing.T) {
	w := newSlackCallWorld(t, botrun.Limits{})
	for name, fields := range map[string]map[string]any{
		"who linked no account":            {"user": "UNOBODY"},
		"a person of another company":      {"team": "T2"},
		"an app":                           {"bot_id": "B1"},
		"an edit":                          {"edited": map[string]any{"user": "UCAL"}},
		"a member in a shared channel":     {"shared": true},
		"where Slack does not say whether": {"shared": nil},
		"and where it says no workspace":   {"team": nil},
	} {
		w.sharedTells(t, fields)
		_, there := w.poll(t, "")
		assert.False(t, there, name)
	}
	assert.Empty(t, texts(t, w.pool, `SELECT id::text FROM inbox_rows WHERE kind = 'slack'`))
}

// sharedTells is a call of cal's with fields, whose "shared" is what the
// envelope says of the channel, nothing where that is nil.
func (w *slackCallWorld) sharedTells(t *testing.T, fields map[string]any) {
	t.Helper()
	event := map[string]any{"type": "message", "channel": "C1", "team": "T1", "user": "UCAL", "text": "<@UT1> what is left?", "ts": w.at(len(w.called(t)) + 50)}
	envelope := map[string]any{"type": "event_callback", "team_id": "T1", "api_app_id": "A1", "event_id": "Ev" + uuid.NewString(), "event_time": w.now.Unix(),
		"authorizations": []any{map[string]any{"team_id": "T1", "is_enterprise_install": false}}, "is_ext_shared_channel": false}
	for name, value := range fields {
		switch {
		case name == "shared" && value == nil:
			delete(envelope, "is_ext_shared_channel")
		case name == "shared":
			envelope["is_ext_shared_channel"] = value
		case value == nil:
			delete(event, name)
		default:
			event[name] = value
		}
	}
	envelope["event"] = event
	_, err := w.events.Take(t.Context(), []byte(mustJSON(t, envelope)))
	require.NoError(t, err)
}

// A thread is one conversation, as long as who calls asked in all of it
// and nothing it was given is gone.
func TestSlackCall_AThreadGoesOnInOneConversation(t *testing.T) {
	w := newSlackCallWorld(t, botrun.Limits{})
	next := func(user, text string, n int) chat.Turn {
		w.says(t, user, text, n, w.at(0))
		turn := w.begun(t)
		w.answered(t, turn, "ok")
		return turn
	}
	first := next("UCAL", "<@UT1> what is left?", 0)
	second := next("UCAL", "<@UT1> and tomorrow?", 1)
	assert.Equal(t, first.Context, second.Context)
	assert.True(t, second.Continued)
	assert.Equal(t, []string{"<@UT1> what is left?", "<@UT1> and tomorrow?"}, w.givenIn(t, second.Run))

	another := next("UBEA", "<@UT1> and me?", 2)
	assert.NotEqual(t, first.Context, another.Context, "another asks, who did not ask before")
	w.says(t, "UCAL", "<@UT1> elsewhere", 3, "")
	elsewhere := w.begun(t)
	w.answered(t, elsewhere, "ok")
	assert.NotEqual(t, another.Context, elsewhere.Context, "another thread")

	// The first message of the thread goes and the others stay.
	w.tells(t, map[string]any{"subtype": "message_deleted", "deleted_ts": w.at(0), "user": nil, "text": nil})
	assert.ElementsMatch(t, []string{first.Context, another.Context}, w.forgotten(t))
	after := next("UCAL", "<@UT1> and now?", 4)
	assert.NotContains(t, []string{first.Context, another.Context}, after.Context)
	assert.False(t, after.Continued)
	assert.Equal(t, []string{"<@UT1> and tomorrow?", "<@UT1> and me?", "<@UT1> and now?"}, w.givenIn(t, after.Run))
}

// What is deleted while the bot is at it, or before it begins, is worked on
// no more.
func TestSlackCall_WhatIsDeletedMeanwhile(t *testing.T) {
	deletes := func(t *testing.T, w *slackCallWorld) {
		w.tells(t, map[string]any{"subtype": "message_deleted", "deleted_ts": w.at(0), "user": nil, "text": nil})
	}
	t.Run("before it is handed out", func(t *testing.T) {
		w := newSlackCallWorld(t, botrun.Limits{})
		w.says(t, "UCAL", "<@UT1> what is left?", 0, "")
		deletes(t, w)
		_, there := w.poll(t, "")
		assert.False(t, there)
		assert.Equal(t, []string{"true"}, texts(t, w.pool, `SELECT started::text FROM inbox_rows WHERE kind = 'slack'`), "it is not weighed again")
		assert.Equal(t, []string{"post C1 " + w.at(0) + " " + slackcall.Words(slackcall.SaysGone)}, w.writes(t))
	})
	t.Run("as it was handed out", func(t *testing.T) {
		w := newSlackCallWorld(t, botrun.Limits{})
		w.says(t, "UCAL", "<@UT1> what is left?", 0, "")
		turn, there := w.poll(t, "")
		require.True(t, there)
		deletes(t, w)
		standing, err := w.work.Begin(t.Context(), w.acme, w.bot, turn.ID, turn.Cursor, w.may)
		require.NoError(t, err)
		assert.True(t, standing.Stop)
		execSQL(t, w.pool, `UPDATE bot_chat_turns SET claim_expires_at = now()`)
		_, there = w.poll(t, "")
		assert.False(t, there)
		assert.Empty(t, texts(t, w.pool, `SELECT id::text FROM bot_runs WHERE kind = 'slack'`))
	})
	t.Run("while it runs", func(t *testing.T) {
		w := newSlackCallWorld(t, botrun.Limits{})
		w.says(t, "UCAL", "<@UT1> what is left?", 0, "")
		turn := w.begun(t)
		deletes(t, w)
		assert.Equal(t, "told", w.ended(t, turn.Run))
		assert.Equal(t, []string{"true"}, texts(t, w.pool, `SELECT (stopped_at IS NOT NULL)::text FROM bot_chat_turns WHERE id = $1`, turn.ID),
			"its process hears of it")
		w.answered(t, turn, "Here it is.")
		require.NoError(t, w.answers.Post(t.Context()))
		assert.Empty(t, w.rooms.posted(), "nothing comes of its answer")
		assert.Equal(t, []string{"post C1 " + w.at(0) + " " + slackcall.Words(slackcall.SaysGone)}, w.writes(t))
		assert.Empty(t, texts(t, w.pool, `SELECT call_id::text FROM slack_lines`))
	})
	t.Run("its workspace is disconnected while it runs", func(t *testing.T) {
		w := newSlackCallWorld(t, botrun.Limits{})
		w.says(t, "UCAL", "<@UT1> what is left?", 0, "")
		turn := w.begun(t)
		require.NoError(t, slackapp.EndBy(slackpg.New(w.pool, connectionpg.EndByItself))(t.Context(), w.workspace(t)))
		w.answered(t, turn, "Here it is.")
		require.NoError(t, w.answers.Post(t.Context()))
		assert.Empty(t, w.rooms.posted())
		assert.NotContains(t, []string{"open", "told"}, w.ended(t, turn.Run))
	})
	t.Run("between two runs of its conversation", func(t *testing.T) {
		w := newSlackCallWorld(t, botrun.Limits{})
		w.says(t, "UCAL", "<@UT1> what is left?", 0, "")
		first := w.begun(t)
		w.answered(t, first, "ok")
		w.says(t, "UCAL", "<@UT1> and now?", 1, w.at(0))
		turn, there := w.poll(t, "")
		require.True(t, there)
		require.Equal(t, first.Context, turn.Context)
		deletes(t, w)
		standing, err := w.work.Begin(t.Context(), w.acme, w.bot, turn.ID, turn.Cursor, w.may)
		require.NoError(t, err)
		assert.True(t, standing.Stop, "its conversation is forgotten")
		execSQL(t, w.pool, `UPDATE bot_chat_turns SET claim_expires_at = now()`)
		again := w.begun(t)
		assert.NotEqual(t, first.Context, again.Context)
		assert.Equal(t, []string{"<@UT1> and now?"}, w.givenIn(t, again.Run))
	})
}

func TestSlackCall_IsHeldAndRefused(t *testing.T) {
	refused := func(t *testing.T, w *slackCallWorld, says slackcall.Saying) {
		t.Helper()
		_, there := w.poll(t, "")
		assert.False(t, there)
		assert.Equal(t, []string{"true"}, texts(t, w.pool, `SELECT started::text FROM inbox_rows WHERE kind = 'slack'`))
		assert.Equal(t, []string{"post C1 " + w.at(0) + " " + slackcall.Words(says)}, w.writes(t))
		assert.Empty(t, w.writes(t), "it is said once")
	}
	for name, c := range map[string]struct {
		was  func(t *testing.T, w *slackCallWorld)
		says slackcall.Saying
	}{
		"who called may not give the bot work": {func(_ *testing.T, w *slackCallWorld) { w.refused[w.cal.String()] = true }, slackcall.SaysRefused},
		"the bot has the channel no more": {func(t *testing.T, w *slackCallWorld) {
			execSQL(t, w.pool, `DELETE FROM slack_channel_bots`)
		}, slackcall.SaysLost},
		"the bot put its row away": {func(t *testing.T, w *slackCallWorld) {
			execSQL(t, w.pool, `UPDATE inbox_rows SET done_at = now() WHERE kind = 'slack'`)
		}, slackcall.SaysStopped},
		"three days are over": {func(t *testing.T, w *slackCallWorld) {
			execSQL(t, w.pool, `UPDATE slack_calls SET called_at = called_at - interval '3 days'`)
			require.NoError(t, w.words.SweepWords(t.Context(), w.now.Add(slackapp.WordsKept)))
		}, slackcall.SaysExpired},
		"who called is suspended": {func(t *testing.T, w *slackCallWorld) {
			_, err := w.pool.Exec(orgchange.ByGaram(t.Context()), `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.cal.String())
			require.NoError(t, err)
		}, slackcall.SaysRefused},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSlackCallWorld(t, botrun.Limits{})
			w.says(t, "UCAL", "<@UT1> what is left?", 0, "")
			c.was(t, w)
			refused(t, w, c.says)
		})
	}
	t.Run("past the workspace's calls a minute it waits for the next", func(t *testing.T) {
		w := newSlackCallWorld(t, botrun.Limits{Slack: 1})
		w.says(t, "UCAL", "<@UT1> what is left?", 0, "")
		w.answered(t, w.begun(t), "ok")
		w.says(t, "UCAL", "<@UT1> and now?", 1, "")
		_, there := w.poll(t, "")
		assert.False(t, there)
		assert.Contains(t, w.writes(t), "post C1 "+w.at(1)+" "+slackcall.Words(slackcall.SaysLater))
		held := texts(t, w.pool, `SELECT (limit_until <= now() + interval '1 minute')::text FROM inbox_rows WHERE limit_until IS NOT NULL`)
		assert.Equal(t, []string{"true"}, held, "who reads its Inbox sees until when")
		execSQL(t, w.pool, `UPDATE bot_runs SET begun_at = begun_at - interval '1 minute'`)
		execSQL(t, w.pool, `UPDATE inbox_rows SET weigh_after = NULL`)
		assert.Equal(t, []string{"<@UT1> and now?"}, w.givenIn(t, w.begun(t).Run))
	})
	t.Run("past a limit it waits and its thread says so", func(t *testing.T) {
		w := newSlackCallWorld(t, botrun.Limits{Asker: 1})
		w.says(t, "UCAL", "<@UT1> what is left?", 0, "")
		w.answered(t, w.begun(t), "ok")
		w.says(t, "UCAL", "<@UT1> and now?", 1, "")
		_, there := w.poll(t, "")
		assert.False(t, there)
		execSQL(t, w.pool, `DELETE FROM slack_lines WHERE thread = $1`, w.at(0))
		assert.Equal(t, []string{"post C1 " + w.at(1) + " " + slackcall.Words(slackcall.SaysLater)}, w.writes(t))
		execSQL(t, w.pool, `UPDATE bot_runs SET begun_at = begun_at - interval '2 hours'`)
		execSQL(t, w.pool, `UPDATE inbox_rows SET weigh_after = NULL`)
		turn := w.begun(t)
		assert.Equal(t, []string{"<@UT1> and now?"}, w.givenIn(t, turn.Run))
		assert.Equal(t, []string{"update C1 1600000000.000001 " + slackcall.Words(slackcall.SaysWorking)}, w.writes(t))
	})
}

// What the bot said last is posted by the one way a bot's words go out, once,
// in the thread of the call, and garam's own line goes (decision 10).
func TestSlackCall_TheAnswerIsPostedOnceInItsThread(t *testing.T) {
	w := newSlackCallWorld(t, botrun.Limits{})
	w.says(t, "UCAL", "<@UT1> what is left?", 0, "")
	turn := w.begun(t)
	assert.Equal(t, []string{"post C1 " + w.at(0) + " " + slackcall.Words(slackcall.SaysWorking)}, w.writes(t))
	assert.Empty(t, w.writes(t), "it says so already")
	w.answered(t, turn, "The deck <!channel>.")
	assert.Empty(t, rowsWith(t, w.slackPostWorld, "The deck"), "no row has it in plaintext")
	assert.Empty(t, w.writes(t), "the answer is on its way")

	// A replica that stopped once the call was made makes none again.
	kept := texts(t, w.pool, `SELECT call_id::text FROM slack_answers`)
	require.Len(t, kept, 1)
	execSQL(t, w.pool, `CREATE TEMP TABLE held AS SELECT * FROM slack_answers`)
	for range 2 {
		require.NoError(t, w.answers.Post(t.Context()))
		execSQL(t, w.pool, `INSERT INTO slack_answers SELECT call_id, org_grn, bot_grn, run_id, channel_id, thread, said, key_version, said_at, now() FROM held ON CONFLICT DO NOTHING`)
	}
	require.NoError(t, w.answers.Post(t.Context()))
	posts := w.rooms.posted()
	require.Len(t, posts, 1)
	assert.Equal(t, "C1", posts[0].body["channel"])
	assert.Equal(t, w.at(0), posts[0].body["thread_ts"])
	assert.Equal(t, "The deck &lt;!channel&gt;.", posts[0].body["text"])
	assert.Equal(t, []string{"done " + turn.Run}, texts(t, w.pool, `SELECT state || ' ' || request_id FROM connection_calls`))
	assert.Equal(t, []string{"delete C1 1600000000.000001"}, w.writes(t))
	assert.Empty(t, texts(t, w.pool, `SELECT call_id::text FROM slack_lines`))
	assert.Empty(t, texts(t, w.pool, `SELECT call_id::text FROM slack_answers`))
}

// With "always ask" one call and one press make one post and no new run.
func TestSlackCall_TheAnswerWaitsForAPress(t *testing.T) {
	for name, c := range map[string]struct {
		press connection.Press
		posts int
		line  string
	}{
		"allowed": {connection.PressAllow, 1, "delete C1 1600000000.000001"},
		"denied":  {connection.PressDeny, 0, "update C1 1600000000.000001 " + slackcall.Words(slackcall.SaysUnposted)},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSlackCallWorld(t, botrun.Limits{})
			w.give(t, w.bot, connection.ValueAsk)
			w.says(t, "UCAL", "<@UT1> what is left?", 0, "")
			w.answered(t, w.begun(t), "The deck.")
			require.NoError(t, w.answers.Post(t.Context()))
			assert.Empty(t, w.rooms.posted())
			assert.Equal(t, []string{"post C1 " + w.at(0) + " " + slackcall.Words(slackcall.SaysAsked)}, w.writes(t))

			id := uuid.MustParse(texts(t, w.pool, `SELECT id::text FROM connection_calls`)[0])
			ask, err := w.calls.Get(t.Context(), w.acme, w.bea, id)
			require.NoError(t, err)
			_, err = w.calls.Press(t.Context(), w.acme, w.bea, id, ask.Revision, ask.Digest, c.press)
			require.NoError(t, err)
			assert.Len(t, w.rooms.posted(), c.posts)
			_, there := w.poll(t, "")
			assert.False(t, there, "the bot had finished")
			assert.Len(t, texts(t, w.pool, `SELECT id::text FROM bot_runs WHERE kind = 'slack'`), 1)
			assert.Equal(t, []string{c.line}, w.writes(t))
		})
	}
}

func TestSlackCall_TheLineSaysHowItEnded(t *testing.T) {
	for name, c := range map[string]struct {
		ends func(t *testing.T, w *slackCallWorld, turn chat.Turn)
		says slackcall.Saying
	}{
		"it was cut off": {func(t *testing.T, w *slackCallWorld, _ chat.Turn) { _, _ = w.poll(t, "") }, slackcall.SaysStopped},
		"a person stopped it": {func(t *testing.T, w *slackCallWorld, turn chat.Turn) {
			require.NoError(t, botrunpg.New(w.pool).Stop(t.Context(), turn.Run))
			w.answered(t, turn, "The deck.")
		}, slackcall.SaysStopped},
		"it said nothing": {func(t *testing.T, w *slackCallWorld, turn chat.Turn) { w.answered(t, turn, " \n") }, slackcall.SaysSilent},
		"the bot lost the channel": {func(t *testing.T, w *slackCallWorld, turn chat.Turn) {
			execSQL(t, w.pool, `DELETE FROM slack_channel_bots`)
			w.answered(t, turn, "The deck.")
		}, slackcall.SaysWithheld},
		"it failed with nothing said": {func(t *testing.T, w *slackCallWorld, turn chat.Turn) {
			require.NoError(t, w.work.Answered(t.Context(), w.bot, turn.ID, turn.Cursor, "API Error: 529 overloaded", true))
			_, _ = w.poll(t, turn.Cursor)
			assert.Equal(t, string(botrun.EndedFailed), w.ended(t, turn.Run))
			assert.Empty(t, texts(t, w.pool, `SELECT call_id::text FROM slack_answers`), "what it failed with is kept for nobody")
		}, slackcall.SaysStopped},
		"nobody knows whether it was posted": {func(t *testing.T, w *slackCallWorld, turn chat.Turn) {
			w.rooms.mu.Lock()
			w.rooms.reply = func(rw http.ResponseWriter) bool { rw.WriteHeader(http.StatusBadGateway); return true }
			w.rooms.mu.Unlock()
			w.answered(t, turn, "The deck.")
		}, slackcall.SaysUnclear},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSlackCallWorld(t, botrun.Limits{})
			w.says(t, "UCAL", "<@UT1> what is left?", 0, "")
			c.ends(t, w, w.begun(t))
			require.NoError(t, w.answers.Post(t.Context()))
			require.NoError(t, w.answers.Post(t.Context()))
			assert.LessOrEqual(t, len(w.rooms.posted()), 1, "it is not posted again")
			assert.Equal(t, []string{"post C1 " + w.at(0) + " " + slackcall.Words(c.says)}, w.writes(t))
			assert.Empty(t, w.writes(t))
			assert.Empty(t, texts(t, w.pool, `SELECT call_id::text FROM slack_lines`))
		})
	}
}

// Slack tells of an answer under a message, garam's own line too, and of a
// link's preview, as of a change of it. Nobody changed its words, so the call
// goes on (ADR-0478 §Errata).
func TestSlackCall_GoesOnWhereSlackTellsOfAnAnswerUnderIt(t *testing.T) {
	w := newSlackCallWorld(t, botrun.Limits{})
	const asked = "<@UT1> what is left?"
	w.says(t, "UCAL", asked, 0, "")
	turn := w.begun(t)
	assert.Equal(t, []string{"post C1 " + w.at(0) + " " + slackcall.Words(slackcall.SaysWorking)}, w.writes(t))
	was := map[string]any{"type": "message", "user": "UCAL", "text": asked, "ts": w.at(0)}
	is := map[string]any{"reply_count": 1, "thread_ts": w.at(0)}
	maps.Copy(is, was)
	w.tells(t, map[string]any{"subtype": "message_changed", "user": nil, "text": nil, "message": is, "previous_message": was})
	assert.Len(t, w.kept(t), 1)
	assert.Empty(t, w.forgotten(t))
	assert.Equal(t, "open", w.ended(t, turn.Run))

	w.answered(t, turn, "The deck.")
	for range 2 {
		require.NoError(t, w.answers.Post(t.Context()))
	}
	assert.Len(t, w.rooms.posted(), 1)
	assert.Equal(t, []string{"delete C1 1600000000.000001"}, w.writes(t))
}

// A line that was read is not forgotten where its call was started meanwhile,
// which nobody would say then.
func TestSlackCall_ALineIsKeptWhereItsCallWasStartedMeanwhile(t *testing.T) {
	w := newSlackCallWorld(t, botrun.Limits{})
	w.says(t, "UCAL", "<@UT1> what is left?", 0, "")
	turn, there, err := w.store.Turn(t.Context(), slackcall.SortLines)
	require.NoError(t, err)
	require.True(t, there)
	read, there, err := w.store.NextLine(t.Context(), turn)
	require.NoError(t, err)
	require.True(t, there)
	require.NoError(t, w.store.EndTurn(t.Context(), turn))
	w.begun(t)
	require.NoError(t, w.store.EndLine(t.Context(), read))
	assert.Len(t, texts(t, w.pool, `SELECT call_id::text FROM slack_lines`), 1)
	assert.Equal(t, []string{"post C1 " + w.at(0) + " " + slackcall.Words(slackcall.SaysWorking)}, w.writes(t))
}

// What is written for an organization goes one at a time: one has its turn,
// and who had it before takes nothing more once it is another's.
func TestSlackCall_OneHasTheTurnToWrite(t *testing.T) {
	w := newSlackCallWorld(t, botrun.Limits{})
	w.says(t, "UCAL", "<@UT1> what is left?", 0, "")
	w.answered(t, w.begun(t), "The deck.")
	for _, sort := range []slackcall.Sort{slackcall.SortLines, slackcall.SortAnswers} {
		take := func() (slackcall.Turn, bool) {
			turn, there, err := w.store.Turn(t.Context(), sort)
			require.NoError(t, err)
			return turn, there
		}
		next := func(turn slackcall.Turn) bool {
			var there bool
			var err error
			if sort == slackcall.SortLines {
				_, there, err = w.store.NextLine(t.Context(), turn)
			} else {
				_, there, err = w.store.NextAnswer(t.Context(), turn)
			}
			require.NoError(t, err)
			return there
		}
		due := func() {
			execSQL(t, w.pool, `UPDATE slack_lines SET next_at = now()`)
			execSQL(t, w.pool, `UPDATE slack_answers SET next_at = now()`)
		}
		first, there := take()
		require.True(t, there, sort)
		assert.Equal(t, w.acme.String(), first.Org)
		_, there = take()
		assert.False(t, there, "somebody has the turn of %s", sort)
		due()
		assert.False(t, next(first), "what is due since is a later turn's")

		execSQL(t, w.pool, `UPDATE slack_turns SET until = now()`)
		second, there := take()
		require.True(t, there, "nobody held on to it")
		execSQL(t, w.pool, `UPDATE slack_lines SET next_at = now() - interval '1 hour'`)
		execSQL(t, w.pool, `UPDATE slack_answers SET next_at = now() - interval '1 hour'`)
		assert.False(t, next(first))
		require.NoError(t, w.store.EndTurn(t.Context(), first))
		_, there = take()
		assert.False(t, there, "it is not the first's to end")
		assert.True(t, next(second))
		assert.False(t, next(second), "there was one")
		require.NoError(t, w.store.EndTurn(t.Context(), second))
		_, there = take()
		assert.False(t, there, "nothing is due")
		due()
		_, there = take()
		assert.True(t, there)
	}
}

// An answer is kept for as long as what it answers, where nobody posts it.
func TestSlackCall_AnAnswerNobodyPostsGoesAfterThreeDays(t *testing.T) {
	w := newSlackCallWorld(t, botrun.Limits{})
	w.says(t, "UCAL", "<@UT1> what is left?", 0, "")
	w.answered(t, w.begun(t), "The deck.")
	left := func(after time.Duration) int {
		require.NoError(t, w.words.SweepWords(t.Context(), w.now.Add(after)))
		return len(texts(t, w.pool, `SELECT call_id::text FROM slack_answers`))
	}
	assert.Equal(t, 1, left(slackapp.WordsKept-time.Hour))
	assert.Zero(t, left(slackapp.WordsKept+time.Hour))
}

// A line whose post Slack did not answer may be there, so it is not posted
// again.
func TestSlackCall_ALineThatMayBeThereIsNotPostedAgain(t *testing.T) {
	w := newSlackCallWorld(t, botrun.Limits{})
	w.says(t, "UCAL", "<@UT1> what is left?", 0, "")
	_ = w.begun(t)
	w.rooms.mu.Lock()
	w.rooms.lost = true
	w.rooms.mu.Unlock()
	w.forget()
	require.Error(t, w.lines.Write(t.Context()))
	w.rooms.mu.Lock()
	w.rooms.lost = false
	w.rooms.mu.Unlock()
	assert.Empty(t, w.writes(t))
}

// Who called and started nothing is told alone, once in ten minutes.
func TestSlackCall_WhoStartedNothingIsToldAlone(t *testing.T) {
	w := newSlackCallWorld(t, botrun.Limits{})
	w.says(t, "UNOBODY", "<@UT1> what is left?", 0, "")
	w.tells(t, map[string]any{"type": "app_mention", "user": "UNOBODY", "text": "<@UT1> what is left?", "ts": w.at(0)})
	assert.Equal(t, []string{"alone C1  UNOBODY" + slackcall.NoticeWords(slackapp.NoticeLink)}, w.writes(t))
	w.says(t, "UNOBODY", "<@UT1> and now?", 1, "")
	assert.Empty(t, w.writes(t))
	w.sharedTells(t, map[string]any{"user": "UNOBODY2", "shared": true})
	w.sharedTells(t, map[string]any{"user": "UOTHER", "team": "T2"})
	assert.Empty(t, w.writes(t), "nothing is said where another company reads, and to none of another")

	w.tells(t, map[string]any{"text": "<@UT1> what is left?", "ts": w.at(2), "channel": "C9"})
	assert.Equal(t, []string{"alone C9  UCAL" + slackcall.NoticeWords(slackapp.NoticeNone)}, w.writes(t))

	// Two bots whose names fit are asked back, and none of them is guessed.
	w.channel(t, w.another(t, "roa"), "C1", false)
	execSQL(t, w.pool, `UPDATE bot_declarations SET name = 'roa' WHERE id = $1`, w.bot.Identifier)
	w.says(t, "UBEA", "<@UT1> Roa, what is left?", 3, w.at(0))
	assert.Equal(t, []string{"alone C1 " + w.at(0) + " UBEA" + slackcall.NoticeWords(slackapp.NoticeTwo) + "\nroa, roa"}, w.writes(t))
	w.says(t, "UCAL", "<@UT1> what is left?", 4, "")
	assert.Equal(t, []string{"alone C1  UCAL" + slackcall.NoticeWords(slackapp.NoticeName) + "\nroa, roa"}, w.writes(t))
	_, there := w.poll(t, "")
	assert.False(t, there)
}

// read is what l is answered of the bot's calls: who called, and what each
// message says to who made the call.
func (w *slackCallWorld) read(t *testing.T, l slackcall.Listing) ([]string, int) {
	t.Helper()
	l.Max, l.PerLink = 10, 10
	calls, unread, err := w.store.Listed(t.Context(), w.acme, w.bot, l)
	require.NoError(t, err)
	out := []string{}
	for _, c := range calls {
		var said []string
		for _, m := range c.Messages {
			said = append(said, m.Text)
		}
		for i, text := range w.channels.Readable(t.Context(), c.Workspace, said, []grn.GRN{c.Caller}) {
			mark := ""
			if c.Messages[i].Asks {
				mark = "!"
			}
			said[i] = mark + text
		}
		out = append(out, c.Caller.Identifier+": "+strings.Join(said, " | ")+strings.Repeat(" +", c.NotGiven))
	}
	return out, unread
}

// A call is read whole by its run and by who made it. Who answers for the bot
// is told that there was one (ADR-0478 decision 13).
func TestSlackCall_IsReadByItsRunAndWhoCalled(t *testing.T) {
	w := newSlackCallWorld(t, botrun.Limits{})
	w.rooms.set("C2", "plans", true, false, "UBEA")
	w.says(t, "UCAL", "<@UT1> ask <@UBEA> and <@UNOBODY> in <#C1>", 0, "")
	w.says(t, "UBEA", "see <https://a.example/x|the deck> &amp; <#C2|plans>", 1, w.at(0))
	w.says(t, "UNOBODY", "an outsider's", 2, w.at(0))
	w.says(t, "UBEA", "<@UT1> another", 3, "")
	first := w.begun(t)

	cal, bea := w.cal.Identifier, w.bea.Identifier
	whole := cal + ": !@garam ask @bea and @someone in #general | see the deck (https://a.example/x) & a private channel +"
	got, unread := w.read(t, slackcall.Listing{Run: first.Run})
	assert.Equal(t, []string{whole}, got)
	assert.Equal(t, 1, unread)
	got, unread = w.read(t, slackcall.Listing{Reader: w.cal})
	assert.Equal(t, []string{bea + ": ", whole}, got)
	assert.Equal(t, 2, unread)
	got, _ = w.read(t, slackcall.Listing{Reader: w.bea})
	assert.Equal(t, []string{bea + ": !@garam another", cal + ": "}, got)
	started := false
	got, _ = w.read(t, slackcall.Listing{Reader: w.dan, Started: &started})
	assert.Equal(t, []string{bea + ": "}, got)

	calls, _, err := w.store.Listed(t.Context(), w.acme, w.bot, slackcall.Listing{Reader: w.cal, Max: 10, PerLink: 10})
	require.NoError(t, err)
	one := slackcall.Listing{Reader: w.cal, Link: calls[1].Link}
	got, _ = w.read(t, one)
	assert.Equal(t, []string{whole}, got)
	got, _ = w.read(t, slackcall.Listing{Reader: w.cal, After: calls[0].At, AfterRow: calls[0].Row})
	assert.Equal(t, []string{whole}, got, "a page goes on after the thread it ended with")

	channels, err := w.store.ChannelsOf(t.Context(), w.acme, []string{first.Run})
	require.NoError(t, err)
	assert.Equal(t, map[string]uuid.UUID{first.Run: calls[1].Channel}, channels)
	assert.NotEqual(t, uuid.Nil, calls[1].Channel)

	// A later call of the thread reads on, and the earlier one as it was.
	execSQL(t, w.pool, `UPDATE inbox_rows SET started = true WHERE link <> $1`, calls[1].Link)
	w.answered(t, first, "Done.")
	w.says(t, "UCAL", "<@UT1> and then?", 3700, w.at(0))
	w.begun(t)
	got, _ = w.read(t, one)
	assert.Equal(t, []string{strings.Replace(strings.TrimSuffix(whole, " +"), "!", "", 1) + " | !@garam and then? +", whole}, got)
}

// Four days after a call nothing of what was written for it is anywhere: not
// in a table, not in a log and not in the conversation of the bot, which its
// process is told to forget (ADR-0478 decision 13).
func TestSlackCall_NothingWrittenIsLeftAfterFourDays(t *testing.T) {
	w := newSlackCallWorld(t, botrun.Limits{})
	w.says(t, "UCAL", "<@UT1> the quarterly figures", 0, "")
	w.says(t, "UBEA", "the quarterly deck", 1, w.at(0))
	turn := w.begun(t)
	w.answered(t, turn, "Here they are.")
	require.NoError(t, w.answers.Post(t.Context()))
	w.writes(t)
	conversation := texts(t, w.pool, `SELECT conversation FROM bot_runs WHERE id = $1`, turn.Run)
	_, unread := w.read(t, slackcall.Listing{Reader: w.cal})
	require.Equal(t, 1, unread)
	require.Len(t, w.kept(t), 2)

	require.NoError(t, w.words.SweepWords(t.Context(), w.now.Add(4*24*time.Hour)))
	for _, table := range []string{"slack_words", "slack_words_given", "slack_answers", "slack_lines"} {
		assert.Equal(t, []string{"0"}, texts(t, w.pool, `SELECT count(*)::text FROM `+table), table)
	}
	assert.Empty(t, rowsWith(t, w.slackPostWorld, "quarterly"))
	assert.NotContains(t, w.logs.String(), "quarterly")
	assert.Equal(t, conversation, w.forgotten(t))
	for _, l := range []slackcall.Listing{{Reader: w.cal}, {Run: turn.Run}} {
		got, _ := w.read(t, l)
		assert.Equal(t, []string{w.cal.Identifier + ": "}, got, "that there was a call is told still")
	}
}
