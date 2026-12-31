package machineapi_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/machine"
	"github.com/garamsh/garam-server/platform/internal/machineapi"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam-server/platform/internal/watch"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

func operatorGRN(org string) grn.GRN {
	return grn.New(org, bot.ServiceTypeOperator, "one")
}

func botGRN(org, id string) grn.GRN {
	return grn.New(org, bot.ServiceType, id)
}

func groupGRN(org, name string) grn.GRN {
	return grn.New(org, "group", name)
}

// call is one thing the surface asked the bot service for.
type call struct{ operator, subject grn.GRN }

// stateReport is one state report the surface passed on: who reported,
// about which bot, at what epoch, and the state it parsed. The state
// is kept as its string so one shape serves both kinds; which kind it
// was is the field the report was recorded in.
type stateReport struct {
	call
	epoch int
	state string
}

// botService is a bot.RecordService recording what the surface passed
// it.
type botService struct {
	err          error
	calls        []call
	provisioning []stateReport
	runtime      []stateReport
	presence     []stateReport
	// audiences is what each mint asked for.
	audiences []*grn.GRN
}

// MintAccessToken answers a token for the bot named, recording the
// caller and audience it was asked with.
func (s *botService) MintAccessToken(_ context.Context, caller, botGRN grn.GRN, audience *grn.GRN) (*bot.AccessToken, error) {
	s.calls = append(s.calls, call{operator: caller, subject: botGRN})
	s.audiences = append(s.audiences, audience)
	if s.err != nil {
		return nil, s.err
	}
	return &bot.AccessToken{Value: bot.AccessTokenPrefix + strings.Repeat("a", 64), Bot: botGRN,
		Assignee: caller, Epoch: 3, Audience: audience, ServerRootPEM: []byte("server root"),
		ExpiresAt: time.Date(2026, time.October, 9, 13, 0, 0, 0, time.UTC)}, nil
}

func (s *botService) ReportProvisioningState(_ context.Context, operator, botGRN grn.GRN, epoch int, state bot.ProvisioningState) error {
	s.provisioning = append(s.provisioning, stateReport{
		call: call{operator: operator, subject: botGRN}, epoch: epoch, state: string(state)})
	return s.err
}

func (s *botService) ReportRuntimeState(_ context.Context, caller, botGRN grn.GRN, epoch int, state bot.RuntimeState, _ bot.Fencing) error {
	s.runtime = append(s.runtime, stateReport{
		call: call{operator: caller, subject: botGRN}, epoch: epoch, state: string(state)})
	return s.err
}

func (s *botService) ReportPresence(_ context.Context, caller, botGRN grn.GRN, epoch int, doing presence.Doing, _ bot.Fencing) error {
	s.presence = append(s.presence, stateReport{
		call: call{operator: caller, subject: botGRN}, epoch: epoch, state: string(doing.Status)})
	return s.err
}

func (s *botService) ReportPlacedPresence(_ context.Context, caller, botGRN grn.GRN, doing presence.Doing) error {
	if caller != botGRN {
		return bot.ErrBotNotFound
	}
	s.presence = append(s.presence, stateReport{call: call{operator: caller, subject: botGRN}, state: string(doing.Status)})
	return s.err
}

// decider is the policydecision.Service a send is asked through, in
// memory: the sender and recipient pairs it allows and no other, and
// the answer a service that cannot decide gives. Evaluate is the whole
// of what the surface asks; the rest panics through the embedded
// interface.
type decider struct {
	policydecision.Service
	allowed map[[2]grn.GRN]bool
	err     error
	asked   []policydecision.Question
}

// allowing builds a decider that allows each sender and recipient pair
// and denies every other.
func allowing(pairs ...[2]grn.GRN) *decider {
	d := &decider{allowed: map[[2]grn.GRN]bool{}}
	for _, p := range pairs {
		d.allowed[p] = true
	}
	return d
}

func (d *decider) Evaluate(_ context.Context, q policydecision.Question) (policydecision.Decision, error) {
	d.asked = append(d.asked, q)
	if d.err != nil {
		return policydecision.Decision{}, d.err
	}
	return policydecision.Decision{Allowed: d.allowed[[2]grn.GRN{q.Subject, q.Resource}]}, nil
}

// roster is the machineapi.BotReader seam in memory: the bots
// garam holds, and the answer a store that cannot read one gives.
type roster struct {
	held map[grn.GRN]bool
	// public is the bots whose contact their organization made
	// public (ADR-0321).
	public map[grn.GRN]bool
	err    error
	asked  []grn.GRN
}

// holding builds a roster of the bots garam holds.
func holding(bots ...grn.GRN) *roster {
	r := &roster{held: map[grn.GRN]bool{}, public: map[grn.GRN]bool{}}
	for _, a := range bots {
		r.held[a] = true
	}
	return r
}

