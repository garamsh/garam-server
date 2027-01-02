package integration_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	automations "github.com/garamsh/garam-server/platform/internal/automation"
	automationpg "github.com/garamsh/garam-server/platform/internal/automation/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	botswitchpg "github.com/garamsh/garam-server/platform/internal/botswitch/postgres"
	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
)

// dueWorld is a start world with the automations of its bot. cara makes
// them.
type dueWorld struct {
	startWorld
	starts *chatpg.Automations
	maker  grn.GRN
}

type testSwitches struct{ *botswitchpg.Store }

func (testSwitches) OnSubscription(ctx context.Context, tx pgx.Tx, keys seal.Keys, org, bot grn.GRN) (bool, error) {
	return botpg.OnSubscriptionIn(ctx, tx, keys, org, bot)
}

func newDueWorld(t *testing.T, name string, limits botrun.Limits) dueWorld {
	t.Helper()
	w := dueWorld{startWorld: newStartWorld(t, name, limits)}
	var err error
	w.maker, err = grn.Parse(w.cara.ID)
	require.NoError(t, err)
	w.starts = chatpg.NewAutomations(w.chats(), w.store(), testSwitches{w.switches})
	w.work.WithAutomations(w.starts, w.chats())
	return w
}

func (w dueWorld) store() *automationpg.Store {
	return automationpg.New(keySpace(w.t, w.pool).Scoped(seal.Words))
}

// due is an automation of the maker's every two hours, last due so long
// ago.
func (w dueWorld) due(instruction string, ago time.Duration) string {
	w.t.Helper()
	made, err := w.store().Make(w.by(w.cara), automations.Draft{
		ID: uuid.NewString(), Org: w.org, Bot: w.bot, Maker: w.maker, On: true,
		Schedule: automations.Schedule{Every: automations.EveryHours, Interval: 2},
		Words: automations.Words{Instruction: instruction, Allow: automations.Allow{
			Tools: []string{"Read"}, Outputs: []string{"chat", "todo"},
		}},
	})
	require.NoError(w.t, err)
	w.pass(made.ID, ago)
	return made.ID
}

// pass has it due since so long ago.
func (w dueWorld) pass(id string, ago time.Duration) {
	execSQL(w.t, w.pool, `UPDATE bot_automations SET due_at = now() - make_interval(secs => $2) WHERE id = $1`, id, ago.Seconds())
}

func (w dueWorld) look() {
	w.t.Helper()
	require.NoError(w.t, automations.StartDue(w.t.Context(), w.starts, w.may))
}

func (w dueWorld) find(id string) automations.Automation {
	w.t.Helper()
	got, err := w.store().Find(w.t.Context(), w.org, w.bot, id, automations.Viewer{Who: w.maker, Own: true})
	require.NoError(w.t, err)
	return got
}

// said is what the maker and the bot said to each other, the oldest first.
func (w dueWorld) said() (out []string) {
	w.t.Helper()
	for _, m := range conversation(w.t, w.registrationWorld, w.chats(), w.maker.String(), w.bot.String()) {
		who := "maker: "
		if m.Sender == w.bot.String() {
			who = "bot: "
		}
		out = append(out, who+m.Body)
	}
	return out
}

// namedOf is the automation each message of them names.
func (w dueWorld) namedOf() (out []string) {
	w.t.Helper()
	for _, m := range conversation(w.t, w.registrationWorld, w.chats(), w.maker.String(), w.bot.String()) {
		out = append(out, m.Automation)
	}
	return out
}

// allows is what the automation that began the run allows.
func (w dueWorld) allows(run string) *automations.Allow {
	w.t.Helper()
	got, err := w.store().AllowOfRun(w.t.Context(), w.bot, run)
	require.NoError(w.t, err)
	return got
}

// polled is a poll of a process that takes automations and given work.
func (w dueWorld) polled(cursor string) (chat.Turn, bool) {
	w.t.Helper()
	return w.pollAs(cursor, w.work.Of(w.org, w.bot, "key", w.may), w.work.AutomationsOf(w.org, w.bot, "key", w.may))
}

