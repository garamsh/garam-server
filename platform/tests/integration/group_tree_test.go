package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// groupTree is the seeded organization's teams, placed under one another
// (ADR-0394 decision 15).
type groupTree struct {
	t    *testing.T
	pool *pgxpool.Pool
	s    *orgpg.Store
	org  grn.GRN
}

func newGroupTree(t *testing.T, p *pgxpool.Pool) groupTree {
	t.Helper()
	of, err := grn.Parse(outboxOrg)
	require.NoError(t, err)
	return groupTree{t: t, pool: p, s: orgpg.New(p).WithKeys(keySpace(t, p)), org: of}
}

func (g groupTree) grn(name string) grn.GRN {
	if name == "" {
		return grn.GRN{}
	}
	return grn.New("acme", org.ServiceTypeGroup, name)
}

// make creates the team name under parent, the top where it is empty.
func (g groupTree) make(name, parent string) error {
	gr := org.NewGroup(g.grn(name), name, g.org)
	gr.Parent = g.grn(parent)
	return g.s.CreateGroup(context.Background(), gr)
}

// chain creates teams each under the one before.
func (g groupTree) chain(names ...string) {
	g.t.Helper()
	parent := ""
	for _, name := range names {
		require.NoError(g.t, g.make(name, parent))
		parent = name
	}
}

func (g groupTree) move(name, parent string) error {
	to := g.grn(parent)
	_, err := g.s.UpdateGroup(context.Background(), g.grn(name), org.GroupPatch{Parent: &to})
	return err
}

// path answers the names above a team, the nearest first.
func (g groupTree) path(name string) []string {
	g.t.Helper()
	above, err := g.s.GroupsAbove(context.Background(), g.grn(name))
	require.NoError(g.t, err)
	return refNames(above[g.grn(name)])
}

func refNames(refs []org.GroupRef) []string {
	out := []string{}
	for _, r := range refs {
		out = append(out, r.Name)
	}
	return out
}

// together runs both at once and answers what each did.
func together(a, b func() error) (error, error) {
	var wg sync.WaitGroup
	start := make(chan struct{})
	var ea, eb error
	wg.Go(func() { <-start; ea = a() })
	wg.Go(func() { <-start; eb = b() })
	close(start)
	wg.Wait()
	return ea, eb
}

func seededTree(t *testing.T) groupTree {
	t.Helper()
	p := pool(t)
	seedOutboxOrg(t, p)
	return newGroupTree(t, p)
}

// TestGroupTree_TwoMovesThatWouldCloseACircleTogetherLeaveOne moves each
// of two teams under the other at once: each move is fine alone, and one
// of the two is refused every time.
func TestGroupTree_TwoMovesThatWouldCloseACircleTogetherLeaveOne(t *testing.T) {
	g := seededTree(t)
	for i := range 50 {
		require.NoError(t, g.move("eng", ""))
		require.NoError(t, g.move("ops", ""))
		one, other := together(
			func() error { return g.move("eng", "ops") },
			func() error { return g.move("ops", "eng") },
		)
		failed := errors.Join(one, other)
		require.ErrorIs(t, failed, org.ErrGroupParentBeneath, "round %d", i)
		require.True(t, one == nil || other == nil, "round %d: one of the two moves", i)
		require.Equal(t, 1, countRows(t, g.pool, `SELECT count(*) FROM groups WHERE parent_grn IS NOT NULL`), "round %d", i)
	}
}

// TestGroupTree_ATeamMadeWhileItsParentIsDeletedStandsUnderOneThatIsThere
// makes a team under one that is deleted at once: it is made first and
// lifted, or refused.
func TestGroupTree_ATeamMadeWhileItsParentIsDeletedStandsUnderOneThatIsThere(t *testing.T) {
	g := seededTree(t)
	for i := range 50 {
		parent, child := fmt.Sprintf("p%d", i), fmt.Sprintf("c%d", i)
		require.NoError(t, g.make(parent, "eng"))
		made, deleted := together(
			func() error { return g.make(child, parent) },
			func() error { return g.s.DeleteGroup(context.Background(), g.grn(parent)) },
		)
		require.NoError(t, deleted)
		if made != nil {
			require.ErrorIs(t, made, org.ErrGroupParentNotFound, "round %d", i)
			continue
		}
		require.Equal(t, []string{"eng"}, g.path(child), "round %d", i)
	}
}

