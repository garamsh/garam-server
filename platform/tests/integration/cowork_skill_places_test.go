package integration_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam/lib/grn"
)

// naming is a target of bots the caller reads.
func naming(bots ...string) *skill.TargetChange {
	readable := map[string]bool{}
	for _, b := range bots {
		readable[b] = true
	}
	return &skill.TargetChange{Bots: bots, Readable: readable}
}

// declareIn declares the bots ids in organization and answers their GRNs.
func declareIn(t *testing.T, p *pgxpool.Pool, organization string, ids ...string) []string {
	t.Helper()
	instance := instancesOf(t, p, connectorIn(t, p, organization), 1)[0]
	out := make([]string, len(ids))
	for i, id := range ids {
		execSQL(t, p, `INSERT INTO bot_declaration_ids (id) VALUES ($1)`, id)
		execSQL(t, p, `INSERT INTO bot_declarations (id, instance_grn, generation, kind, namespace, name, object, last_seq, tombstoned, created_at, updated_at)
			VALUES ($1, $2, 1, 'Bot', 'team', $1, '{}'::jsonb, 1, false, now(), now())`, id, instance.String())
		out[i] = bot.BotGRN(organization, id).String()
	}
	return out
}

func TestOrgSkills_ABotIsNamedByItself(t *testing.T) {
	h := newCoworkHTTP(t)
	bots := declareIn(t, h.db, h.acme.Identifier, "helper", "scribe")
	theirs := declareIn(t, h.db, "other", "spy")[0]
	eng := h.team("eng")
	id, at := h.written("Refunds", "Ask first.\n")
	held := func() []string {
		var got []string
		require.NoError(t, h.db.QueryRow(context.Background(), `SELECT bots FROM org_skills WHERE page_id = $1`, id).Scan(&got))
		return got
	}

	for name, named := range map[string]string{
		"another organization's": theirs,
		"under this one's name":  bot.BotGRN(h.acme.Identifier, "spy").String(),
		"nobody's":               bot.BotGRN(h.acme.Identifier, "nobody").String(),
		"a team":                 eng,
	} {
		status, out := h.apply("ada", id, at, 0, map[string]any{"bots": []string{bots[0], named}})
		assert.Equal(t, http.StatusBadRequest, status, "%s: %v", name, out)
	}

	status, out := h.apply("ada", id, at, 0, map[string]any{"bots": []string{bots[1], bots[0], bots[0]}, "teams": []string{eng}})
	require.Equal(t, http.StatusCreated, status, out)
	assert.ElementsMatch(t, bots, held())

	h.decisions.forbidOn(grn.New(grn.RootOwner, "user", "ada"), org.ActionBotRead, mustGRN(t, bots[1]))
	_, got := h.got("ada", id)
	assert.Equal(t, map[string]any{"teams": []any{eng}, "bots": []any{bots[0]}, "others": true}, got["target"])
	status, out = h.change("ada", id, map[string]any{"seen": 1, "target": map[string]any{"bots": []string{bots[1]}}})
	assert.Equal(t, http.StatusBadRequest, status, "a bot they do not read is not named: %v", out)
	status, out = h.change("ada", id, map[string]any{"seen": 1, "target": map[string]any{"teams": []string{}, "bots": []string{}, "others": false}})
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, []string{bots[1]}, held(), "what they do not read stays")
}

func TestOrgSkills_MayNameNoPlaceAtAll(t *testing.T) {
	h := newCoworkHTTP(t)
	id, at := h.written("Refunds", "Ask first.\n")

	status, out := h.apply("ada", id, at, 0, map[string]any{"teams": []string{}, "bots": []string{}})

	require.Equal(t, http.StatusCreated, status, out)
	assert.Equal(t, true, out["on"])
	assert.Equal(t, map[string]any{"teams": []any{}, "bots": []any{}}, out["target"])
}

// Teams and bots are counted together.
func TestOrgSkills_NamesAtMostSoManyPlaces(t *testing.T) {
	h := newCoworkHTTP(t)
	ids := make([]string, skill.MaxPlaces)
	for i := range ids {
		ids[i] = "b" + strconv.Itoa(i)
	}
	bots := declareIn(t, h.db, h.acme.Identifier, ids...)
	eng := h.team("eng")
	id, at := h.written("Refunds", "Ask first.\n")

	status, out := h.apply("ada", id, at, 0, map[string]any{"teams": []string{eng}, "bots": bots})
	assert.Equal(t, http.StatusBadRequest, status, out)
	status, out = h.apply("ada", id, at, 0, map[string]any{"teams": []string{eng}, "bots": bots[1:]})
	assert.Equal(t, http.StatusCreated, status, out)
}

