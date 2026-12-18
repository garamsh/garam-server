package machineapi_test

import (
	"context"
	"net/http"
	neturl "net/url"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/machineapi"
	"github.com/garamsh/garam/lib/grn"
)

// clusterStore is the default cluster's store in memory: the instances
// it holds, the default ones among them, and the registered operator.
type clusterStore struct {
	registered grn.GRN
	instances  map[grn.GRN]bool // instance → whether it is a default one
}

func (s clusterStore) DefaultClusterOperator(context.Context) (grn.GRN, error) {
	if s.registered == (grn.GRN{}) {
		return grn.GRN{}, app.ErrNotDefaultClusterOperator
	}
	return s.registered, nil
}

func (clusterStore) SetDefaultClusterOperator(context.Context, grn.GRN) error { return nil }

func (s clusterStore) ListDefaultInstances(_ context.Context, cursor string, limit int) ([]*app.Instance, error) {
	var all []string
	for g, isDefault := range s.instances {
		if isDefault && g.String() > cursor {
			all = append(all, g.String())
		}
	}
	sort.Strings(all)
	if len(all) > limit {
		all = all[:limit]
	}
	out := make([]*app.Instance, 0, len(all))
	for _, raw := range all {
		g, _ := grn.Parse(raw)
		out = append(out, &app.Instance{GRN: g, Organization: grn.Org(g.Organization)})
	}
	return out, nil
}

func (s clusterStore) GetInstance(_ context.Context, g grn.GRN) (*app.Instance, error) {
	if _, ok := s.instances[g]; !ok {
		return nil, app.ErrInstanceNotFound
	}
	return &app.Instance{GRN: g, Organization: grn.Org(g.Organization)}, nil
}

func (s clusterStore) IsDefaultInstance(_ context.Context, g grn.GRN) (bool, error) {
	return s.instances[g], nil
}

// tokenStore holds the registration tokens issued, by instance.
type tokenStore struct {
	app.CredentialStore
	mu     sync.Mutex
	issued []grn.GRN
}

func (s *tokenStore) IssueRegistrationToken(_ context.Context, g grn.GRN, _ string, ttl time.Duration) (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.issued = append(s.issued, g)
	return time.Now().Add(ttl), nil
}

// credentialEvents records the credential events written.
type credentialEvents struct {
	mu     sync.Mutex
	events []audit.Credential
}

func (e *credentialEvents) RecordCredential(_ context.Context, c audit.Credential) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, c)
	return nil
}

func defaultInstance(org, id string) grn.GRN { return grn.New(org, app.InstanceType, id) }

