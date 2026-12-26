package integration_test

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/seat"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam/lib/grn"
)

// skillSeat is an organization with a bot in a seat, which its member
// owns, and the store of its skills.
type skillSeat struct {
	seatWorld
	t       *testing.T
	skills  *documentpg.Store
	address grn.GRN
	bot     grn.GRN
}

func newSkillSeat(t *testing.T, name string) *skillSeat {
	t.Helper()
	w := &skillSeat{seatWorld: newSeatWorld(t, name), t: t}
	w.skills = documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	s := w.make(t)
	w.address = s.GRN
	w.bot = w.fill(t, w.ask(t, s, w.owner), w.owner).Bot
	return w
}

// written makes a skill whose page has a body, applied to nothing.
func (w *skillSeat) written() string {
	w.t.Helper()
	ctx := context.Background()
	made, err := w.skills.CreateSkill(ctx, w.org, w.admin.String(), "Refunds")
	require.NoError(w.t, err)
	_, err = w.skills.ChangeNode(ctx, w.org, w.admin.String(), made.ID, document.NodeChange{Body: text("Ask first.\n"), Version: 1})
	require.NoError(w.t, err)
	return made.ID
}

func (w *skillSeat) entry(id string) skill.Entry {
	w.t.Helper()
	entries, err := w.skills.ReadSkills(context.Background(), w.org, id)
	require.NoError(w.t, err)
	require.Len(w.t, entries, 1)
	return entries[0]
}

func (w *skillSeat) inUse(id string) int {
	w.t.Helper()
	if v := w.entry(id).Current; v != nil {
		return v.Number
	}
	return 0
}

// apply applies the page as it is, to every bot the first time.
func (w *skillSeat) apply(id string) {
	w.t.Helper()
	a := skill.Application{ID: id, By: w.admin.String(), PageVersion: w.entry(id).Page.Version, Seen: w.inUse(id)}
	if a.Seen == 0 {
		a.Target = &skill.TargetChange{All: true}
	}
	require.NoError(w.t, w.skills.ApplySkill(context.Background(), w.org, a))
}

func (w *skillSeat) change(id string, c skill.Change) error {
	w.t.Helper()
	seen := w.inUse(id)
	c.ID, c.By = id, w.admin.String()
	if c.Seen == nil {
		c.Seen = &seen
	}
	return w.skills.ChangeSkill(context.Background(), w.org, c)
}

func (w *skillSeat) revert(id string, to int) {
	w.t.Helper()
	require.NoError(w.t, w.change(id, skill.Change{Version: &to}))
}

func (w *skillSeat) accept(id string, version int) error {
	return w.skills.AcceptSkills(context.Background(), w.org, w.bot, w.owner, []skill.Accepted{{ID: id, Version: version}})
}

// offered answers what bot is offered, by skill.
func (w *skillSeat) offered(bot grn.GRN) map[string]skill.Offer {
	w.t.Helper()
	offers, err := w.skills.Offers(context.Background(), w.org, bot)
	require.NoError(w.t, err)
	out := map[string]skill.Offer{}
	for _, o := range offers {
		out[o.ID] = o
	}
	return out
}

func (w *skillSeat) accepted() int {
	w.t.Helper()
	return countRows(w.t, w.pool, `SELECT count(*) FROM org_skill_acceptances`)
}

