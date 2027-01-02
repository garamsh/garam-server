package api_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// TestPartiesOf_ABotActingByItsDelegatedTokenIsAskedWithItsOwner holds
// that the question about a bot that presented a delegated token names
// the owner as subject and the bot as actor, so the policy service
// allows only where both are allowed, and that everyone else is asked
// as themselves with no actor (ADR-0374 decision 4).
func TestPartiesOf_ABotActingByItsDelegatedTokenIsAskedWithItsOwner(t *testing.T) {
	owner := grn.New(grn.RootOwner, "user", "ada")
	bot := grn.New(grn.RootOwner, "bot", "pc-1")

	assert.Equal(t, policydecision.Question{Subject: owner, Actor: bot},
		api.PartiesOf(&user.User{GRN: bot, OnBehalfOf: owner}))
	declared := grn.New("acme", "bot", "decl-a")
	assert.Equal(t, policydecision.Question{Subject: grn.Org("acme"), Actor: declared},
		api.PartiesOf(&user.User{GRN: declared, OnBehalfOf: grn.Org("acme")}),
		"an organization as owner is asked about beside its bot")
	assert.Equal(t, policydecision.Question{Subject: owner},
		api.PartiesOf(&user.User{GRN: owner}), "a person is no actor")
	assert.Equal(t, policydecision.Question{Subject: bot},
		api.PartiesOf(&user.User{GRN: bot}), "a bot with its own credential acts as itself")
}

// deskSession is the one session a desktop's delegated token stands
// behind, which is cut where gone.
type deskSession struct {
	owner grn.GRN
	gone  bool
	// cut, where set, says whether the session was cut since.
	cut *atomic.Bool
	// unkeyed, where set, says whether its device's key was taken since.
	unkeyed *atomic.Bool
}

func (deskSession) Get(context.Context, string) (*authn.Session, error) {
	return nil, authn.ErrSessionNotFound
}

func (s deskSession) GetByID(_ context.Context, id string) (*authn.Session, error) {
	if s.gone || (s.cut != nil && s.cut.Load()) || id != "sid-desk" {
		return nil, authn.ErrSessionNotFound
	}
	key := "device-key"
	if s.unkeyed != nil && s.unkeyed.Load() {
		key = ""
	}
	return &authn.Session{User: s.owner, ID: id, Kind: authn.SessionCLI, Key: key, ExpiresAt: time.Now().Add(time.Hour)}, nil
}

// clusterDevice is the one cluster that asks for a token no session
// stands behind, whose key was withdrawn a moment ago where withdrawn
// says so.
type clusterDevice struct{ withdrawn *atomic.Bool }

func (clusterDevice) GetInstance(_ context.Context, g grn.GRN) (*app.Instance, error) {
	return &app.Instance{GRN: g}, nil
}

func (c clusterDevice) ListKeys(context.Context, grn.GRN) ([]app.Key, error) {
	if c.withdrawn == nil || !c.withdrawn.Load() {
		return []app.Key{{State: app.KeyStateActive}}, nil
	}
	now := time.Now()
	return []app.Key{{State: app.KeyStateRevoked, RevokedAt: &now}}, nil
}

// placedBot is the declaration of the organization's one bot.
type placedBot struct{ live bool }

func (d *placedBot) BotPlace(context.Context, grn.GRN) (grn.GRN, error) {
	if !d.live {
		return grn.GRN{}, bot.ErrBotNotFound
	}
	return grn.New("acme", "instance", "one"), nil
}

// noPersonalBots holds no bot the owner has registered outside an
// organization.
type noPersonalBots struct{}

func (noPersonalBots) GetPersonal(context.Context, grn.GRN) (botrecord.PersonalBot, error) {
	return botrecord.PersonalBot{}, botrecord.ErrBotNotFound
}

func (noPersonalBots) SwitchedOff(context.Context, grn.GRN, grn.GRN) (bool, error) { return false, nil }

type recordedCredentials struct{ events []audit.Credential }

func (r *recordedCredentials) RecordCredential(_ context.Context, c audit.Credential) error {
	r.events = append(r.events, c)
	return nil
}

