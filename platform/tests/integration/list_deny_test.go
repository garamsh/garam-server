package integration_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	feedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/teammail"
	teammailpg "github.com/garamsh/garam-server/platform/internal/teammail/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// listStack is the browser-facing listener over real Postgres and a
// real policy engine, with the stores every org-gated list reads. acme
// holds two owners: ada, whom a test denies one object, and dan, the
// control the Deny does not reach.
type listStack struct {
	url            string
	pool           *pgxpool.Pool
	acme           grn.GRN
	orgs           *orgpg.Store
	bots           *botpg.ExecutionStore
	ada, dan       *http.Cookie
	adaGRN, danGRN grn.GRN
	decisions      *currentDecisions
	// relay stands for the policy service's list of policies, which the
	// search reads through the relay: the service is not started here,
	// and list_policy_test.go holds the search against the real one.
	relay *listedPolicies
}

// listedPolicies is the policy relay as far as a list reads it: the
// policies a test has had it hold, answered whole. Any other method
// is not one these tests call and panics on the nil interface.
type listedPolicies struct {
	policyrelay.Service
	held []policyrelay.Policy
}

// A change of who is in what is allowed, since none of these is a guardrail.
func (l *listedPolicies) CheckMembership(context.Context, policyrelay.Write, []policyfeed.Entry) error {
	return nil
}

// Naming implements policyrelay.Service: no stored rule names anything
// here.
func (l *listedPolicies) Naming(context.Context, grn.GRN, grn.GRN, ...grn.GRN) ([]policyrelay.Named, bool, error) {
	return nil, false, nil
}

func (l *listedPolicies) List(context.Context, grn.GRN, grn.GRN) ([]policyrelay.Policy, error) {
	return slices.Clone(l.held), nil
}

func newListStack(t *testing.T) *listStack {
	t.Helper()
	ctx := context.Background()
	p := pool(t)
	orgs := orgpg.New(p)
	users := userpg.New(p)
	acme := orgRootGRN("acme")
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(acme, "acme")))
	session := func(id string) (*http.Cookie, grn.GRN) {
		g := grn.New(grn.RootOwner, user.ServiceType, id)
		require.NoError(t, users.Create(ctx, user.New(g, id)))
		require.NoError(t, orgs.AddMember(ctx, org.NewMembership(acme, g, org.RoleOwner)))
		token, err := authn.NewToken()
		require.NoError(t, err)
		require.NoError(t, authnpg.NewSessionStore(p).Create(ctx, token, authn.NewSession(g, time.Hour)))
		return &http.Cookie{Name: "garam_session", Value: token}, g
	}
	decisions := newCurrentDecisions(p)
	s := &listStack{pool: p, acme: acme, orgs: orgs, bots: botpg.NewExecutionStore(p), decisions: decisions, relay: &listedPolicies{}}
	s.ada, s.adaGRN = session("ada")
	s.dan, s.danGRN = session("dan")

	srv := api.NewServer(users, orgs, s.bots, nil, nil,
		authnpg.NewSessionStore(p), nil, nil, nil, nil, decisions, cli.NewAuthorityService(p, decisions),
		api.Config{SessionTTL: time.Hour}).WithPolicyRelay(s.relay).WithMemberships(feedpg.NewStore(p)).
		WithTeamMail(teammail.NewService(teammailpg.New(p, keySpace(t, p))))
	browser := httptest.NewServer(apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{ErrorHandlerFunc: api.BindingError}))
	t.Cleanup(browser.Close)
	s.url = browser.URL
	return s
}

// get makes one GET as cookie and answers the status and body.
func (s *listStack) get(t *testing.T, path string, query url.Values, cookie *http.Cookie) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, s.url+path+"?"+query.Encode(), nil)
	require.NoError(t, err)
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(body)
}

// listed lists path as cookie with query and answers the GRNs of the
// objects answered, in order.
func (s *listStack) listed(t *testing.T, path string, query url.Values, cookie *http.Cookie) []string {
	t.Helper()
	out, _ := s.page(t, path, query, cookie)
	return out
}

// page is one page of the list at path: the GRNs it holds, in the
// order answered, and the next page's token. A page holds its entries
// under the one field beside nextPageToken.
func (s *listStack) page(t *testing.T, path string, query url.Values, cookie *http.Cookie) ([]string, *string) {
	t.Helper()
	status, body := s.get(t, path, query, cookie)
	require.Equal(t, http.StatusOK, status, body)
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(body), &fields))
	var next *string
	if raw, ok := fields["nextPageToken"]; ok {
		require.NoError(t, json.Unmarshal(raw, &next))
		delete(fields, "nextPageToken")
	}
	require.Len(t, fields, 1, "a page holds one list: %s", body)
	var objects []struct {
		Grn string `json:"grn"`
	}
	for _, raw := range fields {
		require.NoError(t, json.Unmarshal(raw, &objects))
	}
	out := make([]string, 0, len(objects))
	for _, o := range objects {
		out = append(out, o.Grn)
	}
	return out, next
}

