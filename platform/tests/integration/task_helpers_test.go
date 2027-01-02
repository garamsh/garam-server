package integration_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// helperWorld is a start world with a second bot on a cluster, which
// helps with tasks.
type helperWorld struct {
	startWorld
	helper grn.GRN
}

func newHelperWorld(t *testing.T, name string) helperWorld {
	t.Helper()
	w := helperWorld{startWorld: newStartWorld(t, name, botrun.Limits{})}
	second := w.startWorld
	var at string
	require.NoError(t, w.pool.QueryRow(t.Context(),
		`SELECT instance_grn FROM placed_bots WHERE grn = $1`, w.bot.String()).Scan(&at))
	instance, err := grn.Parse(at)
	require.NoError(t, err)
	second.bot = declareClusterBot(t, w.registrationWorld, instance, "help-"+name)
	second.declare(`"apiKey"`)
	w.helper = second.bot
	return w
}

// of is the world as the helper's process sees it.
func (w helperWorld) of(bot grn.GRN) startWorld {
	out := w.startWorld
	out.bot = bot
	return out
}

func (w helperWorld) helpers(by task.Actor, s task.State, helpers ...string) (task.State, error) {
	return w.tasks.SetHelpers(w.by(by), w.org, by, s.ID, helpers, s.Version)
}

func (w helperWorld) with(s task.State, helpers ...string) task.State {
	w.t.Helper()
	got, err := w.helpers(w.ada, s, helpers...)
	require.NoError(w.t, err)
	return got
}

// bobs is a task ada gives bob in ada's own session, so that it holds no
// outside words and what is done in it may start a bot.
func (w helperWorld) bobs() task.State {
	w.t.Helper()
	made, err := w.tasks.Make(w.by(w.ada), w.org, w.ada, task.Draft{
		ID: uuid.NewString(), Title: "Count the parcels", Assignee: w.bob.ID,
	})
	require.NoError(w.t, err)
	return made
}

// working has bot poll its work and begin the turn.
func (w helperWorld) working(bot grn.GRN) chat.Turn {
	w.t.Helper()
	turn, ok := w.of(bot).poll("")
	require.True(w.t, ok)
	require.False(w.t, w.of(bot).begin(turn).Stop)
	return turn
}