// delegatedRead is a read check the registered bot's owner's desktop
// makes with the bot's delegated token.
type delegatedRead struct {
	f      *registrationFixture
	events *recordedCredentials
	asked  *[]policydecision.Question
	issue  func(t *testing.T) string
	// issueDeclared is issue for the bot the organization declares, for
	// the organization, and declared whether its declaration is live.
	issueDeclared func(t *testing.T) string
	declared      *placedBot
	// issueDeclaredFor is issueDeclared for another scope.
	issueDeclaredFor func(t *testing.T, scope ...string) string
	// issueFor is issue for another bot and scope.
	issueFor func(t *testing.T, bot grn.GRN, scope ...string) string
	// issueErrand is issueFor for one run of an errand.
	issueErrand func(t *testing.T, bot grn.GRN, errand string, run int, scope ...string) string
	proving     *dpoptest.Key
	path        string
	body        string
	bot         grn.GRN
	slug        string
	// registered is the bot as the registration route answers it.
	registered apigen.RegisteredBot
	// runs is the bot's runs, and issueRun issueFor for one of them.
	runs     *standingRuns
	issueRun func(t *testing.T, run string, scope ...string) string
}

func newDelegatedRead(t *testing.T, sessions deskSession) delegatedRead {
	t.Helper()
	return newDelegatedReadHolding(t, sessions, noPersonalBots{})
}

// newDelegatedReadHolding is newDelegatedRead where personal holds the
// bots an owner has registered outside an organization.
func newDelegatedReadHolding(t *testing.T, sessions deskSession, personal personalBotOwners) delegatedRead {
	t.Helper()
	f, active, slug := newReadCheckFixture(t)
	owner := userGRNOf("member-sub")
	sessions.owner = owner
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	key, err := signer.ParseKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	require.NoError(t, err)
	const identifier = "https://garam.test/api"
	declared, runs := &placedBot{}, &standingRuns{standing: map[string]botrun.Standing{}}
	proofs := dpop.NewVerifier(dpoptest.NewStore(nil), nil)
	issuer, err := identity.NewIssuer(identifier, key, sessions, nil, identity.WithDPoP(proofs),
		identity.WithBotOwners(f.store, f.orgs, personal), identity.WithDevices(clusterDevice{withdrawn: sessions.unkeyed}),
		identity.WithPlacedBots(declared), identity.WithRuns(runs))
	require.NoError(t, err)
	events := &recordedCredentials{}
	f.server.WithIdentity(issuer).WithCredentialRecorder(events)

	asked := &[]policydecision.Question{}
	f.probe = func(q policydecision.Question) bool {
		*asked = append(*asked, q)
		return true
	}
	f.allowed[permission{owner, org.ActionDocumentRead}] = true
	proving := dpoptest.NewKey(t)
	botGRN, err := grn.Parse(active.Grn)
	require.NoError(t, err)
	issueBehind := func(t *testing.T, owner grn.GRN, session string, bot grn.GRN, scope ...string) string {
		t.Helper()
		issued, err := issuer.IssueDelegation(context.Background(), identity.Delegation{
			Owner: owner, Bot: bot, Audience: identifier, Scope: scope,
			ClientID: "grn:acme/iam/instance/one", SessionID: session, KeyThumbprint: proving.Thumbprint(t),
			Lifetime: signer.MaxDelegationLifetime,
		})
		require.NoError(t, err)
		return issued.Token
	}
	issueFor := func(t *testing.T, bot grn.GRN, scope ...string) string {
		t.Helper()
		return issueBehind(t, owner, "sid-desk", bot, scope...)
	}
	issueRun := func(t *testing.T, run string, scope ...string) string {
		t.Helper()
		issued, err := issuer.IssueDelegation(context.Background(), identity.Delegation{
			Owner: owner, Bot: botGRN, Audience: identifier, Scope: scope, ClientID: "garam-desktop", SessionID: "sid-desk",
			KeyThumbprint: proving.Thumbprint(t), Lifetime: signer.MaxDelegationLifetime, BotRun: run,
		})
		require.NoError(t, err)
		return issued.Token
	}
	issueErrand := func(t *testing.T, bot grn.GRN, errand string, run int, scope ...string) string {
		t.Helper()
		issued, err := issuer.IssueDelegation(context.Background(), identity.Delegation{
			Owner: owner, Bot: bot, Audience: identifier, Scope: scope, ClientID: "garam-desktop", SessionID: "sid-desk",
			KeyThumbprint: proving.Thumbprint(t), Lifetime: signer.MaxDelegationLifetime, Errand: errand, Run: run,
		})
		require.NoError(t, err)
		return issued.Token
	}
	issueDeclaredFor := func(t *testing.T, scope ...string) string {
		t.Helper()
		// The token is issued while the declaration is live.
		now := declared.live
		declared.live = true
		defer func() { declared.live = now }()
		return issueBehind(t, orgGRNOf(f.slug), "", grn.New(f.slug, "bot", "decl-1"), scope...)
	}
	return delegatedRead{f: f, events: events, asked: asked, proving: proving, issueFor: issueFor, issueErrand: issueErrand, issueRun: issueRun, bot: botGRN, slug: slug, registered: active,
		path: f.path("/cowork/nodes/" + planID + "/bot-read-checks"), body: `{"bot":"` + slug + `"}`,
		issue: func(t *testing.T) string { return issueFor(t, botGRN, "iam:document.read") },
		runs:  runs, declared: declared, issueDeclaredFor: issueDeclaredFor,
		issueDeclared: func(t *testing.T) string { return issueDeclaredFor(t, "iam:document.read") }}
}

