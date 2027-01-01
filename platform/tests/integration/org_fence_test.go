package integration_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/connection"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	"github.com/garamsh/garam-server/platform/internal/keptsecret"
	keptsecretpg "github.com/garamsh/garam-server/platform/internal/keptsecret/postgres"
	"github.com/garamsh/garam-server/platform/internal/operator"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/orgfence"
	orgfencepg "github.com/garamsh/garam-server/platform/internal/orgfence/postgres"
	orgservicepg "github.com/garamsh/garam-server/platform/internal/orgservice/postgres"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	policyfeedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/seal"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	wire "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/skilltext"
)

// askedThen answers as currentDecisions does, and has something happen
// after a question was answered and before what it was asked for is
// written.
type askedThen struct {
	*currentDecisions
	counting sync.Mutex
	asked    int
	then     func(asked int)
	// told is what happens after some were answered together.
	told func(qs []policydecision.Question)
}

// Evaluations answers several questions, of which those about putting a
// bot in the project count as one: a seat's rights are asked about so.
func (a *askedThen) Evaluations(ctx context.Context, qs []policydecision.Question) ([]policydecision.Decision, error) {
	out, err := a.currentDecisions.Evaluations(ctx, qs)
	if slices.ContainsFunc(qs, func(q policydecision.Question) bool { return q.Action == org.ActionProjectMemberAdd }) {
		a.answered()
	}
	if a.told != nil {
		a.told(qs)
	}
	return out, err
}

func (a *askedThen) Evaluate(ctx context.Context, q policydecision.Question) (policydecision.Decision, error) {
	d, err := a.currentDecisions.Evaluate(ctx, q)
	a.answered()
	return d, err
}

func (a *askedThen) answered() {
	a.counting.Lock()
	a.asked++
	asked := a.asked
	a.counting.Unlock()
	if a.then != nil {
		a.then(asked)
	}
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
	relayed                *relayed
	beforeToken            func()
	connections            *connectionStack
	admin, apart, resting  grn.GRN
	ownerCookie, adminOnes *http.Cookie
	// newKey is a public key no app has yet.
	newKey string
	// kept is where secrets wait, and keptID one that waits for the
	// owner.
	kept   *keptsecretpg.Store
	keptID string
}

func newFencedOrg(t *testing.T) *fencedOrg {
	t.Helper()
	ctx := context.Background()
	w := &fencedOrg{lockedOrg: newLockedOrg(t)}
	// The connections say who acts, as the server's do.
	w.pool = connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.PrepareConn = orgchange.Prepare })
	w.store = orgsOn(w.pool)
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
	bots := botpg.New(w.pool, keySpace(t, w.pool))
	require.NoError(t, bots.KeepReport(ctx, w.place, bot.Report{ObservedAt: time.Now(),
		Connector: bot.ReportConnector{Version: "0.18.0", Mode: "apply", Namespaces: []string{"team-a"},
			Definitions: &bot.ReportDefinitions{Release: bot.DeclarationsRelease}},
		Declarations: []bot.DeclarationOutcome{}, Objects: []bot.ReportedObject{},
		Routes: []wire.Route{{Name: "claude", Hosts: []string{"api.anthropic.com"},
			LLM:   &wire.RouteLLM{Provider: "anthropic", AllowedModels: []string{"claude-sonnet-4-5"}},
			Ready: wire.RouteReady{Status: wire.RouteReadyTrue, Reason: "Accepted"}}}}))
	w.connections = connectionStackOver(t, w.pool, w.org, grn.Org("globex"))
	apps := apppg.New(w.pool)
	other, err := app.NewApp(w.org, app.Registration{Slug: "other", Name: "Other", Instances: app.InstancesOne}, grn.Actions())
	require.NoError(t, err)
	_, err = apps.CreateApp(ctx, other)
	require.NoError(t, err)
	w.newKey, err = connectorKeys(t)[1].JWK()
	require.NoError(t, err)
	// The switch of a service is set once the tasks are moved.
	execSQL(t, w.pool, `INSERT INTO task_moving (org_grn, moved_at) VALUES ($1, now())
		ON CONFLICT (org_grn) DO UPDATE SET moved_at = now()`, w.org.String())
	startFeed(t, w.pool)
	w.carry(t)
	execSQL(t, w.pool, `DELETE FROM org_marks`) // as of marks that were carried long ago

	w.kept = keptsecretpg.New(w.pool, keySpace(t, w.pool))
	w.keptID = w.keep(t, keptsecret.CreateInvitation, "grn:acme//invitation/one",
		`{"invitation":{"token":"`+w.invitation.Token+`","role":"member"}}`)
	w.decisions = &askedThen{currentDecisions: newCurrentDecisions(w.pool)}
	w.writes, w.relayed = orgfencepg.New(w.pool, time.Minute), &relayed{}
	sessions := authnpg.NewSessionStore(w.pool)
	fence := orgfence.New(w.writes, 300*time.Millisecond).WithPages(w.skills)
	w.metrics = prometheus.NewRegistry()
	require.NoError(t, fence.RegisterMetrics(w.metrics))
	w.srv = api.NewServer(userpg.New(w.pool), w.store, nil, operatorpg.New(w.pool), nil, sessions, nil, nil, nil, nil, w.decisions,
		cli.NewAuthorityService(w.pool, w.decisions), api.Config{SessionTTL: time.Hour, TokenURL: testTokenURL}).
		WithPolicyRelay(orgfence.Counted(w.relayed, w.writes)).
		WithMemberships(policyfeedpg.NewStore(w.pool)).
		WithApps(apppg.New(w.pool), overtakenTokens{apppg.New(w.pool), w}, bots, bots, bots).
		WithTrustPolicies(bots).
		WithRegistrations(w.registrations).
		WithBotRecords(botrecordpg.New(w.pool), bots).
		WithConnections(w.connections.service).
		WithSeats(w.seats).
		WithKeptSecrets(w.kept).
		WithCowork(w.skills).
		WithErasing(erasuresOn(w.pool)).
		WithSkills(w.skills).
		WithServices(orgservicepg.New(w.pool)).
		WithTasks(taskpg.New(keySpace(t, w.pool).Scoped(seal.Tasks))).
		WithPublicSkills(publicSkills(t, publicEntry("refunds", publicBody))).
		WithFence(fence).
		WithChanges(orgchange.Recorder(w.pool), orgchange.Numbers(w.pool))
	// In the order `serve api` runs them.
	around := append([]apigen.MiddlewareFunc{w.srv.Managing}, cli.APIMiddlewares(func(next http.Handler) http.Handler { return next })...)
	browser := httptest.NewServer(apigen.HandlerWithOptions(w.srv, apigen.StdHTTPServerOptions{
		Middlewares: around, ErrorHandlerFunc: api.BindingError}))
	t.Cleanup(browser.Close)
	w.url = browser.URL
	w.ownerCookie, w.adminOnes = w.session(t, w.owner), w.session(t, w.admin)
	return w
}