func (w dueWorld) turn() chat.Turn {
	w.t.Helper()
	got, ok := w.polled("")
	require.True(w.t, ok)
	require.Equal(w.t, chat.KindAutomationTurn, got.Kind)
	return got
}

func (w dueWorld) lapse() {
	execSQL(w.t, w.pool, `UPDATE bot_chat_turns SET claim_expires_at = now() - interval '1 minute'`)
}

func (w dueWorld) written() int { return w.count(`SELECT count(*) FROM bot_chat_turns`) }

func TestAutomationStart_ItIsATurnOfItsMakersChatWrittenOnce(t *testing.T) {
	w := newDueWorld(t, "duestart", botrun.Limits{})
	id := w.due("Read the news", time.Minute)
	var looking sync.WaitGroup
	for range 4 {
		looking.Go(func() {
			assert.NoError(t, automations.StartDue(t.Context(), chatpg.NewAutomations(w.chats(), w.store(), testSwitches{w.switches}), w.may))
		})
	}
	looking.Wait()

	assert.Equal(t, []string{"maker: Read the news"}, w.said())
	assert.Equal(t, []string{id}, w.namedOf())
	stands := w.find(id)
	assert.True(t, stands.On)
	assert.WithinDuration(t, time.Now(), stands.RanAt, time.Minute)
	assert.WithinDuration(t, time.Now().Add(2*time.Hour-time.Minute), stands.DueAt, 10*time.Second, "it keeps its beat")

	turn := w.turn()
	assert.Equal(t, "Read the news", turn.Body)
	assert.Equal(t, w.maker.String(), turn.Sender)
	assert.Equal(t, &automations.Allow{Tools: []string{"Read"}, Outputs: []string{"chat", "todo"}}, w.allows(turn.Run))
	assert.False(t, turn.Outside)
	assert.NotEmpty(t, turn.Context)
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_runs r JOIN bot_run_askers a ON a.run_id = r.id
		WHERE r.id = $1 AND r.kind = 'automation' AND a.who_grn = $2`, turn.Run, w.maker.String()))

	require.False(t, w.begin(turn).Stop)
	assert.ErrorIs(t, w.work.Answered(t.Context(), w.bot, turn.ID, turn.Cursor, "", false), botrun.ErrNotFound, "its answer is the chat's")
	_, created, err := w.chats().ReplyTurn(t.Context(), w.bot, turn.ID, turn.Cursor, chat.Answer{Body: "Nothing new"})
	require.NoError(t, err)
	assert.True(t, created)
	_, again := w.polled(turn.Cursor)
	assert.False(t, again)
	assert.Equal(t, []string{"maker: Read the news", "bot: Nothing new"}, w.said())
	assert.Equal(t, []string{id, ""}, w.namedOf(), "the answer is the bot's own")
	assert.Equal(t, "done", w.ended(turn.Run))
}

func TestAutomationStart_TheTimesItMissedAreOne(t *testing.T) {
	w := newDueWorld(t, "duemissed", botrun.Limits{})
	id := w.due("Read the news", 9*time.Hour)
	w.look()
	w.look()
	assert.Len(t, w.said(), 1)
	assert.WithinDuration(t, time.Now().Add(time.Hour), w.find(id).DueAt, 10*time.Second)
}

func TestAutomationStart_NoneIsWrittenWhileItsLastWaits(t *testing.T) {
	w := newDueWorld(t, "duewaits", botrun.Limits{})
	id := w.due("Read the news", time.Minute)
	w.look()
	ran := w.find(id).RanAt
	w.pass(id, time.Minute)
	w.look()
	assert.Len(t, w.said(), 1)
	stands := w.find(id)
	assert.True(t, stands.DueAt.After(time.Now()), "it is due again at its next time")
	assert.Equal(t, ran, stands.RanAt)

	require.False(t, w.begin(w.turn()).Stop)
	w.pass(id, time.Minute)
	w.look()
	assert.Len(t, w.said(), 2, "one that began keeps no other from being written")
}

func TestAutomationStart_OneThatMayNotRunIsTurnedOffWithWhy(t *testing.T) {
	for why, cause := range map[automations.Off]func(w dueWorld){
		automations.OffMakerLeft: func(w dueWorld) {
			execSQL(w.t, w.pool, `DELETE FROM org_members WHERE user_grn = $1`, w.maker.String())
		},
		automations.OffMakerSuspended: func(w dueWorld) {
			execSQL(w.t, w.pool, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.maker.String())
		},
		automations.OffMakerMayNot:  func(w dueWorld) { w.refused[w.maker.String()] = true },
		automations.OffSubscription: func(w dueWorld) { w.declare(`"subscription"`) },
	} {
		t.Run(string(why), func(t *testing.T) {
			w := newDueWorld(t, "dueoff-"+uuid.NewString()[:8], botrun.Limits{})
			id := w.due("Read the news", time.Minute)
			before := w.find(id).Version
			cause(w)
			w.look()
			stands := w.find(id)
			assert.False(t, stands.On)
			assert.Equal(t, why, stands.OffFor)
			assert.Greater(t, stands.Version, before)
			assert.True(t, stands.RanAt.IsZero())
			assert.Zero(t, w.count(`SELECT count(*) FROM org_messages`))
			assert.Zero(t, w.written())
		})
	}
}

func TestAutomationStart_WhatThePolicyServiceDoesNotAnswerStaysDue(t *testing.T) {
	w := newDueWorld(t, "dueunasked", botrun.Limits{})
	first, second := w.due("First", 2*time.Minute), w.due("Second", time.Minute)
	down := errors.New("no answer")
	asked := 0
	err := automations.StartDue(t.Context(), w.starts, func(context.Context, grn.GRN, grn.GRN) (bool, error) {
		asked++
		if asked == 1 {
			return false, down
		}
		return true, nil
	})
	assert.ErrorIs(t, err, down)
	assert.Equal(t, []string{"maker: Second"}, w.said(), "one that fails keeps no other from starting")
	assert.True(t, w.find(first).On)
	assert.True(t, w.find(first).DueAt.Before(time.Now()))
	assert.True(t, w.find(second).DueAt.After(time.Now()))
}

func TestAutomationStart_ASwitchHoldsItUntilItIsOn(t *testing.T) {
	for name, turn := range map[string]func(w dueWorld, on bool) error{
		"the bot's": func(w dueWorld, on bool) error {
			return w.switches.SetBot(w.t.Context(), w.org, w.bot, on, w.adaGRN())
		},
		"the organization's": func(w dueWorld, on bool) error {
			return w.switches.SetOrg(w.t.Context(), w.org, on, w.adaGRN())
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newDueWorld(t, "dueheld-"+uuid.NewString()[:8], botrun.Limits{})
			id := w.due("Read the news", 9*time.Hour)
			read, err := w.starts.Due(t.Context(), nil, 10)
			require.NoError(t, err)
			require.Len(t, read, 1)
			require.NoError(t, turn(w, false))
			held, err := w.starts.Due(t.Context(), nil, 10)
			require.NoError(t, err)
			assert.Empty(t, held, "nobody is asked about one that is held")
			w.look()
			// One that was read before the switch was off is held too.
			require.NoError(t, w.starts.Start(t.Context(), read[0], true))
			assert.Empty(t, w.said())
			assert.True(t, w.find(id).On)

			require.NoError(t, turn(w, true))
			w.look()
			assert.Equal(t, []string{"maker: Read the news"}, w.said())
		})
	}
}

func TestAutomationStart_WhatASwitchStopsBeforeItBeginsWaits(t *testing.T) {
	w := newDueWorld(t, "duekept", botrun.Limits{})
	w.due("Read the news", time.Minute)
	w.look()
	first := w.turn()
	require.NoError(t, w.switches.SetBot(t.Context(), w.org, w.bot, false, w.adaGRN()))
	require.NoError(t, w.chats().EndOrphanedTurns(t.Context()))
	_, ok := w.polled("")
	assert.False(t, ok, "the switch is off")

	require.NoError(t, w.switches.SetBot(t.Context(), w.org, w.bot, true, w.adaGRN()))
	second := w.turn()
	assert.Equal(t, first.ID, second.ID)
	assert.Equal(t, 1, second.Attempt, "the hand-out before cost it nothing")
	assert.NotEqual(t, first.Run, second.Run)
	require.False(t, w.begin(second).Stop)
	require.NoError(t, w.switches.SetBot(t.Context(), w.org, w.bot, false, w.adaGRN()))
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_chat_turns WHERE stopped_at IS NOT NULL`), "what began is stopped")
}