func (d delegatedRead) post(t *testing.T, token string, proving *dpoptest.Key) *httptest.ResponseRecorder {
	t.Helper()
	return d.send(t, http.MethodPost, d.path, d.body, token, proving)
}

// send is a request the bot makes with token, proved by proving.
func (d delegatedRead) send(t *testing.T, method, path, body, token string, proving *dpoptest.Key) *httptest.ResponseRecorder {
	t.Helper()
	return d.sendWith(t, method, path, body, token, proving, http.Header{})
}

// sendWith is send with header beside what every request carries. The
// proof names the path without its query (RFC 9449 §4.2).
func (d delegatedRead) sendWith(t *testing.T, method, path, body, token string, proving *dpoptest.Key, header http.Header) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, versioned(path), strings.NewReader(body))
	for name, values := range header {
		req.Header[name] = values
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", dpop.TokenType+" "+token)
	served, _, _ := strings.Cut(versioned(path), "?")
	claims := dpoptest.Claims(method, "https://garam.test/api"+served, time.Now())
	claims["ath"] = dpop.TokenHash(token)
	req.Header.Set(dpop.Header, proving.Sign(t, proving.Header(t), claims))
	rec := httptest.NewRecorder()
	d.f.handler.ServeHTTP(rec, req)
	return rec
}

// TestCoworkBotRead_ADelegatedTokenIsAskedWithTheOwnerAndTheBot holds
// ADR-0374 decisions 1, 2 and 4 at the route: the bot's delegated token
// beside a proof of its key reads the check, the policy is asked with
// the owner as subject and the bot as actor, and a proof of another
// key, or a session that was cut, is refused and, once the bot was
// read, recorded as a refused use.
func TestCoworkBotRead_ADelegatedTokenIsAskedWithTheOwnerAndTheBot(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	token := d.issue(t)

	rec := d.post(t, token, d.proving)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, *d.asked, 1)
	assert.Equal(t, userGRNOf("member-sub"), (*d.asked)[0].Subject, "the owner is the subject")
	assert.Equal(t, "iam", (*d.asked)[0].Actor.Service)
	assert.Equal(t, "bot", (*d.asked)[0].Actor.ServiceType, "the bot is the actor")
	assert.Empty(t, d.events.events, "an accepted use is not recorded")

	rec = d.post(t, token, dpoptest.NewKey(t))
	assert.Equal(t, http.StatusUnauthorized, rec.Code, "a proof of another key")
}

func TestCoworkBotRead_ADelegatedTokenOfACutSessionIsRefusedAndRecorded(t *testing.T) {
	d := newDelegatedRead(t, deskSession{gone: true})
	rec := d.post(t, d.issue(t), d.proving)
	assert.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
	assert.Empty(t, *d.asked, "a refused token asks the policy nothing")
	require.Len(t, d.events.events, 1)
	assert.Equal(t, audit.ActionUse, d.events.events[0].Action())
	assert.Equal(t, audit.OutcomeRefused, d.events.events[0].Outcome())
	named, ok := d.events.events[0].Delegation()
	require.True(t, ok)
	assert.Equal(t, userGRNOf("member-sub"), named.Owner)
}