// keep keeps a secret for the owner.
func (w *fencedOrg) keep(t *testing.T, op keptsecret.Operation, of, answer string) string {
	t.Helper()
	kept, err := w.kept.Keep(context.Background(), keptsecret.New{
		Org: w.org, For: w.owner, Bot: scopedGRN("acme", "bot", "helper"),
		Operation: op, Of: of, Answer: []byte(answer),
	})
	require.NoError(t, err)
	return kept.ID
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

// relayed is a policy service that takes each write of an installation's
// permits, and counts them. then happens at each, before it is answered.
type relayed struct {
	policyrelay.Service
	writes int
	then   func(write int)
}

func (r *relayed) wrote() {
	r.writes++
	if r.then != nil {
		r.then(r.writes)
	}
}

func (r *relayed) Create(context.Context, policyrelay.Write, string, policyrelay.Body) error {
	r.wrote()
	return nil
}

func (r *relayed) Activate(context.Context, policyrelay.Write) error { return nil }

func (r *relayed) CheckMembership(context.Context, policyrelay.Write, []policyfeed.Entry) error {
	return nil
}

func (r *relayed) Delete(context.Context, policyrelay.Write) error {
	r.wrote()
	return nil
}

func (r *relayed) Purge(context.Context, policyrelay.Purge) ([]string, error) {
	r.wrote()
	return nil, nil
}

// Naming implements policyrelay.Service: no stored rule names anything
// here.
func (r *relayed) Naming(context.Context, grn.GRN, grn.GRN, ...grn.GRN) ([]policyrelay.Named, bool, error) {
	return nil, false, nil
}

// writePolicy is a write of the policy service that was asked for and
// answered.
func (w *fencedOrg) writePolicy(t *testing.T) {
	t.Helper()
	_, done, err := w.writes.Begin(context.Background(), w.org)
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

func (carries) SendCarried(context.Context, []policyfeed.OrgCarried) ([]policyfeed.OrgCarried, error) {
	return nil, nil
}

// managingRequests is one request of each operation that manages an organization,
// by its route.
func managingRequests(w *fencedOrg) map[string]struct{ path, body string } {
	esc := func(g grn.GRN) string { return url.PathEscape(g.String()) }
	member := `{"memberGrn":"` + w.apart.String() + `"}`
	place := "/installations/" + connectorSlug + "/instances/" + w.place.Identifier
	declarations := place + "/declarations"
	const terms = `{"name":"Reviewer","job":"Reviews","instructions":"Read each one."}`
	declared := func(name string) string {
		return `{"object":{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot","metadata":{"namespace":"team-a","name":"` + name + `"},
			"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code","model":"claude-sonnet-4-5"}}}}`
	}
	return map[string]struct{ path, body string }{
		"PATCH /v1/orgs/{org}":                                      {"", `{"name":"New"}`},
		"PATCH /v1/orgs/{org}/members/{member}":                     {"/members/" + esc(w.member), `{"role":"admin"}`},
		"DELETE /v1/orgs/{org}/members/{member}":                    {"/members/" + esc(w.member), ""},
		"PUT /v1/orgs/{org}/members/{member}/suspension":            {"/members/" + esc(w.member) + "/suspension", ""},
		"DELETE /v1/orgs/{org}/members/{member}/suspension":         {"/members/" + esc(w.resting) + "/suspension", ""},
		"POST /v1/orgs/{org}/leave":                                 {"/leave", ""},
		"POST /v1/orgs/{org}/kept-secrets/{keptSecret}/take":        {"/kept-secrets/" + w.keptID + "/take", ""},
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

		"POST /v1/orgs/{org}/installations/{installation}/instances/{instance}/declarations":                 {declarations, declared("new")},
		"PUT /v1/orgs/{org}/installations/{installation}/instances/{instance}/declarations/{declaration}":    {declarations + "/rev", declared("reviewer")},
		"DELETE /v1/orgs/{org}/installations/{installation}/instances/{instance}/declarations/{declaration}": {declarations + "/rev", ""},

		"PUT /v1/orgs/{org}/bots/{bot}/switch-off":               {"/bots/rev/switch-off", ""},
		"DELETE /v1/orgs/{org}/bots/{bot}/switch-off":            {"/bots/rev/switch-off", ""},
		"PUT /v1/orgs/{org}/connections/{connection}/allow-list": {"/connections/tracker/allow-list", `{"allBots":true,"bots":[]}`},
		"DELETE /v1/orgs/{org}/connections/{connection}":         {"/connections/tracker", ""},
		"PUT /v1/orgs/{org}/trust-policy":                        {"/trust-policy", `{"requireSignature":true,"cosign":{"publicKeys":["-----BEGIN PUBLIC KEY-----\nk\n-----END PUBLIC KEY-----\n"]}}`},
		"DELETE /v1/orgs/{org}/trust-policy":                     {"/trust-policy", ""},
		"PUT /v1/orgs/{org}/services":                            {"/services", `{"name":"cowork","on":false}`},

		"POST /v1/orgs/{org}/apps":                    {"/apps", `{"slug":"charts","name":"Charts","instances":"one"}`},
		"PATCH /v1/orgs/{org}/apps/{app}":             {"/apps/reports", `{"requestedActions":[]}`},
		"DELETE /v1/orgs/{org}/apps/{app}":            {"/apps/reports", ""},
		"POST /v1/orgs/{org}/apps/{app}/keys":         {"/apps/reports/keys", `{"jwk":` + w.newKey + `}`},
		"DELETE /v1/orgs/{org}/apps/{app}/keys/{kid}": {"/apps/reports/keys/" + w.appKey, ""},

		"POST /v1/orgs/{org}/installations":                              {"/installations", `{"app":"other"}`},
		"DELETE /v1/orgs/{org}/installations/{installation}":             {"/installations/reports", ""},
		"POST /v1/orgs/{org}/installations/{installation}/accept":        {"/installations/reports/accept", `{"actions":[]}`},
		"PUT /v1/orgs/{org}/installations/{installation}/bot-hosting":    {"/installations/" + connectorSlug + "/bot-hosting", ""},
		"DELETE /v1/orgs/{org}/installations/{installation}/bot-hosting": {"/installations/" + connectorSlug + "/bot-hosting", ""},

		"POST /v1/orgs/{org}/installations/{installation}/instances":                               {"/installations/reports/instances", `{}`},
		"PATCH /v1/orgs/{org}/installations/{installation}/instances/{instance}":                   {place, `{"name":"New"}`},
		"DELETE /v1/orgs/{org}/installations/{installation}/instances/{instance}":                  {place, ""},
		"POST /v1/orgs/{org}/installations/{installation}/instances/{instance}/registration-token": {place + "/registration-token", ""},
		"DELETE /v1/orgs/{org}/installations/{installation}/instances/{instance}/keys/{kid}":       {place + "/keys/" + w.appKey, ""},

		"POST /v1/orgs/{org}/operators":                         {"/operators", `{"identifier":"new"}`},
		"PATCH /v1/orgs/{org}/operators/{operator}":             {"/operators/hosted", `{"name":"New"}`},
		"DELETE /v1/orgs/{org}/operators/{operator}":            {"/operators/hosted", ""},
		"PUT /v1/orgs/{org}/operators/{operator}/manager":       {"/operators/hosted/manager", `{"manager":"` + w.manager.String() + `"}`},
		"POST /v1/orgs/{org}/operators/{operator}/keys":         {"/operators/hosted/keys", `{"rotation":"planned"}`},
		"DELETE /v1/orgs/{org}/operators/{operator}/keys/{kid}": {"/operators/hosted/keys/" + w.operatorKey.KID, ""},
		"PUT /v1/orgs/{org}/operators/{operator}/delegation": {"/operators/hosted/delegation",
			`{"requestId":"second","expectedGrantId":"grant-1","operations":["` + string(operator.OperationBotCreate) + `"],
			"controllers":["` + w.manager.String() + `"],"expiresAt":"` + time.Now().Add(time.Hour).UTC().Format(time.RFC3339) + `"}`},
		"DELETE /v1/orgs/{org}/operators/{operator}/delegation":       {"/operators/hosted/delegation", `{"grantId":"grant-1"}`},
		"PUT /v1/orgs/{org}/operators/{operator}/control-endpoint":    {"/operators/hosted/control-endpoint", `{"url":"https://control.example"}`},
		"DELETE /v1/orgs/{org}/operators/{operator}/control-endpoint": {"/operators/hosted/control-endpoint", ""},

		"POST /v1/orgs/{org}/seats":                         {"/seats", `{"terms":` + terms + `}`},
		"PATCH /v1/orgs/{org}/seats/{seat}":                 {"/seats/" + w.open.Identifier, `{"about":"Reads."}`},
		"DELETE /v1/orgs/{org}/seats/{seat}":                {"/seats/" + w.open.Identifier + "?version=1", ""},
		"PUT /v1/orgs/{org}/seats/{seat}/terms":             {"/seats/" + w.open.Identifier + "/terms", `{"version":1,"terms":` + terms + `}`},
		"DELETE /v1/orgs/{org}/seats/{seat}/bot":            {"/seats/" + w.filled.Identifier + "/bot?bot=" + esc(w.seated), ""},
		"POST /v1/orgs/{org}/seats/{seat}/rights":           {"/seats/" + w.open.Identifier + "/rights", `{"kind":"team","resource":"` + w.team.String() + `"}`},
		"DELETE /v1/orgs/{org}/seats/{seat}/rights/{right}": {"/seats/" + w.open.Identifier + "/rights/" + w.right, ""},
		"POST /v1/orgs/{org}/seat-requests": {"/seat-requests",
			`{"seat":"` + w.open.String() + `","version":1,"member":"` + w.apart.String() + `","rights":["` + w.right + `"]}`},
		"DELETE /v1/orgs/{org}/seat-requests/{request}": {"/seat-requests/" + w.asked + "?version=1", ""},
		"POST /v1/orgs/{org}/seat-requests/{request}/acceptance": {"/seat-requests/" + w.asked + "/acceptance",
			`{"version":1,"isolation":"isolated","pc":{"id":"pc-laptop","name":"Laptop"}}`},
		"POST /v1/orgs/{org}/seat-applications/{request}/approval": {"/seat-applications/" + w.applied + "/approval", `{"version":1,"rights":[]}`},
		"POST /v1/orgs/{org}/seat-applications/{request}/refusal":  {"/seat-applications/" + w.applied + "/refusal", `{"version":1}`},

		"POST /v1/orgs/{org}/registered-bots/{bot}/approval": {"/registered-bots/" + w.offered.Identifier + "/approval", `{"soulVersion":1}`},
		"DELETE /v1/orgs/{org}/registered-bots/{bot}":        {"/registered-bots/" + w.offered.Identifier, ""},

		"POST /v1/orgs/{org}/skills/public": {"/skills/public",
			`{"skill":"refunds","version":1,"sha256":"` + skilltext.Sum(publicBody) + `","language":"en","target":{"all":true}}`},
		"POST /v1/orgs/{org}/skills/{skill}/versions": {"/skills/" + w.written + "/versions", `{"pageVersion":2,"seen":0,"target":{"all":true}}`},
		"PATCH /v1/orgs/{org}/skills/{skill}":         {"/skills/" + w.given, `{"on":false}`},
		"DELETE /v1/orgs/{org}/skills/{skill}":        {"/skills/" + w.pageless, ""},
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
// alone. What was overtaken had the policy service write nothing.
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
			run := func(then func(w *fencedOrg)) (asked, relayed int) {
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
				return w.decisions.asked, w.relayed.writes
			}
			once, writes := run(nil)
			require.Positive(t, once)
			rule, writesByRule := run(func(w *fencedOrg) { w.writePolicy(t) })
			caller, writesByCaller := run(func(w *fencedOrg) {
				execSQL(t, w.pool, `INSERT INTO project_members (project_grn, member_grn) VALUES ($1, $2)`, w.project.String(), w.owner.String())
				w.carry(t)
			})
			assert.Equal(t, 2*once, caller, "who asks was changed meanwhile")
			assert.Equal(t, [2]int{writes, writes}, [2]int{writesByRule, writesByCaller}, "the policy service wrote for an overtaken attempt")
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

// tells keeps what the policy service is told of how far each organization
// was carried, or fails with err. It has the number kept of each from
// before, where that is over 0.
type tells struct {
	carries
	told *[]policyfeed.OrgCarried
	err  error
	kept int64
}

func (s tells) SendCarried(_ context.Context, orgs []policyfeed.OrgCarried) (ahead []policyfeed.OrgCarried, err error) {
	if s.err != nil {
		return nil, s.err
	}
	*s.told = append(*s.told, orgs...)
	for _, o := range orgs {
		if s.kept > o.Number {
			ahead = append(ahead, policyfeed.OrgCarried{Org: o.Org, Number: s.kept})
		}
	}
	return ahead, nil
}

// The policy service is told up to which number every change was carried,
// after the pass that carried the last of them, and not of one that is
// carried before an earlier one.
func TestOrgFence_ThePolicyServiceIsToldHowFarItWasCarried(t *testing.T) {
	ctx := context.Background()
	w := newFencedOrg(t)
	feed := policyfeedpg.NewStore(w.pool)
	marks := func() (n int64) {
		require.NoError(t, w.pool.QueryRow(ctx, `SELECT marks FROM org_fences WHERE org_grn = $1`, w.org.String()).Scan(&n))
		return n
	}
	change := func(g grn.GRN, role org.Role) {
		_, err := w.store.SetMemberRole(ctx, w.org, g, role, "")
		require.NoError(t, err)
	}
	pass := func(limit int, err error) []policyfeed.OrgCarried {
		var told []policyfeed.OrgCarried
		_, failed := feed.Deliver(ctx, limit, tells{told: &told, err: err})
		require.NoError(t, failed, "a number that is not told fails no pass")
		return told
	}
	upTo := func(n int64) []policyfeed.OrgCarried {
		return []policyfeed.OrgCarried{{Org: w.org.String(), Number: n}}
	}
	first, second := w.apart, w.member // as a pass orders their marks
	if first.String() > second.String() {
		first, second = second, first
	}
	change(first, org.RoleOwner)
	pass(policyfeed.BatchLimit, nil)
	before := marks()

	change(second, org.RoleAdmin)
	change(first, org.RoleAdmin)
	require.Equal(t, before+2, marks())
	assert.Empty(t, pass(1, nil), "the later change was carried and the earlier one not")
	change(second, org.RoleMember)
	assert.Empty(t, pass(1, errorx.New(errorx.KindUnavailable, "x")), "the policy service did not answer")
	assert.Equal(t, upTo(before+3), pass(policyfeed.BatchLimit, nil))
	assert.Empty(t, pass(policyfeed.BatchLimit, nil), "told a second time")

	change(second, org.RoleAdmin)
	change(first, org.RoleMember)
	change(second, org.RoleMember)
	require.Equal(t, before+6, marks())
	assert.Empty(t, pass(1, nil), "of a thing that changed twice the first change was not carried")
	assert.Empty(t, pass(policyfeed.BatchLimit, errorx.New(errorx.KindUnimplemented, "x")), "a policy service of before")
	assert.Equal(t, upTo(before+6), pass(policyfeed.BatchLimit, nil))
}

// A write names the last change of its writer, or of a team or a project
// they are in, that is on its way. That of nobody else holds it up.
func TestOrgFence_AWriteNamesTheChangeOfItsWriterThatIsOnItsWay(t *testing.T) {
	ctx := context.Background()
	w := newFencedOrg(t)
	needs := func(who ...grn.GRN) bool {
		n, done, err := w.writes.Begin(ctx, w.org, who...)
		require.NoError(t, err)
		done()
		if n == 0 {
			return false
		}
		var marks int64
		require.NoError(t, w.pool.QueryRow(ctx, `SELECT marks FROM org_fences WHERE org_grn = $1`, w.org.String()).Scan(&marks))
		assert.Equal(t, marks, n)
		return true
	}
	require.False(t, needs(w.member))

	_, err := w.store.SetMemberRole(ctx, w.org, w.apart, org.RoleAdmin, "")
	require.NoError(t, err)
	assert.True(t, needs(w.apart))
	assert.False(t, needs(w.member), "another's change holds a write up")
	assert.False(t, needs(), "a write of nobody's rests on a change")
	require.NoError(t, w.store.PutGroupGrant(ctx, &org.GroupGrant{Group: w.team, Resource: w.project, Role: org.RoleAdmin,
		GrantedBy: w.owner, GrantedAt: time.Now().UTC()}))
	assert.True(t, needs(w.member), "a change of their team")

	_, err = policyfeedpg.NewStore(w.pool).Deliver(ctx, policyfeed.BatchLimit, carries{refuse: map[string]bool{w.apart.String(): true}})
	require.NoError(t, err)
	assert.False(t, needs(w.member))
	assert.False(t, needs(w.apart), "a change that was refused for good is waited for")
}

// What a writer has lost is named by their write until the policy service was
// told of it, however they lost it.
func TestOrgFence_AWriteNamesWhatItsWriterLost(t *testing.T) {
	ctx := context.Background()
	for name, lose := range map[string]func(w *fencedOrg) error{
		"they are removed from the organization": func(w *fencedOrg) error { return w.store.RemoveMember(ctx, w.org, w.member, "") },
		"they are suspended": func(w *fencedOrg) error {
			_, err := w.store.SuspendMember(ctx, w.org, w.member, "")
			return err
		},
		"they are taken out of a team":    func(w *fencedOrg) error { return w.store.RemoveGroupMember(ctx, w.team, w.member) },
		"they are taken out of a project": func(w *fencedOrg) error { return w.store.RemoveProjectMember(ctx, w.project, w.member) },
		"their team is deleted":           func(w *fencedOrg) error { return w.store.DeleteGroup(ctx, w.team) },
		"their team's grant is taken":     func(w *fencedOrg) error { return w.store.DeleteGroupGrant(ctx, w.team, w.project) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newFencedOrg(t)
			needs := func(who grn.GRN) int64 {
				n, done, err := w.writes.Begin(ctx, w.org, who)
				require.NoError(t, err)
				done()
				return n
			}
			require.Zero(t, needs(w.member))
			before := w.count(t, "marks")
			require.NoError(t, lose(w))
			assert.Greater(t, needs(w.member), before)
			assert.Zero(t, needs(w.apart), "another's loss holds a write up")
			w.carry(t)
			assert.Zero(t, needs(w.member))
		})
	}
}

// count is a number org_fences keeps of the organization.
func (w *fencedOrg) count(t *testing.T, column string) (n int64) {
	t.Helper()
	require.NoError(t, w.pool.QueryRow(context.Background(),
		`SELECT `+column+` FROM org_fences WHERE org_grn = $1`, w.org.String()).Scan(&n))
	return n
}

// A feed that is stopped throws away what it had not carried, and tells
// nobody it was. Once it starts, every right waits to be told again.
func TestOrgFence_AFeedThatStartsAgainTellsNothingItThrewAway(t *testing.T) {
	ctx := context.Background()
	w := newFencedOrg(t)
	feed, turn := policyfeedpg.NewStore(w.pool), policyfeedpg.New(w.pool)
	var told []policyfeed.OrgCarried
	pass := func(limit int) []policyfeed.OrgCarried {
		told = nil
		_, err := feed.Deliver(ctx, limit, tells{told: &told})
		require.NoError(t, err)
		return told
	}
	before := w.count(t, "told")
	_, err := w.store.SetMemberRole(ctx, w.org, w.member, org.RoleAdmin, "")
	require.NoError(t, err)
	lost := w.count(t, "marks")
	require.Greater(t, lost, before)

	_, err = turn.Stop(ctx)
	require.NoError(t, err)
	assert.Empty(t, pass(policyfeed.BatchLimit), "a feed that is off told how far it was")
	_, err = turn.Start(ctx)
	require.NoError(t, err)

	rows, err := w.pool.Query(ctx, `SELECT DISTINCT replace(entity_type, 'Iam::', '') FROM org_marks WHERE generation IS NOT NULL ORDER BY 1`)
	require.NoError(t, err)
	kinds, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	assert.Equal(t, []string{"Bot", "BotLink", "Installation", "Instance", "Operator", "Project", "RoleLink", "ScopedRoleLink", "Team", "TeamLink", "User"}, kinds)
	for _, who := range []grn.GRN{w.member, w.apart, w.admin} {
		n, done, err := w.writes.Begin(ctx, w.org, who)
		require.NoError(t, err)
		done()
		assert.Greater(t, n, lost, "%s", who)
	}
	assert.Empty(t, pass(1), "told before the rights were carried again")
	assert.Equal(t, before, w.count(t, "told"))
	assert.Equal(t, []policyfeed.OrgCarried{{Org: w.org.String(), Number: w.count(t, "marks")}}, pass(policyfeed.BatchLimit))
}

// A platform whose database was set back counts on from what the policy
// service was told before, and takes no change as carried by that.
func TestOrgFence_ACountThatWasSetBackGoesOnFromWhatWasTold(t *testing.T) {
	ctx := context.Background()
	w := newFencedOrg(t)
	feed := policyfeedpg.NewStore(w.pool)
	const kept = 5000
	var told []policyfeed.OrgCarried
	pass := func(limit int) {
		told = nil
		_, err := feed.Deliver(ctx, limit, tells{told: &told, kept: kept})
		require.NoError(t, err)
	}
	needs := func(who grn.GRN) int64 {
		n, done, err := w.writes.Begin(ctx, w.org, who)
		require.NoError(t, err)
		done()
		return n
	}
	// The first is carried, and tells the number; the second still waits.
	first, second := w.apart, w.member
	if first.String() > second.String() {
		first, second = second, first
	}
	for _, g := range []grn.GRN{first, second} {
		_, err := w.store.SetMemberRole(ctx, w.org, g, org.RoleAdmin, "")
		require.NoError(t, err)
	}
	waiting := needs(second)
	require.Less(t, waiting, int64(kept))

	pass(1)
	require.Equal(t, []policyfeed.OrgCarried{{Org: w.org.String(), Number: waiting - 1}}, told)
	assert.Equal(t, int64(kept+1), w.count(t, "marks"))
	assert.Equal(t, waiting-1, w.count(t, "told"), "what was raised is taken for what was told")
	assert.Equal(t, int64(kept+1), needs(second), "a write names a number the service was told before its change was carried")
	assert.Zero(t, needs(first))

	_, err := w.store.SetMemberRole(ctx, w.org, first, org.RoleMember, "")
	require.NoError(t, err)
	assert.Equal(t, int64(kept+2), needs(first))
	pass(1)
	assert.Empty(t, told, "told over a change that still waits")

	pass(policyfeed.BatchLimit)
	assert.Equal(t, []policyfeed.OrgCarried{{Org: w.org.String(), Number: kept + 2}}, told)
	assert.Equal(t, int64(kept+2), w.count(t, "marks"))
	assert.Equal(t, int64(kept+2), w.count(t, "told"))
}

// slowToTell has something happen while the policy service is told how far
// the organizations were carried.
type slowToTell struct {
	tells
	meanwhile func()
}

func (s slowToTell) SendCarried(ctx context.Context, orgs []policyfeed.OrgCarried) ([]policyfeed.OrgCarried, error) {
	s.meanwhile()
	return s.tells.SendCarried(ctx, orgs)
}

// Of two passes at once, the one that told less ends last, and what was
// told stays the higher number.
func TestOrgFence_OfTwoPassesAtOnceTheHigherNumberStays(t *testing.T) {
	ctx := context.Background()
	w := newFencedOrg(t)
	feed := policyfeedpg.NewStore(w.pool)
	change := func(role org.Role) {
		_, err := w.store.SetMemberRole(ctx, w.org, w.member, role, "")
		require.NoError(t, err)
	}
	change(org.RoleAdmin)
	lower := w.count(t, "marks")
	var late, early []policyfeed.OrgCarried
	_, err := feed.Deliver(ctx, policyfeed.BatchLimit, slowToTell{tells{told: &late}, func() {
		change(org.RoleMember)
		_, err := feed.Deliver(ctx, policyfeed.BatchLimit, tells{told: &early})
		require.NoError(t, err)
	}})
	require.NoError(t, err)
	require.Equal(t, []policyfeed.OrgCarried{{Org: w.org.String(), Number: lower}}, late)
	require.Equal(t, []policyfeed.OrgCarried{{Org: w.org.String(), Number: lower + 1}}, early)
	assert.Equal(t, lower+1, w.count(t, "told"))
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

// A provider's code is good once, so a connection's write alone is asked
// about after it was exchanged, and again where it was overtaken.
func TestOrgFence_AConnectionIsAskedAboutAfterItsProviderAnswered(t *testing.T) {
	ctx := context.Background()
	connect := func(t *testing.T, w *fencedOrg, cookie *http.Cookie, who grn.GRN) string {
		t.Helper()
		started, err := w.connections.service.Start(ctx, w.org, who, "fresh", "tracker", nil)
		require.NoError(t, err)
		state, code := w.connections.provider.consent(t, started)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet,
			w.url+"/v1/connections/callback?"+url.Values{"state": {state}, "code": {code}}.Encode(), nil)
		require.NoError(t, err)
		req.AddCookie(cookie)
		res, err := http.DefaultTransport.RoundTrip(req)
		require.NoError(t, err)
		require.NoError(t, res.Body.Close())
		require.Equal(t, http.StatusFound, res.StatusCode)
		return res.Header.Get("Location")
	}
	held := func(t *testing.T, w *fencedOrg) int {
		return countRows(t, w.pool, `SELECT count(*) FROM connections WHERE name = 'fresh'`)
	}

	t.Run("who may not any more", func(t *testing.T) {
		w := newFencedOrg(t)
		w.connections.provider.meanwhile = func() {
			_, err := w.store.SetMemberRole(ctx, w.org, w.admin, org.RoleMember, "")
			assert.NoError(t, err)
			w.carry(t)
		}
		assert.Contains(t, connect(t, w, w.adminOnes, w.admin), "result=failed")
		assert.Zero(t, held(t, w))
		assert.Empty(t, w.connections.provider.revoked, "the organization's other connection may end with it")
	})
	for name, meanwhile := range map[string]func(w *fencedOrg){
		"nobody keeps the tokens of who may not": func(w *fencedOrg) { w.decisions.forbid(w.admin, org.ActionConnectionManage) },
		"nobody keeps the tokens of a busy organization": func(w *fencedOrg) {
			w.decisions.then = func(int) { w.writePolicy(t) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newFencedOrg(t)
			require.NoError(t, w.connections.service.Disconnect(ctx, w.org, "tracker", w.owner))
			w.connections.provider.revoked = nil
			w.connections.provider.meanwhile = func() { meanwhile(w) }
			assert.Contains(t, connect(t, w, w.adminOnes, w.admin), "result=failed")
			assert.Zero(t, held(t, w))
			secrets := w.connections.provider.secrets
			assert.Equal(t, []string{secrets[len(secrets)-1]}, w.connections.provider.revoked)
		})
	}
	t.Run("overtaken", func(t *testing.T) {
		w := newFencedOrg(t)
		exchanges := 0
		w.connections.provider.meanwhile = func() { exchanges++ }
		// The first question comes before the exchange.
		w.decisions.then = func(asked int) {
			if asked == 2 {
				w.writePolicy(t)
			}
		}
		assert.Contains(t, connect(t, w, w.adminOnes, w.admin), "result=connected")
		assert.Equal(t, 1, held(t, w))
		assert.Equal(t, 3, w.decisions.asked)
		assert.Equal(t, 1, exchanges)
	})
}

// A renewal keeps a connection while its provider answers. A change of
// the connection waits for that without the organization, and is held to
// what it asked once more when it goes on.
func TestOrgFence_ARenewalKeepsNobodyElseWaiting(t *testing.T) {
	const route = "PUT /v1/orgs/{org}/connections/{connection}/allow-list"
	ctx := context.Background()
	w := newFencedOrg(t)
	renewing, answered := make(chan struct{}), make(chan struct{})
	answer := sync.OnceFunc(func() { close(answered) })
	defer answer()
	renewed := make(chan error, 1)
	go func() {
		_, _, err := connectionpg.New(w.pool).Renew(ctx, w.org, "tracker", func(connection.Record, connection.Sealed) (connection.Renewal, error) {
			close(renewing)
			<-answered
			return connection.Renewal{}, nil
		})
		renewed <- err
	}()
	<-renewing

	changed := make(chan string, 1)
	go func() {
		status, body := w.send(t, route, w.ownerCookie)
		changed <- http.StatusText(status) + " " + body
	}()
	require.Eventually(t, func() bool {
		return countRows(t, w.pool, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%SetConnectionAllowAll%'`) == 1
	}, 5*time.Second, 5*time.Millisecond, "the change did not wait for the renewal")
	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	require.NoError(t, w.store.CreateGroup(bounded, org.NewGroup(grn.New("acme", org.ServiceTypeGroup, "ops"), "Ops", w.org)),
		"the organization waited for a provider")
	w.writePolicy(t)
	select {
	case got := <-changed:
		t.Fatal("the change did not wait for the renewal: ", got)
	default:
	}
	answer()
	require.NoError(t, <-renewed)
	assert.Contains(t, <-changed, "OK ")
	assert.Equal(t, 2, w.decisions.asked, "a rule was written while it waited")
}

// A declared bot is one of its organization: a change of it waits until
// the policy service was told of its declaration, and one of another bot
// does not.
func TestOrgFence_ADeclaredBotIsWaitedFor(t *testing.T) {
	const route = "DELETE /v1/orgs/{org}/bots/{bot}/switch-off"
	for id, want := range map[string]int{"rev": http.StatusConflict, "other": http.StatusOK} {
		t.Run(id, func(t *testing.T) {
			w := newFencedOrg(t)
			s := botpg.New(w.pool, keySpace(t, w.pool))
			_, _, err := s.Declare(context.Background(), w.place, "other", object(t, "other"))
			require.NoError(t, err)
			w.carry(t)
			execSQL(t, w.pool, `UPDATE bot_declarations SET tombstoned = tombstoned WHERE id = $1`, id)
			status, body := w.send(t, route, w.ownerCookie)
			assert.Equal(t, want, status, body)
			w.carry(t)
			status, body = w.send(t, route, w.ownerCookie)
			assert.Equal(t, http.StatusOK, status, body)
		})
	}
}

// What is asked about one of the organization's machines rests on it: a
// step waits until the policy service was told of that one, and not of
// another. Each change is written as its row is, so that the marks are
// the triggers' own.
func TestOrgFence_AStepOnAMachineRestsOnIt(t *testing.T) {
	const (
		key      = "POST /v1/orgs/{org}/operators/{operator}/keys"
		delegate = "PUT /v1/orgs/{org}/operators/{operator}/delegation"
		declare  = "POST /v1/orgs/{org}/installations/{installation}/instances/{instance}/declarations"
	)
	hosted := func(t *testing.T, w *fencedOrg) {
		execSQL(t, w.pool, `UPDATE operator_delegations SET ended_at = ended_at WHERE operator_grn = $1`, w.hosted.String())
	}
	another := func(t *testing.T, w *fencedOrg) { register(t, operatorpg.New(w.pool), "another") }
	made := func(t *testing.T, w *fencedOrg) grn.GRN { return instancesOf(t, w.pool, w.connector, 1)[0] }
	for name, tt := range map[string]struct {
		route  string
		change func(t *testing.T, w *fencedOrg)
		busy   bool
	}{
		"a key of the operator that changed":        {key, hosted, true},
		"a key while another operator changed":      {key, another, false},
		"a delegation to the operator that changed": {delegate, hosted, true},
		"a delegation while another changed":        {delegate, another, false},
		"a declaration on the instance just made":   {declare, func(t *testing.T, w *fencedOrg) { w.place = made(t, w) }, true},
		"a declaration while another was made":      {declare, func(t *testing.T, w *fencedOrg) { made(t, w) }, false},
		"a declaration where the installation changed": {declare, func(t *testing.T, w *fencedOrg) {
			execSQL(t, w.pool, `UPDATE installations SET revoked_at = revoked_at WHERE grn = $1`, w.connector.GRN.String())
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newFencedOrg(t)
			tt.change(t, w)
			require.NotEmpty(t, outboxMarks(t, w.pool), "nothing is to be told")
			status, body := w.send(t, tt.route, w.ownerCookie)
			if !tt.busy {
				assert.Less(t, status, 300, body)
				return
			}
			assert.Equal(t, http.StatusConflict, status, body)
			assert.Contains(t, body, `"org.busy"`)

			w.carry(t)
			_, body = w.send(t, tt.route, w.ownerCookie)
			assert.NotContains(t, body, `"org.busy"`)
		})
	}
}

// ADR-0473 decision 4: taking a kept machine's token asks what the
// machine holds, which the request's question rests on.
func TestOrgFence_AKeptTokenOfAMachineIsTaken(t *testing.T) {
	w := newFencedOrg(t)
	status, body := w.send(t,
		"POST /v1/orgs/{org}/installations/{installation}/instances/{instance}/registration-token", w.ownerCookie)
	require.Equal(t, http.StatusCreated, status, body)
	w.keptID = w.keep(t, keptsecret.ReissueInstanceRegistrationToken, w.place.String(),
		`{"registrationToken":`+body+`}`)
	status, body = w.send(t, "POST /v1/orgs/{org}/kept-secrets/{keptSecret}/take", w.ownerCookie)
	assert.Equal(t, http.StatusOK, status, body)
}

// A transaction that was given up and is run again is held to the same
// question again.
func TestOrgFence_ARunThatWasGivenUpIsHeldAgain(t *testing.T) {
	for name, tt := range map[string]struct {
		between func(w *fencedOrg)
		moved   bool
	}{
		"nothing changed":                    {func(*fencedOrg) {}, false},
		"a rule was written between the two": {func(w *fencedOrg) { w.writePolicy(t) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newFencedOrg(t)
			fence := orgfence.New(w.writes, time.Second)
			moved := false
			err := fence.Run(context.Background(), w.org, false, func(ctx context.Context, c *orgfence.Change) {
				if moved {
					return
				}
				require.NoError(t, fence.Ask(ctx, []grn.GRN{w.owner}))
				hold := orgfencepg.Holding(w.org)
				run := func() error {
					tx, err := w.pool.Begin(ctx)
					require.NoError(t, err)
					defer func() { _ = tx.Rollback(ctx) }()
					return hold(ctx, tx)
				}
				require.NoError(t, run())
				tt.between(w)
				err := run()
				moved = c.Moved()
				assert.Equal(t, tt.moved, err != nil)
			})
			require.NoError(t, err)
			assert.Equal(t, tt.moved, moved)
		})
	}
}