// TestGroupTree_ASixthLevelIsRefused holds the five levels where a team
// is made, where one is moved and where what hangs under the moved one
// would pass them, and leaves the tree as it was.
func TestGroupTree_ASixthLevelIsRefused(t *testing.T) {
	g := seededTree(t)
	g.chain("a1", "a2", "a3", "a4", "a5")
	g.chain("b1", "b2")

	assert.ErrorIs(t, g.make("a6", "a5"), org.ErrGroupTooDeep)
	assert.ErrorIs(t, g.move("eng", "a5"), org.ErrGroupTooDeep)
	assert.ErrorIs(t, g.move("b1", "a4"), org.ErrGroupTooDeep, "b2 would stand sixth")
	assert.Empty(t, g.path("b1"))

	require.NoError(t, g.move("b1", "a3"))
	assert.Equal(t, []string{"b1", "a3", "a2", "a1"}, g.path("b2"), "b2 stands fifth")
}

// TestGroupTree_AParentThatIsNoTeamOfTheOrganizationIsRefused names one
// that is not there and one of another organization, which are told
// alike, and the team itself.
func TestGroupTree_AParentThatIsNoTeamOfTheOrganizationIsRefused(t *testing.T) {
	g := seededTree(t)
	ctx := context.Background()
	globex := grnOf("org", "globex")
	require.NoError(t, g.s.CreateOrg(ctx, org.NewOrganization(globex, "globex")))
	theirs := grn.New("globex", org.ServiceTypeGroup, "eng")
	require.NoError(t, g.s.CreateGroup(ctx, org.NewGroup(theirs, "eng", globex)))

	assert.ErrorIs(t, g.move("eng", "nowhere"), org.ErrGroupParentNotFound)
	_, err := g.s.UpdateGroup(ctx, g.grn("eng"), org.GroupPatch{Parent: &theirs})
	assert.ErrorIs(t, err, org.ErrGroupParentNotFound)
	assert.ErrorIs(t, g.move("eng", "eng"), org.ErrGroupParentBeneath)
	assert.ErrorIs(t, g.move("nowhere", "eng"), org.ErrGroupNotFound)

	_, err = g.pool.Exec(ctx, `UPDATE groups SET parent_grn = $1 WHERE grn = $2`, theirs.String(), outboxTeam)
	assert.ErrorContains(t, err, "groups_parent_grn_fkey", "the schema holds it too")
}

// TestGroupTree_AMoveWritesWhereTheTeamStandsAndNothingElse moves a team
// that has a member, a role, a grant and a page shared with it, with a
// team beneath, under another that has a grant and a share of its own.
// What the policy service is told of each stays as it was, so nothing
// given to the team above reaches a member of the ones beneath, and
// nothing is marked for it.
func TestGroupTree_AMoveWritesWhereTheTeamStandsAndNothingElse(t *testing.T) {
	ctx := context.Background()
	f := newAccessFeed(t)
	g := newGroupTree(t, f.pool)
	lee, err := grn.Parse(outboxUser)
	require.NoError(t, err)
	require.NoError(t, g.make("beneath", ""))
	require.NoError(t, g.move("beneath", "eng"))
	require.NoError(t, g.s.AddGroupMember(ctx, g.grn("beneath"), lee))
	require.NoError(t, g.s.PutGroupGrant(ctx, &org.GroupGrant{
		Group: g.grn("ops"), Resource: g.org, Role: org.RoleAdmin, GrantedBy: lee, GrantedAt: time.Now().UTC(),
	}))
	page := f.page("Plans", "")
	f.restrict(page.ID, outboxUser, outboxTeam2)

	told := func() string {
		var state string
		require.NoError(t, f.pool.QueryRow(ctx, `SELECT string_agg(e.type || ' ' || e.id || ' ' || state::text, E'\n' ORDER BY e.type, e.id)
			FROM (SELECT 'Iam::User' AS type, grn AS id FROM users UNION ALL SELECT 'Iam::Bot', grn FROM bots
				UNION ALL SELECT 'Iam::Team', grn FROM groups UNION ALL SELECT 'Iam::ScopedRoleLink', grn FROM groups) e,
				LATERAL policy_entity_state(e.type, e.id) state`).Scan(&state))
		return state
	}
	access := func() []org.AccessEntry {
		entries, err := g.s.ListMemberAccess(ctx, g.org, lee)
		require.NoError(t, err)
		return entries
	}
	before, held := told(), access()
	require.Contains(t, before, g.grn("beneath").String(), "control: the member's teams are told")
	execSQL(t, f.pool, `DELETE FROM policy_outbox`)

	require.NoError(t, g.move("eng", "ops"))

	assert.Equal(t, []string{"eng", "ops"}, g.path("beneath"), "what hangs under it goes along")
	assert.Equal(t, before, told())
	assert.Equal(t, held, access(), "the grant of the team above gives lee nothing")
	assert.Empty(t, outboxMarks(t, f.pool))
	members, err := g.s.ListGroupMembers(ctx, g.grn("beneath"))
	require.NoError(t, err)
	assert.Equal(t, []grn.GRN{lee}, members)
}