// publicly adds bots to r, each with its contact public.
func (r *roster) publicly(bots ...grn.GRN) *roster {
	for _, a := range bots {
		r.held[a], r.public[a] = true, true
	}
	return r
}

// mailed is the machineapi.MailedBots seam in memory: the registered
// and declared bots, and the answer a store that cannot read one gives.
type mailed struct {
	bots []grn.GRN
	err  error
}

// mailing builds a mailed of the registered and declared bots.
func mailing(bots ...grn.GRN) mailed { return mailed{bots: bots} }

func (m mailed) HoldsMail(_ context.Context, g grn.GRN) (bool, error) {
	return slices.Contains(m.bots, g), m.err
}

func (r *roster) Get(_ context.Context, g grn.GRN) (*bot.Bot, error) {
	r.asked = append(r.asked, g)
	if r.err != nil {
		return nil, r.err
	}
	if !r.held[g] {
		return nil, bot.ErrBotNotFound
	}
	return &bot.Bot{GRN: g, ContactPublic: r.public[g]}, nil
}

// organization returns the GRN of the org the identifier names. Orgs
// are root-owned (ADR-0001).
func organization(identifier string) grn.GRN {
	return grn.New(grn.RootOwner, "org", identifier)
}

// listenerCertificate is what garam presents, as the listener asks for
// it (machine.ServerCertificate).
type listenerCertificate tls.Certificate

// loopback is the certificate the listener terminates TLS with. What
// garam presents is not what these tests are about, so it is
// self-signed and the client below does not verify it.
func loopback(t *testing.T) listenerCertificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "garam machine listener"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	return listenerCertificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// Get answers every handshake with the one certificate above. The
// listener asks per handshake so a replaced certificate is served
// without a restart (ADR-0040); nothing replaces this one.
func (c listenerCertificate) Get() (*tls.Certificate, error) {
	certificate := tls.Certificate(c)
	return &certificate, nil
}

// listener serves the surface behind the machine listener and returns
// its URL with a client presenting a token for the caller. Everything
// below the surface is real except the services it answers from: the
// identity a handler reads is the one the listener resolved the token
// to.
func listener(t *testing.T, bots bot.RecordService, operators operator.Service, messages message.Service, watches watch.Service, decisions policydecision.Service, held machineapi.BotReader, caller grn.GRN) (string, *http.Client) {
	t.Helper()
	return serveTLS(t, machineapi.NewServer(bots, operators, messages, watches, nil, nil, nil, nil, nil, stubKeyring{}).
		WithSendPolicy(decisions, held, mailing()), caller)
}

// stubKeyID is the one key stubSigner publishes.
const stubKeyID message.KeyID = "stub-key"

// stubKeyring stands in for the message keyring, whose signatures and
// keys are exercised against the real queue and keys in
// tests/integration. It answers fixed values, so a test here reads the
// surface's rendering of them.
type stubKeyring struct{}

func (stubKeyring) Signer(context.Context) (message.Signer, error) { return stubKeyring{}, nil }

func (stubKeyring) Sign(context.Context, *message.Claim) (message.Signed, error) {
	return message.Signed{Content: "stub content", Signature: "stub.signature.value"}, nil
}

func (stubKeyring) PublishedKeys(context.Context) ([]message.PublishedKey, error) {
	return []message.PublishedKey{{ID: stubKeyID, X: make([]byte, 32), Y: make([]byte, 32)}}, nil
}

// serveTLS serves srv behind the machine listener, as listener does,
// for a test that composes the server itself, inside middlewares where
// a test names them.
func serveTLS(t *testing.T, srv *machineapi.Server, caller grn.GRN, middlewares ...machinegen.MiddlewareFunc) (string, *http.Client) {
	t.Helper()
	return serveTLSTokens(t, srv, caller, presentedTokens{}, middlewares...)
}

// presentedTokens is the machine.Tokens seam in memory: the GRN each
// live token names. One no entry names is refused.
type presentedTokens map[string]grn.GRN

func (k presentedTokens) Resolve(_ context.Context, token string) (machine.Bearer, error) {
	subject, ok := k[token]
	if !ok {
		return machine.Bearer{}, errorx.New(errorx.KindUnauthenticated, "token not live")
	}
	// A bot's token carries a serial the fence reads, as the bot
	// store answers one; an operator's carries none.
	serial := ""
	if subject.ServiceType == bot.ServiceType {
		serial = "t" + strings.Repeat("0", 32)
	}
	// An instance's token reaches what its app lists, as the instance
	// store answers it; another kind's confines nothing.
	var reach machine.Reach
	if app.IsInstanceGRN(subject) {
		reach = machine.ReachOf(nil)
		if r, ok := instanceReach[subject]; ok {
			reach = r
		}
	}
	return machine.Bearer{Subject: subject, Serial: serial, IssuedAt: time.Now().Add(-time.Minute),
		ExpiresAt: time.Now().Add(time.Hour), Reach: reach}, nil
}