// A bot named by itself is given the skill, one in a seat only what its
// owner accepted, and a name goes with the bot and is not put back.
func TestOrgSkills_ANameGoesWithTheBot(t *testing.T) {
	ctx := context.Background()
	w := newSkillSeat(t, "skname")
	declared := declareIn(t, w.pool, w.org.Identifier, "kept", "tombstoned", "deleted", "unnamed")
	id := w.written()
	named := append([]string{w.bot.String()}, declared[:3]...)
	apply := func(bots []string) {
		t.Helper()
		require.NoError(t, w.skills.ApplySkill(ctx, w.org, skill.Application{
			ID: id, By: w.admin.String(), PageVersion: w.entry(id).Page.Version,
			Target: naming(bots...),
		}))
	}
	apply(nil)
	require.NoError(t, w.change(id, skill.Change{Target: naming(named...)}))
	held := func() []string { return w.entry(id).Target.Bots }

	given := w.offered(mustGRN(t, declared[0]))[id]
	assert.Equal(t, 1, given.Given)
	assert.True(t, given.Named)
	assert.NotContains(t, w.offered(mustGRN(t, declared[3])), id, "a bot the skill does not name")
	seated := w.offered(w.bot)[id]
	assert.Zero(t, seated.Given, "a seat's bot waits for its owner")
	assert.True(t, seated.Waits())
	require.NoError(t, w.accept(id, 1))
	assert.Equal(t, 1, w.offered(w.bot)[id].Given)

	execSQL(t, w.pool, `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = 'tombstoned'`)
	execSQL(t, w.pool, `DELETE FROM bot_declarations WHERE id = 'deleted'`)
	require.NoError(t, w.seats.Remove(ctx, w.org, w.address, w.admin, w.bot))
	assert.Equal(t, declared[:1], held())
	execSQL(t, w.pool, `UPDATE bot_declarations SET tombstoned = false, object = '{}'::jsonb WHERE id = 'tombstoned'`)
	assert.Equal(t, declared[:1], held(), "declared again, it is given nothing it was given")

	var was, now []string
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT ARRAY(SELECT jsonb_array_elements_text(before->'bots')),
		ARRAY(SELECT jsonb_array_elements_text(after->'bots')) FROM org_changes
		WHERE org_grn = $1 AND event = 'skill_changed'`, w.org.String()).Scan(&was, &now))
	assert.Empty(t, was)
	assert.ElementsMatch(t, named, now)
}

// A seat deleted with a bot in it takes the bot's name with it.
func TestOrgSkills_ADeletedSeatTakesItsBotsName(t *testing.T) {
	ctx := context.Background()
	w := newSkillSeat(t, "skseatgone")
	id := w.written()
	require.NoError(t, w.skills.ApplySkill(ctx, w.org, skill.Application{
		ID: id, By: w.admin.String(), PageVersion: w.entry(id).Page.Version,
		Target: naming(w.bot.String()),
	}))
	var version int
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT version FROM bot_seats WHERE grn = $1`, w.address.String()).Scan(&version))

	require.NoError(t, w.seats.Delete(ctx, w.org, w.address, w.admin, version, w.bot))

	assert.Empty(t, w.entry(id).Target.Bots)
}

// A bot that is on its way out is not named behind the back of what takes
// its names away: naming it waits, and is then refused.
func TestOrgSkills_ABotLeavingIsNotNamedMeanwhile(t *testing.T) {
	ctx := context.Background()
	w := newSkillSeat(t, "skleave")
	declared := declareIn(t, w.pool, w.org.Identifier, "leaving")[0]
	for name, c := range map[string]struct{ bot, leave string }{
		"a declaration deleted": {declared, `DELETE FROM bot_declarations WHERE id = grn_id($1)`},
		"a seat emptied": {w.bot.String(), `UPDATE bot_seats SET state = 'open', bot_grn = NULL, accepted_version = NULL, filled_at = NULL,
			declined_version = NULL, pc_id = NULL, pc_name = NULL WHERE bot_grn = $1`},
	} {
		id := w.written()
		w.apply(id)
		tx, err := w.pool.Begin(ctx)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
		_, err = tx.Exec(ctx, c.leave, c.bot)
		require.NoError(t, err, name)
		named := make(chan error, 1)
		change := skill.Change{Target: naming(c.bot)}
		go func() { named <- w.change(id, change) }()

		select {
		case err := <-named:
			t.Fatalf("%s: named while it left: %v", name, err)
		case <-time.After(500 * time.Millisecond):
		}
		require.NoError(t, tx.Commit(ctx), name)

		assert.ErrorIs(t, <-named, skill.ErrTarget, name)
		assert.Empty(t, w.entry(id).Target.Bots, name)
	}
}
