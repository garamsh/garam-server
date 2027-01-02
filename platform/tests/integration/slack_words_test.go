package integration_test

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"

	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	slackpg "github.com/garamsh/garam-server/platform/internal/slackapp/postgres"
	"github.com/garamsh/garam/lib/grn"
	"github.com/jackc/pgx/v5"
)

// slackWordsWorld is slackPostWorld whose bot was given the channel C1, and
// in which Slack tells of messages.
type slackWordsWorld struct {
	*slackPostWorld
	words *slackpg.Words
	mu    sync.Mutex
	told  int
}

func newSlackWordsWorld(t *testing.T) *slackWordsWorld {
	t.Helper()
	w := &slackWordsWorld{slackPostWorld: newSlackPostWorld(t, connection.ValueAllow)}
	w.words = slackpg.NewWords(w.pool, keySpace(t, w.pool))
	w.channel(t, w.bot, "C1", false)
	return w
}

// at is the time of a message of Slack's, n seconds after an hour ago.
func (w *slackWordsWorld) at(n int) string {
	return fmt.Sprintf("%d.000100", w.now.Add(-time.Hour).Unix()+int64(n))
}

// tells has Slack tell of a message with an event of its own.
func (w *slackWordsWorld) tells(t *testing.T, fields map[string]any) {
	t.Helper()
	w.mu.Lock()
	w.told++
	id := fmt.Sprintf("EvW%d", w.told)
	w.mu.Unlock()
	w.tellsAs(t, id, fields)
}

func (w *slackWordsWorld) tellsAs(t *testing.T, id string, fields map[string]any) {
	t.Helper()
	event := map[string]any{"type": "message", "channel": "C1", "team": "T1", "user": "UCAL"}
	for name, value := range fields {
		event[name] = value
	}
	raw, err := json.Marshal(event)
	require.NoError(t, err)
	_, err = w.events.Take(t.Context(), slackEvent(id, "T1", w.now, string(raw)))
	assert.NoError(t, err)
}

// kept are the messages that are kept, as they open, in their order.
func (w *slackWordsWorld) kept(t *testing.T) []string {
	t.Helper()
	out := []string{}
	require.NoError(t, keySpace(t, w.pool).WithSpaceKeys(t.Context(), "read", func(tx pgx.Tx, keys seal.Keys) error {
		rows, err := tx.Query(t.Context(), `SELECT id, said, key_version FROM slack_words ORDER BY written_at`)
		require.NoError(t, err)
		var all []sealedtext.Kept
		var id uuid.UUID
		k := sealedtext.Kept{Place: sealedtext.Place{Org: w.acme.String(), Column: slackapp.ColumnSaid}}
		_, err = pgx.ForEachRow(rows, []any{&id, &k.Sealed, &k.Version}, func() error {
			k.ID, k.Row = id, id.String()
			all = append(all, k)
			k.Sealed = nil
			return nil
		})
		require.NoError(t, err)
		out, err = sealedtext.Read(t.Context(), keys, all...)
		return err
	}))
	return out
}

func (w *slackWordsWorld) called(t *testing.T) []string {
	t.Helper()
	return texts(t, w.pool, `SELECT user_grn || ' ' || bot_grn || ' ' || channel || ' ' || ts FROM slack_calls ORDER BY called_at`)
}

// given has the conversation that run is in given every message kept.
func (w *slackWordsWorld) given(t *testing.T, run uuid.UUID) string {
	t.Helper()
	conversation := uuid.New()
	execSQL(t, w.pool, `INSERT INTO slack_words_given (word_id, conversation, org_grn, bot_grn, run_id)
		SELECT id, $1, org_grn, $2, $3 FROM slack_words`, conversation, w.bot.String(), run)
	execSQL(t, w.pool, `UPDATE bot_runs SET conversation = $2 WHERE id = $1`, run, conversation)
	return conversation.String()
}

func (w *slackWordsWorld) forgotten(t *testing.T) []string {
	t.Helper()
	return texts(t, w.pool, `SELECT context_id::text FROM bot_chat_forgets WHERE bot_grn = $1 ORDER BY seq`, w.bot.String())
}