// The bot in a seat is given the newest version its owner accepted that
// is not newer than the one in use (ADR-0429 decision 8).
func TestOrgSkills_ASeatsBotIsGivenWhatItsOwnerAccepted(t *testing.T) {
	w := newSkillSeat(t, "skseat")
	type step func(id string)
	apply := func(n int) step {
		return func(id string) {
			for range n {
				w.apply(id)
			}
		}
	}
	accept := func(id string) { require.NoError(t, w.accept(id, w.inUse(id))) }
	revert := func(id string) { w.revert(id, 4) }
	off := func(id string) {
		no := false
		require.NoError(t, w.change(id, skill.Change{On: &no}))
	}

	for name, c := range map[string]struct {
		steps []step
		given int
		waits bool
	}{
		"none accepted":                    {[]step{apply(4)}, 0, true},
		"the one in use":                   {[]step{apply(4), accept}, 4, false},
		"a newer one applied":              {[]step{apply(4), accept, apply(1)}, 4, true},
		"a newer one alone, taken back":    {[]step{apply(5), accept, revert}, 0, true},
		"both, taken back":                 {[]step{apply(4), accept, apply(1), accept, revert}, 4, false},
		"an older and a newer, taken back": {[]step{apply(3), accept, apply(2), accept, revert}, 3, true},
		"taken back and applied anew":      {[]step{apply(4), accept, apply(1), accept, revert, apply(1)}, 4, true},
		"the newer alone, and anew":        {[]step{apply(5), accept, revert, apply(1)}, 0, true},
	} {
		id := w.written()
		for _, s := range c.steps {
			s(id)
		}
		o := w.offered(w.bot)[id]
		assert.Equal(t, c.given, o.Given, name)
		assert.Equal(t, c.waits, o.Waits(), name)
	}

	id := w.written()
	apply(4)(id)
	accept(id)
	apply(1)(id)
	accept(id)
	off(id)
	assert.NotContains(t, w.offered(w.bot), id, "switched off, no version is given and none waits")
}

func TestOrgSkills_AnAcceptanceIsOfTheVersionInUseAlone(t *testing.T) {
	ctx := context.Background()
	w := newSkillSeat(t, "skaccept")
	one, other := w.written(), w.written()
	w.apply(one)
	w.apply(one)
	w.apply(other)

	err := w.skills.AcceptSkills(ctx, w.org, w.bot, w.owner, []skill.Accepted{{ID: other, Version: 1}, {ID: one, Version: 1}})
	assert.ErrorIs(t, err, skill.ErrChanged)
	assert.ErrorIs(t, w.skills.AcceptSkills(ctx, w.org, w.bot, w.sender, []skill.Accepted{{ID: one, Version: 2}}), skill.ErrChanged, "not the owner")
	assert.ErrorIs(t, w.accept("nothing", 1), skill.ErrChanged)
	assert.Zero(t, w.accepted(), "nothing is written")

	require.NoError(t, w.accept(one, 2))
	require.NoError(t, w.accept(one, 2), "again is the same")
	assert.Equal(t, 1, w.accepted())

	stale, first := 1, 1
	assert.ErrorIs(t, w.change(one, skill.Change{Seen: &stale, Version: &first}), skill.ErrChanged)
	assert.Equal(t, 1, w.accepted(), "a refused change ends none")
}

// An acceptance that is under way as an earlier version is taken up is
// deleted by it: the taking up waits for the skill and ends what was
// written meanwhile.
func TestOrgSkills_NoNewerAcceptanceOutlivesATakingBack(t *testing.T) {
	ctx := context.Background()
	w := newSkillSeat(t, "skrace")
	id := w.written()
	w.apply(id)
	w.apply(id)
	waiting := func(like string) func() bool {
		return func() bool {
			return countRows(t, w.pool, `SELECT count(*) FROM pg_stat_activity
				WHERE wait_event_type = 'Lock' AND query LIKE '%' || $1 || '%'`, like) > 0
		}
	}
	tx, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	_, err = tx.Exec(ctx, `LOCK TABLE org_skill_acceptances IN EXCLUSIVE MODE`)
	require.NoError(t, err)
	accepted, taken := make(chan error, 1), make(chan error, 1)

	go func() { accepted <- w.accept(id, 2) }()
	require.Eventually(t, waiting("INSERT INTO org_skill_acceptances"), 10*time.Second, 20*time.Millisecond)
	go func() {
		seen, first := 2, 1
		taken <- w.skills.ChangeSkill(ctx, w.org, skill.Change{ID: id, By: w.admin.String(), Seen: &seen, Version: &first})
	}()
	require.Eventually(t, waiting("FROM org_skills"), 10*time.Second, 20*time.Millisecond)
	require.NoError(t, tx.Rollback(ctx))

	require.NoError(t, <-accepted)
	require.NoError(t, <-taken)
	assert.Zero(t, w.accepted())
}