// personalBotOwners is what the issuer reads of the bots an owner
// registered outside an organization.
type personalBotOwners interface {
	GetPersonal(context.Context, grn.GRN) (botrecord.PersonalBot, error)
	SwitchedOff(context.Context, grn.GRN, grn.GRN) (bool, error)
}

// TestCoworkBotRead_ATokenWithoutTheActionIsRefused holds that a token
// asked for another action than the route needs is refused as a
// forbidden use and the policy is asked nothing (ADR-0374 decision 2).
func TestCoworkBotRead_ATokenWithoutTheActionIsRefused(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	for _, scope := range []string{"iam:message.send", "iam:document.write"} {
		rec := d.post(t, d.issueFor(t, d.bot, scope), d.proving)
		assert.Equal(t, http.StatusForbidden, rec.Code, scope+": "+rec.Body.String())
	}
	assert.Empty(t, *d.asked, "a refused token asks the policy nothing")

	rec := d.post(t, d.issueFor(t, d.bot, "iam:message.send", "iam:document.read"), d.proving)
	assert.Equal(t, http.StatusOK, rec.Code, "control: a scope naming the action among others: "+rec.Body.String())
}

// TestCoworkBotRead_ATokenAsksAboutItsOwnBotAlone holds that a bot's
// token asks about the bot it names and no other: another bot, one the
// organization holds nothing of included, is refused the same way, so
// the answer says nothing of whether it exists (ADR-0374 decision 2).
func TestCoworkBotRead_ATokenAsksAboutItsOwnBotAlone(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	token := d.issue(t)

	var answers []string
	for _, other := range []string{"theirs", "no-such-bot"} {
		d.body = `{"bot":"` + other + `"}`
		rec := d.post(t, token, d.proving)
		assert.Equal(t, http.StatusForbidden, rec.Code, other+": "+rec.Body.String())
		answers = append(answers, rec.Body.String())
	}
	assert.Equal(t, answers[0], answers[1], "a bot that exists is refused as one that does not")
	assert.Empty(t, *d.asked)

	d.body = `{"bot":"` + d.slug + `"}`
	assert.Equal(t, http.StatusOK, d.post(t, token, d.proving).Code, "control: its own bot")
}

// ownedPersonalBot holds one bot of the root as ada's.
type ownedPersonalBot struct{ bot, owner grn.GRN }

func (p ownedPersonalBot) GetPersonal(_ context.Context, g grn.GRN) (botrecord.PersonalBot, error) {
	if g != p.bot {
		return botrecord.PersonalBot{}, botrecord.ErrBotNotFound
	}
	return botrecord.PersonalBot{GRN: g, Owner: p.owner}, nil
}

func (ownedPersonalBot) SwitchedOff(context.Context, grn.GRN, grn.GRN) (bool, error) {
	return false, nil
}

// TestCoworkBotRead_ABotOfAnotherOrganizationIsRefused holds that a
// delegated token's bot belongs to the organization of the route it is
// presented at: a personal bot, which the root holds, is refused at an
// organization's route, before the policy is asked (ADR-0374
// decision 2).
func TestCoworkBotRead_ABotOfAnotherOrganizationIsRefused(t *testing.T) {
	personal := grn.New(grn.RootOwner, "bot", "pc-1")
	d := newDelegatedReadHolding(t, deskSession{}, ownedPersonalBot{bot: personal, owner: userGRNOf("member-sub")})
	d.body = `{}`

	rec := d.post(t, d.issueFor(t, personal, "iam:document.read"), d.proving)
	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	assert.Empty(t, *d.asked)
}