// stopped reports whether the run of bot on s was told to stop.
func (w helperWorld) stopped(bot grn.GRN, s task.State) bool {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM bot_runs WHERE bot_grn = $1 AND task_id = $2 AND stop_at IS NOT NULL`,
		bot.String(), s.ID) > 0
}

func TestTaskHelpers_JoinsReadsAndAsksButDoesNotFinish(t *testing.T) {
	ctx := t.Context()
	w := newHelperWorld(t, "helpjoin")
	made := w.given(t, w.bob.ID)
	added := w.with(made, w.cara.ID, w.helper.String())
	assert.ElementsMatch(t, []string{w.cara.ID, w.helper.String()}, added.Head.Helpers)
	assert.Equal(t, rules.StatusPlanned, added.Head.Status)

	page, err := w.tasks.Inbox(ctx, w.org, task.InboxListing{Who: w.cara.ID, Max: 10})
	require.NoError(t, err)
	require.Len(t, page.Groups, 1, "who joins has a row")
	assert.Zero(t, page.Waiting, "helping is nobody's turn")

	read, err := w.tasks.Read(ctx, w.org, w.cara.ID, made.ID)
	require.NoError(t, err)
	_, err = w.tasks.Comment(w.by(w.cara), w.org, w.cara, made.ID, uuid.NewString(), "Half of them.")
	require.NoError(t, err)

	_, err = w.tasks.Move(w.by(w.cara), w.org, w.cara, made.ID, task.Step{Move: rules.MoveFinish, Over: read.Last.ID})
	assert.ErrorIs(t, err, rules.ErrParty)
	_, err = w.tasks.Move(w.by(w.cara), w.org, w.cara, made.ID,
		task.Step{Move: rules.MoveAssign, To: w.cara.ID, Over: read.Last.ID})
	assert.ErrorIs(t, err, rules.ErrParty)

	asked := w.step(w.cara, read, task.Step{Move: rules.MoveAsk, Ask: &rules.Question{Text: "Which hall?"}})
	assert.Equal(t, rules.StatusPlanned, asked.Head.Status, "a helper's question moves nothing")
	require.Len(t, asked.Questions, 1)

	answered, err := w.tasks.Answer(w.by(w.bob), w.org, w.bob, made.ID, asked.Questions[0].ID, nil, "The second.")
	require.NoError(t, err)
	assert.Equal(t, rules.StatusPlanned, answered.Head.Status)

	file := &written{files: map[string]*bytes.Buffer{}}
	require.NoError(t, w.tasks.WriteTask(ctx, w.org, made.ID, file))
	require.Len(t, file.files, 1)
	for _, f := range file.files {
		var out orgexport.Task
		require.NoError(t, json.Unmarshal(f.Bytes(), &out))
		assert.ElementsMatch(t, added.Head.Helpers, out.Helpers, "the file names who helps")
	}
}

func TestTaskHelpers_WhoWritesThemAndWhomTheyName(t *testing.T) {
	w := newHelperWorld(t, "helpwho")
	made := w.given(t, w.bob.ID)
	added := w.with(made, w.cara.ID)

	_, err := w.helpers(w.cara, added, w.cara.ID, w.helper.String())
	assert.ErrorIs(t, err, rules.ErrParty, "a helper adds nobody")
	_, err = w.helpers(w.ada, added, grnOf("user", "helpwho-eve").String())
	assert.ErrorIs(t, err, task.ErrOrg)
	_, err = w.helpers(w.ada, added, w.bob.ID)
	assert.ErrorIs(t, err, rules.ErrHelpers, "the assignee is not a helper")
	_, err = w.helpers(w.ada, added, "1", "2", "3", "4", "5", "6")
	assert.ErrorIs(t, err, rules.ErrHelpers)
	_, err = w.helpers(w.ada, made, w.helper.String())
	assert.ErrorIs(t, err, rules.ErrChanged, "the list was written since")
	_, err = w.tasks.Make(w.by(w.ada), w.org, w.ada, task.Draft{
		ID: uuid.NewString(), Title: "Away", Helpers: []string{grnOf("user", "helpwho-eve").String()},
	})
	assert.ErrorIs(t, err, task.ErrOrg)

	_, err = w.tasks.Make(w.by(w.ada), w.org, w.ada, task.Draft{
		ID: uuid.NewString(), Title: "Crowd", Helpers: []string{"1", "2", "3", "4", "5", "6"},
	})
	assert.ErrorIs(t, err, rules.ErrHelpers, "a list too long is refused before anybody is looked up")

	left, err := w.helpers(w.cara, added)
	require.NoError(t, err, "a helper takes themselves off")
	assert.Empty(t, left.Head.Helpers)
	_, err = w.tasks.Read(t.Context(), w.org, w.cara.ID, made.ID)
	assert.ErrorIs(t, err, task.ErrNotFound)
}

func TestTaskHelpers_ABotThatJoinsIsStartedAndStoppedAsItIsTakenOff(t *testing.T) {
	w := newHelperWorld(t, "helpstart")
	made := w.give(w.ada)
	w.working(w.bot)
	added := w.with(made, w.helper.String())
	w.working(w.helper)
	assert.False(t, w.stopped(w.bot, made), "a helper's joining stops nobody")

	w.with(added)
	assert.True(t, w.stopped(w.helper, made))
	assert.False(t, w.stopped(w.bot, made), "the assignee goes on")
}

func TestTaskHelpers_EveryTurnStopsAsTheTaskEnds(t *testing.T) {
	for name, end := range map[string]func(w helperWorld, s task.State){
		"done": func(w helperWorld, s task.State) { w.step(w.ada, s, task.Step{Move: rules.MoveFinish}) },
		"given on": func(w helperWorld, s task.State) {
			w.step(w.ada, s, task.Step{Move: rules.MoveAssign, To: w.cara.ID})
		},
		"deleted": func(w helperWorld, s task.State) {
			require.NoError(w.t, w.tasks.Delete(w.by(w.ada), w.org, w.ada, s.ID))
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newHelperWorld(t, "helpend")
			made := w.give(w.ada)
			w.working(w.bot)
			added := w.with(made, w.helper.String())
			w.working(w.helper)

			end(w, added)
			for _, bot := range []grn.GRN{w.bot, w.helper} {
				assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_runs WHERE bot_grn = $1 AND stop_at IS NOT NULL`,
					bot.String()), bot.String())
			}
		})
	}
}

func TestTaskHelpers_GivingATaskOnStartsNoHelper(t *testing.T) {
	w := newHelperWorld(t, "helpgiven")
	made := w.bobs()
	added := w.with(made, w.helper.String())

	w.comment(w.ada, made.ID, "Start at the door.")
	read, err := w.tasks.Read(t.Context(), w.org, w.ada.ID, added.ID)
	require.NoError(t, err)
	w.step(w.ada, read, task.Step{Move: rules.MoveAssign, To: w.cara.ID})
	_, ok := w.of(w.helper).poll("")
	assert.False(t, ok, "not by what waited for them either")
}

// turned has bot poll its work and be done with the turn.
func (w helperWorld) turned(bot grn.GRN) {
	w.t.Helper()
	turn, ok := w.of(bot).poll("")
	require.True(w.t, ok, "%s is started", bot)
	w.of(bot).done(turn)
}