// callerToken is the token the test client presents for the caller,
// on every request whose Authorization a test does not set itself.
const callerToken = "garam_at_caller"

// callerTokens answers callerToken for caller and every other token
// from base.
type callerTokens struct {
	base   machine.Tokens
	caller grn.GRN
}

func (c callerTokens) Resolve(ctx context.Context, token string) (machine.Bearer, error) {
	if token != callerToken {
		return c.base.Resolve(ctx, token)
	}
	return presentedTokens{callerToken: c.caller}.Resolve(ctx, token)
}

// presentingCaller sets the caller's token on a request that carries no
// Authorization of its own, as a caller's client does on every call.
type presentingCaller struct{ base http.RoundTripper }

func (p presentingCaller) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Header.Get("Authorization") == "" {
		r = r.Clone(r.Context())
		r.Header.Set("Authorization", machine.TokenScheme+" "+callerToken)
	}
	return p.base.RoundTrip(r)
}

// serveTLSTokens is serveTLS answering a presented token from tokens.
func serveTLSTokens(t *testing.T, srv *machineapi.Server, caller grn.GRN, tokens machine.Tokens, middlewares ...machinegen.MiddlewareFunc) (string, *http.Client) {
	t.Helper()
	served := machine.NewServer(
		callerTokens{base: tokens, caller: caller},
		nil,
		loopback(t),
		machinegen.HandlerWithOptions(srv, machinegen.StdHTTPServerOptions{
			ErrorHandlerFunc: machineapi.BindingError, Middlewares: middlewares,
		}),
	)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = served.ServeTLS(lis, "", "") }()
	t.Cleanup(func() { _ = served.Close() })

	transport := &http.Transport{TLSClientConfig: &tls.Config{
		//nolint:gosec // the listener's own certificate is not under test.
		InsecureSkipVerify: true,
		MinVersion:         tls.VersionTLS13,
	}}
	client := &http.Client{Transport: presentingCaller{base: transport}}
	t.Cleanup(transport.CloseIdleConnections)
	return "https://" + lis.Addr().String(), client
}

// do performs one request and returns the status and the body.
func do(t *testing.T, client *http.Client, method, url string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(body)
}

// TestServer_AnswersNothingToAConnectionThatAuthenticatedNobody keeps
// every handler behind the identity the listener resolved. The answer
// through the listener sits beside the refusals, because a 401 from
// every route holds as readily for a surface that answers nothing at
// all.
func TestServer_AnswersNothingToAConnectionThatAuthenticatedNobody(t *testing.T) {
	operator := operatorGRN("acme")
	bots := &botService{}
	messages := &messageService{}
	held := &roster{}
	policies := &decider{}
	url, client := listener(t, bots, nil, messages, unwatched(t), policies, held, operator)

	status, body := do(t, client, http.MethodGet, url+"/identity")
	require.Equal(t, http.StatusOK, status)
	require.JSONEq(t, `{"grn":"`+operator.String()+`"}`, body)

	// The same surface served any other way carries no identity, and no
	// handler invents one.
	relay := &announced{}
	plain := httptest.NewServer(machinegen.Handler(machineapi.NewServer(bots, nil, messages, watching(t, relay), nil, nil, nil, nil, nil, nil).
		WithSendPolicy(policies, held, mailing())))
	t.Cleanup(plain.Close)
	bot := neturl.PathEscape(botGRN("acme", "0a1b2c3d4e5f6071").String())
	routes := map[string]struct{ method, path string }{
		"identity": {http.MethodGet, "/identity"},
		"post":     {http.MethodPost, "/messages"},
		"claim":    {http.MethodPost, "/bots/" + bot + "/claims"},
		"renew":    {http.MethodPost, "/bots/" + bot + "/claims/claim-1/renewal"},
		"complete": {http.MethodPost, "/bots/" + bot + "/claims/claim-1/completion"},
		"forward":  {http.MethodPost, "/bots/" + bot + "/turn-events"},
	}
	for name, route := range routes {
		t.Run(name, func(t *testing.T) {
			status, body := do(t, plain.Client(), route.method, plain.URL+route.path)
			assert.Equal(t, http.StatusUnauthorized, status)
			assert.JSONEq(t, `{"kind":"unauthenticated","message":"no machine identity"}`, body)
		})
	}
	assert.Empty(t, bots.calls, "a request that authenticated nobody reached the service")
	assert.Empty(t, messages.calls, "a request that authenticated nobody reached the service")
	assert.Empty(t, held.asked, "a request that authenticated nobody was looked up as a bot")
	assert.Empty(t, policies.asked, "a request that authenticated nobody was decided by policy")
	assert.Empty(t, relay.made(), "a request that authenticated nobody forwarded a turn event")
}
