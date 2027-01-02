package integration_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/connection"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	platformsdk "github.com/garamsh/garam/lib/platform-sdk-go"
)

// newBoardWorld is a switch world whose bot is at nothing yet.
func newBoardWorld(t *testing.T, name string) switchWorld {
	t.Helper()
	w := newSwitchWorld(t, name)
	execSQL(t, w.pool, `DELETE FROM bot_runs WHERE bot_grn = $1`, w.bot.String())
	return w
}

func (w switchWorld) runsOf() string { return "/bots/" + w.bot.Identifier + "/runs" }

// listed is the runs who is listed under query, by ID.
func (w switchWorld) listed(who grn.GRN, query string) (map[string]apigen.BotRun, apigen.BotRunList) {
	w.t.Helper()
	var out apigen.BotRunList
	status, body := w.send(who, http.MethodGet, w.runsOf()+query, nil, &out)
	require.Equal(w.t, http.StatusOK, status, body)
	byID := map[string]apigen.BotRun{}
	for _, run := range out.Runs {
		byID[run.Id.String()] = run
	}
	return byID, out
}

func (w switchWorld) asked(run string, who ...grn.GRN) {
	w.t.Helper()
	for _, one := range who {
		execSQL(w.t, w.pool, `INSERT INTO bot_run_askers (run_id, who_grn) VALUES ($1, $2)`, run, one.String())
	}
}

func (w switchWorld) ended(run, how string) {
	w.t.Helper()
	execSQL(w.t, w.pool, `UPDATE bot_runs SET ended_at = now(), ended = $2 WHERE id = $1`, run, how)
}

func (w switchWorld) stop(who grn.GRN, run string) (int, string) {
	w.t.Helper()
	return w.send(who, http.MethodPost, w.runsOf()+"/"+run+"/stop", nil, nil)
}

// w.sender may chat and not configure, and w.admin configures.
func TestBotRunBoard_AskersAndWhoMayConfigureAreToldMoreThanThatItRuns(t *testing.T) {
	w := newBoardWorld(t, "boardtold")
	mine, others, chat := w.run("given", w.bot), w.run("automation", w.bot), w.run("chat", w.bot)
	w.asked(mine, w.sender)
	w.asked(others, w.owner)
	w.asked(chat, w.owner)
	execSQL(t, w.pool, `UPDATE bot_runs SET outside = true WHERE bot_grn = $1`, w.bot.String())

	got, _ := w.listed(w.sender, "")
	require.Len(t, got, 3)
	require.NotNil(t, got[mine].Askers)
	assert.Equal(t, w.sender.String(), (*got[mine].Askers)[0].Id)
	require.NotNil(t, got[mine].Outside)
	assert.True(t, *got[mine].Outside)
	assert.True(t, got[mine].MayStop)
	for name, run := range map[string]string{"another's automation": others, "another's chat": chat} {
		assert.Nil(t, got[run].Askers, name)
		assert.Nil(t, got[run].Outside, name)
		assert.False(t, got[run].MayStop, name)
		assert.Equal(t, apigen.BotRunRunning, got[run].State, name)
	}

	got, _ = w.listed(w.admin, "")
	assert.NotNil(t, got[others].Askers, "nobody's turn began it")
	assert.NotNil(t, got[mine].Askers)
	assert.Nil(t, got[chat].Askers, "a chat is its asker's")
	assert.Nil(t, got[chat].Outside)
	assert.True(t, got[chat].MayStop)
}

