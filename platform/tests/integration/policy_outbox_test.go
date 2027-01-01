package integration_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/cli"
	policyfeedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
)

const (
	outboxOrg      = "grn:root/iam/org/acme"
	outboxUser     = "grn:acme/iam/user/lee"
	outboxBot      = "grn:acme/iam/bot/bot"
	outboxOperator = "grn:acme/iam/operator/op1"
	outboxTeam     = "grn:acme/iam/group/eng"
	outboxTeam2    = "grn:acme/iam/group/ops"
	outboxProject  = "grn:acme/iam/project/web"
)

// seedOutboxOrg writes one organization holding a user, a bot, an
// operator, two teams and a project, with the user and the bot in
// the team and the project and the user a member of the organization.
func seedOutboxOrg(t *testing.T, p *pgxpool.Pool) {
	t.Helper()
	for _, q := range []string{
		`INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('` + outboxOrg + `', 'acme', now(), now())`,
		`INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ('` + outboxUser + `', 'lee', now(), now())`,
		`INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ('` + outboxOrg + `', '` + outboxUser + `', 'member', now())`,
		`INSERT INTO groups (grn, org_grn, name, created_at, updated_at) VALUES ('` + outboxTeam + `', '` + outboxOrg + `', 'eng', now(), now())`,
		`INSERT INTO groups (grn, org_grn, name, created_at, updated_at) VALUES ('` + outboxTeam2 + `', '` + outboxOrg + `', 'ops', now(), now())`,
		`INSERT INTO projects (grn, org_grn, name, created_at, updated_at) VALUES ('` + outboxProject + `', '` + outboxOrg + `', 'web', now(), now())`,
		`INSERT INTO bots (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at) VALUES ('` + outboxBot + `', '` + outboxOrg + `', 'ready', 'unknown', now(), now())`,
		`INSERT INTO operators (grn, org_grn, registered_by, created_at, name) VALUES ('` + outboxOperator + `', '` + outboxOrg + `', '` + outboxUser + `', now(), 'op1')`,
		`INSERT INTO group_members (group_grn, member_grn) VALUES ('` + outboxTeam + `', '` + outboxUser + `')`,
		`INSERT INTO group_members (group_grn, member_grn) VALUES ('` + outboxTeam + `', '` + outboxBot + `')`,
		`INSERT INTO project_members (project_grn, member_grn) VALUES ('` + outboxProject + `', '` + outboxUser + `')`,
		`INSERT INTO project_members (project_grn, member_grn) VALUES ('` + outboxProject + `', '` + outboxBot + `')`,
	} {
		execSQL(t, p, q)
	}
}

// outboxEntities is every entity the seeded organization holds.
var outboxEntities = []string{
	"Iam::Bot " + outboxBot, outboxBotLinkMark, outboxDefaultMark, "Iam::Operator " + outboxOperator, "Iam::Org " + outboxOrg,
	"Iam::OrgMembers " + outboxOrg, "Iam::Project " + outboxProject, outboxLinkMark,
	"Iam::ScopedRoleLink " + outboxTeam, "Iam::ScopedRoleLink " + outboxTeam2,
	"Iam::ScopedRoleLink " + outboxProject,
	"Iam::Team " + outboxTeam, "Iam::Team " + outboxTeam2, "Iam::User " + outboxUser,
}

// outboxDefaultMark is the mark of the seeded organization's default
// role for its Cowork pages (ADR-0373).
const outboxDefaultMark = "Iam::DocumentAccess default " + outboxOrg

// outboxLinkMark is the mark of the seeded user's role link.
const outboxLinkMark = "Iam::RoleLink " + outboxOrg + " " + outboxUser

// outboxBotLinkMark is the mark of the seeded bot's role links: every
// live bot holds the worker link (ADR-0351).
const outboxBotLinkMark = "Iam::BotLink " + outboxBot

func execSQL(t *testing.T, p *pgxpool.Pool, q string, args ...any) {
	t.Helper()
	_, err := p.Exec(context.Background(), q, args...)
	require.NoError(t, err, q)
}

// outboxMarks reads the outbox as "Type id" keys with their
// generations.
func outboxMarks(t *testing.T, p *pgxpool.Pool) map[string]int64 {
	t.Helper()
	rows, err := p.Query(context.Background(), `SELECT entity_type || ' ' || entity_id, generation FROM policy_outbox`)
	require.NoError(t, err)
	defer rows.Close()
	marks := map[string]int64{}
	for rows.Next() {
		var key string
		var gen int64
		require.NoError(t, rows.Scan(&key, &gen))
		marks[key] = gen
	}
	require.NoError(t, rows.Err())
	return marks
}

