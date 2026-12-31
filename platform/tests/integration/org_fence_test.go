package integration_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/orgfence"
	orgfencepg "github.com/garamsh/garam-server/platform/internal/orgfence/postgres"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	policyfeedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// askedThen answers as currentDecisions does, and has something happen
// after a question was answered and before what it was asked for is
// written.
type askedThen struct {
	*currentDecisions
	counting sync.Mutex
	asked    int
	then     func(asked int)
}

func (a *askedThen) Evaluate(ctx context.Context, q policydecision.Question) (policydecision.Decision, error) {
	d, err := a.currentDecisions.Evaluate(ctx, q)
	a.counting.Lock()
	a.asked++
	asked := a.asked
	a.counting.Unlock()
	if a.then != nil {
		a.then(asked)
	}
	return d, err
}

// fencedOrg is a lockedOrg behind the browser's listener, with an
// administrator, a member of the team and the project, one of neither,
// and one who is suspended. Everything that was changed to make it is
// carried.
type fencedOrg struct {
	lockedOrg
	url                    string
	srv                    *api.Server
	metrics                *prometheus.Registry
	decisions              *askedThen
	writes                 *orgfencepg.Store
	admin, apart, resting  grn.GRN
	ownerCookie, adminOnes *http.Cookie
}

func newFencedOrg(t *testing.T) *fencedOrg {
	t.Helper()
	ctx := context.Background()
	w := &fencedOrg{lockedOrg: newLockedOrg(t)}
	// The connections say who acts, as the server's do.
	w.pool = connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.PrepareConn = orgchange.Prepare })
	w.store = orgpg.New(w.pool)
	for name, g := range map[string]*grn.GRN{"bea": &w.admin, "dee": &w.apart, "eve": &w.resting} {
		*g = grn.New(grn.RootOwner, user.ServiceType, name)
		require.NoError(t, userpg.New(w.pool).Create(ctx, user.New(*g, name)))
		role := org.RoleMember
		if name == "bea" {
			role = org.RoleAdmin
		}
		require.NoError(t, w.store.AddMember(ctx, org.NewMembership(w.org, *g, role)))
	}
	_, err := w.store.SuspendMember(ctx, w.org, w.resting, "")
	require.NoError(t, err)
	require.NoError(t, w.store.AddGroupMember(ctx, w.team, w.member))
	require.NoError(t, w.store.AddProjectMember(ctx, w.project, w.member))
	require.NoError(t, w.store.PutGroupGrant(ctx, &org.GroupGrant{Group: w.team, Resource: w.project, Role: org.RoleMember,
		GrantedBy: w.owner, GrantedAt: time.Now().UTC()}))
	w.store.WithKeys(keySpace(t, w.pool))
	startFeed(t, w.pool)
	w.carry(t)

	w.decisions = &askedThen{currentDecisions: newCurrentDecisions(w.pool)}
	w.writes = orgfencepg.New(w.pool, time.Minute)
	sessions := authnpg.NewSessionStore(w.pool)
	fence := orgfence.New(w.writes, 300*time.Millisecond)
	w.metrics = prometheus.NewRegistry()
	require.NoError(t, fence.RegisterMetrics(w.metrics))
	w.srv = api.NewServer(userpg.New(w.pool), w.store, nil, nil, nil, sessions, nil, nil, nil, nil, w.decisions, nil,
		api.Config{SessionTTL: time.Hour}).WithFence(fence).WithChanges(orgchange.Recorder(w.pool))
	// In the order `serve api` runs them.
	around := append([]apigen.MiddlewareFunc{w.srv.Managing}, cli.APIMiddlewares(func(next http.Handler) http.Handler { return next })...)
	browser := httptest.NewServer(apigen.HandlerWithOptions(w.srv, apigen.StdHTTPServerOptions{
		Middlewares: around, ErrorHandlerFunc: api.BindingError}))
	t.Cleanup(browser.Close)
	w.url = browser.URL
	w.ownerCookie, w.adminOnes = w.session(t, w.owner), w.session(t, w.admin)
	return w
}

// session signs g in.
func (w *fencedOrg) session(t *testing.T, g grn.GRN) *http.Cookie {
	t.Helper()
	token, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, authnpg.NewSessionStore(w.pool).Create(context.Background(), token, authn.NewSession(g, time.Hour)))
	return &http.Cookie{Name: "garam_session", Value: token}
}

