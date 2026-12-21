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
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam-server/platform/internal/user"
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
}

func (deskSession) Get(context.Context, string) (*authn.Session, error) {
	return nil, authn.ErrSessionNotFound
}

func (s deskSession) GetByID(_ context.Context, id string) (*authn.Session, error) {
	if s.gone || id != "sid-desk" {
		return nil, authn.ErrSessionNotFound
	}
	return &authn.Session{User: s.owner, ID: id, Kind: authn.SessionCLI, ExpiresAt: time.Now().Add(time.Hour)}, nil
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
	f       *registrationFixture
	events  *recordedCredentials
	asked   *[]policydecision.Question
	issue   func(t *testing.T) string
	proving *dpoptest.Key
	path    string
	body    string
}

func newDelegatedRead(t *testing.T, sessions deskSession) delegatedRead {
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
	proofs := dpop.NewVerifier(dpoptest.NewStore(nil), nil)
	issuer, err := identity.NewIssuer(identifier, key, sessions, nil, identity.WithDPoP(proofs),
		identity.WithBotOwners(f.store, f.orgs, noPersonalBots{}))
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
	return delegatedRead{f: f, events: events, asked: asked, proving: proving,
		path: f.path("/cowork/nodes/plan/bot-read-checks"), body: `{"bot":"` + slug + `"}`,
		issue: func(t *testing.T) string {
			t.Helper()
			issued, err := issuer.IssueDelegation(context.Background(), identity.Delegation{
				Owner: owner, Bot: botGRN, Audience: identifier, Scope: []string{"iam:document.read"},
				ClientID: "grn:acme/iam/instance/one", SessionID: "sid-desk", KeyThumbprint: proving.Thumbprint(t),
				Lifetime: signer.MaxDelegationLifetime,
			})
			require.NoError(t, err)
			return issued.Token
		}}
}

func (d delegatedRead) post(t *testing.T, token string, proving *dpoptest.Key) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, versioned(d.path), strings.NewReader(d.body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", dpop.TokenType+" "+token)
	claims := dpoptest.Claims(http.MethodPost, "https://garam.test/api"+versioned(d.path), time.Now())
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
