package integration_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/staffaccess"
	"github.com/garamsh/garam/lib/grn"
)

// join has a team or a project take member in.
func (w *staffReadWorld) join(t *testing.T, of, member grn.GRN) {
	t.Helper()
	table, column := "group_members", "group_grn"
	if of == w.project {
		table, column = "project_members", "project_grn"
	}
	execSQL(t, w.pool, `INSERT INTO `+table+` (`+column+`, member_grn) VALUES ($1, $2)`, of.String(), member.String())
}

// didOf writes a run of bot that began ago ago, and a change and a call
// it made in it, for ada.
func (w *staffReadWorld) didOf(t *testing.T, bot grn.GRN, ago time.Duration) (run string) {
	t.Helper()
	require.NoError(t, w.pool.QueryRow(t.Context(), `INSERT INTO bot_runs (org_grn, bot_grn, kind, begun_at, ended_at, ended)
		VALUES ($1, $2, 'automation', now() - $3::interval, now(), 'done') RETURNING id`, w.org.String(), bot.String(), ago).Scan(&run))
	execSQL(t, w.pool, `INSERT INTO bot_run_askers (run_id, who_grn) VALUES ($1, $2)`, run, w.owner.String())
	execSQL(t, w.pool, `INSERT INTO connection_calls (id, org_grn, bot_grn, connection, provider, connection_number, tool, run_id, request_id, askers, was_asked, state, digest, asked_at)
		VALUES ($1, $2, $3, 'notes', 'notion', 1, 'search', $4, $5, $6, false, 'done', 'x', now() - $7::interval)`,
		uuid.NewString(), w.org.String(), bot.String(), run, uuid.NewString(), []string{w.owner.String()}, ago)
	execSQL(t, w.pool, `INSERT INTO org_changes (org_grn, at, event, kind, item, actor_kind, actor_grn, asked_by, after)
		VALUES ($1, now() - $2::interval, 'group_created', 'teams', 'board', 'bot', $3, $4, '{"name": "The secret board"}')`,
		w.org.String(), ago, bot.String(), []string{w.owner.String()})
	return run
}

type staffBotRead struct {
	Settings   map[string]json.RawMessage
	Unreadable int
}

type staffRecordsRead struct {
	Records []struct {
		Event, Item, Connection, Tool, State string
		Askers                               []string
		After                                map[string]any
	}
	Next string
}