func markKeys(marks map[string]int64) []string {
	keys := make([]string, 0, len(marks))
	for k := range marks {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// startFeed turns the feed on as `garam policy-feed start` does and
// turns it off with the test.
func startFeed(t *testing.T, p *pgxpool.Pool) int64 {
	t.Helper()
	sw := policyfeedpg.New(p)
	marked, err := sw.Start(context.Background())
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = sw.Stop(context.Background()) })
	return marked
}

func feedEnabled(t *testing.T, p *pgxpool.Pool) bool {
	t.Helper()
	var enabled bool
	require.NoError(t, p.QueryRow(context.Background(), `SELECT enabled FROM policy_feed`).Scan(&enabled))
	return enabled
}

// seedWithFeedOn seeds the organization with the feed on and empties
// the outbox, so a case reads only what its own statement marked.
func seedWithFeedOn(t *testing.T, p *pgxpool.Pool) {
	t.Helper()
	startFeed(t, p)
	seedOutboxOrg(t, p)
	execSQL(t, p, `DELETE FROM policy_outbox`)
	execSQL(t, p, `DELETE FROM org_marks`)
	require.True(t, feedEnabled(t, p), "the case needs the feed on")
	require.Empty(t, outboxMarks(t, p), "the case needs an empty outbox")
}

// ofMembership is whether the mark a case raises says who is in what, or
// what an operator is, so that the organization's changes are held to it
// (org_marks): not where a person, a bot or an organization is itself
// made or taken away.
func ofMembership(name, mark string) bool {
	kind, _, _ := strings.Cut(mark, " ")
	switch kind {
	case "Iam::Team", "Iam::Project", "Iam::RoleLink", "Iam::ScopedRoleLink", "Iam::Operator":
		return true
	case "Iam::User", "Iam::Bot":
		return name != "a user is added" && name != "a bot is added" && name != "a bot is removed"
	}
	return false
}

func orgMarkKeys(t *testing.T, p *pgxpool.Pool) []string {
	t.Helper()
	rows, err := p.Query(context.Background(), `SELECT entity_type || ' ' || entity_id FROM org_marks WHERE org_grn = $1`, outboxOrg)
	require.NoError(t, err)
	keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	sort.Strings(keys)
	return keys
}