// TestGroupTree_DeletingATeamLiftsThoseDirectlyUnderIt deletes one in the
// middle and then the top, and the organization with teams under teams.
func TestGroupTree_DeletingATeamLiftsThoseDirectlyUnderIt(t *testing.T) {
	ctx := context.Background()
	g := seededTree(t)
	g.chain("top", "middle", "left", "leaf")
	require.NoError(t, g.make("right", "middle"))

	require.NoError(t, g.s.DeleteGroup(ctx, g.grn("middle")))
	assert.Equal(t, []string{"top"}, g.path("left"))
	assert.Equal(t, []string{"top"}, g.path("right"))
	assert.Equal(t, []string{"left", "top"}, g.path("leaf"))

	require.NoError(t, g.s.DeleteGroup(ctx, g.grn("top")))
	assert.Empty(t, g.path("left"))
	assert.Equal(t, []string{"left"}, g.path("leaf"))

	require.NoError(t, deleteOrg(ctx, g.s, g.org))
	assert.Zero(t, countRows(t, g.pool, `SELECT count(*) FROM groups`))
}

// TestGroupTree_TheGroupsNearATeam answers the one above, those beneath
// and those beside, no further, and at the top the others at the top.
func TestGroupTree_TheGroupsNearATeam(t *testing.T) {
	g := seededTree(t)
	g.chain("top", "mid", "low", "lowest")
	require.NoError(t, g.make("mid2", "top"))
	require.NoError(t, g.make("low2", "mid2"))

	near, err := g.s.GroupsNear(context.Background(), g.grn("mid"), g.grn("top"), g.grn("nowhere"))
	require.NoError(t, err)
	require.Len(t, near, 2)
	mid, top := near[g.grn("mid")], near[g.grn("top")]
	require.NotNil(t, mid.Above)
	assert.Equal(t, "top", mid.Above.Name)
	assert.Equal(t, []string{"low"}, refNames(mid.Beneath))
	assert.Equal(t, []string{"mid2"}, refNames(mid.Beside))
	assert.Nil(t, top.Above)
	assert.Equal(t, []string{"mid", "mid2"}, refNames(top.Beneath))
	assert.Equal(t, []string{"eng", "ops"}, refNames(top.Beside))
}