func TestTaskHelpers_ACommentAndAQuestionWakeWhomTheyAreFor(t *testing.T) {
	w := newHelperWorld(t, "helpwake")
	made := w.give(w.ada)
	w.turned(w.bot)
	added := w.with(made, w.helper.String())
	w.turned(w.helper)

	w.comment(w.ada, made.ID, "Start at the door.")
	w.turned(w.bot)
	turn := w.working(w.helper)

	// The helper asks from the turn the comment woke it for.
	helper := task.Actor{ID: w.helper.String(), Bot: true, Messages: true, Run: turn.Run}
	read, err := w.tasks.Read(t.Context(), w.org, helper.ID, added.ID)
	require.NoError(t, err)
	asked := w.step(helper, read, task.Step{Move: rules.MoveAsk, Ask: &rules.Question{Text: "Which door?"}})
	_, again := w.of(w.helper).poll(turn.Cursor)
	require.False(t, again, "its own question starts nothing")

	assignee := w.working(w.bot)
	answering := w.as
	answering.Run = assignee.Run
	_, err = w.tasks.Answer(w.by(answering), w.org, answering, made.ID, asked.Questions[0].ID, nil, "The back one.")
	require.NoError(t, err)
	_, again = w.of(w.bot).poll(assignee.Cursor)
	require.False(t, again)
	w.turned(w.helper)
}

func TestTaskHelpers_ATurnGoesOnForAHelperUntilTheyAreTakenOff(t *testing.T) {
	w := newHelperWorld(t, "helpstands")
	made := w.given(t, w.bob.ID)
	added := w.with(made, w.helper.String())
	since := time.Now()
	// It helps, though the task was given within the time asked about.
	stands, err := w.tasks.Stands(t.Context(), w.org, w.helper, made.ID, since.Add(-time.Minute))
	require.NoError(t, err)
	assert.True(t, stands)

	w.with(added)
	stands, err = w.tasks.Stands(t.Context(), w.org, w.helper, made.ID, since)
	require.NoError(t, err)
	assert.False(t, stands)
}

// helpersIn are the IDs of the helpers of a task as it is answered.
func helpersIn(body map[string]any) []any {
	out := []any{}
	for _, h := range jsonObjects(body["helpers"]) {
		out = append(out, h["id"])
	}
	return out
}

func TestTaskHelpers_TheAPIWritesThemAndSaysWhatTheyCannotRead(t *testing.T) {
	h, _, kept := newReferenceHTTP(t)
	status, _, made := h.do("ada", http.MethodPost, orgTasks, draftOf(map[string]any{
		"links": []string{pageLink(kept)}, "helpers": []string{h.user("bob")},
	}))
	require.Equal(t, http.StatusCreated, status, made)
	assert.Equal(t, []any{h.user("bob")}, helpersIn(made))
	unshared := jsonObjects(made["unshared"])
	require.Len(t, unshared, 1, "%v", made)
	helper, _ := unshared[0]["helper"].(map[string]any)
	assert.Equal(t, h.user("bob"), helper["id"])

	path := orgTasks + "/" + made["id"].(string) + "/helpers"
	status, _, body := h.do("ada", http.MethodPut, path, map[string]any{"version": made["version"]})
	assert.Equal(t, http.StatusBadRequest, status, "a list left out takes nobody off: %v", body)
	status, _, off := h.do("ada", http.MethodPut, path, map[string]any{"version": made["version"], "helpers": []string{}})
	require.Equal(t, http.StatusOK, status, off)
	assert.Empty(t, helpersIn(off))
	status, _, on := h.do("ada", http.MethodPut, path,
		map[string]any{"version": off["version"], "helpers": []string{h.user("bob")}})
	require.Equal(t, http.StatusOK, status, on)
	assert.Equal(t, []any{h.user("bob")}, helpersIn(on))
	assert.Len(t, jsonObjects(on["unshared"]), 1, "who the write added is asked about")
}

// An empty seat has no one to help, and the bot in a filled one helps.
func TestTaskHelpers_AnEmptySeatHelpsNobody(t *testing.T) {
	w := newSeatRowsHTTP(t)
	w.moveTasks(true)
	status, _, made := w.do("ada", http.MethodPost, orgTasks, draftOf(map[string]any{}))
	require.Equal(t, http.StatusCreated, status, made)
	path := orgTasks + "/" + made["id"].(string) + "/helpers"
	write := map[string]any{"version": made["version"], "helpers": []string{w.address}}
	status, _, body := w.do("ada", http.MethodPut, path, write)
	assert.NotEqual(t, http.StatusOK, status, body)
	status, _, body = w.do("ada", http.MethodPost, orgTasks, draftOf(map[string]any{"helpers": []string{w.address}}))
	assert.NotEqual(t, http.StatusCreated, status, body)

	bot := w.seats("ada")
	status, _, body = w.do("ada", http.MethodPut, path, write)
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, []any{bot.String()}, helpersIn(body))
}

func TestTaskHelpers_OneTakenOffBeforeTheyAreStartedIsNotStarted(t *testing.T) {
	w := newHelperWorld(t, "helpunjoin")
	made := w.bobs()
	added := w.with(made, w.helper.String())
	// Still a reader of it, so that the row of joining can be read.
	read, err := w.tasks.SetReaders(w.by(w.ada), w.org, w.ada, made.ID, []string{w.helper.String()}, added.Version)
	require.NoError(t, err)
	w.with(read)
	_, ok := w.of(w.helper).poll("")
	assert.False(t, ok)

	// The same on another task starts it, so the silence above is the
	// taking off.
	w.with(w.bobs(), w.helper.String())
	w.turned(w.helper)
}