func TestSlackWords_ACallIsKeptOnceAndSealed(t *testing.T) {
	w := newSlackWordsWorld(t)
	const said = "<@UT1> the quarterly figures"
	// Slack tells of it as a mention and as the channel's message, and more
	// than once, to whichever replica.
	var all sync.WaitGroup
	for i := range 8 {
		all.Go(func() {
			w.tells(t, map[string]any{"type": []string{"message", "app_mention"}[i%2], "text": said, "ts": w.at(0)})
		})
	}
	all.Wait()
	assert.Equal(t, []string{said}, w.kept(t))
	assert.Equal(t, []string{w.cal.String() + " " + w.bot.String() + " C1 " + w.at(0)}, w.called(t))
	assert.Equal(t, []string{"3 days true false"}, texts(t, w.pool,
		`SELECT goes_at - written_at || ' ' || (call_id IS NOT NULL) || ' ' || left_out FROM slack_words`))
	assert.Empty(t, rowsWith(t, w.slackPostWorld, "quarterly figures"), "no row has it in plaintext")
	assert.NotContains(t, w.logs.String(), "quarterly figures")
}

// What is kept beside a call is what linked members answer there, and
// everything else is a number (ADR-0478 decision 8).
func TestSlackWords_WhatIsKeptBesideACall(t *testing.T) {
	w := newSlackWordsWorld(t)
	w.tells(t, map[string]any{"text": "before any call", "ts": w.at(1), "thread_ts": w.at(0)})
	w.tells(t, map[string]any{"text": "nobody's, before", "ts": w.at(2), "thread_ts": w.at(0), "user": "UNOBODY"})
	assert.Empty(t, w.kept(t), "a thread no bot was called in is not read")
	w.tells(t, map[string]any{"text": "<@UT1> what is left?", "ts": w.at(3), "thread_ts": w.at(0)})
	w.tells(t, map[string]any{"text": "the deck", "ts": w.at(4), "thread_ts": w.at(0), "user": "UBEA",
		"attachments": []any{map[string]any{"text": "somebody else's words"}}})
	w.tells(t, map[string]any{"text": "another thread", "ts": w.at(5), "thread_ts": w.at(1)})
	w.tells(t, map[string]any{"text": "the channel", "ts": w.at(6)})
	w.tells(t, map[string]any{"text": "another channel", "ts": w.at(7), "thread_ts": w.at(0), "channel": "C2"})
	for range 2 {
		w.tellsAs(t, "EvNobody", map[string]any{"text": "nobody's", "ts": w.at(8), "thread_ts": w.at(0), "user": "UNOBODY"})
	}
	// A call of somebody else comes as two events.
	w.tells(t, map[string]any{"text": "<@UT1> nobody's", "ts": w.at(9), "thread_ts": w.at(0), "user": "UNOBODY"})
	w.tells(t, map[string]any{"text": "<@UT1> nobody's", "ts": w.at(9), "thread_ts": w.at(0), "user": "UNOBODY", "type": "app_mention"})
	assert.Equal(t, []string{"<@UT1> what is left?", "the deck"}, w.kept(t))
	assert.Equal(t, []string{"false", "true"}, texts(t, w.pool, `SELECT left_out::text FROM slack_words ORDER BY written_at`))
	assert.Len(t, w.called(t), 1)
	assert.Equal(t, []string{"2"}, texts(t, w.pool, `SELECT not_given::text FROM slack_threads`))
}