// An acceptance under way as its owner is suspended waits for the
// suspension and writes nothing.
func TestOrgSkills_ASuspensionUnderWayRefusesTheAcceptance(t *testing.T) {
	ctx := context.Background()
	w := newSkillSeat(t, "sksusp")
	id := w.written()
	w.apply(id)
	tx, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	_, err = tx.Exec(ctx, `UPDATE org_members SET suspended_at = now() WHERE org_grn = $1 AND user_grn = $2`,
		w.org.String(), w.owner.String())
	require.NoError(t, err)

	accepted := make(chan error, 1)
	go func() { accepted <- w.accept(id, 1) }()
	require.Eventually(t, func() bool {
		return len(accepted) > 0 || countRows(t, w.pool, `SELECT count(*) FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND query LIKE '%FROM org_members%'`) > 0
	}, 10*time.Second, 20*time.Millisecond)
	require.NoError(t, tx.Commit(ctx))

	assert.ErrorIs(t, <-accepted, seat.ErrMemberSuspended)
	assert.Zero(t, w.accepted())
}

func TestOrgSkills_TheTargetDecidesAndLeavingTheSeatEndsAcceptances(t *testing.T) {
	ctx := context.Background()
	w := newSkillSeat(t, "skteam")
	team := grn.New(w.org.Identifier, org.ServiceTypeGroup, "eng")
	beneath := grn.New(w.org.Identifier, org.ServiceTypeGroup, "web")
	require.NoError(t, w.orgs.CreateGroup(ctx, org.NewGroup(team, "Eng", w.org)))
	require.NoError(t, w.orgs.CreateGroup(ctx, org.NewGroup(beneath, "Web", w.org)))
	_, err := w.orgs.UpdateGroup(ctx, beneath, org.GroupPatch{Parent: &team})
	require.NoError(t, err)
	id := w.written()
	w.apply(id)
	require.NoError(t, w.change(id, skill.Change{Target: &skill.TargetChange{
		Teams: []string{team.String()}, Readable: map[string]bool{team.String(): true},
	}}))

	assert.Empty(t, w.offered(w.bot), "in no team it goes to")
	require.NoError(t, w.orgs.AddGroupMember(ctx, beneath, w.bot))
	assert.Empty(t, w.offered(w.bot), "a team beneath is not the team")
	require.NoError(t, w.orgs.AddGroupMember(ctx, team, w.bot))
	require.NoError(t, w.accept(id, 1))
	assert.Equal(t, 1, w.offered(w.bot)[id].Given)
	require.NoError(t, w.orgs.RemoveGroupMember(ctx, team, w.bot))
	assert.Empty(t, w.offered(w.bot), "out of the team")
	assert.ErrorIs(t, w.accept(id, 1), skill.ErrChanged, "and accepts nothing of it")
	require.NoError(t, w.orgs.AddGroupMember(ctx, team, w.bot))
	assert.Equal(t, 1, w.offered(w.bot)[id].Given)

	require.NoError(t, w.seats.Remove(ctx, w.org, w.address, w.admin, w.bot))
	assert.Empty(t, w.offered(w.bot), "a bot in no seat")
	assert.Zero(t, w.accepted())
}

// A bot declared on a cluster is given the version in use, and nobody
// accepts anything for it.
func TestOrgSkills_ADeclaredBotIsGivenTheVersionInUse(t *testing.T) {
	w := newSkillSeat(t, "skdecl")
	cluster, _ := tokenRecords(t, w.pool, w.org.Identifier)
	declared, gone := declaredBot(t, w.org.Identifier), declaredBot(t, w.org.Identifier)
	placeBot(t, w.pool, cluster, declared, false)
	placeBot(t, w.pool, cluster, gone, true)
	id := w.written()
	w.apply(id)
	w.apply(id)

	o := w.offered(declared)[id]
	assert.Equal(t, 2, o.Given)
	assert.False(t, o.Waits())
	w.revert(id, 1)
	assert.Equal(t, 1, w.offered(declared)[id].Given)

	assert.Empty(t, w.offered(gone), "a deleted declaration")
	assert.Empty(t, w.offered(declaredBot(t, w.org.Identifier)), "a bot garam holds nothing of")
	elsewhere, err := w.skills.Offers(context.Background(), grnOf("org", "skelse"), declared)
	require.NoError(t, err)
	assert.Empty(t, elsewhere)
}

