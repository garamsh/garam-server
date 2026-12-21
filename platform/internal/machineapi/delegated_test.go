package machineapi_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/machineapi"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	botreg "github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/grn"
)

const garamIdentifier = "https://garam.test/api"

var (
	deskOwner     = grn.New(grn.RootOwner, "user", "ada")
	deskBot       = grn.New(grn.RootOwner, "bot", "pc-1")
	deskDev       = grn.New("acme", "instance", "one")
	deskOtherPeer = grn.New(grn.RootOwner, "bot", "peer-2")
	deskPeer      = grn.New(grn.RootOwner, "bot", "peer-1")
	clusterPeer   = grn.New("acme", "bot", "decl-b")
)

type noRegistrations struct{}

func (noRegistrations) Get(context.Context, grn.GRN) (*botreg.Bot, error) {
	return nil, botreg.ErrBotNotFound
}

type noMembers struct{}

func (noMembers) GetMember(context.Context, grn.GRN, grn.GRN) (*org.Membership, error) {
	return nil, org.ErrMemberNotFound
}

// personalBots holds deskBot as deskOwner's, switched off where off.
type personalBots struct{ off bool }

func (p personalBots) GetPersonal(_ context.Context, g grn.GRN) (botrecord.PersonalBot, error) {
	if g != deskBot {
		return botrecord.PersonalBot{}, botrecord.ErrBotNotFound
	}
	return botrecord.PersonalBot{GRN: g, Owner: deskOwner}, nil
}

func (p personalBots) SwitchedOff(context.Context, grn.GRN, grn.GRN) (bool, error) { return p.off, nil }

// deskSessions holds the session a desktop's token stands behind, or
// none where cut.
type deskSessions struct{ cut bool }

func (deskSessions) Get(context.Context, string) (*authn.Session, error) {
	return nil, authn.ErrSessionNotFound
}

func (s deskSessions) GetByID(_ context.Context, id string) (*authn.Session, error) {
	if s.cut || id != "sid-desk" {
		return nil, authn.ErrSessionNotFound
	}
	return &authn.Session{User: deskOwner, ID: id, Kind: authn.SessionCLI, ExpiresAt: time.Now().Add(time.Hour)}, nil
}

// delegatedServer is the machine listener accepting the desktop's
// delegated token, with the switches the test sets.
type delegatedServer struct {
	base     string
	client   *http.Client
	key      *dpoptest.Key
	token    string
	messages *messageService
	events   *credentialEvents
	policy   *decider
	// clusterToken is the token of a bot an organization declares, for
	// the organization, and declared whether its declaration is live.
	clusterToken string
	declared     *placedBot
	bots         *connectionClusters
}

// placedBot is the declaration of the organization's one bot.
type placedBot struct{ live bool }

func (d *placedBot) BotPlace(context.Context, grn.GRN) (grn.GRN, error) {
	if !d.live {
		return grn.GRN{}, bot.ErrBotNotFound
	}
	return connectedGRN, nil
}

func serveDelegated(t *testing.T, sessions deskSessions, off bool) delegatedServer {
	t.Helper()
	return serveDelegatedWith(t, sessions, off, "iam:message.send")
}

// serveDelegatedWith is serveDelegated for a token granted scope.
func serveDelegatedWith(t *testing.T, sessions deskSessions, off bool, scope ...string) delegatedServer {
	t.Helper()
	turns := &chatTurns{handed: map[string]bool{}, claimed: map[string]chat.Turn{}, replies: map[string]string{}}
	recipient := deskPeer
	return serveDelegatedServing(t, sessions, off, turns, allowing([2]grn.GRN{deskOwner, recipient}), scope...)
}