func TestSlackWords_WhoIsNoMemberAnyMoreIsNotHeard(t *testing.T) {
	w := newSlackWordsWorld(t)
	h := slackapp.Heard{Workspace: w.workspace(t), Member: w.cal, Channel: "C1", Thread: w.at(0), TS: w.at(0), Said: "x", WrittenAt: w.now,
		Callee: func([]slackapp.ChannelBot, grn.GRN) (grn.GRN, bool) { return w.bot, true }}
	_, err := w.pool.Exec(orgchange.ByGaram(t.Context()), `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.cal.String())
	require.NoError(t, err)
	came, err := w.words.Hear(t.Context(), h)
	require.NoError(t, err)
	assert.Equal(t, slackapp.HeardNothing, came)

	h.Member, h.WrittenAt = w.bea, w.now.Add(-slackapp.WordsKept)
	came, err = w.words.Hear(t.Context(), h)
	require.NoError(t, err)
	assert.Equal(t, slackapp.HeardNothing, came, "what has no time left is not begun to be kept")
	h.WrittenAt = w.now
	came, err = w.words.Hear(t.Context(), h)
	require.NoError(t, err)
	assert.Equal(t, slackapp.HeardKept, came)
}

// A message deleted or changed in Slack goes at once, with the conversations
// that were given it, and is not heard again (ADR-0478 decisions 6, 13).
func TestSlackWords_WhatIsDeletedInSlackGoesWithItsConversation(t *testing.T) {
	for name, event := range map[string]func(at string) map[string]any{
		"deleted": func(at string) map[string]any {
			return map[string]any{"subtype": "message_deleted", "deleted_ts": at, "user": nil, "text": nil}
		},
		"changed": func(at string) map[string]any {
			return map[string]any{"subtype": "message_changed", "user": nil, "text": nil,
				"message": map[string]any{"user": "UCAL", "text": "<@UT1> changed", "ts": at, "edited": map[string]any{"user": "UCAL"}}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSlackWordsWorld(t)
			first := map[string]any{"text": "<@UT1> what is left?", "ts": w.at(0)}
			w.tells(t, first)
			w.tells(t, map[string]any{"text": "the deck", "ts": w.at(1), "thread_ts": w.at(0)})
			gone := w.given(t, w.run)
			require.NoError(t, w.words.Gone(t.Context(), w.workspace(t), "C1", w.at(5)), "one that was not kept")
			assert.Empty(t, w.forgotten(t))
			later := map[string]any{"text": "<@UT1> and now?", "ts": w.at(2), "thread_ts": w.at(0)}
			w.tells(t, event(w.at(0)))
			assert.Equal(t, []string{"the deck"}, w.kept(t))
			assert.Equal(t, []string{gone}, w.forgotten(t))
			assert.Empty(t, texts(t, w.pool, `SELECT word_id::text FROM slack_words_given`))
			assert.Equal(t, []string{"true"}, texts(t, w.pool, `SELECT (stop_at IS NOT NULL)::text FROM bot_runs WHERE id = $1`, w.run))
			w.tells(t, first)
			assert.Equal(t, []string{"the deck"}, w.kept(t), "Slack told of it again")

			w.tells(t, later)
			stands := w.given(t, w.runOf(t, w.bot, w.cal))
			assert.Equal(t, []string{"the deck", "<@UT1> and now?"}, w.kept(t))
			assert.NotContains(t, w.forgotten(t), stands)
			assert.Len(t, w.called(t), 2, "that somebody called is kept")
		})
	}
}

// What was kept before the last bot of the channel was taken out goes as it
// is deleted in Slack, though nobody can be called there any more.
func TestSlackWords_WhatIsDeletedGoesWhereTheChannelHasNoBotAnyMore(t *testing.T) {
	w := newSlackWordsWorld(t)
	w.tells(t, map[string]any{"text": "<@UT1> what is left?", "ts": w.at(0)})
	gone := w.given(t, w.run)
	execSQL(t, w.pool, `DELETE FROM slack_channel_bots`)
	w.tells(t, map[string]any{"text": "the deck", "ts": w.at(1), "thread_ts": w.at(0)})
	assert.Equal(t, []string{"<@UT1> what is left?"}, w.kept(t), "nothing more is kept")
	w.tells(t, map[string]any{"subtype": "message_deleted", "deleted_ts": w.at(0), "user": nil, "text": nil})
	assert.Empty(t, w.kept(t))
	assert.Equal(t, []string{gone}, w.forgotten(t))
}

// asksIn has the world's bot ask in run before it posts.
func (w *slackWordsWorld) asksIn(t *testing.T, run uuid.UUID) uuid.UUID {
	t.Helper()
	w.give(t, w.bot, connection.ValueAsk)
	id := uuid.New()
	execSQL(t, w.pool, `INSERT INTO connection_calls (id, org_grn, bot_grn, connection, provider, connection_number, tool, run_id,
			request_id, askers, was_asked, state, digest)
		VALUES ($1, $2, $3, 'slack', 'slack', 1, 'post_message', $4, gen_random_uuid(), ARRAY[$5], true, 'waiting', 'd')`,
		id, w.acme.String(), w.bot.String(), run, w.cal.String())
	return id
}

func TestSlackWords_GoOnTime(t *testing.T) {
	const day = 24 * time.Hour
	ends := func(t *testing.T, w *slackWordsWorld, ago time.Duration) {
		execSQL(t, w.pool, `UPDATE bot_runs SET ended_at = $2, ended = 'done' WHERE id = $1`, w.run, w.now.Add(-ago))
	}
	for name, c := range map[string]struct {
		had   func(t *testing.T, w *slackWordsWorld)
		after time.Duration
		kept  bool
	}{
		"nobody read it, and 3 days are not over": {nil, 3*day - 2*time.Hour, true},
		"nobody read it, and 3 days are over":     {nil, 3 * day, false},
		"a run reads it, and 3 days are not over": {func(t *testing.T, w *slackWordsWorld) { w.given(t, w.run) }, 2 * day, true},
		"a run reads it, and 3 days are over":     {func(t *testing.T, w *slackWordsWorld) { w.given(t, w.run) }, 3 * day, false},
		"its run ended less than a day ago":       {func(t *testing.T, w *slackWordsWorld) { w.given(t, w.run); ends(t, w, 0) }, day - time.Hour, true},
		"its run ended a day ago":                 {func(t *testing.T, w *slackWordsWorld) { w.given(t, w.run); ends(t, w, 0) }, day + time.Minute, false},
		"another run reads it still": {func(t *testing.T, w *slackWordsWorld) {
			w.given(t, w.run)
			ends(t, w, 0)
			w.given(t, w.runOf(t, w.bot, w.cal))
		}, 2 * day, true},
		"an ask of its run waits":                  {func(t *testing.T, w *slackWordsWorld) { w.given(t, w.run); w.asksIn(t, w.run); ends(t, w, 0) }, 2 * day, true},
		"an ask of its run waits, 3 days are over": {func(t *testing.T, w *slackWordsWorld) { w.given(t, w.run); w.asksIn(t, w.run); ends(t, w, 0) }, 3 * day, false},
		"the run is gone from the record":          {func(t *testing.T, w *slackWordsWorld) { w.given(t, uuid.New()) }, time.Minute, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSlackWordsWorld(t)
			w.tells(t, map[string]any{"text": "<@UT1> what is left?", "ts": w.at(0)})
			if c.had != nil {
				c.had(t, w)
			}
			conversations := texts(t, w.pool, `SELECT DISTINCT conversation::text FROM slack_words_given`)
			require.NoError(t, w.words.SweepWords(t.Context(), w.now.Add(c.after)))
			if c.kept {
				assert.Len(t, w.kept(t), 1)
				assert.Empty(t, w.forgotten(t))
				return
			}
			assert.Empty(t, texts(t, w.pool, `SELECT id::text FROM slack_words`))
			assert.ElementsMatch(t, conversations, w.forgotten(t))
			assert.Empty(t, texts(t, w.pool, `SELECT id::text FROM connection_calls WHERE state = 'waiting'`), "an ask ends with what it was asked in")
			assert.Len(t, w.called(t), 1)
		})
	}
}

func TestSlackWords_TheRecordOfCallsGoesAfter90Days(t *testing.T) {
	w := newSlackWordsWorld(t)
	w.tells(t, map[string]any{"text": "<@UT1> what is left?", "ts": w.at(0)})
	w.tells(t, map[string]any{"subtype": "message_deleted", "deleted_ts": w.at(9), "user": nil})
	left := func(after time.Duration) []string {
		require.NoError(t, w.words.SweepWords(t.Context(), w.now.Add(after)))
		return texts(t, w.pool, `SELECT 'call' FROM slack_calls UNION ALL SELECT 'thread' FROM slack_threads UNION ALL SELECT 'gone' FROM slack_words_gone`)
	}
	assert.Equal(t, []string{"call", "thread", "gone"}, left(2*24*time.Hour))
	assert.Equal(t, []string{"call", "thread"}, left(4*24*time.Hour))
	assert.Equal(t, []string{"call", "thread"}, left(slackapp.CallsKept-2*time.Hour))
	assert.Empty(t, left(slackapp.CallsKept))
}

// What ends where the words are of deletes them, and the bot is told to
// forget its conversation whatever it was.
func TestSlackWords_GoWithWhatTheyAreOf(t *testing.T) {
	for name, ends := range map[string]func(t *testing.T, w *slackWordsWorld){
		"the workspace": func(t *testing.T, w *slackWordsWorld) {
			require.NoError(t, slackapp.EndBy(slackpg.New(w.pool, connectionpg.EndByItself))(t.Context(), w.workspace(t)))
		},
		"who wrote": func(t *testing.T, w *slackWordsWorld) {
			_, err := w.pool.Exec(orgchange.ByGaram(t.Context()), `DELETE FROM users WHERE grn = $1`, w.cal.String())
			require.NoError(t, err)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSlackWordsWorld(t)
			w.tells(t, map[string]any{"text": "<@UT1> what is left?", "ts": w.at(0)})
			conversation := w.given(t, w.run)
			ends(t, w)
			assert.Empty(t, texts(t, w.pool, `SELECT id::text FROM slack_words`))
			assert.Equal(t, []string{conversation}, w.forgotten(t))
			assert.Len(t, w.called(t), 1)
		})
	}
	w := newSlackWordsWorld(t)
	w.tells(t, map[string]any{"text": "<@UT1> what is left?", "ts": w.at(0)})
	w.given(t, w.run)
	require.NoError(t, deleteOrg(orgchange.ByGaram(t.Context()), orgsOn(w.pool), w.acme), "an organization goes with all of it")
	assert.Empty(t, w.called(t))
	assert.Empty(t, w.forgotten(t))
}