// What a grant opens of the bots that stand in a team: what they are set
// to, when they ran and what they did.
func TestStaffRead_ABotIsReadWhereItStandsInWhatIsOpen(t *testing.T) {
	w := newStaffReadWorld(t, "staffbots")
	instance := instancesOf(t, w.pool, installConnector(t, w.registrationWorld), 1)[0]
	cluster := declareClusterBot(t, w.registrationWorld, instance, "helper")
	elsewhere := declareClusterBot(t, w.registrationWorld, instance, "other")
	w.join(t, w.team, cluster)
	w.join(t, w.project, elsewhere)
	first, last := w.didOf(t, cluster, 2*time.Hour), w.didOf(t, cluster, time.Hour)
	w.didOf(t, elsewhere, time.Minute)
	// Who talks with it is between them: one that goes on is only there.
	var talking string
	require.NoError(t, w.pool.QueryRow(t.Context(), `INSERT INTO bot_runs (org_grn, bot_grn, kind) VALUES ($1, $2, 'chat') RETURNING id`, w.org.String(), cluster.String()).Scan(&talking))
	execSQL(t, w.pool, `INSERT INTO bot_runs (org_grn, bot_grn, kind, ended_at, ended) VALUES ($1, $2, 'chat', now(), 'done')`, w.org.String(), cluster.String())
	execSQL(t, w.pool, `INSERT INTO bot_run_askers (run_id, who_grn) SELECT id, $1 FROM bot_runs WHERE kind = 'chat'`, w.owner.String())
	// What another bot did at its asking is the other's.
	execSQL(t, w.pool, `UPDATE org_changes SET asked_by = $2 WHERE actor_grn = $1`, elsewhere.String(), []string{cluster.String()})
	w.allowed(t, staffaccess.Scope{Thing: w.team, Opens: staffaccess.Bots}, staffaccess.Scope{Thing: w.project, Opens: staffaccess.Documents})

	var list struct {
		Bots []struct{ ID, Name string }
		Next string
	}
	w.read(t, "/groups/support/bots", &list)
	require.Len(t, list.Bots, 1)
	assert.Equal(t, cluster.String(), list.Bots[0].ID)
	assert.Empty(t, list.Next)

	var bot staffBotRead
	w.read(t, "/bots/"+cluster.Identifier, &bot)
	assert.Zero(t, bot.Unreadable)
	said, err := json.Marshal(bot.Settings)
	require.NoError(t, err)
	assert.Contains(t, string(said), `"id":"helper"`)
	assert.NotContains(t, string(said), `"other"`, "another bot is not in it")

	var runs struct {
		Runs []struct {
			ID, Kind, State string
			EndedAt         *time.Time
			Askers          []string
		}
		Next *string
	}
	w.read(t, "/bots/"+cluster.Identifier+"/runs", &runs)
	require.Len(t, runs.Runs, 3)
	assert.Equal(t, []string{talking, last, first}, []string{runs.Runs[0].ID, runs.Runs[1].ID, runs.Runs[2].ID}, "the latest first")
	assert.Equal(t, "running", runs.Runs[0].State)
	assert.Nil(t, runs.Runs[0].EndedAt)
	assert.Empty(t, runs.Runs[0].Askers)
	assert.Equal(t, "done", runs.Runs[1].State)
	assert.NotNil(t, runs.Runs[1].EndedAt)
	assert.Equal(t, []string{w.owner.String()}, runs.Runs[1].Askers)
	assert.Nil(t, runs.Next)

	var did staffRecordsRead
	w.read(t, "/bots/"+cluster.Identifier+"/records", &did)
	require.Len(t, did.Records, 4)
	for i, r := range did.Records {
		assert.Equal(t, []string{w.owner.String()}, r.Askers, i)
		if r.Event == "connection.call" {
			assert.Equal(t, []string{"notes", "search", "done"}, []string{r.Connection, r.Tool, r.State})
			continue
		}
		assert.Equal(t, []string{"group_created", "board"}, []string{r.Event, r.Item})
		assert.NotContains(t, r.After, "name")
	}
	assert.Empty(t, did.Next)

	id := cluster.String()
	assert.Equal(t, []string{
		"Gina bots " + w.team.String() + " 1", "Gina bot " + id, "Gina runs " + id + " 3", "Gina records " + id + " 4",
	}, w.lines(t))

	for _, path := range []string{"", "/runs", "/records"} {
		w.refused(t, "gina", "/bots/"+elsewhere.Identifier+path, "a bot of a project whose documents alone are open")
		w.refused(t, "gina", "/bots/nobody"+path, "a bot there is not")
	}
	w.refused(t, "gina", "/projects/launch/bots", "a project whose documents alone are open")
	execSQL(t, w.pool, `DELETE FROM group_members WHERE member_grn = $1`, id)
	w.refused(t, "gina", "/bots/"+cluster.Identifier, "a bot that left")
	assert.Len(t, w.lines(t), 4, "no refusal is a line")
}