// serveDelegatedServing is serveDelegatedWith over the chat turns and
// the policy decisions the test holds.
func serveDelegatedServing(t *testing.T, sessions deskSessions, off bool, turns *chatTurns, policy *decider,
	scope ...string) delegatedServer {
	t.Helper()
	signing := newMachineKey(t)
	store, declared := dpoptest.NewStore(nil), &placedBot{}
	proofs := dpop.NewVerifier(store, nil)
	issuer, err := identity.NewIssuer(garamIdentifier, signing, sessions, nil,
		identity.WithDPoP(proofs), identity.WithBotOwners(noRegistrations{}, noMembers{}, personalBots{off: off}),
		identity.WithDevices(connectedInstances{}), identity.WithPlacedBots(declared))
	require.NoError(t, err)
	key := dpoptest.NewKey(t)
	// The token is issued while everything stands and read after the
	// switches were set.
	signedBy, err := identity.NewIssuer(garamIdentifier, signing, deskSessions{}, nil,
		identity.WithBotOwners(noRegistrations{}, noMembers{}, personalBots{}))
	require.NoError(t, err)
	issued, err := signedBy.IssueDelegation(context.Background(), identity.Delegation{
		Owner: deskOwner, Bot: deskBot, Audience: garamIdentifier, Scope: scope,
		ClientID: deskDev.String(), SessionID: "sid-desk", KeyThumbprint: key.Thumbprint(t),
		Lifetime: signer.MaxDelegationLifetime,
	})
	require.NoError(t, err)
	cluster, err := signedBy.IssueDelegation(context.Background(), identity.Delegation{
		Owner: clusterOwner, Bot: clusterBot, Audience: garamIdentifier, Scope: scope,
		ClientID: connectedGRN.String(), KeyThumbprint: key.Thumbprint(t), Lifetime: signer.MaxDelegationLifetime,
	})
	require.NoError(t, err)

	messages, events := &messageService{}, &credentialEvents{}
	bots := &connectionClusters{}
	srv := machineapi.NewServer(&botService{}, nil, messages, unwatched(t), nil, nil, nil, nil, nil, stubKeyring{}).
		WithInstances(nil, bots, operator.TokenEndpoint{}, mailboxOrigin).
		WithIdentity(issuer, nil).
		WithSendPolicy(policy, holding(deskPeer, deskOtherPeer, clusterPeer)).
		WithCredentialAudit(events).
		WithChatTurns(turns)
	base, client := serveTLS(t, srv, connectedGRN)
	return delegatedServer{base: base, client: client, key: key, token: issued.Token, clusterToken: cluster.Token, declared: declared,
		messages: messages, events: events, policy: policy, bots: bots}
}

func newMachineKey(t *testing.T) *signer.Key {
	t.Helper()
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	key, err := signer.ParseKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	require.NoError(t, err)
	return key
}