// TestMigration000192_TeamsStandAtTheTopAndGoBack holds that the teams
// there are stay as they were, both ways.
func TestMigration000192_TeamsStandAtTheTopAndGoBack(t *testing.T) {
	databaseURL := isolatedSchema(t, pool(t), "migrate_000192")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(190))
	p, err := pgxpool.New(t.Context(), databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	seedOutboxOrg(t, p)

	require.NoError(t, m.Migrate(192))
	g := newGroupTree(t, p)
	assert.Empty(t, g.path("eng"))
	execSQL(t, p, `UPDATE groups SET parent_grn = '`+outboxTeam2+`' WHERE grn = '`+outboxTeam+`'`)
	assert.Equal(t, []string{"ops"}, g.path("eng"))
	require.NoError(t, m.Migrate(190))
	assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM groups`))
	require.NoError(t, m.Migrate(192), "and up again")
	assert.Empty(t, g.path("eng"))
}

// placedGroup is the answer for a group, as far as where it stands.
type placedGroup struct {
	Grn    string   `json:"grn"`
	Name   string   `json:"name"`
	Parent *string  `json:"parent"`
	Path   []string `json:"path"`
}

// send makes a request with a body as cookie and answers the status and
// the body.
func (s *listStack) send(t *testing.T, method, path, body string, cookie *http.Cookie) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, s.url+path, strings.NewReader(body))
	require.NoError(t, err)
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(out)
}

// TestGroupRoutes_WhereATeamStandsIsAskedOfBothAndToldAsFarAsItMayBeRead
// has ada, who may not change ops, and dan, who may, place teams through
// the routes, and hides a team above from ada.
func TestGroupRoutes_WhereATeamStandsIsAskedOfBothAndToldAsFarAsItMayBeRead(t *testing.T) {
	s := newListStack(t)
	ctx := context.Background()
	team := func(name string) string { return grn.New("acme", org.ServiceTypeGroup, name).String() }
	for _, name := range []string{"eng", "ops", "web"} {
		require.NoError(t, s.orgs.CreateGroup(ctx, org.NewGroup(grn.New("acme", org.ServiceTypeGroup, name), name, s.acme)))
	}
	s.decisions.forbidOn(s.adaGRN, org.ActionGroupUpdate, grn.New("acme", org.ServiceTypeGroup, "ops"))
	const groups = "/v1/orgs/acme/groups"
	under := func(parent string) string { return fmt.Sprintf(`{"parent":%q}`, team(parent)) }
	placed := func(status int, body string) placedGroup {
		t.Helper()
		require.Less(t, status, 300, body)
		var got placedGroup
		require.NoError(t, json.Unmarshal([]byte(body), &got))
		return got
	}
	refused := func(status int, body string) string {
		t.Helper()
		var got struct {
			Reason string `json:"reason"`
		}
		require.NoError(t, json.Unmarshal([]byte(body), &got), body)
		return fmt.Sprintf("%d %s", status, got.Reason)
	}

	assert.Contains(t, refused(s.send(t, "PATCH", groups+"/eng", under("ops"), s.ada)), "403")
	assert.Contains(t, refused(s.send(t, "POST", groups, `{"name":"new","parent":"`+team("ops")+`"}`, s.ada)), "403")
	got := placed(s.send(t, "GET", groups+"/eng", "", s.ada))
	assert.Nil(t, got.Parent)
	assert.Equal(t, []string{}, got.Path)

	got = placed(s.send(t, "PATCH", groups+"/eng", under("ops"), s.dan))
	require.NotNil(t, got.Parent)
	assert.Equal(t, team("ops"), *got.Parent)
	got = placed(s.send(t, "POST", groups, `{"name":"api","parent":"`+team("eng")+`"}`, s.dan))
	assert.Equal(t, []string{"ops", "eng"}, got.Path)
	made := strings.TrimPrefix(got.Grn, team(""))

	got = placed(s.send(t, "PATCH", groups+"/eng", `{"name":"engineering"}`, s.dan))
	require.NotNil(t, got.Parent, "a rename moves nothing")

	assert.Equal(t, "400 group.parent_beneath", refused(s.send(t, "PATCH", groups+"/ops", under("eng"), s.dan)))
	assert.Equal(t, "400 group.parent_not_found", refused(s.send(t, "PATCH", groups+"/web", under("nowhere"), s.dan)))
	assert.Equal(t, "400 group.parent_not_found", refused(s.send(t, "PATCH", groups+"/web", `{"parent":"grn:globex/iam/group/eng"}`, s.dan)))
	assert.Contains(t, refused(s.send(t, "PATCH", groups+"/web", `{"parent":7}`, s.dan)), "400")

	s.decisions.forbidOn(s.adaGRN, org.ActionGroupRead, grn.New("acme", org.ServiceTypeGroup, "ops"))
	got = placed(s.send(t, "GET", groups+"/eng", "", s.ada))
	assert.Nil(t, got.Parent, "eng stands at the top for one who may not read ops")
	assert.Equal(t, []string{}, got.Path)
	status, body := s.send(t, "GET", groups, "", s.ada)
	require.Equal(t, http.StatusOK, status, body)
	assert.NotContains(t, body, `"ops"`)
	assert.NotContains(t, body, team("ops"))
	got = placed(s.send(t, "GET", groups+"/"+made, "", s.ada))
	assert.Equal(t, []string{"engineering"}, got.Path)

	s.decisions.forbidOn(s.danGRN, org.ActionGroupMemberAdd, grn.New("acme", org.ServiceTypeGroup, "eng"))
	for _, body := range []string{`{"parent":null}`, under("web")} {
		assert.Contains(t, refused(s.send(t, "PATCH", groups+"/eng", body, s.dan)), "403", "who reads what waits for it is not dan's to say")
	}
	placed(s.send(t, "PATCH", groups+"/eng", under("ops"), s.dan))
	got = placed(s.send(t, "PATCH", groups+"/eng", `{"parent":null}`, s.ada))
	assert.Nil(t, got.Parent, "to the top is asked of no team above")
	got = placed(s.send(t, "GET", groups+"/eng", "", s.dan))
	assert.Nil(t, got.Parent)
}