func TestBotRunBoard_AnEndedRunIsAnsweredToWhoItIsWholeTo(t *testing.T) {
	w := newBoardWorld(t, "boardended")
	mine, others, chat := w.run("chat", w.bot), w.run("given", w.bot), w.run("chat", w.bot)
	w.asked(mine, w.sender)
	w.asked(others, w.owner)
	w.asked(chat, w.owner)
	waiting, unchosen, old := w.run("given", w.bot), w.run("given", w.bot), w.run("given", w.bot)
	w.asked(waiting, w.sender)
	w.asked(unchosen, w.sender)
	w.asked(old, w.sender)
	execSQL(t, w.pool, `UPDATE bot_runs SET ended_at = now() - interval '91 days', ended = 'done' WHERE id = $1`, old)
	for _, run := range []string{mine, others, chat} {
		w.ended(run, "done")
	}
	w.ended(waiting, "not_begun")
	w.ended(unchosen, "not_chosen")
	elsewhere := w.run("given", w.admin)
	w.asked(elsewhere, w.sender)

	got, _ := w.listed(w.sender, "")
	assert.Len(t, got, 1)
	assert.NotNil(t, got[mine].EndedAt)
	assert.Equal(t, apigen.BotRunDone, got[mine].State)
	assert.False(t, got[mine].MayStop)
	got, _ = w.listed(w.admin, "")
	assert.Len(t, got, 1)
	assert.Contains(t, got, others)

	for run, status := range map[string]int{mine: http.StatusOK, others: http.StatusNotFound, chat: http.StatusNotFound,
		waiting: http.StatusNotFound, elsewhere: http.StatusNotFound, uuid.NewString(): http.StatusNotFound} {
		got, body := w.send(w.sender, http.MethodGet, w.runsOf()+"/"+run, nil, nil)
		assert.Equal(t, status, got, body)
	}
}

func TestBotRunBoard_APageAtATimeAndOneState(t *testing.T) {
	w := newBoardWorld(t, "boardpages")
	first, second, third := w.run("given", w.bot), w.run("given", w.bot), w.run("given", w.bot)
	w.ended(first, "failed")

	got, page := w.listed(w.admin, "?pageSize=2")
	require.Len(t, got, 2)
	assert.Equal(t, third, page.Runs[0].Id.String())
	assert.Equal(t, second, page.Runs[1].Id.String())
	require.NotNil(t, page.NextPageToken)
	got, page = w.listed(w.admin, "?pageSize=2&pageToken="+*page.NextPageToken)
	assert.Len(t, got, 1)
	assert.Contains(t, got, first)
	assert.Nil(t, page.NextPageToken)

	got, _ = w.listed(w.admin, "?state=failed")
	assert.Len(t, got, 1)
	assert.Contains(t, got, first)
	got, _ = w.listed(w.admin, "?state=running")
	assert.Len(t, got, 2)

	for _, token := range []string{"nonsense", listfilter.At(time.Now(), "no run").Token()} {
		status, body := w.send(w.admin, http.MethodGet, w.runsOf()+"?pageToken="+token, nil, nil)
		assert.Equal(t, http.StatusBadRequest, status, body)
	}
}

func TestBotRunBoard_OneWhoMayNeitherChatNorConfigureReadsNone(t *testing.T) {
	w := newBoardWorld(t, "boardnone")
	mine := w.run("given", w.bot)
	w.asked(mine, w.sender)
	w.listed(w.sender, "")

	w.decisions.forbid(w.sender, org.ActionBotChat)
	status, body := w.send(w.sender, http.MethodGet, w.runsOf(), nil, nil)
	assert.Equal(t, http.StatusForbidden, status, body)
	status, body = w.send(w.sender, http.MethodGet, w.runsOf()+"/"+mine, nil, nil)
	assert.Equal(t, http.StatusForbidden, status, body)
	status, body = w.stop(w.sender, mine)
	assert.Equal(t, http.StatusNoContent, status, "who asked stops it without iam:bot.chat: %s", body)
	assert.True(t, w.told(mine))
}

func TestBotRunBoard_StoppedByWhoAskedOrMayConfigure(t *testing.T) {
	w := newBoardWorld(t, "boardstop")
	others, theirChat := w.run("given", w.bot), w.run("chat", w.bot)
	turned := w.turnOf(others)
	w.asked(others, w.owner)
	w.asked(theirChat, w.owner)

	status, body := w.stop(w.sender, others)
	assert.Equal(t, http.StatusForbidden, status, body)
	assert.False(t, w.told(others))
	assert.False(t, turned())

	status, body = w.stop(w.admin, others)
	require.Equal(t, http.StatusNoContent, status, body)
	assert.True(t, w.told(others))
	assert.True(t, turned(), "the process hears of it on the turn")
	status, body = w.stop(w.admin, theirChat)
	require.Equal(t, http.StatusNoContent, status, body)
	assert.True(t, w.told(theirChat))

	// An ended run is left as it is, and one not to be seen is not found.
	over := w.run("chat", w.bot)
	w.asked(over, w.sender)
	w.ended(over, "done")
	status, body = w.stop(w.sender, over)
	assert.Equal(t, http.StatusNoContent, status, body)
	assert.False(t, w.told(over))
	for who, run := range map[grn.GRN]string{w.admin: over, w.sender: uuid.NewString()} {
		status, body = w.stop(who, run)
		assert.Equal(t, http.StatusNotFound, status, body)
	}
	endedOthers := w.run("given", w.bot)
	w.asked(endedOthers, w.owner)
	w.ended(endedOthers, "done")
	status, body = w.stop(w.sender, endedOthers)
	assert.Equal(t, http.StatusNotFound, status, body)
}

