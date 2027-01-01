package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrecord"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// taskErrandHTTP is acme with its tasks moved, where bob has two bots of
// his own.
type taskErrandHTTP struct {
	*coworkHTTP
	ada, bob     grn.GRN
	bots         botrecord.Store
	scout, quill string
}

func newTaskErrandHTTP(t *testing.T) taskErrandHTTP {
	h := taskErrandHTTP{coworkHTTP: newCoworkHTTP(t)}
	h.moveTasks(true)
	// An errand's row outlives the organization of a run before.
	execSQL(t, h.db, `DELETE FROM task_errands`)
	h.ada = grn.New(grn.RootOwner, user.ServiceType, "ada")
	h.bob = grn.New(grn.RootOwner, user.ServiceType, "bob")
	h.bots = botrecordpg.New(h.db)
	h.scout = declarePersonal(t, h.bots, h.bob, "Scout").GRN.String()
	h.quill = declarePersonal(t, h.bots, h.bob, "Quill").GRN.String()
	return h
}

func (h taskErrandHTTP) got(who, task string) map[string]any {
	h.t.Helper()
	status, _, body := h.do(who, http.MethodGet, orgTasks+"/"+task, nil)
	require.Equal(h.t, http.StatusOK, status, body)
	return body
}

// draft is a press of bot on the task as bob sees it.
func (h taskErrandHTTP) draft(task, bot string) map[string]any {
	h.t.Helper()
	return map[string]any{
		"id": uuid.NewString(), "bot": bot, "over": h.got("bob", task)["last"].(map[string]any)["id"],
	}
}

func (h taskErrandHTTP) give(who, task string, draft map[string]any) (int, map[string]any) {
	h.t.Helper()
	status, _, body := h.do(who, http.MethodPut, orgTasks+"/"+task+"/errand", draft)
	return status, body
}

func (h taskErrandHTTP) takeBack(who, task string) (int, map[string]any) {
	h.t.Helper()
	status, _, body := h.do(who, http.MethodDelete, orgTasks+"/"+task+"/errand", nil)
	return status, body
}

// bobs is a new task ada gave bob.
func (h taskErrandHTTP) bobs() string {
	h.t.Helper()
	return h.task("ada", "Count the parcels", "bob")["id"].(string)
}

// ended is why each errand the task had is over, the first first, and
// "" for the live one.
func (h taskErrandHTTP) ended(task string) []string {
	h.t.Helper()
	rows, err := h.db.Query(context.Background(),
		`SELECT coalesce(over_why, '') FROM task_errands WHERE task_id = $1 ORDER BY made_at`, task)
	require.NoError(h.t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var why string
		require.NoError(h.t, rows.Scan(&why))
		out = append(out, why)
	}
	require.NoError(h.t, rows.Err())
	return out
}

func TestTaskErrandHTTP_TheAssigneesBotIsGivenTheTaskAndTakenOffIt(t *testing.T) {
	h := newTaskErrandHTTP(t)
	task := h.bobs()
	assert.Equal(t, "yes", h.got("bob", task)["mayErrand"])
	assert.Equal(t, "not_assignee", h.got("ada", task)["mayErrand"])

	d := h.draft(task, h.scout)
	status, body := h.give("bob", task, d)
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, "doing", body["status"], "the task is begun")
	assert.Equal(t, h.bob.String(), body["assignee"].(map[string]any)["id"])
	e := body["errand"].(map[string]any)
	assert.Equal(t, d["id"], e["id"])
	assert.Equal(t, h.scout, e["bot"].(map[string]any)["id"])
	assert.Equal(t, "Scout", e["bot"].(map[string]any)["name"])
	assert.Equal(t, true, e["bot"].(map[string]any)["bot"])
	assert.Equal(t, "waiting", e["state"])
	assert.Equal(t, float64(0), e["run"])
	assert.NotEmpty(t, e["since"])

	status, body = h.give("bob", task, d)
	require.Equal(t, http.StatusOK, status, "the same press again: %v", body)
	status, body = h.give("bob", task, h.draft(task, h.scout))
	require.Equal(t, http.StatusOK, status, "the bot that has it, picked again: %v", body)
	assert.Equal(t, []string{""}, h.ended(task))

	seen := h.got("ada", task)["errand"].(map[string]any)
	assert.Equal(t, "waiting", seen["state"])
	assert.NotContains(t, seen, "since", "since when is its owner's")
	assert.NotContains(t, seen, "run")
	h.decisions.forbid(h.ada, org.ActionPresenceRead)
	assert.Equal(t, "given", h.got("ada", task)["errand"].(map[string]any)["state"])

	status, body = h.takeBack("ada", task)
	assert.Equal(t, http.StatusForbidden, status, body)
	assert.Equal(t, "task.party", body["reason"])
	status, body = h.takeBack("bob", task)
	require.Equal(t, http.StatusNoContent, status, body)
	assert.NotContains(t, h.got("bob", task), "errand")
	status, body = h.takeBack("bob", task)
	require.Equal(t, http.StatusNoContent, status, "with no errand to end: %v", body)
	assert.Equal(t, []string{"released"}, h.ended(task))

	status, body = h.give("bob", task, d)
	require.Equal(t, http.StatusOK, status, body)
	assert.NotContains(t, body, "errand", "a press that was made starts nothing")
}