// Who asked is asked about again while it runs, as of every run.
func TestAutomationTurn_WhatItsMakerMayNoLongerAskForIsEndedAsItBegins(t *testing.T) {
	w := newDueWorld(t, "duerecheck", botrun.Limits{})
	w.due("Read the news", time.Minute)
	w.look()
	first := w.turn()
	runs := botrunpg.New(w.pool)
	require.NoError(t, runs.StopAsked(t.Context(), first.Run))
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_chat_turns WHERE id = $1 AND completed_at IS NULL AND stopped_at IS NULL AND attempts = 0`, first.ID),
		"it waits to be weighed as it is handed out")
	assert.Zero(t, w.count(`SELECT count(*) FROM bot_runs WHERE id = $1`, first.Run))

	second := w.turn()
	assert.Equal(t, first.ID, second.ID)
	require.False(t, w.begin(second).Stop)
	require.NoError(t, runs.StopAsked(t.Context(), second.Run))
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_chat_turns WHERE id = $1 AND stopped_at IS NOT NULL`, first.ID))
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_runs WHERE id = $1 AND stop_at IS NOT NULL`, second.Run))
}

func TestAutomationStart_OneChangedSinceItWasReadIsNotStarted(t *testing.T) {
	w := newDueWorld(t, "duechanged", botrun.Limits{})
	id := w.due("Read the news", time.Minute)
	read, err := w.starts.Due(t.Context(), nil, 10)
	require.NoError(t, err)
	require.Len(t, read, 1)
	said := "Read the weather"
	_, err = w.store().Change(w.by(w.cara), automations.Change{
		ID: id, Org: w.org, Bot: w.bot, By: automations.Viewer{Who: w.maker, Own: true}, Version: read[0].Version, Instruction: &said,
	})
	require.NoError(t, err)
	require.NoError(t, w.starts.Start(t.Context(), read[0], true))
	assert.Empty(t, w.said())
	w.look()
	assert.Equal(t, []string{"maker: Read the weather"}, w.said())
}

func TestAutomationStart_ManyAreAllStarted(t *testing.T) {
	w := newDueWorld(t, "duemany", botrun.Limits{})
	w.due("Read the news", time.Minute)
	// Copies of one are its words sealed for another row, which do not open.
	execSQL(t, w.pool, `INSERT INTO bot_automations (id, org_grn, bot_grn, maker_grn, every, interval_n, switched_on, due_at, words, key_version)
		SELECT gen_random_uuid(), org_grn, bot_grn, maker_grn, every, interval_n, true, now() - interval '1 hour', words, key_version
		FROM bot_automations, generate_series(1, 120)`)
	w.look()
	assert.Equal(t, []string{"maker: Read the news"}, w.said())
	assert.Zero(t, w.count(`SELECT count(*) FROM bot_automations WHERE due_at <= now()`))
}

func TestAutomationStart_NoneOfABotThatIsGone(t *testing.T) {
	w := newDueWorld(t, "duegone", botrun.Limits{})
	w.due("Read the news", time.Minute)
	read, err := w.starts.Due(t.Context(), nil, 10)
	require.NoError(t, err)
	require.Len(t, read, 1)
	execSQL(t, w.pool, `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = $1`, w.bot.Identifier)
	w.look()
	assert.Error(t, w.starts.Start(t.Context(), read[0], true), "its declaration is gone")
	assert.Zero(t, w.written())
}

func TestAutomationTurn_AProcessThatTakesNoneIsHandedNone(t *testing.T) {
	w := newDueWorld(t, "dueold", botrun.Limits{})
	w.due("Read the news", time.Minute)
	w.look()
	_, ok := w.pollAs("")
	assert.False(t, ok)
	_, ok = w.pollAs("", w.work.Of(w.org, w.bot, "key", w.may))
	assert.False(t, ok, "it takes given work alone")
	w.post()
	typed, ok := w.pollAs("")
	require.True(t, ok)
	assert.Equal(t, "ping", typed.Body)
	assert.Empty(t, typed.Kind)
}

func TestAutomationTurn_ItGoesAfterWhatIsTypedAndGivenUnlessItWaitedLong(t *testing.T) {
	w := newDueWorld(t, "dueorder", botrun.Limits{})
	w.due("Read the news", time.Minute)
	w.look()
	w.give(w.ada)
	w.post()
	var kinds []string
	cursor := ""
	for range 3 {
		got, ok := w.polled(cursor)
		require.True(t, ok)
		kinds, cursor = append(kinds, got.Kind), got.Cursor
	}
	assert.Equal(t, []string{"", chat.KindGiven, chat.KindAutomationTurn}, kinds)

	w.lapse()
	execSQL(t, w.pool, `UPDATE bot_chat_turns SET created_at = now() - interval '31 minutes' WHERE kind = 'automation'`)
	w.post()
	got, ok := w.polled("")
	require.True(t, ok)
	assert.Equal(t, chat.KindAutomationTurn, got.Kind)
}

func TestAutomationTurn_ItBeginsWithTheMarkOfItsChat(t *testing.T) {
	w := newDueWorld(t, "duemark", botrun.Limits{})
	post := func(who string) {
		_, err := w.chats().Post(t.Context(), w.org, who, false, chat.Draft{To: w.bot.String(), Body: "ping"})
		require.NoError(t, err)
	}
	// Outside words in another's chat with the bot are none of the maker's.
	post(w.ada.ID)
	typed, ok := w.polled("")
	require.True(t, ok)
	execSQL(t, w.pool, `UPDATE bot_runs SET outside = true WHERE id = $1`, typed.Run)
	w.due("Read the news", time.Minute)
	w.look()
	clean, ok := w.polled(typed.Cursor)
	require.True(t, ok)
	require.Equal(t, chat.KindAutomationTurn, clean.Kind)
	assert.False(t, clean.Outside)

	post(w.cara.ID)
	typed, ok = w.polled(clean.Cursor)
	require.True(t, ok)
	require.Empty(t, typed.Kind)
	execSQL(t, w.pool, `UPDATE bot_runs SET outside = true WHERE id = $1`, typed.Run)
	w.due("Read the news again", time.Minute)
	w.look()
	marked, ok := w.polled(typed.Cursor)
	require.True(t, ok)
	require.Equal(t, chat.KindAutomationTurn, marked.Kind)
	assert.True(t, marked.Outside)
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_runs WHERE id = $1 AND outside`, marked.Run))
}