func TestPolicyOutbox_EachChangeMarksTheEntitiesItReaches(t *testing.T) {
	const org2 = "grn:root/iam/org/globex"
	tests := []struct {
		name string
		sql  string
		want []string
	}{
		{"an organization is added", `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('` + org2 + `', 'globex', now(), now())`,
			[]string{"Iam::DocumentAccess default " + org2, "Iam::Org " + org2, "Iam::OrgMembers " + org2}},
		{"a team is added", `INSERT INTO groups (grn, org_grn, name, created_at, updated_at) VALUES ('grn:acme/iam/group/new', '` + outboxOrg + `', 'new', now(), now())`,
			[]string{"Iam::ScopedRoleLink grn:acme/iam/group/new", "Iam::Team grn:acme/iam/group/new"}},
		{"a project is added", `INSERT INTO projects (grn, org_grn, name, created_at, updated_at) VALUES ('grn:acme/iam/project/new', '` + outboxOrg + `', 'new', now(), now())`,
			[]string{"Iam::Project grn:acme/iam/project/new", "Iam::ScopedRoleLink grn:acme/iam/project/new"}},
		{"a user is added", `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ('grn:acme/iam/user/new', 'new', now(), now())`,
			[]string{"Iam::User grn:acme/iam/user/new"}},
		{"a bot is added", `INSERT INTO bots (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at) VALUES ('grn:acme/iam/bot/new', '` + outboxOrg + `', 'ready', 'unknown', now(), now())`,
			[]string{"Iam::Bot grn:acme/iam/bot/new", "Iam::BotLink grn:acme/iam/bot/new"}},
		{"an operator is added", `INSERT INTO operators (grn, org_grn, registered_by, created_at, name) VALUES ('grn:acme/iam/operator/new', '` + outboxOrg + `', 'x', now(), 'new')`,
			[]string{"Iam::Operator grn:acme/iam/operator/new"}},
		{"a user joins a team", `INSERT INTO group_members (group_grn, member_grn) VALUES ('` + outboxTeam2 + `', '` + outboxUser + `')`,
			[]string{"Iam::User " + outboxUser}},
		{"a bot joins a team", `INSERT INTO group_members (group_grn, member_grn) VALUES ('` + outboxTeam2 + `', '` + outboxBot + `')`,
			[]string{"Iam::Bot " + outboxBot}},
		{"a member of another type joins a team", `INSERT INTO group_members (group_grn, member_grn) VALUES ('` + outboxTeam2 + `', '` + outboxOperator + `')`,
			nil},
		{"a bot leaves a project", `DELETE FROM project_members WHERE member_grn = '` + outboxBot + `'`,
			[]string{"Iam::Bot " + outboxBot}},
		{"a user leaves an organization", `DELETE FROM org_members WHERE user_grn = '` + outboxUser + `'`,
			[]string{"Iam::User " + outboxUser, outboxLinkMark}},
		{"a team is removed", `DELETE FROM groups WHERE grn = '` + outboxTeam + `'`,
			[]string{"Iam::Team " + outboxTeam, "Iam::ScopedRoleLink " + outboxTeam, "Iam::User " + outboxUser, "Iam::Bot " + outboxBot}},
		{"a project is removed", `DELETE FROM projects WHERE grn = '` + outboxProject + `'`,
			[]string{"Iam::Project " + outboxProject, "Iam::ScopedRoleLink " + outboxProject, "Iam::User " + outboxUser, "Iam::Bot " + outboxBot}},
		{"a user is removed", `DELETE FROM users WHERE grn = '` + outboxUser + `'`,
			[]string{"Iam::User " + outboxUser, outboxLinkMark}},
		{"a bot is removed", `DELETE FROM bots WHERE grn = '` + outboxBot + `'`,
			[]string{"Iam::Bot " + outboxBot, outboxBotLinkMark}},
		{"an operator is removed", `DELETE FROM operators WHERE grn = '` + outboxOperator + `'`,
			[]string{"Iam::Operator " + outboxOperator}},
		{"an organization is removed and its foreign keys take the rest", deleteOrgSQL(outboxOrg),
			slices.DeleteFunc(slices.Clone(outboxEntities), func(k string) bool { return k == outboxDefaultMark })},
		{"a member's role changes", `UPDATE org_members SET role = 'admin'`,
			[]string{outboxLinkMark}},
		{"a user is renamed", `UPDATE users SET nickname = 'renamed', updated_at = now()`, nil},
		{"an organization is renamed", `UPDATE orgs SET name = 'renamed', updated_at = now()`, nil},
		{"a team is renamed", `UPDATE groups SET name = 'renamed', updated_at = now()`, nil},
		{"a team is given a role", `UPDATE groups SET roles = ARRAY['admin'] WHERE grn = '` + outboxTeam + `'`,
			[]string{"Iam::ScopedRoleLink " + outboxTeam}},
		{"a team's role is written again unchanged", `UPDATE groups SET roles = '{}', updated_at = now()`, nil},
		{"a project is renamed", `UPDATE projects SET name = 'renamed', updated_at = now()`, nil},
		{"a project is given a role", `UPDATE projects SET roles = ARRAY['member']`,
			[]string{"Iam::ScopedRoleLink " + outboxProject}},
		{"a bot reports a state", `UPDATE bots SET runtime_state = 'connected', name = 'renamed', updated_at = now()`, nil},
		{"an operator is renamed", `UPDATE operators SET name = 'renamed', description = 'd'`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := pool(t)
			seedWithFeedOn(t, p)

			execSQL(t, p, tt.sql)

			got := markKeys(outboxMarks(t, p))
			want := append([]string{}, tt.want...)
			sort.Strings(want)
			assert.Equal(t, want, got)
			assert.Equal(t, slices.DeleteFunc(want, func(mark string) bool { return !ofMembership(tt.name, mark) }), orgMarkKeys(t, p))
		})
	}
}