// listKind is one org-gated list of addressable objects: its path, the
// read each of its objects is answered on, and how a test seeds one
// object of it. An object's own read is at the list's path and the
// object's identifier. The policies list is not here: the service
// decides a policy's read on the organization (ADR-0171 item 7), so it
// cannot hide one policy alone, and list_policy_test.go holds it.
type listKind struct {
	name   string
	path   string
	query  url.Values
	action string
	seed   func(t *testing.T, s *listStack, name string) grn.GRN
}

func listKinds() []listKind {
	return []listKind{
		{name: "groups", path: "/v1/orgs/acme/groups", action: org.ActionGroupRead, seed: seedListGroup},
		{name: "the caller's own groups", path: "/v1/orgs/acme/groups", query: url.Values{"member": {"me"}},
			action: org.ActionGroupRead, seed: seedListGroup},
		{name: "projects", path: "/v1/orgs/acme/projects", action: org.ActionProjectRead, seed: seedListProject},
		{name: "bots", path: "/v1/orgs/acme/bots", action: org.ActionBotRead,
			seed: func(t *testing.T, s *listStack, _ string) grn.GRN { return seedBot(t, s.bots, s.acme) }},
	}
}

// seedListGroup creates a group both owners belong to, so member=me
// lists it for either.
func seedListGroup(t *testing.T, s *listStack, name string) grn.GRN {
	t.Helper()
	g := grn.New("acme", org.ServiceTypeGroup, name)
	require.NoError(t, s.orgs.CreateGroup(context.Background(), org.NewGroup(g, name, s.acme)))
	for _, m := range []grn.GRN{s.adaGRN, s.danGRN} {
		require.NoError(t, s.orgs.AddGroupMember(context.Background(), g, m))
	}
	return g
}

// seedListProject creates a project ada belongs to, holding the admin
// role, so a project's own statements reach her through it.
func seedListProject(t *testing.T, s *listStack, name string) grn.GRN {
	t.Helper()
	g := grn.New("acme", org.ServiceTypeProject, name)
	require.NoError(t, s.orgs.CreateProject(context.Background(), org.NewProject(g, name, s.acme, string(org.RoleAdmin))))
	require.NoError(t, s.orgs.AddProjectMember(context.Background(), g, s.adaGRN))
	return g
}

// TestLists_ADenyOnOneObjectHidesThatObjectAlone seeds three objects of
// each list and refuses ada the read of the middle one alone, as the
// policy service does (ADR-0172). Her list before the refusal holds
// all three, which is the setup read back and the control that the
// list is what narrows. After it, her list is dan's without that
// object, and dan's still holds it: the refusal hid one object from
// one caller. Reading the hidden object itself is refused, so the list
// and the read agree.
func TestLists_ADenyOnOneObjectHidesThatObjectAlone(t *testing.T) {
	for _, k := range listKinds() {
		t.Run(k.name, func(t *testing.T) {
			s := newListStack(t)
			first, hidden, last := k.seed(t, s, "a-first"), k.seed(t, s, "b-hidden"), k.seed(t, s, "c-last")
			before := s.listed(t, k.path, k.query, s.ada)
			require.Subset(t, before, []string{first.String(), hidden.String(), last.String()}, "control, before the refusal")

			s.decisions.forbidOn(s.adaGRN, k.action, hidden)

			control := s.listed(t, k.path, k.query, s.dan)
			require.Contains(t, control, hidden.String(), "the refusal does not reach dan")
			want := slices.DeleteFunc(slices.Clone(control), func(g string) bool { return g == hidden.String() })
			assert.Equal(t, want, s.listed(t, k.path, k.query, s.ada), "ada's list is dan's without the refused object")

			status, body := s.get(t, k.path+"/"+hidden.Identifier, nil, s.ada)
			assert.Equal(t, http.StatusForbidden, status, "the read of the hidden object refuses as the list hides it: %s", body)
			status, body = s.get(t, k.path+"/"+first.Identifier, nil, s.ada)
			assert.Equal(t, http.StatusOK, status, "control: a sibling reads: %s", body)
		})
	}
}

// TestLists_AFilteredPageCanBeShortWithMoreAfterIt pages ada's groups
// two at a time with the middle of three denied: the first page holds
// one group and the second the last, so a short page is not the end
// and no group is skipped or repeated across the two.
func TestLists_AFilteredPageCanBeShortWithMoreAfterIt(t *testing.T) {
	s := newListStack(t)
	first, hidden, last := seedListGroup(t, s, "a-first"), seedListGroup(t, s, "b-hidden"), seedListGroup(t, s, "c-last")
	page := url.Values{"pageSize": {"2"}}
	require.Equal(t, []string{first.String(), hidden.String()}, s.listed(t, "/v1/orgs/acme/groups", page, s.ada),
		"control, before the Deny: a full page")

	s.decisions.forbidOn(s.adaGRN, org.ActionGroupRead, hidden)

	short, next := s.page(t, "/v1/orgs/acme/groups", page, s.ada)
	assert.Equal(t, []string{first.String()}, short, "a short first page")
	require.NotNil(t, next, "with more after it")
	page.Set("pageToken", *next)
	rest, next := s.page(t, "/v1/orgs/acme/groups", page, s.ada)
	assert.Equal(t, []string{last.String()}, rest, "which the token reaches")
	assert.Nil(t, next)
}