// TestRegisteredBotRoutes_ADelegatedTokenIsHeldToTheActionOfTheRoute
// holds the table of ADR-0374 decision 2 at each route a registered
// bot calls: a token asked for another action is refused 403, and one
// asked for the route's action is not.
func TestRegisteredBotRoutes_ADelegatedTokenIsHeldToTheActionOfTheRoute(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	base := "/registered-bots/" + d.slug
	for _, tc := range []struct {
		name, method, rest, body, action, other string
		// control is whether the route's handler is served by the
		// fixture beyond the check, so a token with its action can be
		// seen to pass it.
		control bool
	}{
		{"mail list", http.MethodGet, "/mail", "", "iam:message.send", "iam:document.read", true},
		{"mail take", http.MethodPost, "/mail/m1/taking", "", "iam:message.send", "iam:document.read", true},
		{"mail reply", http.MethodPost, "/mail/m1/reply", `{"body":"ok"}`, "iam:message.send", "iam:document.read", true},
		{"access record", http.MethodPost, "/access", `{}`, "iam:message.send", "iam:document.read", true},
		{"presence", http.MethodPut, "/presence", `{}`, "iam:message.send", "iam:document.read", true},
		{"shared list", http.MethodGet, "/cowork/shared", "", "iam:document.read", "iam:document.write", false},
		{"shared page", http.MethodGet, "/cowork/shared/s1", "", "iam:document.read", "iam:document.write", false},
		{"shared change", http.MethodPatch, "/cowork/shared/s1", `{}`, "iam:document.write", "iam:document.read", false},
		{"shared comment", http.MethodPost, "/cowork/shared/s1/comments", `{}`, "iam:document.write", "iam:document.read", false},
		{"todo run", http.MethodPost, "/cowork/nodes/plan/runs", `{}`, "iam:document.write", "iam:document.read", false},
		{"connection token", http.MethodPost, "/connections/token", `{"connection":"github"}`, "iam:bot.secret-use", "iam:message.send", true},
	} {
		path := d.f.path(base + tc.rest)
		refused := d.send(t, tc.method, path, tc.body, d.issueFor(t, d.bot, tc.other), d.proving)
		assert.Equal(t, http.StatusForbidden, refused.Code, tc.name+": "+refused.Body.String())

		if !tc.control {
			continue
		}
		held := d.send(t, tc.method, path, tc.body, d.issueFor(t, d.bot, tc.action), d.proving)
		assert.NotContains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, held.Code,
			tc.name+" with its action: "+held.Body.String())
	}
}

// TestSendBotEmail_ATokenSendsAsItsOwnBotWithTheActionAlone holds a
// delegated token to the bot it names and to iam:email.send. The fixture
// sends no email, so a request that passes both is answered 503.
func TestSendBotEmail_ATokenSendsAsItsOwnBotWithTheActionAlone(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	own := d.f.path("/bots/" + d.slug + "/email/sends")
	send := func(path, action string) int {
		return d.send(t, http.MethodPost, path, `{}`, d.issueFor(t, d.bot, action), d.proving).Code
	}

	assert.Equal(t, http.StatusServiceUnavailable, send(own, "iam:email.send"), "control: its own bot")
	assert.Equal(t, http.StatusForbidden, send(own, "iam:message.send"), "a scope without the action")
	assert.Equal(t, http.StatusNotFound, send(d.f.path("/bots/theirs/email/sends"), "iam:email.send"), "another bot's")
}

// TestRegisteredBotRoutes_ATokenWithoutARunOpensWhatTheHubAsks holds
// ADR-0475 decision 3 for a desktop that names its runs: its hub reads,
// takes and answers the bot's mail, reports its presence and records who
// opened its mailbox with no run in hand. Every other route takes the
// token of a run alone.
func TestRegisteredBotRoutes_ATokenWithoutARunOpensWhatTheHubAsks(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	const noRun = "bot.no_run"
	base := "/registered-bots/" + d.slug
	d.runs.standing["at-work"] = botrun.Standing{ID: "at-work", Kind: botrun.KindOwner}
	hub := d.issueFor(t, d.bot, "iam:message.send")
	earlier := d.issueFor(t, d.bot, "iam:bot.secret-use")
	d.runs.names = true

	for _, call := range [][3]string{
		{http.MethodGet, "/mail", ""},
		{http.MethodPost, "/mail/m1/taking", ""},
		{http.MethodPost, "/mail/m1/reply", `{"body":"ok"}`},
		{http.MethodPut, "/presence", `{}`},
		{http.MethodPost, "/access", `{}`},
	} {
		rec := d.send(t, call[0], d.f.path(base+call[1]), call[2], hub, d.proving)
		assert.NotContains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, rec.Code, "%v: %s", call, rec.Body.String())
	}

	token := d.f.path(base + "/connections/token")
	rec := d.send(t, http.MethodPost, token, `{"connection":"github"}`, earlier, d.proving)
	assert.Equal(t, http.StatusForbidden, rec.Code, "one given out before the first run: %s", rec.Body.String())
	assert.Contains(t, rec.Body.String(), noRun)
	rec = d.send(t, http.MethodPost, token, `{"connection":"github"}`, d.issueRun(t, "at-work", "iam:bot.secret-use"), d.proving)
	assert.NotContains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, rec.Code, "the run that uses it: %s", rec.Body.String())
}