func TestTaskErrandHTTP_IsRefusedToWhoeverMayNotHaveIt(t *testing.T) {
	h := newTaskErrandHTTP(t)
	task := h.bobs()
	refused := func(who, task string, d map[string]any, status int, reason string) {
		t.Helper()
		got, body := h.give(who, task, d)
		require.Equal(t, status, got, body)
		if reason != "" {
			assert.Equal(t, reason, body["reason"], body)
		}
	}

	refused("ada", task, h.draft(task, h.scout), http.StatusForbidden, "task.party")
	refused("eve", task, h.draft(task, h.scout), http.StatusForbidden, "")
	adas := h.task("ada", "Mine", "ada")["id"].(string)
	got, body := h.give("bob", adas, map[string]any{"id": uuid.NewString(), "bot": h.scout, "over": uuid.NewString()})
	require.Equal(t, http.StatusNotFound, got, "bob is not in it: %v", body)
	got, body = h.takeBack("bob", adas)
	require.Equal(t, http.StatusNotFound, got, body)

	theirs := declarePersonal(t, h.bots, h.ada, "Hers").GRN.String()
	refused("bob", task, h.draft(task, theirs), http.StatusNotFound, "")

	stale := h.draft(task, h.scout)
	stale["over"] = uuid.NewString()
	refused("bob", task, stale, http.StatusConflict, "task.moved")

	// A planned task is begun by the press, which reads over too; one that
	// is under way says it the same.
	begun := h.bobs()
	h.move("bob", map[string]any{"id": begun}, "take")
	stale = h.draft(begun, h.scout)
	stale["over"] = uuid.NewString()
	refused("bob", begun, stale, http.StatusConflict, "task.moved")
	assert.Empty(t, h.ended(begun))

	execSQL(t, h.db, `UPDATE personal_bots SET switched_off_at = now() WHERE grn = $1`, h.scout)
	refused("bob", task, h.draft(task, h.scout), http.StatusConflict, "task.errand_bot_off")
	execSQL(t, h.db, `UPDATE personal_bots SET switched_off_at = NULL WHERE grn = $1`, h.scout)

	execSQL(t, h.db, `UPDATE orgs SET errands = false WHERE grn = $1`, h.acme.String())
	assert.Equal(t, "off", h.got("bob", task)["mayErrand"])
	refused("bob", task, h.draft(task, h.scout), http.StatusForbidden, "task.errand_off")
	execSQL(t, h.db, `UPDATE orgs SET errands = true WHERE grn = $1`, h.acme.String())

	h.decisions.forbid(h.bob, org.ActionTaskErrand)
	assert.Equal(t, "forbidden", h.got("bob", task)["mayErrand"])
	refused("bob", task, h.draft(task, h.scout), http.StatusForbidden, "task.errand_forbidden")
	assert.Empty(t, h.ended(task), "no refused press leaves an errand")
}

// A session alone gives a task: no credential a bot presents does, its
// owner's own bot's included.
func TestTaskErrandHTTP_ABotsCredentialGivesNothing(t *testing.T) {
	h := newTaskErrandHTTP(t)
	task := h.bobs()
	bot := h.credentialedBot()
	status, body := h.give(bot.Identifier, task, h.draft(task, h.scout))
	assert.Equal(t, http.StatusUnauthorized, status, body)
	status, body = h.takeBack(bot.Identifier, task)
	assert.Equal(t, http.StatusUnauthorized, status, body)
}

func TestTaskErrandHTTP_AnotherBotTakesItOverOnlyByNamingTheLiveOne(t *testing.T) {
	h := newTaskErrandHTTP(t)
	task := h.bobs()
	first := h.draft(task, h.scout)
	status, body := h.give("bob", task, first)
	require.Equal(t, http.StatusOK, status, body)

	for _, replaces := range []any{nil, uuid.NewString()} {
		d := h.draft(task, h.quill)
		if replaces != nil {
			d["replaces"] = replaces
		}
		status, body = h.give("bob", task, d)
		require.Equal(t, http.StatusConflict, status, body)
		assert.Equal(t, "task.errand_live", body["reason"])
	}
	d := h.draft(task, h.quill)
	d["replaces"] = first["id"]
	status, body = h.give("bob", task, d)
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, h.quill, body["errand"].(map[string]any)["bot"].(map[string]any)["id"])
	assert.Equal(t, []string{"replaced", ""}, h.ended(task))
}