func TestAutomationTurn_AtALimitItWaits(t *testing.T) {
	w := newDueWorld(t, "duelimit", botrun.Limits{Asker: 1})
	w.due("First", 2*time.Minute)
	w.due("Second", time.Minute)
	w.look()
	first := w.turn()
	require.False(t, w.begin(first).Stop)
	_, ok := w.polled(first.Cursor)
	assert.False(t, ok)
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_chat_turns WHERE attempts = 0 AND completed_at IS NULL`))

	execSQL(t, w.pool, `UPDATE bot_runs SET begun_at = now() - interval '61 minutes'`)
	assert.Equal(t, "Second", w.turn().Body)
}

func TestAutomationTurn_WhatNeverBeginsOrIsCutOffIsAnswered(t *testing.T) {
	w := newDueWorld(t, "duenever", botrun.Limits{})
	w.due("Read the news", time.Minute)
	w.look()
	for n := range chat.TurnAttempts {
		assert.Equal(t, n+1, w.turn().Attempt)
		w.lapse()
	}
	_, ok := w.polled("")
	assert.False(t, ok)
	assert.Equal(t, []string{"maker: Read the news", "bot: " + chat.NoticeUnanswered}, w.said())

	w.due("Read the weather", time.Minute)
	w.look()
	cut := w.turn()
	require.False(t, w.begin(cut).Stop)
	w.due("Read the sky", time.Minute)
	w.look()
	w.lapse()
	next, err := w.starts.ClaimAutomation(t.Context(), w.bot, "key", 0, botrun.DefaultLimits)
	require.NoError(t, err)
	assert.Equal(t, "Read the sky", next.Body, "what began is not handed out again")
	assert.Equal(t, "Read the sky", w.turn().Body)
	assert.Equal(t, "bot: "+chat.NoticeUnanswered, w.said()[4])
	assert.Equal(t, "cut_off", w.ended(cut.Run))
}

func TestAutomationTurn_OneWhoseMakerMayNotChatIsNotGiven(t *testing.T) {
	w := newDueWorld(t, "duerefused", botrun.Limits{})
	w.due("Read the news", time.Minute)
	w.look()
	w.refused[w.maker.String()] = true
	_, ok := w.polled("")
	assert.False(t, ok)
	assert.Equal(t, []string{"maker: Read the news", "bot: " + chat.NoticeNotAllowed}, w.said())
	assert.Zero(t, w.count(`SELECT count(*) FROM bot_runs WHERE ended_at IS NULL`))
}

func TestAutomationTurn_WhatThePolicyServiceDoesNotAnswerSpendsNoAttempt(t *testing.T) {
	w := newDueWorld(t, "dueunspent", botrun.Limits{})
	w.due("Read the news", time.Minute)
	w.look()
	down := errors.New("no answer")
	_, err := w.work.AutomationsOf(w.org, w.bot, "key", func(context.Context, grn.GRN, grn.GRN) (bool, error) { return false, down }).
		Next(t.Context(), 0)
	assert.ErrorIs(t, err, down)
	assert.Zero(t, w.count(`SELECT count(*) FROM bot_runs`))
	assert.Equal(t, 1, w.turn().Attempt)
}

func TestAutomationTurn_OneDeletedSinceAllowsNothing(t *testing.T) {
	w := newDueWorld(t, "duedeleted", botrun.Limits{})
	id := w.due("Read the news", time.Minute)
	w.look()
	require.NoError(t, w.store().Delete(w.by(w.cara), w.org, w.bot, id, automations.Viewer{Who: w.maker, Own: true}))
	assert.Equal(t, &automations.Allow{}, w.allows(w.turn().Run))
}

func TestAutomationTurn_ItsListIsItsOwnRunsAlone(t *testing.T) {
	w := newDueWorld(t, "dueallow", botrun.Limits{})
	id := w.due("Read the news", time.Minute)
	w.look()
	automated := w.turn()
	only := automations.Allow{Tools: []string{"Write"}, Outputs: []string{}}
	_, err := w.store().Change(w.by(w.cara), automations.Change{
		ID: id, Org: w.org, Bot: w.bot, By: automations.Viewer{Who: w.maker, Own: true}, Version: w.find(id).Version, Allow: &only,
	})
	require.NoError(t, err)
	assert.Equal(t, &only, w.allows(automated.Run), "it is the automation's as it stands now")
	other, err := w.store().AllowOfRun(t.Context(), w.maker, automated.Run)
	require.NoError(t, err)
	assert.Nil(t, other, "the run is another's")

	require.NoError(t, w.chats().Delete(t.Context(), w.org, w.maker.String(), w.bot.String()))
	assert.Equal(t, &automations.Allow{}, w.allows(automated.Run), "its chat is gone")

	w.post()
	typed, ok := w.polled("")
	require.True(t, ok)
	assert.Nil(t, w.allows(typed.Run), "nothing bounds a run that a person began")
}

func TestAutomationTurn_OneForbiddenSinceTheHandOutStopsTheBeginning(t *testing.T) {
	w := newDueWorld(t, "duebegin", botrun.Limits{})
	w.due("Read the news", time.Minute)
	w.look()
	turn := w.turn()
	w.refused[w.maker.String()] = true
	assert.True(t, w.begin(turn).Stop)
	_, ok := w.polled(turn.Cursor)
	assert.False(t, ok)
	assert.Equal(t, "bot: "+chat.NoticeUnanswered, w.said()[1])
}

// besides is another organization of the same database, with an
// automation due since so long ago.
func (w dueWorld) besides(name string, ago time.Duration) dueWorld {
	w.t.Helper()
	o := dueWorld{startWorld: startWorld{rowWorld: rowWorld{registrationWorld: registrationWorldIn(w.t, w.pool, name)}, t: w.t}}
	o.ada = task.Actor{ID: o.owner.String()}
	o.cara, o.maker = o.ada, o.owner
	o.bot = placeClusterBot(w.t, o.registrationWorld, "decl-"+name)
	o.declare(`"apiKey"`)
	o.due("Read the other news", ago)
	return o
}

func TestAutomationStart_AnOrganizationWhoseKeyDoesNotOpenKeepsNoOtherBack(t *testing.T) {
	w := newDueWorld(t, "duekey", botrun.Limits{})
	id := w.due("Read the news", time.Hour)
	other := w.besides("duekeyother", time.Minute)
	var kept string
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT wrapped FROM cowork_space_keys WHERE owner_grn = $1`, w.org.String()).Scan(&kept))
	execSQL(t, w.pool, `UPDATE cowork_space_keys SET wrapped = 'v1.broken' WHERE owner_grn = $1`, w.org.String())
	starts := func() error {
		return automations.StartDue(t.Context(), chatpg.NewAutomations(w.chats(), w.store(), testSwitches{w.switches}), w.may)
	}
	assert.ErrorContains(t, starts(), id)
	assert.Equal(t, []string{"maker: Read the other news"}, other.said())
	assert.Equal(t, 1, w.written())

	execSQL(t, w.pool, `UPDATE cowork_space_keys SET wrapped = $2 WHERE owner_grn = $1`, w.org.String(), kept)
	require.NoError(t, starts())
	assert.Equal(t, []string{"maker: Read the news"}, w.said(), "it was due all along")
}