func TestPolicyOutbox_AUserJoiningAnOrganizationMarksTheUserAndItsRoleLink(t *testing.T) {
	p := pool(t)
	seedWithFeedOn(t, p)
	execSQL(t, p, `DELETE FROM org_members`)
	execSQL(t, p, `DELETE FROM policy_outbox`)

	execSQL(t, p, `INSERT INTO org_members (org_grn, user_grn, role, created_at)
		VALUES ($1, $2, 'member', now())`, outboxOrg, outboxUser)

	assert.Equal(t, []string{outboxLinkMark, "Iam::User " + outboxUser}, markKeys(outboxMarks(t, p)))
}

func TestPolicyOutbox_AFeedThatIsOffWritesNothing(t *testing.T) {
	p := pool(t)
	require.False(t, feedEnabled(t, p), "the case needs the feed off")

	seedOutboxOrg(t, p)
	execSQL(t, p, deleteOrgSQL("%"))
	execSQL(t, p, `DELETE FROM users`)
	execSQL(t, p, `DELETE FROM bot_identifiers`)
	execSQL(t, p, `DELETE FROM operator_identifiers`)

	assert.Empty(t, outboxMarks(t, p))

	// The control: the same writes with the feed on mark entities, so
	// the empty outbox above is the gate and not the statements.
	startFeed(t, p)
	seedOutboxOrg(t, p)
	assert.Equal(t, outboxEntities, markKeys(outboxMarks(t, p)))
}

func TestPolicyOutbox_AWriteRaisesTheGeneration(t *testing.T) {
	p := pool(t)
	seedWithFeedOn(t, p)

	execSQL(t, p, `DELETE FROM group_members WHERE member_grn = '`+outboxUser+`'`)
	first := outboxMarks(t, p)
	require.Equal(t, int64(1), first["Iam::User "+outboxUser], "the first mark starts at one")

	execSQL(t, p, `INSERT INTO group_members (group_grn, member_grn) VALUES ('`+outboxTeam2+`', '`+outboxUser+`')`)
	execSQL(t, p, `DELETE FROM project_members WHERE member_grn = '`+outboxUser+`'`)
	execSQL(t, p, `DELETE FROM project_members WHERE member_grn = '`+outboxBot+`'`)

	second := outboxMarks(t, p)
	assert.Equal(t, int64(3), second["Iam::User "+outboxUser], "each write raised the mark's generation")
	assert.Equal(t, int64(1), second["Iam::Bot "+outboxBot], "a mark written once stays at one")
}

func TestPolicyFeedStart_MarksEveryLiveEntityAsTheTriggersWould(t *testing.T) {
	p := pool(t)
	require.False(t, feedEnabled(t, p))
	seedOutboxOrg(t, p)
	require.Empty(t, outboxMarks(t, p), "the seed ran with the feed off")

	marked := startFeed(t, p)

	assert.True(t, feedEnabled(t, p))
	marks := outboxMarks(t, p)
	assert.Equal(t, outboxEntities, markKeys(marks))
	assert.Equal(t, int64(len(outboxEntities)), marked)
	numbered := orgMarkKeys(t, p)
	assert.NotEmpty(t, numbered)

	// The same state built with the feed on is the set the triggers
	// mark, so the backfill and the triggers cannot drift apart.
	execSQL(t, p, deleteOrgSQL("%"))
	execSQL(t, p, `DELETE FROM users`)
	execSQL(t, p, `DELETE FROM bot_identifiers`)
	execSQL(t, p, `DELETE FROM operator_identifiers`)
	execSQL(t, p, `DELETE FROM policy_outbox`)
	execSQL(t, p, `DELETE FROM org_marks`)
	seedOutboxOrg(t, p)
	assert.Equal(t, markKeys(marks), markKeys(outboxMarks(t, p)))
	assert.Equal(t, numbered, orgMarkKeys(t, p))
}

func TestPolicyFeedStart_WaitsOutAWriterThatReadTheFeedAsOff(t *testing.T) {
	p := pool(t)
	ctx := context.Background()
	// Registered first so it runs last: Stop waits on the writer's
	// lock, which the rollback below releases.
	t.Cleanup(func() { _, _ = policyfeedpg.New(p).Stop(ctx) })
	tx, err := p.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	_, err = tx.Exec(ctx, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('`+outboxOrg+`', 'acme', now(), now())`)
	require.NoError(t, err)

	started := make(chan error, 1)
	go func() {
		_, err := policyfeedpg.New(p).Start(ctx)
		started <- err
	}()

	// Start is waiting on the writer's lock, which is what the
	// pause below depends on.
	require.Eventually(t, func() bool {
		var n int
		err := p.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND query LIKE 'LOCK TABLE%'`).Scan(&n)
		return err == nil && n == 1
	}, 10*time.Second, 20*time.Millisecond)
	select {
	case err := <-started:
		require.Failf(t, "start returned while a writer held the table", "%v", err)
	default:
	}

	require.NoError(t, tx.Commit(ctx))
	require.NoError(t, <-started)

	assert.Equal(t, []string{outboxDefaultMark, "Iam::Org " + outboxOrg, "Iam::OrgMembers " + outboxOrg}, markKeys(outboxMarks(t, p)),
		"the organization the writer committed is marked")
}