func TestBotRunBoard_AStopFindsWhatAReadFinds(t *testing.T) {
	w := newBoardWorld(t, "boardgone")
	waiting, unchosen, old := w.run("given", w.bot), w.run("given", w.bot), w.run("given", w.bot)
	for _, run := range []string{waiting, unchosen, old} {
		w.asked(run, w.sender)
	}
	w.ended(waiting, "not_begun")
	w.ended(unchosen, "not_chosen")
	execSQL(t, w.pool, `UPDATE bot_runs SET ended_at = now() - interval '91 days', ended = 'done' WHERE id = $1`, old)

	for name, run := range map[string]string{"not begun": waiting, "not chosen": unchosen, "past its time": old} {
		for _, who := range []grn.GRN{w.sender, w.admin} {
			status, body := w.stop(who, run)
			assert.Equal(t, http.StatusNotFound, status, "%s: %s", name, body)
			status, body = w.send(who, http.MethodGet, w.runsOf()+"/"+run, nil, nil)
			assert.Equal(t, http.StatusNotFound, status, "%s: %s", name, body)
		}
	}
}

func TestBotRunBoard_ASuspendedMemberAndOneWhoLeftAreRefusedTheirOwnRuns(t *testing.T) {
	for name, gone := range map[string]string{
		"suspended": `UPDATE org_members SET suspended_at = now() WHERE org_grn = $1 AND user_grn = $2`,
		"left":      `DELETE FROM org_members WHERE org_grn = $1 AND user_grn = $2`,
	} {
		t.Run(name, func(t *testing.T) {
			w := newBoardWorld(t, "boardgone"+name)
			mine := w.run("given", w.bot)
			w.asked(mine, w.sender)
			w.listed(w.sender, "")
			execSQL(t, w.pool, gone, w.org.String(), w.sender.String())

			for _, path := range []string{w.runsOf(), w.runsOf() + "/" + mine} {
				status, body := w.send(w.sender, http.MethodGet, path, nil, nil)
				assert.Equal(t, http.StatusForbidden, status, body)
			}
			status, body := w.stop(w.sender, mine)
			assert.Equal(t, http.StatusForbidden, status, body)
			assert.False(t, w.told(mine))
		})
	}
}

func TestBotRunBoard_WhoAskedStopsWhileThePolicyServiceDoesNotAnswer(t *testing.T) {
	w := newBoardWorld(t, "boardsilent")
	mine, others := w.run("given", w.bot), w.run("given", w.bot)
	w.asked(mine, w.sender)
	w.asked(others, w.owner)
	w.decisions.failWith(errorx.New(errorx.KindUnavailable, "the policy service does not answer"))

	status, body := w.stop(w.sender, mine)
	assert.Equal(t, http.StatusNoContent, status, body)
	assert.True(t, w.told(mine))
	status, body = w.stop(w.admin, others)
	assert.Equal(t, http.StatusServiceUnavailable, status, "another's rests on its answer: %s", body)
	assert.False(t, w.told(others))
}

func TestBotRunBoard_ARefusalIsAskedAsNoProbe(t *testing.T) {
	w := newBoardWorld(t, "boardrecord")
	others := w.run("given", w.bot)
	w.asked(others, w.owner)
	// unprobed is the actions asked of the bot since the last look.
	unprobed := func() []string {
		w.decisions.mu.Lock()
		defer w.decisions.mu.Unlock()
		var out []string
		for _, q := range w.decisions.unprobedOn {
			if q[1] == w.bot.String() {
				out = append(out, q[0])
			}
		}
		w.decisions.unprobedOn = nil
		return out
	}
	unprobed()

	w.listed(w.sender, "")
	assert.NotContains(t, unprobed(), org.ActionBotChat, "what is shown is no attempt")
	status, body := w.stop(w.sender, others)
	require.Equal(t, http.StatusForbidden, status, body)
	assert.Contains(t, unprobed(), org.ActionBotConfigure)
	w.decisions.forbid(w.sender, org.ActionBotChat)
	status, body = w.send(w.sender, http.MethodGet, w.runsOf(), nil, nil)
	require.Equal(t, http.StatusForbidden, status, body)
	assert.Contains(t, unprobed(), org.ActionBotChat)
}