// Going down drops what was accepted, and going up again starts with
// nothing accepted.
func TestMigrationOrgSkillAcceptances_GoesDownAndUp(t *testing.T) {
	w := newSkillSeat(t, "skmig")
	id := w.written()
	w.apply(id)
	require.NoError(t, w.accept(id, 1))
	down, err := os.ReadFile(migrationsDir(t) + "/000231_org_skill_acceptances.down.sql")
	require.NoError(t, err)
	up, err := os.ReadFile(migrationsDir(t) + "/000231_org_skill_acceptances.up.sql")
	require.NoError(t, err)

	execSQL(t, w.pool, string(down))
	execSQL(t, w.pool, string(up))

	assert.Zero(t, w.accepted())
	assert.True(t, w.offered(w.bot)[id].Waits())
}

func TestOrgSkills_TheOwnerOfASeatsBotReadsAndAccepts(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
	seats := seatpg.New(p, keySpace(t, p))
	bob := grn.New(grn.RootOwner, "user", "bob")
	made, err := seats.Create(ctx, h.acme, grn.New(grn.RootOwner, "user", "ada"), seat.Draft{Terms: seatTerms, InstructionsShown: true})
	require.NoError(t, err)
	asked, err := seats.Ask(ctx, h.acme, made.GRN, grn.New(grn.RootOwner, "user", "ada"), bob, made.Last.Number, nil)
	require.NoError(t, err)
	_, err = seats.Accept(ctx, h.acme, bob, asked.Request.ID, acceptance(asked.Last.Number, laptop))
	require.NoError(t, err)
	id, at := h.written("Refunds", "Ask first.\n")
	status, out := h.apply("ada", id, at, 0, skillsAll)
	require.Equal(t, http.StatusCreated, status, out)
	base := "/v1/orgs/acme/seats/" + made.GRN.Identifier + "/skills"
	waiting := func() any {
		status, _, out := h.do("bob", http.MethodGet, "/v1/me/bot-seats", nil)
		require.Equal(t, http.StatusOK, status, out)
		return out["seats"].([]any)[0].(map[string]any)["skillsWaiting"]
	}
	choose := func(who string, version int) (int, map[string]any) {
		status, _, out := h.do(who, http.MethodPost, base+"/acceptance",
			map[string]any{"items": []any{map[string]any{"skill": id, "version": version}}})
		return status, out
	}

	assert.EqualValues(t, 1, waiting())
	status, _, out = h.do("bob", http.MethodGet, base, nil)
	require.Equal(t, http.StatusOK, status, out)
	items := out["items"].([]any)
	require.Len(t, items, 1)
	item := items[0].(map[string]any)
	assert.Equal(t, "Ask first.\n", item["body"])
	assert.EqualValues(t, 1, item["version"])
	assert.NotContains(t, item, "accepted")
	for _, who := range []string{"ada", "eve"} {
		status, _, out = h.do(who, http.MethodGet, base, nil)
		assert.Equal(t, http.StatusForbidden, status, "%s: %v", who, out)
		status, out = choose(who, 1)
		assert.Equal(t, http.StatusForbidden, status, "%s: %v", who, out)
	}
	for _, who := range []string{"ada", "bob"} {
		status, _, out = h.do(who, http.MethodGet, "/v1/orgs/acme/bot-skills", nil)
		assert.Equal(t, http.StatusForbidden, status, "a person is no bot: %v", out)
	}
	status, out = choose("bob", 2)
	assert.Equal(t, http.StatusConflict, status, out)
	assert.Equal(t, "skill.changed", out["reason"])
	status, _, out = h.do("bob", http.MethodPost, base+"/acceptance", map[string]any{"items": []any{}})
	assert.Equal(t, http.StatusBadRequest, status, out)
	status, out = choose("bob", 1)
	require.Equal(t, http.StatusNoContent, status, out)
	assert.EqualValues(t, 0, waiting())
	status, _, out = h.do("bob", http.MethodGet, base, nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.Empty(t, out["items"])

	at = h.write(id, "Ask twice.\n")
	status, out = h.apply("ada", id, at, 1, nil)
	require.Equal(t, http.StatusCreated, status, out)
	_, _, out = h.do("bob", http.MethodGet, base, nil)
	item = out["items"].([]any)[0].(map[string]any)
	assert.Equal(t, "Ask first.\n", item["accepted"].(map[string]any)["body"])
}