func TestPolicyFeedStop_TurnsTheFeedOffAndEmptiesTheOutbox(t *testing.T) {
	p := pool(t)
	startFeed(t, p)
	seedOutboxOrg(t, p)
	require.NotEmpty(t, outboxMarks(t, p), "the case needs marks to remove")

	removed, err := policyfeedpg.New(p).Stop(context.Background())
	require.NoError(t, err)

	assert.Equal(t, int64(len(outboxEntities)), removed)
	assert.False(t, feedEnabled(t, p))
	assert.Empty(t, outboxMarks(t, p))
	execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ('grn:acme/iam/user/late', 'late', now(), now())`)
	assert.Empty(t, outboxMarks(t, p), "a write after stop marks nothing")
}

// TestPolicyFeedCommands_SwitchTheFeedThroughTheRootCommand runs the
// two commands as a deployment does.
func TestPolicyFeedCommands_SwitchTheFeedThroughTheRootCommand(t *testing.T) {
	p := pool(t)
	t.Setenv("GARAM_DATABASE_URL", os.Getenv("GARAM_TEST_DATABASE_URL"))
	run := func(verb string) {
		root := cli.NewRootCommand()
		root.SetArgs([]string{"policy-feed", verb})
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		require.NoError(t, root.Execute())
	}
	seedOutboxOrg(t, p)

	run("start")
	assert.True(t, feedEnabled(t, p))
	assert.Equal(t, outboxEntities, markKeys(outboxMarks(t, p)))

	run("stop")
	assert.False(t, feedEnabled(t, p))
	assert.Empty(t, outboxMarks(t, p))
}

type entityState struct {
	org     *string
	members *string
	parents []string
}

func readEntityState(t *testing.T, p *pgxpool.Pool, typ, id string) *entityState {
	t.Helper()
	rows, err := p.Query(context.Background(),
		`SELECT org, members, parent_types, parent_ids FROM policy_entity_state($1, $2)`, typ, id)
	require.NoError(t, err)
	defer rows.Close()
	if !rows.Next() {
		require.NoError(t, rows.Err())
		return nil
	}
	var s entityState
	var types, ids []string
	require.NoError(t, rows.Scan(&s.org, &s.members, &types, &ids))
	require.Len(t, ids, len(types))
	for i := range types {
		s.parents = append(s.parents, types[i]+" "+ids[i])
	}
	require.False(t, rows.Next(), "an entity has one state")
	return &s
}

func TestPolicyEntityState_ReturnsWhatTheOwnersTablesSay(t *testing.T) {
	p := pool(t)
	seedOutboxOrg(t, p)

	tests := []struct {
		name string
		typ  string
		id   string
		want entityState
	}{
		{"an org names itself and its members", "Iam::Org", outboxOrg, entityState{org: ptr(outboxOrg), members: ptr(outboxOrg)}},
		{"an OrgMembers names nothing", "Iam::OrgMembers", outboxOrg, entityState{}},
		{"a team sits in its org", "Iam::Team", outboxTeam, entityState{org: ptr(outboxOrg), parents: []string{"Iam::Org " + outboxOrg}}},
		{"a project sits in its org", "Iam::Project", outboxProject, entityState{org: ptr(outboxOrg), parents: []string{"Iam::Org " + outboxOrg}}},
		{"an operator sits in its org and among its members", "Iam::Operator", outboxOperator, entityState{org: ptr(outboxOrg), parents: []string{
			"Iam::Org " + outboxOrg, "Iam::OrgMembers " + outboxOrg}}},
		{"a user sits in each membership it holds", "Iam::User", outboxUser, entityState{parents: []string{
			"Iam::OrgMembers " + outboxOrg, "Iam::Project " + outboxProject, "Iam::Team " + outboxTeam}}},
		{"a bot is a member and a contained resource", "Iam::Bot", outboxBot, entityState{org: ptr(outboxOrg), parents: []string{
			"Iam::Org " + outboxOrg, "Iam::OrgMembers " + outboxOrg, "Iam::Project " + outboxProject, "Iam::Team " + outboxTeam}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := readEntityState(t, p, tt.typ, tt.id)
			require.NotNil(t, got)
			assert.Equal(t, tt.want, *got)
		})
	}

	t.Run("an entity the tables no longer hold has no state", func(t *testing.T) {
		require.NotNil(t, readEntityState(t, p, "Iam::User", outboxUser), "the control: the user is held")
		execSQL(t, p, `DELETE FROM users WHERE grn = $1`, outboxUser)
		// A deleted user leaves its group_members and project_members
		// rows behind, which must not read as a user.
		require.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM group_members WHERE member_grn = $1`, outboxUser))
		assert.Nil(t, readEntityState(t, p, "Iam::User", outboxUser))
		assert.Nil(t, readEntityState(t, p, "Iam::Team", "grn:acme/iam/group/absent"))
	})

	t.Run("a change to a membership reaches the next read", func(t *testing.T) {
		execSQL(t, p, `DELETE FROM project_members WHERE member_grn = $1`, outboxBot)
		got := readEntityState(t, p, "Iam::Bot", outboxBot)
		require.NotNil(t, got)
		assert.Equal(t, []string{"Iam::Org " + outboxOrg, "Iam::OrgMembers " + outboxOrg, "Iam::Team " + outboxTeam}, got.parents)
	})
}