func TestBotRunBoard_ARunOfAnotherOrganizationIsNotFound(t *testing.T) {
	w := newBoardWorld(t, "boardabroad")
	other := orgRootGRN("boardelsewhere")
	require.NoError(t, orgsOn(w.pool).CreateOrg(t.Context(), org.NewOrganization(other, "boardelsewhere")))
	run := uuid.NewString()
	execSQL(t, w.pool, `INSERT INTO bot_runs (id, org_grn, bot_grn, kind) VALUES ($1, $2, $3, 'given')`,
		run, other.String(), grn.New(other.Identifier, "bot", w.bot.Identifier).String())
	w.asked(run, w.sender)

	status, body := w.send(w.sender, http.MethodGet, w.runsOf()+"/"+run, nil, nil)
	assert.Equal(t, http.StatusNotFound, status, body)
	status, body = w.stop(w.sender, run)
	assert.Equal(t, http.StatusNotFound, status, body)
	assert.False(t, w.told(run))
}

func TestBotRunBoard_ARunOfTheOwnerIsToOthersThatItRunsAlone(t *testing.T) {
	w := newBoardWorld(t, "boardowner")
	run := w.run("owner", w.bot)
	w.asked(run, w.owner)

	got, _ := w.listed(w.admin, "")
	require.Contains(t, got, run)
	assert.Nil(t, got[run].Askers)
	assert.Nil(t, got[run].Outside)

	w.ended(run, "done")
	got, _ = w.listed(w.admin, "")
	assert.Empty(t, got)
	status, body := w.send(w.admin, http.MethodGet, w.runsOf()+"/"+run, nil, nil)
	assert.Equal(t, http.StatusNotFound, status, body)
}

// The turn's completion holds the turn and the run: a stop pressed
// meanwhile waits, and leaves what ended as it ended.
func TestBotRunBoard_AStopThatMeetsTheTurnEndingChangesNothing(t *testing.T) {
	w := newBoardWorld(t, "boardrace")
	run := w.run("given", w.bot)
	w.asked(run, w.sender)
	w.turnOf(run)

	ending, err := w.pool.Begin(t.Context())
	require.NoError(t, err)
	defer func() { _ = ending.Rollback(context.Background()) }()
	_, err = ending.Exec(t.Context(),
		`UPDATE bot_chat_turns SET completed_at = now() WHERE id = (SELECT turn_id FROM bot_runs WHERE id = $1)`, run)
	require.NoError(t, err)
	_, err = ending.Exec(t.Context(), `UPDATE bot_runs SET ended_at = now(), ended = 'done' WHERE id = $1`, run)
	require.NoError(t, err)

	answered := make(chan int, 1)
	go func() {
		status, _ := w.stop(w.sender, run)
		answered <- status
	}()
	require.Eventually(t, func() bool {
		var waits bool
		err := w.pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND query LIKE '%UPDATE bot_chat_turns SET stopped_at%')`).Scan(&waits)
		return err == nil && waits
	}, 10*time.Second, 10*time.Millisecond, "the stop did not meet the ending")
	require.NoError(t, ending.Commit(t.Context()))

	assert.Equal(t, http.StatusNoContent, <-answered)
	assert.False(t, w.told(run))
	var stopped bool
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT t.stopped_at IS NOT NULL
		FROM bot_chat_turns t JOIN bot_runs r ON r.turn_id = t.id WHERE r.id = $1`, run).Scan(&stopped))
	assert.False(t, stopped)
}