// A person's own bot stands in a team only beside its owner.
func TestStaffRead_ARegisteredBotStandsWhereItsOwnerDoes(t *testing.T) {
	w := newStaffReadWorld(t, "staffowned")
	mine := grn.GRN{Organization: w.org.Identifier, Service: "iam", ServiceType: "bot", Identifier: "mine"}
	execSQL(t, w.pool, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version)
		VALUES ($1, $2, $3, 'Mine', 'active', 'on_this_pc', 'Reads.', 1)`, mine.String(), w.org.String(), w.sender.String())
	w.join(t, w.project, mine)
	w.allowed(t, staffaccess.Scope{Thing: w.project, Opens: staffaccess.Bots})
	listed := func() []struct{ ID, Name string } {
		var list struct{ Bots []struct{ ID, Name string } }
		w.read(t, "/projects/launch/bots", &list)
		return list.Bots
	}
	w.refused(t, "gina", "/bots/mine", "its owner is not in the project")
	assert.Empty(t, listed())

	w.join(t, w.project, w.sender)
	assert.Equal(t, []struct{ ID, Name string }{{mine.String(), "Mine"}}, listed())
	var bot staffBotRead
	w.read(t, "/bots/mine", &bot)
	assert.Contains(t, string(bot.Settings["registered-bots"]), mine.String())

	execSQL(t, w.pool, `UPDATE org_members SET suspended_at = now() WHERE org_grn = $1 AND user_grn = $2`, w.org.String(), w.sender.String())
	w.refused(t, "gina", "/bots/mine", "a bot of a suspended member")
	assert.Empty(t, listed())
	execSQL(t, w.pool, `UPDATE org_members SET suspended_at = NULL WHERE org_grn = $1 AND user_grn = $2`, w.org.String(), w.sender.String())
	assert.Len(t, listed(), 1)

	execSQL(t, w.pool, `UPDATE registered_bots SET state = 'ended', ended_at = now() WHERE grn = $1`, mine.String())
	execSQL(t, w.pool, `INSERT INTO project_members (project_grn, member_grn) VALUES ($1, $2) ON CONFLICT DO NOTHING`, w.project.String(), mine.String())
	w.refused(t, "gina", "/bots/mine", "a bot that was removed")
	assert.Empty(t, listed())
}

// What a bot did goes on over what is not its own, page by page.
func TestStaffRead_ABotsRecordsAndRunsGoOn(t *testing.T) {
	w := newStaffReadWorld(t, "staffbotpages")
	instance := instancesOf(t, w.pool, installConnector(t, w.registrationWorld), 1)[0]
	bot, other := declareClusterBot(t, w.registrationWorld, instance, "helper"), declareClusterBot(t, w.registrationWorld, instance, "other")
	w.join(t, w.team, bot)
	w.allowed(t, staffaccess.Scope{Thing: w.team, Opens: staffaccess.Bots})
	execSQL(t, w.pool, `INSERT INTO org_changes (org_grn, at, event, kind, item, actor_kind, actor_grn, asked_by)
		SELECT $1, now() - i * interval '1 minute', 'group_created', 'teams', 'g' || i, 'bot', CASE i % 2 WHEN 0 THEN $2 ELSE $3 END, ARRAY[$2]
		FROM generate_series(1, 250) i`, w.org.String(), bot.String(), other.String())
	execSQL(t, w.pool, `INSERT INTO bot_runs (org_grn, bot_grn, kind, begun_at) SELECT $1, $2, 'chat', now() - (i % 3) * interval '1 minute' FROM generate_series(1, 205) i`,
		w.org.String(), bot.String())

	seen := map[string]bool{}
	for next, pages := "?", 1; next != ""; pages++ {
		var did staffRecordsRead
		w.read(t, "/bots/"+bot.Identifier+"/records"+next, &did)
		for _, r := range did.Records {
			assert.False(t, seen[r.Item], r.Item)
			seen[r.Item] = true
		}
		if next = did.Next; next != "" {
			next = "?after=" + next
		}
		require.LessOrEqual(t, pages, 3)
	}
	assert.Len(t, seen, 125)
	runs := map[string]bool{}
	for next, pages := "?", 1; next != ""; pages++ {
		var page struct {
			Runs []struct{ ID string }
			Next string
		}
		w.read(t, "/bots/"+bot.Identifier+"/runs"+next, &page)
		for _, r := range page.Runs {
			runs[r.ID] = true
		}
		if next = page.Next; next != "" {
			next = "?after=" + next
		}
		require.LessOrEqual(t, pages, 3)
	}
	assert.Len(t, runs, 205)

	for _, path := range []string{"/records?after=x", "/runs?after=x"} {
		res, _, err := w.ask(t, "gina", "/bots/"+bot.Identifier+path)
		require.NoError(t, err)
		assert.Equal(t, 400, res.StatusCode, path)
	}
}