// runFeedCommand runs `garam policy-feed <verb>` as a deployment does
// and returns what it printed.
func runFeedCommand(t *testing.T, verb string) string {
	t.Helper()
	t.Setenv("GARAM_DATABASE_URL", os.Getenv("GARAM_TEST_DATABASE_URL"))
	root := cli.NewRootCommand()
	var out strings.Builder
	root.SetArgs([]string{"policy-feed", verb})
	root.SetOut(&out)
	root.SetErr(io.Discard)
	require.NoError(t, root.Execute())
	return out.String()
}

// TestPolicyFeedStart_IsSafeToRunTwice holds that a second start leaves
// the feed on with the same entities marked, which is what lets a
// deployment run it after every install without asking whether it ran.
func TestPolicyFeedStart_IsSafeToRunTwice(t *testing.T) {
	p := pool(t)
	seedOutboxOrg(t, p)

	runFeedCommand(t, "start")
	runFeedCommand(t, "start")

	assert.True(t, feedEnabled(t, p))
	assert.Equal(t, outboxEntities, markKeys(outboxMarks(t, p)))
}

// TestPolicyFeedEnsure_StartsAFeedThatIsOffAndLeavesOneThatIsOn holds
// the restore case: a database restored with the feed off comes back
// on, and a feed that is on is neither locked nor marked again.
func TestPolicyFeedEnsure_StartsAFeedThatIsOffAndLeavesOneThatIsOn(t *testing.T) {
	p := pool(t)
	seedOutboxOrg(t, p)
	require.False(t, feedEnabled(t, p))

	out := runFeedCommand(t, "ensure")

	assert.Contains(t, out, "policy feed started")
	assert.True(t, feedEnabled(t, p))
	assert.Equal(t, outboxEntities, markKeys(outboxMarks(t, p)))

	before := outboxMarks(t, p)
	out = runFeedCommand(t, "ensure")

	assert.Contains(t, out, "already on")
	assert.Equal(t, before, outboxMarks(t, p), "an ensure on a feed that is on re-marks nothing")
}

// TestPolicyFeedStatus_PrintsWhetherTheFeedIsOnAndWhatTheOutboxHolds
// holds the command that replaces reading `policy_feed` in SQL.
func TestPolicyFeedStatus_PrintsWhetherTheFeedIsOnAndWhatTheOutboxHolds(t *testing.T) {
	p := pool(t)
	seedOutboxOrg(t, p)

	assert.Equal(t, "policy feed: off\noutbox: 0 pending, 0 set aside\n", runFeedCommand(t, "status"))

	runFeedCommand(t, "start")
	assert.Equal(t, fmt.Sprintf("policy feed: on\noutbox: %d pending, 0 set aside\n", len(outboxEntities)),
		runFeedCommand(t, "status"))
}