func TestBotRunBoard_TheTaskOfARunIsToldToWhoMayReadIt(t *testing.T) {
	w := newBoardWorld(t, "boardtask")
	made, err := taskpg.New(keySpace(t, w.pool).Scoped(seal.Tasks)).Make(t.Context(), w.org,
		task.Actor{ID: w.sender.String()}, task.Draft{ID: uuid.NewString(), Title: "Look at it", Assignee: w.sender.String()})
	require.NoError(t, err)
	id := made.ID
	run := w.run("given", w.bot)
	w.asked(run, w.sender)
	execSQL(t, w.pool, `UPDATE bot_runs SET task_id = $2 WHERE id = $1`, run, id)

	got, _ := w.listed(w.sender, "")
	require.NotNil(t, got[run].On)
	assert.Equal(t, grn.New(w.org.Identifier, "task", id).String(), *got[run].On)
	got, _ = w.listed(w.admin, "")
	assert.NotNil(t, got[run].Askers, "who configures is told who asked")
	assert.Nil(t, got[run].On, "and not a task they are not in")

	w.decisions.forbid(w.sender, org.ActionTaskRead)
	got, _ = w.listed(w.sender, "")
	assert.Nil(t, got[run].On)
}

// What was read for a run is told to who asked for it alone.
func TestBotRunBoard_ContentFromIsToldToWhoAsked(t *testing.T) {
	w := newBoardWorld(t, "boardcontent")
	w.api.WithConnections(connection.NewService(connectionpg.New(w.pool), connection.Config{Providers: connection.Providers{
		List: []connection.Provider{{ID: "called", Attribution: &connection.Attribution{
			Name: "Called", URL: "https://called.example", Mark: "called"}}}}}))
	run := w.run("given", w.bot)
	w.asked(run, w.sender)
	execSQL(t, w.pool, `INSERT INTO audit_connection_calls
		(call_id, org_grn, bot_grn, run_id, askers, connection, tool, reads, outcome, provider)
		VALUES (gen_random_uuid(), $1, $2, $3, '{}', 'called', 'search', true, 'done', 'called')`,
		w.org.String(), w.bot.String(), run)

	got, _ := w.listed(w.sender, "")
	require.NotNil(t, got[run].ContentFrom)
	got, _ = w.listed(w.admin, "")
	assert.NotNil(t, got[run].Askers)
	assert.Nil(t, got[run].ContentFrom)
}

// A bot's token is no session, and these routes take a session alone.
func TestBotRunBoard_TakesNoBotsToken(t *testing.T) {
	w := newBoardWorld(t, "boardperson")
	run := w.run("given", w.bot)
	client := w.asCardBot()
	slug := platformsdk.Org(w.org.Identifier)

	listed, err := client.ListBotRunsWithResponse(t.Context(), slug, w.bot.Identifier, &platformsdk.ListBotRunsParams{})
	require.NoError(t, err)
	assert.Equal(t, http.StatusUnauthorized, listed.StatusCode(), string(listed.Body))
	stopped, err := client.StopBotRunWithResponse(t.Context(), slug, w.bot.Identifier, uuid.MustParse(run))
	require.NoError(t, err)
	assert.Equal(t, http.StatusUnauthorized, stopped.StatusCode(), string(stopped.Body))
	assert.False(t, w.told(run))
	one, err := client.GetBotRunWithResponse(t.Context(), slug, w.bot.Identifier, uuid.MustParse(run))
	require.NoError(t, err)
	assert.Equal(t, http.StatusUnauthorized, one.StatusCode(), string(one.Body))

	w.listed(w.admin, "")
}

// A run of a call from Slack is who called's. Who may configure the bot is
// told of each that there was one, whatever became of it, and nobody else of
// any that is over (ADR-0478 decision 13).
func TestBotRunBoard_ACallFromSlackIsWhoCalledsAlone(t *testing.T) {
	w := newBoardWorld(t, "boardslack")
	mine, others := w.run("slack", w.bot), w.run("slack", w.bot)
	w.asked(mine, w.sender)
	w.asked(others, w.owner)
	w.ended(mine, "done")
	w.ended(others, "done")

	got, _ := w.listed(w.sender, "")
	require.Len(t, got, 1)
	assert.Equal(t, apigen.BotRunSlack, got[mine].Kind)
	assert.NotNil(t, got[mine].Askers)
	got, _ = w.listed(w.admin, "")
	require.Len(t, got, 2)
	for _, run := range got {
		assert.Equal(t, apigen.BotRunSlack, run.Kind)
		assert.NotNil(t, run.EndedAt)
		assert.Nil(t, run.Askers)
		assert.Nil(t, run.Outside)
		assert.Nil(t, run.Slack)
	}
}