// TestRegisteredBotConnectionToken_ADelegatedTokenIsAnsweredWithItsKindAndComment
// holds the delegated token at the connection token route (ADR-0374
// decisions 1, 2 and 5): the allow list decides for the bot the token
// names, the answer carries the kind of the token and the User-Agent
// comment naming the bot and its owner, a proof of another key and a
// token without iam:bot.secret-use are refused, and the bot's own
// credential is answered the same token with the comment naming the bot
// alone.
func TestRegisteredBotConnectionToken_ADelegatedTokenIsAnsweredWithItsKindAndComment(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	store := connectTracker(t, d.f)
	d.f.allowed[permission{userGRNOf("admin-sub"), org.ActionConnectionManage}] = true
	rec := d.f.do(t, "PUT", d.f.path("/connections/tracker/allow-list"), `{"allBots":false,"bots":["`+d.bot.String()+`"]}`, d.f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	path := d.f.path("/registered-bots/" + d.slug + "/connections/token")
	ask := `{"connection":"tracker"}`
	token := d.issueFor(t, d.bot, "iam:bot.secret-use")

	rec = d.send(t, http.MethodPost, path, ask, token, dpoptest.NewKey(t))
	assert.Equal(t, http.StatusUnauthorized, rec.Code, "a proof of another key")
	rec = d.send(t, http.MethodPost, path, ask, d.issueFor(t, d.bot, "iam:message.send"), d.proving)
	assert.Equal(t, http.StatusForbidden, rec.Code, "a scope without the action: "+rec.Body.String())
	assert.Empty(t, store.issued, "a refused token reaches no connection")

	rec = d.send(t, http.MethodPost, path, ask, token, d.proving)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.ConnectionAccessToken](t, rec)
	assert.Equal(t, "provider-access-token", got.AccessToken)
	assert.Equal(t, "Bearer", got.Kind)
	assert.Equal(t, "garam-bot="+d.bot.String()+"; owner="+userGRNOf("member-sub").String(), got.UserAgentComment)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	require.Len(t, store.issued, 1)
	assert.Equal(t, d.bot, store.issued[0].Bot)

	_, credential := d.f.activeBotCredential(t, d.registered)
	rec = d.f.bearerDo(t, http.MethodPost, path, ask, credential)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	own := decodeBody[apigen.ConnectionAccessToken](t, rec)
	assert.Equal(t, "Bearer", own.Kind)
	assert.Equal(t, "garam-bot="+d.bot.String(), own.UserAgentComment, "the bot's own credential names no owner")
}

// TestDelegatedToken_ABotThePolicyServiceRefusesIsReadInGaramsRecords
// holds the answer to a page asked for by a bot the policy service does
// not hold as its owner's: 503, to ask again, where garam still holds
// the bot and the service has not heard of it, and 401 where its
// declaration was deleted, whose token is not accepted at all. A
// service that failed stays 503 whatever status it failed with.
func TestDelegatedToken_ABotThePolicyServiceRefusesIsReadInGaramsRecords(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	path := d.f.path("/cowork/nodes/" + planID + "/live/stream")
	for name, tc := range map[string]struct {
		issue func(*testing.T) string
		live  bool
		fault error
		want  int
	}{
		"a declaration that was deleted":          {d.issueDeclared, false, policydecision.ErrActorNotSubjects, http.StatusUnauthorized},
		"a declaration the service has not heard": {d.issueDeclared, true, policydecision.ErrActorNotSubjects, http.StatusServiceUnavailable},
		"a registered bot it has not heard of":    {d.issue, false, policydecision.ErrActorNotSubjects, http.StatusServiceUnavailable},
		"a service not reached":                   {d.issueDeclared, true, errorx.New(errorx.KindUnavailable, "down"), http.StatusServiceUnavailable},
		"a service that refused garam":            {d.issueDeclared, true, errorx.New(errorx.KindPermissionDenied, "not a caller"), http.StatusServiceUnavailable},
	} {
		d.declared.live, d.f.fault = tc.live, tc.fault
		rec := d.send(t, http.MethodGet, path, "", tc.issue(t), d.proving)
		assert.Equal(t, tc.want, rec.Code, name+": "+rec.Body.String())
	}
}