// carry has the policy service hold all it was to be told.
func (w *fencedOrg) carry(t *testing.T) {
	t.Helper()
	_, err := policyfeedpg.NewStore(w.pool).Deliver(context.Background(), policyfeed.BatchLimit, carries{})
	require.NoError(t, err)
	require.Empty(t, outboxMarks(t, w.pool))
}

// writePolicy is a write of the policy service that was asked for and
// answered.
func (w *fencedOrg) writePolicy(t *testing.T) {
	t.Helper()
	done, err := w.writes.Begin(context.Background(), w.org)
	require.NoError(t, err)
	done()
}

// carries takes whatever it is sent, but for the roles it refuses for
// good.
type carries struct{ refuse map[string]bool }

func (carries) Send(context.Context, int64, []policyfeed.Entry) ([]policyfeed.Refusal, error) {
	return nil, nil
}

func (c carries) SendLinks(_ context.Context, links []policyfeed.Link) (refused []policyfeed.LinkRefusal, _ error) {
	for _, l := range links {
		if c.refuse[l.User] {
			refused = append(refused, policyfeed.LinkRefusal{Link: l, Code: "InvalidArgument", Reason: "refused"})
		}
	}
	return refused, nil
}

func (carries) SendScopedLinks(context.Context, []policyfeed.ScopedLink) ([]policyfeed.ScopedLinkRefusal, error) {
	return nil, nil
}

func (carries) SendBotLinks(context.Context, []policyfeed.BotLink) ([]policyfeed.BotLinkRefusal, error) {
	return nil, nil
}

func (carries) SendTeamLinks(context.Context, []policyfeed.TeamLink) ([]policyfeed.TeamLinkRefusal, error) {
	return nil, nil
}

func (carries) SendDocumentAccess(context.Context, []policyfeed.DocumentAccess) ([]policyfeed.DocumentAccessRefusal, error) {
	return nil, nil
}

// managingRequests is one request of each operation that manages an organization,
// by its route.
func managingRequests(w *fencedOrg) map[string]struct{ path, body string } {
	esc := func(g grn.GRN) string { return url.PathEscape(g.String()) }
	member := `{"memberGrn":"` + w.apart.String() + `"}`
	return map[string]struct{ path, body string }{
		"PATCH /v1/orgs/{org}":                                      {"", `{"name":"New"}`},
		"PATCH /v1/orgs/{org}/members/{member}":                     {"/members/" + esc(w.member), `{"role":"admin"}`},
		"DELETE /v1/orgs/{org}/members/{member}":                    {"/members/" + esc(w.member), ""},
		"PUT /v1/orgs/{org}/members/{member}/suspension":            {"/members/" + esc(w.member) + "/suspension", ""},
		"DELETE /v1/orgs/{org}/members/{member}/suspension":         {"/members/" + esc(w.resting) + "/suspension", ""},
		"POST /v1/orgs/{org}/leave":                                 {"/leave", ""},
		"POST /v1/orgs/{org}/transfer-ownership":                    {"/transfer-ownership", `{"to":"` + w.member.String() + `"}`},
		"POST /v1/orgs/{org}/invitations":                           {"/invitations", `{"role":"member"}`},
		"DELETE /v1/orgs/{org}/invitations/{invitation}":            {"/invitations/" + w.invitation.ID.String(), ""},
		"POST /v1/orgs/{org}/groups":                                {"/groups", `{"name":"Ops"}`},
		"PATCH /v1/orgs/{org}/groups/{group}":                       {"/groups/core", `{"name":"New"}`},
		"DELETE /v1/orgs/{org}/groups/{group}":                      {"/groups/core", ""},
		"POST /v1/orgs/{org}/groups/{group}/members":                {"/groups/core/members", member},
		"DELETE /v1/orgs/{org}/groups/{group}/members/{member}":     {"/groups/core/members/" + esc(w.member), ""},
		"PUT /v1/orgs/{org}/groups/{group}/grants":                  {"/groups/core/grants", `{"resourceGrn":"` + w.project.String() + `","role":"admin"}`},
		"DELETE /v1/orgs/{org}/groups/{group}/grants/{resource}":    {"/groups/core/grants/" + esc(w.project), ""},
		"POST /v1/orgs/{org}/projects":                              {"/projects", `{"name":"App"}`},
		"PATCH /v1/orgs/{org}/projects/{project}":                   {"/projects/web", `{"name":"New"}`},
		"DELETE /v1/orgs/{org}/projects/{project}":                  {"/projects/web", ""},
		"POST /v1/orgs/{org}/projects/{project}/members":            {"/projects/web/members", member},
		"DELETE /v1/orgs/{org}/projects/{project}/members/{member}": {"/projects/web/members/" + esc(w.member), ""},
	}
}