// TestServer_ServesTheDefaultClusterToTheDeploymentsOperatorOnly holds
// ADR-0246 decision 3: the operator the deployment registered lists the
// default instances in pages and obtains a token for one; an
// organization's own operator, a person-like caller and every caller
// where none is registered are 403, an instance that is not the
// default cluster's is 404, and each token and each refusal is an
// event in the instance's organization.
func TestServer_ServesTheDefaultClusterToTheDeploymentsOperatorOnly(t *testing.T) {
	deployment := operatorGRN("platform")
	own := operatorGRN("acme")
	a, b, c := defaultInstance("acme", "0000000000000001"), defaultInstance("globex", "0000000000000002"),
		defaultInstance("initech", "0000000000000003")
	own1 := defaultInstance("acme", "00000000000000ff")
	store := clusterStore{registered: deployment, instances: map[grn.GRN]bool{a: true, b: true, c: true, own1: false}}

	serve := func(caller grn.GRN, store clusterStore) (string, *http.Client, *tokenStore, *credentialEvents) {
		tokens, events := &tokenStore{}, &credentialEvents{}
		url, client := serveTLS(t, machineapi.NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, stubKeyring{}).
			WithCredentialAudit(events).WithDefaultCluster(app.NewDefaultCluster(store, tokens)), caller)
		return url, client, tokens, events
	}
	tokenPath := func(g grn.GRN) string {
		return "/default-cluster/instances/" + neturl.PathEscape(g.String()) + "/registration-token"
	}

	url, client, tokens, events := serve(deployment, store)
	status, body := send(t, client, http.MethodGet, url+"/default-cluster/instances?limit=2", "")
	require.Equal(t, http.StatusOK, status, body)
	assert.Contains(t, body, a.String())
	assert.Contains(t, body, b.String())
	assert.NotContains(t, body, c.String(), "the third is on the next page")
	assert.NotContains(t, body, own1.String(), "an organization's own instance is not the default's")
	assert.Contains(t, body, `"next":"`+b.String()+`"`)

	status, body = send(t, client, http.MethodGet, url+"/default-cluster/instances?limit=2&after="+neturl.QueryEscape(b.String()), "")
	require.Equal(t, http.StatusOK, status, body)
	assert.Contains(t, body, c.String())
	assert.NotContains(t, body, `"next"`, "the last page names no next")
	status, _ = send(t, client, http.MethodGet, url+"/default-cluster/instances?limit=0", "")
	assert.Equal(t, http.StatusBadRequest, status)

	status, body = send(t, client, http.MethodPost, url+tokenPath(b), "")
	require.Equal(t, http.StatusCreated, status, body)
	assert.Contains(t, body, `"registrationToken"`)
	assert.Equal(t, []grn.GRN{b}, tokens.issued)
	require.Len(t, events.events, 1)
	assert.Equal(t, b, events.events[0].Subject(), "the event is the instance's, in its organization")
	assert.Equal(t, audit.OutcomeIssued, events.events[0].Outcome())

	status, _ = send(t, client, http.MethodPost, url+tokenPath(own1), "")
	assert.Equal(t, http.StatusNotFound, status, "an instance of an organization's own installation")
	status, _ = send(t, client, http.MethodPost, url+tokenPath(defaultInstance("acme", "ffffffffffffffff")), "")
	assert.Equal(t, http.StatusNotFound, status, "an instance that does not exist")
	assert.Len(t, tokens.issued, 1, "neither 404 issued a token")

	for name, refused := range map[string]struct {
		caller grn.GRN
		store  clusterStore
	}{
		"an organization's own operator": {own, store},
		"a person":                       {grn.New("acme", "user", "alice"), store},
		"no operator registered":         {deployment, clusterStore{instances: store.instances}},
	} {
		url, client, tokens, events := serve(refused.caller, refused.store)
		status, _ = send(t, client, http.MethodGet, url+"/default-cluster/instances", "")
		assert.Equal(t, http.StatusForbidden, status, name+": list")
		status, _ = send(t, client, http.MethodPost, url+tokenPath(b), "")
		assert.Equal(t, http.StatusForbidden, status, name+": token")
		assert.Empty(t, tokens.issued, name+": no token")
		require.Len(t, events.events, 1, name+": the refused token request is audited, the list is not")
		assert.Equal(t, audit.OutcomeRefused, events.events[0].Outcome())
		assert.Equal(t, b, events.events[0].Subject())

		status, _ = send(t, client, http.MethodPost, url+tokenPath(defaultInstance("globex", "ffffffffffffffff")), "")
		assert.Equal(t, http.StatusNotFound, status, name+": a refused caller naming an instance that does not exist")
		status, _ = send(t, client, http.MethodPost, url+tokenPath(own1), "")
		assert.Equal(t, http.StatusNotFound, status, name+": a refused caller naming an organization's own instance")
		assert.Len(t, events.events, 1, name+": neither 404 wrote an event into any organization's audit")
		assert.Empty(t, tokens.issued, name+": still no token")
	}
}

// TestServer_AnswersTheDefaultClusterUnavailableWhereItIsOff holds
// ADR-0325 decision 1 at the machine listener: a server given no default
// cluster, as `serve machine` builds one with GARAM_DEFAULT_CLUSTER
// unset, answers both routes 503 to the operator the deployment
// registered, issuing no token and writing no event. The same caller
// against a server given it is the control.
func TestServer_AnswersTheDefaultClusterUnavailableWhereItIsOff(t *testing.T) {
	deployment := operatorGRN("platform")
	a := defaultInstance("acme", "0000000000000001")
	store := clusterStore{registered: deployment, instances: map[grn.GRN]bool{a: true}}
	tokenPath := "/default-cluster/instances/" + neturl.PathEscape(a.String()) + "/registration-token"

	for _, on := range []bool{true, false} {
		tokens, events := &tokenStore{}, &credentialEvents{}
		srv := machineapi.NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, stubKeyring{}).WithCredentialAudit(events)
		if on {
			srv.WithDefaultCluster(app.NewDefaultCluster(store, tokens))
		}
		url, client := serveTLS(t, srv, deployment)

		list, body := send(t, client, http.MethodGet, url+"/default-cluster/instances", "")
		token, _ := send(t, client, http.MethodPost, url+tokenPath, "")
		if on {
			assert.Equal(t, http.StatusOK, list, body)
			assert.Equal(t, http.StatusCreated, token)
			assert.Len(t, tokens.issued, 1)
			continue
		}
		assert.Equal(t, http.StatusServiceUnavailable, list, body)
		assert.Equal(t, http.StatusServiceUnavailable, token)
		assert.Empty(t, tokens.issued, "no token")
		assert.Empty(t, events.events, "no event")
	}
}