func TestAutomationStart_AnOrganizationThatIsHeldKeepsNoOtherBack(t *testing.T) {
	w := newDueWorld(t, "duelock", botrun.Limits{})
	id := w.due("Read the news", time.Hour)
	other := w.besides("duelockother", time.Minute)
	tx, err := w.pool.Begin(t.Context())
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()
	_, err = tx.Exec(t.Context(), `SELECT 1 FROM orgs WHERE grn = $1 FOR UPDATE`, w.org.String())
	require.NoError(t, err)

	ctx, done := context.WithTimeout(t.Context(), 20*time.Second)
	defer done()
	assert.ErrorContains(t, automations.StartDue(ctx, w.starts, w.may), id)
	assert.Equal(t, []string{"maker: Read the other news"}, other.said())
}

func TestAutomationTurn_OneThatIsOffAllowsNothing(t *testing.T) {
	w := newDueWorld(t, "dueoff", botrun.Limits{})
	id := w.due("Read the news", time.Minute)
	w.look()
	own := automations.Viewer{Who: w.maker, Own: true}
	change := func(c automations.Change) {
		t.Helper()
		c.ID, c.Org, c.Bot, c.By, c.Version = id, w.org, w.bot, own, w.find(id).Version
		_, err := w.store().Change(w.by(w.cara), c)
		require.NoError(t, err)
	}
	_, err := w.chats().Post(w.by(w.cara), w.org, w.cara.ID, false, chat.Draft{To: w.bot.String(), Body: "ping"})
	require.NoError(t, err)
	typed, ok := w.polled("")
	require.True(t, ok)
	require.Empty(t, typed.Kind)
	wider := automations.Allow{Tools: []string{"Read", "Write"}, Outputs: []string{"chat"}}
	change(automations.Change{Run: typed.Run, Allow: &wider})
	waited, ok := w.polled(typed.Cursor)
	require.True(t, ok)
	require.Equal(t, chat.KindAutomationTurn, waited.Kind)
	run := waited.Run
	assert.Equal(t, &automations.Allow{}, w.allows(run), "its maker did not see what the bot made of it")

	require.NoError(t, w.inTx(func(tx pgx.Tx) error {
		return automationpg.Shown(t.Context(), tx, automationpg.Draft{ID: id, Org: w.org.String(), Bot: w.bot.String(), Maker: w.maker.String()}, false)
	}))
	assert.Equal(t, &automations.Allow{}, w.allows(run), "its maker declined it")

	on, off := true, false
	change(automations.Change{On: &on})
	assert.Equal(t, &wider, w.allows(run), "the control: its maker turned it on")
	change(automations.Change{On: &off})
	assert.Equal(t, &automations.Allow{}, w.allows(run), "its maker turned it off")
}