// registeredRoutes collects the routes the listener registers.
type registeredRoutes struct {
	http.ServeMux
	patterns []string
}

func (r *registeredRoutes) HandleFunc(pattern string, _ func(http.ResponseWriter, *http.Request)) {
	r.patterns = append(r.patterns, pattern)
}

// send makes the request of route as the caller cookie names.
func (w *fencedOrg) send(t *testing.T, route string, cookie *http.Cookie) (int, string) {
	t.Helper()
	call, known := managingRequests(w)[route]
	require.True(t, known, "no request of %s is written here", route)
	method, _, _ := strings.Cut(route, " ")
	return browse(t, method, w.url+"/v1/orgs/acme"+call.path, cookie, call.body)
}

// TestOrgFence_EveryManagingRouteAsksAgainWhereItWasOvertaken has the
// organization change between the question and the write of each route
// that manages it. One that gives asks again after any rule was written
// and after who asks was changed; one that takes away after the latter
// alone.
func TestOrgFence_EveryManagingRouteAsksAgainWhereItWasOvertaken(t *testing.T) {
	var all registeredRoutes
	apigen.HandlerWithOptions((*api.Server)(nil), apigen.StdHTTPServerOptions{BaseRouter: &all})
	seen := 0
	for _, route := range all.patterns {
		manages, takesAway := api.Manages(route)
		if !manages {
			continue
		}
		seen++
		t.Run(route, func(t *testing.T) {
			run := func(then func(w *fencedOrg)) int {
				w := newFencedOrg(t)
				// Another owner, so that the first one may leave.
				_, err := w.store.SetMemberRole(context.Background(), w.org, w.apart, org.RoleOwner, "")
				require.NoError(t, err)
				w.carry(t)
				w.decisions.then = func(asked int) {
					if asked == 1 && then != nil {
						then(w)
					}
				}
				status, body := w.send(t, route, w.ownerCookie)
				require.Less(t, status, 300, body)
				return w.decisions.asked
			}
			once := run(nil)
			require.Positive(t, once)
			rule := run(func(w *fencedOrg) { w.writePolicy(t) })
			caller := run(func(w *fencedOrg) {
				execSQL(t, w.pool, `INSERT INTO project_members (project_grn, member_grn) VALUES ($1, $2)`, w.project.String(), w.owner.String())
				w.carry(t)
			})
			assert.Equal(t, 2*once, caller, "who asks was changed meanwhile")
			if takesAway {
				assert.Equal(t, once, rule, "a rule was written meanwhile")
			} else {
				assert.Equal(t, 2*once, rule, "a rule was written meanwhile")
			}
		})
	}
	assert.Len(t, managingRequests(&fencedOrg{lockedOrg: lockedOrg{invitation: &org.Invitation{}}}), seen, "a request here is of no route")
}

// Who is no administrator any more by the time of the write is refused,
// and what they asked for is not written.
func TestOrgFence_ARightThatEndedMeanwhileWritesNothing(t *testing.T) {
	const route = "PATCH /v1/orgs/{org}/members/{member}"
	role := func(w *fencedOrg, g grn.GRN) org.Role {
		m, err := w.store.GetMember(context.Background(), w.org, g)
		require.NoError(t, err)
		return m.Role
	}

	w := newFencedOrg(t)
	w.decisions.then = func(asked int) {
		if asked == 1 {
			_, err := w.store.SetMemberRole(context.Background(), w.org, w.admin, org.RoleMember, "")
			require.NoError(t, err)
			w.carry(t)
		}
	}
	// The second question of the first attempt is let through too, as a
	// service that has not heard yet would.
	w.decisions.permit(w.admin, org.ActionOrgUpdate)
	status, body := w.send(t, route, w.adminOnes)
	assert.Equal(t, http.StatusForbidden, status, body)
	assert.Equal(t, org.RoleMember, role(w, w.member))

	control := newFencedOrg(t)
	status, body = control.send(t, route, control.adminOnes)
	assert.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, org.RoleAdmin, role(control, control.member))
}