func TestTaskErrandHTTP_ATaskThatGoesOnEndsItsErrand(t *testing.T) {
	h := newTaskErrandHTTP(t)
	for move, why := range map[string]string{"finish": "done", "return": "returned", "assign": "reassigned"} {
		task := h.bobs()
		status, body := h.give("bob", task, h.draft(task, h.scout))
		require.Equal(t, http.StatusOK, status, body)
		step := map[string]any{"move": move, "over": body["last"].(map[string]any)["id"]}
		switch move {
		case "return":
			step["note"] = "Not mine."
		case "assign":
			step["to"] = h.ada.String()
		}
		status, _, body = h.do("bob", http.MethodPost, orgTasks+"/"+task+"/moves", step)
		require.Less(t, status, http.StatusMultipleChoices, "%s: %v", move, body)
		assert.Equal(t, []string{why}, h.ended(task), move)
		assert.NotContains(t, h.got("ada", task), "errand", move)
		if move == "finish" {
			got, body := h.give("bob", task, h.draft(task, h.scout))
			assert.Equal(t, http.StatusBadRequest, got, "a done task takes none: %v", body)
		}
	}

	// A step that leaves the task with its assignee ends nothing.
	task := h.bobs()
	status, body := h.give("bob", task, h.draft(task, h.scout))
	require.Equal(t, http.StatusOK, status, body)
	status, _, body = h.do("bob", http.MethodPost, orgTasks+"/"+task+"/moves",
		map[string]any{"move": "progress", "note": "Half.", "over": body["last"].(map[string]any)["id"]})
	require.Less(t, status, http.StatusMultipleChoices, body)
	assert.Equal(t, []string{""}, h.ended(task))
}

// What the task's errand waits on its owner for, the lists and the
// counts say.
func TestTaskErrandHTTP_ABotThatStoppedMakesItTheOwnersTurn(t *testing.T) {
	h := newTaskErrandHTTP(t)
	task := h.bobs()
	status, body := h.give("bob", task, h.draft(task, h.scout))
	require.Equal(t, http.StatusOK, status, body)
	stands := func(stage string, yours, doing int) {
		t.Helper()
		assert.Equal(t, stage, h.got("bob", task)["stage"])
		status, _, list := h.do("bob", http.MethodGet, "/v1/me/tasks", nil)
		require.Equal(t, http.StatusOK, status, list)
		counts := list["counts"].(map[string]any)
		assert.Equal(t, float64(yours), counts["yours"], list)
		assert.Equal(t, float64(doing), counts["doing"], list)
	}
	stands("doing", 0, 1)

	// Nobody took it for the seven days an errand waits.
	execSQL(t, h.db, `UPDATE task_errands SET since = now() - interval '7 days 1 minute' WHERE task_id = $1`, task)
	assert.Equal(t, "stopped", h.got("bob", task)["errand"].(map[string]any)["state"])
	stands("yours", 1, 0)
}

func TestTaskErrandHTTP_APersonsBotsHoldFiftyTasks(t *testing.T) {
	h := newTaskErrandHTTP(t)
	task := h.bobs()
	execSQL(t, h.db, `INSERT INTO task_errands (owner_grn, id, org_grn, task_id, bot_grn, bot_name)
		SELECT $1, gen_random_uuid(), $2, gen_random_uuid(), $3, 'Scout' FROM generate_series(1, 49)`,
		h.bob.String(), h.acme.String(), h.scout)
	status, body := h.give("bob", task, h.draft(task, h.scout))
	require.Equal(t, http.StatusOK, status, "the fiftieth: %v", body)
	next := h.bobs()
	status, body = h.give("bob", next, h.draft(next, h.scout))
	require.Equal(t, http.StatusConflict, status, body)
	assert.Empty(t, h.ended(next))
}

// An organization that turned errands off still lets one be taken back.
func TestTaskErrandHTTP_IsTakenBackWhereErrandsAreOff(t *testing.T) {
	h := newTaskErrandHTTP(t)
	task := h.bobs()
	status, body := h.give("bob", task, h.draft(task, h.scout))
	require.Equal(t, http.StatusOK, status, body)
	execSQL(t, h.db, `UPDATE orgs SET errands = false WHERE grn = $1`, h.acme.String())
	status, body = h.takeBack("bob", task)
	require.Equal(t, http.StatusNoContent, status, body)
}

func TestTaskErrandHTTP_IsShutUntilTheOrganizationsTasksAreMoved(t *testing.T) {
	h := newTaskErrandHTTP(t)
	execSQL(t, h.db, `DELETE FROM task_moving WHERE org_grn = $1`, h.acme.String())
	draft := map[string]any{"id": uuid.NewString(), "bot": h.scout, "over": uuid.NewString()}
	task := uuid.NewString()
	status, body := h.give("bob", task, draft)
	assert.Equal(t, http.StatusNotFound, status, body)
	h.moveTasks(false)
	status, body = h.give("bob", task, draft)
	assert.Equal(t, http.StatusServiceUnavailable, status, body)
	status, body = h.takeBack("bob", task)
	assert.Equal(t, http.StatusServiceUnavailable, status, body)
}

// The press is a write of the task: who may write none gives none.
func TestTaskErrandHTTP_TakesTheRightToWriteTasks(t *testing.T) {
	h := newTaskErrandHTTP(t)
	task := h.bobs()
	d := h.draft(task, h.scout)
	h.decisions.forbid(h.bob, org.ActionTaskWrite)
	status, body := h.give("bob", task, d)
	require.Equal(t, http.StatusForbidden, status, body)
	assert.Empty(t, h.ended(task))
	assert.Equal(t, "forbidden", h.got("bob", task)["mayErrand"])
}