// do sends a request to path as the desktop's bot presents token, with
// a proof by proving for path's URL at the listener's origin.
func (d delegatedServer) do(t *testing.T, method, path, body string, proving *dpoptest.Key) (int, string, string) {
	t.Helper()
	req, err := http.NewRequest(method, d.base+path, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Authorization", dpop.TokenType+" "+d.token)
	claims := dpoptest.Claims(method, mailboxOrigin+path, time.Now())
	claims["ath"] = dpop.TokenHash(d.token)
	req.Header.Set(dpop.Header, proving.Sign(t, proving.Header(t), claims))
	resp, err := d.client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(raw), resp.Header.Get("WWW-Authenticate")
}

// TestPollBotMailbox_AcceptsTheDelegatedTokenAsTheBot holds that the
// mailbox takes the bot's delegated token beside a proof of its key
// (ADR-0374 decision 1): the queue is polled as the bot, and a proof of
// another key reaches nothing.
func TestPollBotMailbox_AcceptsTheDelegatedTokenAsTheBot(t *testing.T) {
	d := serveDelegated(t, deskSessions{}, false)
	path := mailboxOf(deskBot)

	status, _, challenge := d.do(t, http.MethodPost, path, "", dpoptest.NewKey(t))
	assert.Equal(t, http.StatusUnauthorized, status, "a proof of another key")
	assert.NotEmpty(t, challenge)
	assert.Empty(t, d.messages.calls)

	status, _, _ = d.do(t, http.MethodPost, path, "", d.key)
	assert.Equal(t, http.StatusNoContent, status, "control: a proof of its key")
	require.Len(t, d.messages.calls, 1)
	assert.Equal(t, deskBot, d.messages.calls[0].caller)
}

// TestPollBotMailbox_RefusesADelegatedTokenWhoseSwitchWasThrown holds
// the three switches, each read on the request (ADR-0374 decision 2),
// and that the refusal is recorded as a refused use of the bot's
// delegation naming its owner (decision 3).
func TestPollBotMailbox_RefusesADelegatedTokenWhoseSwitchWasThrown(t *testing.T) {
	for name, tc := range map[string]struct {
		sessions deskSessions
		off      bool
	}{
		"a cut device":       {deskSessions{cut: true}, false},
		"a switched-off bot": {deskSessions{}, true},
	} {
		d := serveDelegated(t, tc.sessions, tc.off)
		status, _, _ := d.do(t, http.MethodPost, mailboxOf(deskBot), "", d.key)
		assert.Equal(t, http.StatusUnauthorized, status, name)
		assert.Empty(t, d.messages.calls, name)
		recorded := d.events.all()
		require.Len(t, recorded, 1, name)
		assert.Equal(t, deskBot, recorded[0].Subject(), name)
		assert.Equal(t, audit.ActionUse, recorded[0].Action(), name)
		assert.Equal(t, audit.OutcomeRefused, recorded[0].Outcome(), name)
		named, ok := recorded[0].Delegation()
		require.True(t, ok, name)
		assert.Equal(t, deskOwner, named.Owner, name)
	}
}

// TestPostMessage_AsksThePolicyOfTheOwnerWithTheBotAsActor holds that
// a message the bot posts with its delegated token is asked with the
// owner as subject and the bot as actor (ADR-0374 decision 4), and is
// refused where the owner is denied.
func TestPostMessage_AsksThePolicyOfTheOwnerWithTheBotAsActor(t *testing.T) {
	d := serveDelegated(t, deskSessions{}, false)
	recipient := deskPeer

	status, body, _ := d.do(t, http.MethodPost, "/messages",
		`{"recipient":"`+recipient.String()+`","idempotencyKey":"k-1","body":"hello"}`, d.key)
	require.Equal(t, http.StatusCreated, status, body)
	require.NotEmpty(t, d.policy.asked)
	for _, q := range d.policy.asked {
		assert.Equal(t, deskOwner, q.Subject)
		assert.Equal(t, deskBot, q.Actor)
	}
	require.Len(t, d.messages.calls, 1)
	assert.Equal(t, deskBot, d.messages.calls[0].caller)

	status, body, _ = d.do(t, http.MethodPost, "/messages",
		`{"recipient":"`+deskOtherPeer.String()+`","idempotencyKey":"k-2","body":"hello"}`, d.key)
	assert.Equal(t, http.StatusForbidden, status, "an owner the policy denies: "+body)
}

// TestBotRoutes_ADelegatedTokenIsHeldToTheActionOfTheRoute holds the
// token's scope against each machine route (ADR-0374 decision 2): a
// token without iam:message.send is refused with insufficient_scope
// and reaches no service, and the same route answers the token that
// holds it.
func TestBotRoutes_ADelegatedTokenIsHeldToTheActionOfTheRoute(t *testing.T) {
	routes := map[string]struct{ path, body string }{
		"poll": {mailboxOf(deskBot), ""},
		"ack":  {mailboxOf(deskBot) + "/ack?cursor=c-1", ""},
		"post": {"/messages", `{"recipient":"` + deskOtherPeer.String() + `","idempotencyKey":"k-1","body":"hello"}`},
	}
	for name, route := range routes {
		d := serveDelegatedWith(t, deskSessions{}, false, "iam:document.read")
		status, body, challenge := d.do(t, http.MethodPost, route.path, route.body, d.key)
		assert.Equal(t, http.StatusForbidden, status, name+": "+body)
		assert.Equal(t, `DPoP error="insufficient_scope"`, challenge, name)
		assert.Empty(t, d.messages.calls, name)
		recorded := d.events.all()
		require.Len(t, recorded, 1, name+": a refused use is recorded")
		assert.Equal(t, deskBot, recorded[0].Subject(), name)
	}
}

// TestBotMailbox_ABotsTokenIsRefusedOnAnotherBotsMailbox holds that a
// delegated token reads and acknowledges its own bot's mailbox alone,
// whatever the recipient the path names.
func TestBotMailbox_ABotsTokenIsRefusedOnAnotherBotsMailbox(t *testing.T) {
	d := serveDelegated(t, deskSessions{}, false)
	other := mailboxOf(deskOtherPeer)
	for name, path := range map[string]string{"poll": other, "ack": other + "/ack?cursor=c-1"} {
		status, _, _ := d.do(t, http.MethodPost, path, "", d.key)
		assert.Equal(t, http.StatusForbidden, status, name)
	}
	assert.Empty(t, d.messages.calls, "another bot's mailbox is never read")

	status, _, _ := d.do(t, http.MethodPost, mailboxOf(deskBot), "", d.key)
	assert.Equal(t, http.StatusNoContent, status, "control: its own mailbox")
	require.Len(t, d.messages.calls, 1)
}

// TestPostMessage_ABotThePolicyServiceRefusesIsReadInGaramsRecords
// holds the same at a message's send: 403 where the declaration of the
// refused bot was deleted, and 503 where it is live or the service was
// not reached.
func TestPostMessage_ABotThePolicyServiceRefusesIsReadInGaramsRecords(t *testing.T) {
	d := serveDelegated(t, deskSessions{}, false)
	d.token = d.clusterToken
	body := `{"recipient":"` + clusterPeer.String() + `","idempotencyKey":"k-1","body":"hello"}`

	d.policy.err = policydecision.ErrActorNotSubjects
	status, answer, _ := d.do(t, http.MethodPost, "/messages", body, d.key)
	assert.Equal(t, http.StatusForbidden, status, "deleted: "+answer)

	d.declared.live = true
	status, answer, _ = d.do(t, http.MethodPost, "/messages", body, d.key)
	assert.Equal(t, http.StatusServiceUnavailable, status, "not heard of: "+answer)

	d.declared.live, d.policy.err = false, errors.New("policy service unreachable")
	status, answer, _ = d.do(t, http.MethodPost, "/messages", body, d.key)
	assert.Equal(t, http.StatusServiceUnavailable, status, "not reached: "+answer)
	assert.Empty(t, d.messages.calls)
}