func TestOrgFence_AnOrganizationThatKeepsChangingIsBusy(t *testing.T) {
	const route = "POST /v1/orgs/{org}/groups"
	w := newFencedOrg(t)
	w.decisions.then = func(int) { w.writePolicy(t) }
	status, body := w.send(t, route, w.ownerCookie)
	assert.Equal(t, http.StatusConflict, status, body)
	assert.Contains(t, body, `"org.busy"`)
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM groups`), "a refused request made a team")
	assert.Equal(t, orgfence.Tries, w.decisions.asked)

	w.decisions.then = nil
	status, body = w.send(t, route, w.ownerCookie)
	assert.Equal(t, http.StatusCreated, status, body)
}

// What a request waits for, and what it does not.
func TestOrgFence_WaitsForWhatItsQuestionRestsOn(t *testing.T) {
	const gives, takes = "POST /v1/orgs/{org}/groups/{group}/members", "PUT /v1/orgs/{org}/members/{member}/suspension"
	mark := func(entity string) string {
		return `SELECT policy_outbox_mark('Iam::User', ` + entity + `, '` + grn.Org("acme").String() + `')`
	}
	for name, tt := range map[string]struct {
		before string
		of     func(w *fencedOrg) []any
		busy   map[string]bool
	}{
		"a change of who asks": {mark("$1"), func(w *fencedOrg) []any { return []any{w.owner.String()} },
			map[string]bool{gives: true, takes: true}},
		"a change of whom it is about": {mark("$1"), func(w *fencedOrg) []any { return []any{w.apart.String()} },
			map[string]bool{gives: true}},
		"a change of the team": {`UPDATE groups SET roles = '{member}' WHERE grn = $1`, func(w *fencedOrg) []any { return []any{w.team.String()} },
			map[string]bool{gives: true}},
		"a change of somebody else": {mark("$1"), func(w *fencedOrg) []any { return []any{w.newcomer.String()} }, nil},
		"a page shared with who asks": {`SELECT policy_outbox_mark('Iam::User', $1)`,
			func(w *fencedOrg) []any { return []any{w.owner.String()} }, nil},
		"a change that was refused for good": {
			`SELECT policy_outbox_mark('Iam::RoleLink', '` + grn.Org("acme").String() + ` ' || $1, '` + grn.Org("acme").String() + `')`,
			func(w *fencedOrg) []any { return []any{w.owner.String()} }, nil},
		"a rule being written": {`INSERT INTO org_policy_writes (org_grn, lapses_at) VALUES ($1, now() + interval '1 minute')`,
			func(w *fencedOrg) []any { return []any{w.org.String()} }, map[string]bool{gives: true}},
		"a rule nobody answered for": {`INSERT INTO org_policy_writes (org_grn, lapses_at) VALUES ($1, now() - interval '1 second')`,
			func(w *fencedOrg) []any { return []any{w.org.String()} }, nil},
	} {
		for _, route := range []string{gives, takes} {
			t.Run(name+"/"+route, func(t *testing.T) {
				w := newFencedOrg(t)
				execSQL(t, w.pool, tt.before, tt.of(w)...)
				if name == "a change that was refused for good" {
					execSQL(t, w.pool, `UPDATE policy_outbox SET set_aside_at = now(), set_aside_code = 'x', set_aside_reason = 'x'`)
				}
				status, body := w.send(t, route, w.ownerCookie)
				if !tt.busy[route] {
					assert.Less(t, status, 300, body)
					return
				}
				assert.Equal(t, http.StatusConflict, status, body)
				assert.Contains(t, body, `"org.busy"`)
				switch name {
				case "a change of whom it is about", "a change of the team":
					// A body names the one, which is read after a first
					// question, and the address the other, which is waited
					// for after one was allowed.
					assert.Equal(t, 1, w.decisions.asked)
				default:
					assert.Zero(t, w.decisions.asked, "it asked before the service could answer")
				}

				// It goes on once the service has it.
				execSQL(t, w.pool, `DELETE FROM org_policy_writes`)
				w.carry(t)
				status, body = w.send(t, route, w.ownerCookie)
				assert.Less(t, status, 300, body)
			})
		}
	}
}

// orgMarks reads the marks of organizations as "<type> <id> <settled>".
func (w *fencedOrg) orgMarks(t *testing.T) map[string]bool {
	t.Helper()
	rows, err := w.pool.Query(context.Background(), `SELECT entity_type || ' ' || entity_id, generation IS NULL FROM org_marks`)
	require.NoError(t, err)
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var key string
		var settled bool
		require.NoError(t, rows.Scan(&key, &settled))
		out[key] = settled
	}
	require.NoError(t, rows.Err())
	return out
}

// A mark is settled by the pass that carried it, or that found it
// refused, and not by one that carried an older one; and it is
// forgotten a while later.
func TestOrgFence_APassSettlesTheMarksItCarried(t *testing.T) {
	ctx := context.Background()
	w := newFencedOrg(t)
	link := "Iam::RoleLink " + w.org.String() + " " + w.member.String()
	refused := "Iam::RoleLink " + w.org.String() + " " + w.apart.String()
	for _, g := range []grn.GRN{w.member, w.apart} {
		_, err := w.store.SetMemberRole(ctx, w.org, g, org.RoleAdmin, "")
		require.NoError(t, err)
	}
	require.Equal(t, map[string]bool{link: false, refused: false}, w.orgMarks(t))

	feed := policyfeedpg.NewStore(w.pool)
	_, err := feed.Deliver(ctx, policyfeed.BatchLimit, carries{refuse: map[string]bool{w.apart.String(): true}})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{link: true, refused: true}, w.orgMarks(t))

	again := changing{carries{}, func() {
		_, err := w.store.SetMemberRole(ctx, w.org, w.member, org.RoleMember, "")
		require.NoError(t, err)
	}}
	_, err = w.store.SetMemberRole(ctx, w.org, w.member, org.RoleOwner, "")
	require.NoError(t, err)
	_, err = feed.Deliver(ctx, policyfeed.BatchLimit, again)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{link: false, refused: true}, w.orgMarks(t), "a role changed again while the one before was carried")

	execSQL(t, w.pool, `UPDATE org_marks SET settled_at = settled_at - interval '2 minutes'`)
	_, err = feed.Deliver(ctx, policyfeed.BatchLimit, carries{})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{link: true}, w.orgMarks(t))
}

// changing has something happen while the roles are carried.
type changing struct {
	carries
	meanwhile func()
}

func (c changing) SendLinks(ctx context.Context, links []policyfeed.Link) ([]policyfeed.LinkRefusal, error) {
	c.meanwhile()
	return c.carries.SendLinks(ctx, links)
}

// A team that moved stands under others, which nobody tells the policy
// service of, and is found by a request that asked before.
func TestOrgFence_ATeamThatMovedIsAskedAboutAgain(t *testing.T) {
	ctx := context.Background()
	w := newFencedOrg(t)
	above := grn.New("acme", org.ServiceTypeGroup, "above")
	require.NoError(t, w.store.CreateGroup(ctx, org.NewGroup(above, "Above", w.org)))
	w.carry(t)
	once := func(then func(int)) int {
		w.decisions.asked, w.decisions.then = 0, then
		status, body := w.send(t, "PATCH /v1/orgs/{org}/groups/{group}", w.ownerCookie)
		require.Less(t, status, 300, body)
		return w.decisions.asked
	}
	asked := once(nil)
	assert.Equal(t, 2*asked, once(func(n int) {
		if n == 1 {
			_, err := w.store.UpdateGroup(ctx, w.team, org.GroupPatch{Parent: &above})
			require.NoError(t, err)
		}
	}))
	assert.Empty(t, outboxMarks(t, w.pool), "a move is not told to the policy service")
}

// What a team is given is given to who asks where they are in it, or in
// a project, and holds up nobody else.
func TestOrgFence_AChangeOfATeamIsOneOfWhoIsInIt(t *testing.T) {
	ctx := context.Background()
	const takes = "DELETE /v1/orgs/{org}/members/{member}"
	for name, join := range map[string]func(w *fencedOrg) error{
		"in neither":     func(*fencedOrg) error { return nil },
		"in the team":    func(w *fencedOrg) error { return w.store.AddGroupMember(ctx, w.team, w.owner) },
		"in the project": func(w *fencedOrg) error { return w.store.AddProjectMember(ctx, w.project, w.owner) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newFencedOrg(t)
			require.NoError(t, join(w))
			w.carry(t)
			require.NoError(t, w.store.PutGroupGrant(ctx, &org.GroupGrant{Group: w.team, Resource: w.project, Role: org.RoleAdmin,
				GrantedBy: w.owner, GrantedAt: time.Now().UTC()}))
			status, body := w.send(t, takes, w.ownerCookie)
			if name == "in neither" {
				assert.Less(t, status, 300, body)
			} else {
				assert.Equal(t, http.StatusConflict, status, body)
			}
		})
	}
}