func (w dueWorld) inTx(do func(tx pgx.Tx) error) error {
	return pgx.BeginFunc(w.t.Context(), w.pool, do)
}

// TestAutomationTurn_OneThatNoProcessBeganIsNoTurnInHand: the bot asks
// with cards, and says who asked, of what it works on alone.
func TestAutomationTurn_OneThatNoProcessBeganIsNoTurnInHand(t *testing.T) {
	w := newDueWorld(t, "duehand", botrun.Limits{})
	cards := chatpg.NewCards(documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)))
	w.due("Read the news", time.Minute)
	w.look()
	polled := func(holder string) chat.Turn {
		t.Helper()
		got, err := chat.PollTurn(t.Context(), w.chats(), w.bot, holder, "", 0, chat.TurnPollInterval, admitAll,
			w.work.AutomationsOf(w.org, w.bot, holder, w.may))
		require.NoError(t, err)
		return got
	}
	unbegun := polled("another")
	require.Equal(t, chat.KindAutomationTurn, unbegun.Kind)
	asked, err := cards.Askers(t.Context(), w.org, w.bot)
	require.NoError(t, err)
	assert.Empty(t, asked)
	_, err = cards.Turn(t.Context(), w.bot)
	assert.ErrorIs(t, err, chat.ErrNoCardTurn)
	assert.ErrorIs(t, cards.Ask(t.Context(), chat.CardTurn{ID: unbegun.ID, Org: w.org, Person: w.maker.String()},
		chat.Card{ID: uuid.NewString(), Bot: w.bot.String()}), chat.ErrNoCardTurn)

	w.post()
	typed := polled("key")
	require.Empty(t, typed.Kind)
	turn, err := cards.Turn(t.Context(), w.bot)
	require.NoError(t, err)
	assert.Equal(t, typed.ID, turn.ID)
	asked, err = cards.Askers(t.Context(), w.org, w.bot)
	require.NoError(t, err)
	assert.Equal(t, []string{w.ada.ID}, asked)

	require.False(t, w.begin(unbegun).Stop)
	asked, err = cards.Askers(t.Context(), w.org, w.bot)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{w.ada.ID, w.maker.String()}, asked, "the control: it is worked on now")
}
