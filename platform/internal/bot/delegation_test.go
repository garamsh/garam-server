package bot_test

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam-server/platform/internal/workload"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	deviceKID        = "device-key"
	clusterIssuer    = "https://oidc.cluster.test"
	clusterAccount   = "system:serviceaccount:garam:connector"
	spiffeDomain     = "spiffe://cluster.test"
	spiffeID         = "spiffe://cluster.test/ns/garam/sa/connector"
	delegationScope  = "codehub:repo.read codehub:repo.write"
	workloadKeyID    = "sa-key"
	delegationBotID  = "decl-a"
	delegationAssert = "bot-assertion-jti"
	// garamAudience is the issuer's own identifier, the audience of a
	// token for garam's own routes.
	garamAudience = "https://garam.test/api"
)

// deviceToken is self's live access token.
var deviceToken = app.TokenPrefix + strings.Repeat("cd", 32)

// delegationStore is the instance self: its access token, its live
// key, the workload identity its registration recorded, the jtis it
// spent, the declaration placing decl-a, and the installations that
// stand.
type delegationStore struct {
	app.CredentialStore
	bot.DeclarationStore
	deviceKey   *rsa.PrivateKey
	identity    *workload.Identity
	spent       map[string]bool
	manifest    string
	tombstone   bool
	keyFault    error
	asksNot     bool
	installed   bool
	resolveHash string
}

func (s *delegationStore) ResolveToken(_ context.Context, hash string) (app.TokenHolder, error) {
	s.resolveHash = hash
	if hash != app.HashSecret(deviceToken) {
		return app.TokenHolder{}, app.ErrTokenInvalid
	}
	return app.TokenHolder{Instance: self, Installation: selfInstallation, RequestsBotHosting: !s.asksNot}, nil
}

func (s *delegationStore) VerificationKey(_ context.Context, g grn.GRN, kid string) (app.Key, error) {
	if s.keyFault != nil {
		return app.Key{}, s.keyFault
	}
	if g != self || kid != deviceKID {
		return app.Key{}, operator.ErrClientInvalid
	}
	return app.Key{Instance: self, KID: kid, Public: &s.deviceKey.PublicKey}, nil
}

func (s *delegationStore) WorkloadIdentity(_ context.Context, g grn.GRN) (workload.Identity, error) {
	if s.identity == nil || g != self {
		return workload.Identity{}, app.ErrWorkloadIdentityNotFound
	}
	return *s.identity, nil
}

func (s *delegationStore) SpendJTI(_ context.Context, g grn.GRN, jti string, _ time.Time) error {
	key := g.String() + " " + jti
	if s.spent[key] {
		return app.ErrJTISpent
	}
	s.spent[key] = true
	return nil
}

func (s *delegationStore) GetDeclaration(_ context.Context, _ grn.GRN, id string) (bot.Declaration, error) {
	if s.tombstone || id != delegationBotID {
		return bot.Declaration{}, bot.ErrDeclarationNotFound
	}
	object, err := bot.ParseDeclaredObject([]byte(s.manifest))
	if err != nil {
		return bot.Declaration{}, err
	}
	return bot.Declaration{ID: id, Object: object}, nil
}

func (s *delegationStore) IsInstallationLive(context.Context, grn.GRN) (bool, error) {
	return s.installed, nil
}

// delegationIssuer records what it was asked to sign, and answers a
// bot's organization as its owner.
type delegationIssuer struct {
	issued   []identity.Delegation
	err      error
	ownerErr error
}

func (d *delegationIssuer) DeclaredOwner(_ context.Context, _, bot grn.GRN) (grn.GRN, error) {
	if d.ownerErr != nil {
		return grn.GRN{}, d.ownerErr
	}
	return grn.Org(bot.Organization), nil
}

func (d *delegationIssuer) IssueDelegation(_ context.Context, del identity.Delegation) (identity.Exchanged, error) {
	if d.err != nil {
		return identity.Exchanged{}, d.err
	}
	d.issued = append(d.issued, del)
	return identity.Exchanged{Token: "signed.delegation", ExpiresIn: int(del.Lifetime / time.Second)}, nil
}

// clusterFixture is a cluster device and everything its exchange
// presents, each part signed by the key that stands for it.
type clusterFixture struct {
	svc      bot.Service
	store    *delegationStore
	issuer   *delegationIssuer
	hosts    *hosting
	workload *rsa.PrivateKey
	proofKey *ecdsa.PrivateKey
}

func newClusterFixture(t *testing.T) *clusterFixture {
	return newClusterFixtureAt(t, 2)
}

// newClusterFixtureAt is newClusterFixture with the deployment of the
// audience at level (ADR-0374 decision 6).
func newClusterFixtureAt(t *testing.T, level int) *clusterFixture {
	t.Helper()
	deviceKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	workloadKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	proofKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	id, err := workload.NewIdentity(workload.KindKubernetes, clusterIssuer, clusterAccount,
		jwks(t, workloadKey, workloadKeyID))
	require.NoError(t, err)
	// Only a level-two deployment takes a scope.
	scope := ""
	if level == app.LevelBound {
		scope = `,"scope":["codehub:repo.read","codehub:repo.write","codehub:repo.propose"]`
	}
	deployments, err := app.ParseDeployments([]byte(
		`{"codehub":{"server":"https://codehub.example","audience":"` + codehubAudience + `","level":` + strconv.Itoa(level) +
			scope + `}}`))
	require.NoError(t, err)
	f := &clusterFixture{
		store: &delegationStore{deviceKey: deviceKey, identity: &id, spent: map[string]bool{},
			manifest: naming(codehubAudience), installed: true},
		issuer:   &delegationIssuer{},
		hosts:    &hosting{hosts: map[grn.GRN]bool{selfInstallation: true}},
		workload: workloadKey,
		proofKey: proofKey,
	}
	f.svc = bot.NewService(f.store, f.store, nil, nil, bot.Config{
		TokenEndpoint: operator.NewTokenEndpoint(tokenURL, ""), Decisions: f.hosts,
		Deployments: deployments, Installations: f.store, Delegations: f.issuer,
		GaramAudience: garamAudience,
		Now:           func() time.Time { return now },
	})
	return f
}

// garamExchange is exchange for garam's own routes, as a cluster's
// connector asks for its bots.
func (f *clusterFixture) garamExchange(t *testing.T) bot.DelegationExchange {
	t.Helper()
	ex := f.exchange(t)
	ex.Audience, ex.Scope = garamAudience, "iam:message.send"
	return ex
}

// jwks is key's public half as a set under kid.
func jwks(t *testing.T, key *rsa.PrivateKey, kid string) []byte {
	t.Helper()
	raw, err := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
		{Key: &key.PublicKey, KeyID: kid, Algorithm: string(jose.RS256), Use: "sig"}}})
	require.NoError(t, err)
	return raw
}

// sign is claims signed by key under kid, RS256.
func sign(t *testing.T, key *rsa.PrivateKey, kid string, claims ...any) string {
	t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", kid))
	require.NoError(t, err)
	builder := jwt.Signed(signer)
	for _, c := range claims {
		builder = builder.Claims(c)
	}
	token, err := builder.Serialize()
	require.NoError(t, err)
	return token
}

// serviceAccountClaims is the projected token the device's pod holds,
// for the token endpoint, living ten minutes.
func serviceAccountClaims() jwt.Claims {
	return jwt.Claims{Issuer: clusterIssuer, Subject: clusterAccount, Audience: jwt.Audience{tokenURL},
		IssuedAt: jwt.NewNumericDate(now.Add(-time.Minute)), Expiry: jwt.NewNumericDate(now.Add(9 * time.Minute))}
}

// assertionClaims is the device's bot assertion for decl-a, living a
// minute, carrying the proof key's public half.
func (f *clusterFixture) assertionClaims(t *testing.T) (jwt.Claims, map[string]any) {
	t.Helper()
	public, err := json.Marshal(jose.JSONWebKey{Key: &f.proofKey.PublicKey})
	require.NoError(t, err)
	return jwt.Claims{Issuer: self.String(), Subject: bot.BotGRN(self.Organization, delegationBotID).String(),
			Audience: jwt.Audience{tokenURL}, ID: delegationAssert,
			IssuedAt: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(now.Add(time.Minute))},
		map[string]any{"cnf": map[string]json.RawMessage{"jwk": public}}
}

// exchange is the well-formed exchange f's device makes.
func (f *clusterFixture) exchange(t *testing.T) bot.DelegationExchange {
	t.Helper()
	claims, cnf := f.assertionClaims(t)
	return bot.DelegationExchange{
		SubjectToken:      deviceToken,
		WorkloadProof:     sign(t, f.workload, workloadKeyID, serviceAccountClaims()),
		WorkloadProofType: workload.AssertionTypeKubernetes,
		BotAssertion:      sign(t, f.store.deviceKey, deviceKID, claims, cnf),
		Audience:          codehubAudience,
		Scope:             delegationScope,
	}
}

// thumbprintOf is the RFC 7638 thumbprint of key's public half.
func thumbprintOf(t *testing.T, key *ecdsa.PrivateKey) string {
	t.Helper()
	sum, err := (&jose.JSONWebKey{Key: &key.PublicKey}).Thumbprint(crypto.SHA256)
	require.NoError(t, err)
	return base64.RawURLEncoding.EncodeToString(sum)
}

// TestMintDelegation_SignsTheBotsTokenForItsOrganization is the
// success path with the projected service account token, the default
// proof (ADR-0362 decision 8): the owner is the organization whose
// declared bot it is, the device the client, the token bound to the
// assertion's key for 600 seconds, and the answer names all four.
func TestMintDelegation_SignsTheBotsTokenForItsOrganization(t *testing.T) {
	f := newClusterFixture(t)
	got, err := f.svc.MintDelegation(context.Background(), f.exchange(t))
	require.NoError(t, err)

	placed := bot.BotGRN(self.Organization, delegationBotID)
	assert.Equal(t, []identity.Delegation{{
		Owner: grn.Org(self.Organization), Bot: placed, Audience: codehubAudience,
		Scope: []string{"codehub:repo.read", "codehub:repo.write"}, ClientID: self.String(),
		KeyThumbprint: thumbprintOf(t, f.proofKey), Lifetime: signer.MaxDelegationLifetime,
	}}, f.issuer.issued)
	assert.Equal(t, bot.Delegated{Owner: grn.Org(self.Organization), Bot: placed, Device: self,
		Audience: codehubAudience, Token: "signed.delegation", ExpiresIn: signer.MaxDelegationLifetime,
		ExpiresAt: now.Add(signer.MaxDelegationLifetime)}, got)
	assert.True(t, f.store.spent[self.String()+" "+delegationAssert], "the assertion's jti is spent")
}

// TestMintDelegation_OwnedByAnOrganizationGoesOnlyToALevelTwoDeployment
// holds the rule that a token whose owner is an organization is signed
// only for a deployment that checks its key and asks with the actor
// (ADR-0374 decision 6): a deployment that does not is refused with
// nothing signed and the assertion unspent.
func TestMintDelegation_OwnedByAnOrganizationGoesOnlyToALevelTwoDeployment(t *testing.T) {
	for _, level := range []int{0, 1} {
		f := newClusterFixtureAt(t, level)
		_, err := f.svc.MintDelegation(context.Background(), f.exchange(t))
		require.ErrorIs(t, err, identity.ErrOwnerLevel, "level %d", level)
		assert.Empty(t, f.issuer.issued, "level %d signs nothing", level)
		assert.Empty(t, f.store.spent, "level %d spends nothing", level)
	}
}

// TestMintDelegation_ADeploymentWithNoScopeSignsNothing holds ADR-0431
// decision 5: a deployment that says no scope gives a cluster's bot
// none of its app's actions.
func TestMintDelegation_ADeploymentWithNoScopeSignsNothing(t *testing.T) {
	f := newClusterFixture(t)
	deployments, err := app.ParseDeployments([]byte(
		`{"codehub":{"server":"https://codehub.example","audience":"` + codehubAudience + `","level":2}}`))
	require.NoError(t, err)
	svc := bot.NewService(f.store, f.store, nil, nil, bot.Config{
		TokenEndpoint: operator.NewTokenEndpoint(tokenURL, ""), Decisions: f.hosts,
		Deployments: deployments, Installations: f.store, Delegations: f.issuer,
		GaramAudience: garamAudience, Now: func() time.Time { return now },
	})
	_, err = svc.MintDelegation(context.Background(), f.exchange(t))
	require.ErrorIs(t, err, bot.ErrScopeRefused)
	assert.Empty(t, f.issuer.issued)
}

// TestMintDelegation_AcceptsAJWTSVIDWhereTheRegistrationRecordedOne is
// the optional proof (ADR-0362 decision 8): a JWT-SVID verified against
// the trust domain's bundle the registration recorded.
func TestMintDelegation_AcceptsAJWTSVIDWhereTheRegistrationRecordedOne(t *testing.T) {
	f := newClusterFixture(t)
	id, err := workload.NewIdentity(workload.KindSPIFFE, spiffeDomain, spiffeID,
		jwks(t, f.workload, workloadKeyID))
	require.NoError(t, err)
	f.store.identity = &id
	svid := jwt.Claims{Subject: spiffeID, Audience: jwt.Audience{tokenURL},
		IssuedAt: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(now.Add(5 * time.Minute))}

	ex := f.exchange(t)
	ex.WorkloadProof, ex.WorkloadProofType = sign(t, f.workload, workloadKeyID, svid), workload.AssertionTypeSPIFFE
	_, err = f.svc.MintDelegation(context.Background(), ex)
	require.NoError(t, err)

	other, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	ex = f.exchange(t)
	ex.WorkloadProof, ex.WorkloadProofType = sign(t, other, workloadKeyID, svid), workload.AssertionTypeSPIFFE
	_, err = f.svc.MintDelegation(context.Background(), ex)
	assert.ErrorIs(t, err, bot.ErrWorkloadUnproved, "an SVID outside the recorded bundle")

	ex = f.exchange(t)
	ex.WorkloadProofType = workload.AssertionTypeSPIFFE
	_, err = f.svc.MintDelegation(context.Background(), ex)
	assert.ErrorIs(t, err, bot.ErrWorkloadUnproved, "a service account token where an SVID is recorded")
	assert.Len(t, f.issuer.issued, 1)
}

// TestMintDelegation_Refuses holds each of ADR-0362 decision 4's six
// checks, and the workload proof of decision 8, to the success path as
// its control: nothing refused is signed, and what was read before the
// refusal is answered for the credential event.
func TestMintDelegation_Refuses(t *testing.T) {
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	for _, tc := range []struct {
		name   string
		change func(*testing.T, *clusterFixture, *bot.DelegationExchange)
		want   error
		// bot is whether the refusal comes after the bot was read.
		bot bool
	}{
		// Check 1: the subject is a live instance's access token.
		{"a subject token not live", func(_ *testing.T, _ *clusterFixture, e *bot.DelegationExchange) {
			e.SubjectToken = app.TokenPrefix + strings.Repeat("00", 32)
		}, bot.ErrSubjectTokenRefused, false},
		{"a subject token not an access token", func(_ *testing.T, _ *clusterFixture, e *bot.DelegationExchange) {
			e.SubjectToken = "not-a-garam-token"
		}, bot.ErrSubjectTokenRefused, false},
		{"an installation not hosting bots", func(_ *testing.T, f *clusterFixture, _ *bot.DelegationExchange) {
			f.hosts.hosts = map[grn.GRN]bool{}
		}, bot.ErrNotHosting, false},
		// Check 2: the workload proves the device as its registration
		// recorded.
		{"no workload identity recorded", func(_ *testing.T, f *clusterFixture, _ *bot.DelegationExchange) {
			f.store.identity = nil
		}, bot.ErrWorkloadUnproved, false},
		{"a token of an issuer not recorded", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims := serviceAccountClaims()
			claims.Issuer = "https://oidc.elsewhere.test"
			e.WorkloadProof = sign(t, f.workload, workloadKeyID, claims)
		}, bot.ErrWorkloadUnproved, false},
		{"a token signed outside the recorded keys", func(t *testing.T, _ *clusterFixture, e *bot.DelegationExchange) {
			e.WorkloadProof = sign(t, other, workloadKeyID, serviceAccountClaims())
		}, bot.ErrWorkloadUnproved, false},
		{"a token for another audience", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims := serviceAccountClaims()
			claims.Audience = jwt.Audience{"https://kubernetes.default.svc"}
			e.WorkloadProof = sign(t, f.workload, workloadKeyID, claims)
		}, bot.ErrWorkloadUnproved, false},
		{"an expired service account token", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			// Past the minute of clock skew the check allows.
			claims := serviceAccountClaims()
			claims.IssuedAt = jwt.NewNumericDate(now.Add(-time.Hour))
			claims.Expiry = jwt.NewNumericDate(now.Add(-2 * time.Minute))
			e.WorkloadProof = sign(t, f.workload, workloadKeyID, claims)
		}, bot.ErrWorkloadUnproved, false},
		{"a token of another ServiceAccount", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims := serviceAccountClaims()
			claims.Subject = "system:serviceaccount:garam:other"
			e.WorkloadProof = sign(t, f.workload, workloadKeyID, claims)
		}, bot.ErrWorkloadUnproved, false},
		{"a token naming no audience", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims := serviceAccountClaims()
			claims.Audience = nil
			e.WorkloadProof = sign(t, f.workload, workloadKeyID, claims)
		}, bot.ErrWorkloadUnproved, false},
		{"a token without an expiry", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims := serviceAccountClaims()
			claims.Expiry = nil
			e.WorkloadProof = sign(t, f.workload, workloadKeyID, claims)
		}, bot.ErrWorkloadUnproved, false},
		{"another proof type", func(_ *testing.T, _ *clusterFixture, e *bot.DelegationExchange) {
			e.WorkloadProofType = workload.AssertionTypeSPIFFE
		}, bot.ErrWorkloadUnproved, false},
		// Check 6: the bot assertion is the device's, for this
		// endpoint, within a minute, carrying a key, not replayed.
		{"an assertion by a key not the device's", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims, cnf := f.assertionClaims(t)
			e.BotAssertion = sign(t, other, deviceKID, claims, cnf)
		}, bot.ErrBotAssertionRefused, false},
		{"an unsigned assertion (alg none)", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims, cnf := f.assertionClaims(t)
			e.BotAssertion = unsigned(t, deviceKID, claims, cnf)
		}, bot.ErrBotAssertionRefused, false},
		{"an assertion HS256 keyed by the device's public key", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims, cnf := f.assertionClaims(t)
			e.BotAssertion = hmacSigned(t, &f.store.deviceKey.PublicKey, deviceKID, claims, cnf)
		}, bot.ErrBotAssertionRefused, false},
		{"an assertion under a kid not live", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims, cnf := f.assertionClaims(t)
			e.BotAssertion = sign(t, f.store.deviceKey, "withdrawn", claims, cnf)
		}, bot.ErrBotAssertionRefused, false},
		{"an assertion issued by another instance", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims, cnf := f.assertionClaims(t)
			claims.Issuer = grn.New("acme", app.InstanceType, "0000000000000000").String()
			e.BotAssertion = sign(t, f.store.deviceKey, deviceKID, claims, cnf)
		}, bot.ErrBotAssertionRefused, false},
		{"an assertion for another endpoint", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims, cnf := f.assertionClaims(t)
			claims.Audience = jwt.Audience{"https://elsewhere.test/oauth/token"}
			e.BotAssertion = sign(t, f.store.deviceKey, deviceKID, claims, cnf)
		}, bot.ErrBotAssertionRefused, false},
		{"an assertion living past a minute", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims, cnf := f.assertionClaims(t)
			claims.Expiry = jwt.NewNumericDate(now.Add(61 * time.Second))
			e.BotAssertion = sign(t, f.store.deviceKey, deviceKID, claims, cnf)
		}, bot.ErrBotAssertionRefused, false},
		{"an expired assertion", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims, cnf := f.assertionClaims(t)
			claims.IssuedAt = jwt.NewNumericDate(now.Add(-2 * time.Minute))
			claims.Expiry = jwt.NewNumericDate(now.Add(-time.Minute))
			e.BotAssertion = sign(t, f.store.deviceKey, deviceKID, claims, cnf)
		}, bot.ErrBotAssertionRefused, false},
		{"an assertion without a jti", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims, cnf := f.assertionClaims(t)
			claims.ID = ""
			e.BotAssertion = sign(t, f.store.deviceKey, deviceKID, claims, cnf)
		}, bot.ErrBotAssertionRefused, false},
		{"an assertion carrying no key", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims, _ := f.assertionClaims(t)
			e.BotAssertion = sign(t, f.store.deviceKey, deviceKID, claims)
		}, bot.ErrBotAssertionRefused, false},
		{"an assertion carrying a private key", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims, _ := f.assertionClaims(t)
			private, err := json.Marshal(jose.JSONWebKey{Key: f.proofKey})
			require.NoError(t, err)
			e.BotAssertion = sign(t, f.store.deviceKey, deviceKID, claims,
				map[string]any{"cnf": map[string]json.RawMessage{"jwk": private}})
		}, bot.ErrBotAssertionRefused, false},
		{"a replayed assertion", func(_ *testing.T, f *clusterFixture, _ *bot.DelegationExchange) {
			f.store.spent[self.String()+" "+delegationAssert] = true
		}, bot.ErrBotAssertionRefused, true},
		// Check 3: a live declaration places the bot on the device.
		{"a bot of another organization", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims, cnf := f.assertionClaims(t)
			claims.Subject = bot.BotGRN("globex", delegationBotID).String()
			e.BotAssertion = sign(t, f.store.deviceKey, deviceKID, claims, cnf)
		}, bot.ErrBotNotPlaced, false},
		{"a subject that is no bot", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims, cnf := f.assertionClaims(t)
			claims.Subject = self.String()
			e.BotAssertion = sign(t, f.store.deviceKey, deviceKID, claims, cnf)
		}, bot.ErrBotNotPlaced, false},
		{"a declaration withdrawn", func(_ *testing.T, f *clusterFixture, _ *bot.DelegationExchange) {
			f.store.tombstone = true
		}, bot.ErrBotNotPlaced, true},
		// The owner: a registered bot's registrant who left refuses it.
		{"an owner the issuer refuses", func(_ *testing.T, f *clusterFixture, _ *bot.DelegationExchange) {
			f.issuer.ownerErr = identity.ErrNotDelegable
		}, identity.ErrNotDelegable, true},
		// ADR-0362 decision 9: a bot switched off, as the issuer reads it.
		{"a bot switched off", func(_ *testing.T, f *clusterFixture, _ *bot.DelegationExchange) {
			f.issuer.ownerErr = identity.ErrBotSwitchedOff
		}, identity.ErrBotSwitchedOff, true},
		// Check 4: the audience is a deployment the declaration names.
		{"an audience no deployment holds", func(_ *testing.T, _ *clusterFixture, e *bot.DelegationExchange) {
			e.Audience = "tracker.test"
		}, bot.ErrServiceAudienceRefused, true},
		{"a deployment the declaration does not name", func(_ *testing.T, f *clusterFixture, _ *bot.DelegationExchange) {
			f.store.manifest = naming("elsewhere.test")
		}, bot.ErrServiceAudienceRefused, true},
		{"a deployment whose app was since uninstalled", func(_ *testing.T, f *clusterFixture, _ *bot.DelegationExchange) {
			f.store.installed = false
		}, bot.ErrServiceAudienceRefused, true},
		// Check 5: each scope is an action of that service.
		{"no scope", func(_ *testing.T, _ *clusterFixture, e *bot.DelegationExchange) {
			e.Scope = " "
		}, bot.ErrScopeRefused, true},
		{"an action of another service", func(_ *testing.T, _ *clusterFixture, e *bot.DelegationExchange) {
			e.Scope = "codehub:repo.read sandbox:sandbox.exec"
		}, bot.ErrScopeRefused, true},
		{"an action no bot may ask", func(_ *testing.T, _ *clusterFixture, e *bot.DelegationExchange) {
			e.Scope = "codehub:repo.read codehub:repo.secrets"
		}, bot.ErrScopeRefused, true},
		{"an action outside the deployment's scope", func(_ *testing.T, _ *clusterFixture, e *bot.DelegationExchange) {
			e.Scope = "codehub:repo.read codehub:repo.delete"
		}, bot.ErrScopeRefused, true},
		{"a name the catalogue does not hold", func(_ *testing.T, _ *clusterFixture, e *bot.DelegationExchange) {
			e.Scope = "codehub:repo.everything"
		}, bot.ErrScopeRefused, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newClusterFixture(t)
			ex := f.exchange(t)
			tc.change(t, f, &ex)
			got, err := f.svc.MintDelegation(context.Background(), ex)
			assert.ErrorIs(t, err, tc.want)
			assert.Empty(t, f.issuer.issued, "nothing refused is signed")
			assert.Equal(t, ex.Audience, got.Audience)
			if tc.want == bot.ErrSubjectTokenRefused {
				assert.True(t, got.Device.IsZero(), "no device was read")
				return
			}
			assert.Equal(t, self, got.Device)
			assert.Equal(t, grn.Org(self.Organization), got.Owner, "a refusal names the organization")
			assert.Equal(t, tc.bot, !got.Bot.IsZero(), "the bot is answered once read: %v", got.Bot)
		})
	}
}

// TestMintDelegation_SignsATokenForGaramsOwnRoutes holds ADR-0382
// decision 1: garam's own audience is no deployment and no service a
// declaration names, and the bot of a live declaration that names no
// service at all is signed a token for it.
func TestMintDelegation_SignsATokenForGaramsOwnRoutes(t *testing.T) {
	f := newClusterFixture(t)
	f.store.manifest = `{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",
		"metadata":{"namespace":"team-a","name":"reviewer"},
		"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"}}}`
	got, err := f.svc.MintDelegation(context.Background(), f.garamExchange(t))
	require.NoError(t, err)

	placed := bot.BotGRN(self.Organization, delegationBotID)
	assert.Equal(t, []identity.Delegation{{
		Owner: grn.Org(self.Organization), Bot: placed, Audience: garamAudience,
		Scope: []string{"iam:message.send"}, ClientID: self.String(),
		KeyThumbprint: thumbprintOf(t, f.proofKey), Lifetime: signer.MaxDelegationLifetime,
	}}, f.issuer.issued)
	assert.Equal(t, garamAudience, got.Audience)
	assert.True(t, f.store.spent[self.String()+" "+delegationAssert], "the assertion's jti is spent")

	_, err = f.svc.MintDelegation(context.Background(), f.garamExchange(t))
	assert.ErrorIs(t, err, bot.ErrBotAssertionRefused, "a replayed assertion")
	assert.Len(t, f.issuer.issued, 1)
}

// TestMintDelegation_SignsGaramsActionsAsAskedAndNoMore holds that a
// listed action is signed for the placed bot acting for its own
// organization, with the names asked for and none beside them.
func TestMintDelegation_SignsGaramsActionsAsAskedAndNoMore(t *testing.T) {
	for _, scope := range [][]string{
		{"iam:document.read"},
		{"iam:document.write"},
		{"iam:document.write", "iam:message.send"},
		{"iam:document.comment"},
		{"iam:document.comment", "iam:message.send"},
	} {
		t.Run(strings.Join(scope, " "), func(t *testing.T) {
			f := newClusterFixture(t)
			ex := f.garamExchange(t)
			ex.Scope = strings.Join(scope, " ")
			_, err := f.svc.MintDelegation(context.Background(), ex)
			require.NoError(t, err)
			require.Len(t, f.issuer.issued, 1)
			issued := f.issuer.issued[0]
			assert.Equal(t, scope, issued.Scope)
			assert.Equal(t, grn.Org(self.Organization), issued.Owner)
			assert.Equal(t, bot.BotGRN(self.Organization, delegationBotID), issued.Bot)
		})
	}
}

// TestMintDelegation_RefusesForGaramsOwnRoutes holds each refusal to
// garamExchange as its control: every check but the deployment's binds
// garam's own audience, and only a listed action is a scope of it.
func TestMintDelegation_RefusesForGaramsOwnRoutes(t *testing.T) {
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	scoped := func(scope string) func(*testing.T, *clusterFixture, *bot.DelegationExchange) {
		return func(_ *testing.T, _ *clusterFixture, e *bot.DelegationExchange) { e.Scope = scope }
	}
	named := func(audience string) func(*testing.T, *clusterFixture, *bot.DelegationExchange) {
		return func(_ *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			// Named by the declaration too, so the audience alone refuses.
			f.store.manifest = naming(audience)
			e.Audience = audience
		}
	}
	for _, tc := range []struct {
		name   string
		change func(*testing.T, *clusterFixture, *bot.DelegationExchange)
		want   error
	}{
		{"no scope", scoped(" "), bot.ErrScopeRefused},
		{"another iam action", scoped("iam:bot.chat"), bot.ErrScopeRefused},
		{"another iam action beside the listed one", scoped("iam:message.send iam:bot.chat"), bot.ErrScopeRefused},
		{"another service's action beside the listed one", scoped("iam:message.send codehub:repo.read"), bot.ErrScopeRefused},
		{"a longer name", scoped("iam:message.send.all"), bot.ErrScopeRefused},
		{"managing documents", scoped("iam:document.manage"), bot.ErrScopeRefused},
		{"managing documents beside the listed ones", scoped("iam:document.read iam:document.manage"), bot.ErrScopeRefused},
		{"every document action", scoped("iam:document.*"), bot.ErrScopeRefused},
		{"every iam action", scoped("iam:*"), bot.ErrScopeRefused},
		{"garam's audience with a slash", named(garamAudience + "/"), bot.ErrServiceAudienceRefused},
		{"garam's audience in another case", named("https://GARAM.test/api"), bot.ErrServiceAudienceRefused},
		{"garam's origin", named("https://garam.test"), bot.ErrServiceAudienceRefused},
		{"a path under garam's audience", named(garamAudience + "/oauth/token"), bot.ErrServiceAudienceRefused},
		{"a declaration withdrawn", func(_ *testing.T, f *clusterFixture, _ *bot.DelegationExchange) {
			f.store.tombstone = true
		}, bot.ErrBotNotPlaced},
		{"a bot never declared", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims, cnf := f.assertionClaims(t)
			claims.Subject = bot.BotGRN(self.Organization, "decl-b").String()
			e.BotAssertion = sign(t, f.store.deviceKey, deviceKID, claims, cnf)
		}, bot.ErrBotNotPlaced},
		{"a bot of another organization", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims, cnf := f.assertionClaims(t)
			claims.Subject = bot.BotGRN("globex", delegationBotID).String()
			e.BotAssertion = sign(t, f.store.deviceKey, deviceKID, claims, cnf)
		}, bot.ErrBotNotPlaced},
		{"a declaration of no Bot", func(_ *testing.T, f *clusterFixture, _ *bot.DelegationExchange) {
			f.store.manifest = `{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Workspace",
				"metadata":{"namespace":"team-a","name":"small"},"spec":{}}`
		}, bot.ErrBotNotPlaced},
		{"a subject token not live", func(_ *testing.T, _ *clusterFixture, e *bot.DelegationExchange) {
			e.SubjectToken = app.TokenPrefix + strings.Repeat("00", 32)
		}, bot.ErrSubjectTokenRefused},
		{"an unproved workload", func(t *testing.T, _ *clusterFixture, e *bot.DelegationExchange) {
			e.WorkloadProof = sign(t, other, workloadKeyID, serviceAccountClaims())
		}, bot.ErrWorkloadUnproved},
		{"an installation not hosting bots", func(_ *testing.T, f *clusterFixture, _ *bot.DelegationExchange) {
			f.hosts.hosts = map[grn.GRN]bool{}
		}, bot.ErrNotHosting},
		{"an assertion by a key not the device's", func(t *testing.T, f *clusterFixture, e *bot.DelegationExchange) {
			claims, cnf := f.assertionClaims(t)
			e.BotAssertion = sign(t, other, deviceKID, claims, cnf)
		}, bot.ErrBotAssertionRefused},
		{"a bot switched off", func(_ *testing.T, f *clusterFixture, _ *bot.DelegationExchange) {
			f.issuer.ownerErr = identity.ErrBotSwitchedOff
		}, identity.ErrBotSwitchedOff},
	} {
		t.Run(tc.name, func(t *testing.T) {
			control := newClusterFixture(t)
			_, err := control.svc.MintDelegation(context.Background(), control.garamExchange(t))
			require.NoError(t, err, "the control")

			f := newClusterFixture(t)
			ex := f.garamExchange(t)
			tc.change(t, f, &ex)
			_, err = f.svc.MintDelegation(context.Background(), ex)
			assert.ErrorIs(t, err, tc.want)
			assert.Empty(t, f.issuer.issued, "nothing refused is signed")
			assert.Empty(t, f.store.spent, "nothing refused is spent")
		})
	}
}

// TestMintDelegation_ADeploymentUnderGaramsAudienceIsNotAsked holds that
// a deployment configured under garam's own audience, which a bot's
// declaration names, does not open its actions there.
func TestMintDelegation_ADeploymentUnderGaramsAudienceIsNotAsked(t *testing.T) {
	f := newClusterFixture(t)
	f.store.manifest = naming(garamAudience)
	deployments, err := app.ParseDeployments([]byte(
		`{"codehub":{"server":"https://codehub.example","audience":"` + garamAudience + `","level":2}}`))
	require.NoError(t, err)
	svc := bot.NewService(f.store, f.store, nil, nil, bot.Config{
		TokenEndpoint: operator.NewTokenEndpoint(tokenURL, ""), Decisions: f.hosts,
		Deployments: deployments, Installations: f.store, Delegations: f.issuer,
		GaramAudience: garamAudience, Now: func() time.Time { return now },
	})
	ex := f.garamExchange(t)
	ex.Scope = delegationScope
	_, err = svc.MintDelegation(context.Background(), ex)
	require.ErrorIs(t, err, bot.ErrScopeRefused)
	assert.Empty(t, f.issuer.issued)
	_, err = svc.MintDelegation(context.Background(), f.garamExchange(t))
	assert.NoError(t, err, "the control")
}

// TestMintDelegation_AProcessWithoutGaramsAudienceMatchesNone holds
// that an unset audience of garam's is not matched by an exchange that
// names none.
func TestMintDelegation_AProcessWithoutGaramsAudienceMatchesNone(t *testing.T) {
	f := newClusterFixture(t)
	svc := bot.NewService(f.store, f.store, nil, nil, bot.Config{
		TokenEndpoint: operator.NewTokenEndpoint(tokenURL, ""), Decisions: f.hosts,
		Installations: f.store, Delegations: f.issuer, Now: func() time.Time { return now },
	})
	ex := f.garamExchange(t)
	ex.Audience = ""
	_, err := svc.MintDelegation(context.Background(), ex)
	assert.ErrorIs(t, err, bot.ErrServiceAudienceRefused)
	assert.Empty(t, f.issuer.issued)
}

// TestMintDelegation_SpendsTheAssertionOnlyOnceEveryCheckPassed holds
// that a refused exchange leaves the jti for the retry, and a second
// use of a granted one is refused.
func TestMintDelegation_SpendsTheAssertionOnlyOnceEveryCheckPassed(t *testing.T) {
	f := newClusterFixture(t)
	ex := f.exchange(t)
	refused := ex
	refused.Scope = "codehub:repo.everything"
	_, err := f.svc.MintDelegation(context.Background(), refused)
	require.ErrorIs(t, err, bot.ErrScopeRefused)
	assert.Empty(t, f.store.spent)

	_, err = f.svc.MintDelegation(context.Background(), ex)
	require.NoError(t, err)
	_, err = f.svc.MintDelegation(context.Background(), ex)
	assert.ErrorIs(t, err, bot.ErrBotAssertionRefused)
	assert.Len(t, f.issuer.issued, 1)
}

// TestMintDelegation_PassesFaultsAndTheIssuersRefusalThrough holds that
// a store fault is not read as a refused assertion, and that what the
// issuer refuses is answered as it refused it.
func TestMintDelegation_PassesFaultsAndTheIssuersRefusalThrough(t *testing.T) {
	f := newClusterFixture(t)
	fault := errorx.Wrap(errors.New("down"), "get key", errorx.KindInternal)
	f.store.keyFault = fault
	_, err := f.svc.MintDelegation(context.Background(), f.exchange(t))
	assert.ErrorIs(t, err, fault)
	assert.NotErrorIs(t, err, bot.ErrBotAssertionRefused)

	f = newClusterFixture(t)
	f.issuer.err = identity.ErrNotDelegable
	_, err = f.svc.MintDelegation(context.Background(), f.exchange(t))
	assert.ErrorIs(t, err, identity.ErrNotDelegable)
}

// TestMintDelegation_IsUnavailableWithoutAnIssuer holds a process
// holding no issuer to refusing every exchange before reading it.
func TestMintDelegation_IsUnavailableWithoutAnIssuer(t *testing.T) {
	f := newClusterFixture(t)
	svc := bot.NewService(f.store, f.store, nil, nil, bot.Config{
		TokenEndpoint: operator.NewTokenEndpoint(tokenURL, ""), Decisions: f.hosts,
		Installations: f.store, Now: func() time.Time { return now },
	})
	_, err := svc.MintDelegation(context.Background(), f.exchange(t))
	assert.ErrorIs(t, err, bot.ErrDelegationsUnavailable)
	assert.Empty(t, f.store.resolveHash, "nothing was read")
}

// TestMintDelegation_BindsTheKeyEachAssertionCarries holds cnf.jkt to
// the assertion's own cnf.jwk: another key binds another thumbprint.
func TestMintDelegation_BindsTheKeyEachAssertionCarries(t *testing.T) {
	f := newClusterFixture(t)
	first := thumbprintOf(t, f.proofKey)
	_, err := f.svc.MintDelegation(context.Background(), f.exchange(t))
	require.NoError(t, err)

	f.proofKey, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	claims, cnf := f.assertionClaims(t)
	claims.ID = "second-jti"
	ex := f.exchange(t)
	ex.BotAssertion = sign(t, f.store.deviceKey, deviceKID, claims, cnf)
	_, err = f.svc.MintDelegation(context.Background(), ex)
	require.NoError(t, err)

	require.Len(t, f.issuer.issued, 2)
	assert.Equal(t, first, f.issuer.issued[0].KeyThumbprint)
	assert.Equal(t, thumbprintOf(t, f.proofKey), f.issuer.issued[1].KeyThumbprint)
	assert.NotEqual(t, f.issuer.issued[0].KeyThumbprint, f.issuer.issued[1].KeyThumbprint)
}

// TestMintDelegation_ProvesTheWorkloadBeforeCountingOrAsking holds that
// an exchange whose workload proof fails neither asks the hosting
// decision nor draws on the device's bound of BotTokensPerInstance.
func TestMintDelegation_ProvesTheWorkloadBeforeCountingOrAsking(t *testing.T) {
	f := newClusterFixture(t)
	refused := f.exchange(t)
	refused.WorkloadProofType = workload.AssertionTypeSPIFFE
	for range bot.BotTokensPerInstance {
		_, err := f.svc.MintDelegation(context.Background(), refused)
		require.ErrorIs(t, err, bot.ErrWorkloadUnproved)
	}
	assert.Empty(t, f.hosts.asked, "no hosting decision is asked for an unproved workload")
	_, err := f.svc.MintDelegation(context.Background(), f.exchange(t))
	require.NoError(t, err, "the refused exchanges drew nothing on the bound")
}

// unsigned is claims under a header of `alg: none` naming kid, with an
// empty signature.
func unsigned(t *testing.T, kid string, claims ...any) string {
	t.Helper()
	header, err := json.Marshal(map[string]string{"alg": "none", "typ": "JWT", "kid": kid})
	require.NoError(t, err)
	payload := map[string]any{}
	for _, c := range claims {
		raw, err := json.Marshal(c)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, &payload))
	}
	body, err := json.Marshal(payload)
	require.NoError(t, err)
	return base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(body) + "."
}

// hmacSigned is claims signed HS256 under the DER of public, which
// anyone holding the device's public key can compute.
func hmacSigned(t *testing.T, public *rsa.PublicKey, kid string, claims ...any) string {
	t.Helper()
	secret, err := x509.MarshalPKIXPublicKey(public)
	require.NoError(t, err)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.HS256, Key: secret},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", kid))
	require.NoError(t, err)
	builder := jwt.Signed(signer)
	for _, c := range claims {
		builder = builder.Claims(c)
	}
	token, err := builder.Serialize()
	require.NoError(t, err)
	return token
}

// TestMintDelegation_CarriesTheRunTheAssertionNames holds ADR-0475
// decision 3: the run is the assertion's own claim, and an empty one is
// not read as none.
func TestMintDelegation_CarriesTheRunTheAssertionNames(t *testing.T) {
	const run = "5b0d9f57-8d2f-4f0e-9f43-0d1f0c4c2a11"
	f := newClusterFixture(t)
	ex := f.exchange(t)
	claims, cnf := f.assertionClaims(t)
	ex.BotAssertion = sign(t, f.store.deviceKey, deviceKID, claims, cnf, map[string]any{"bot_run": run})
	_, err := f.svc.MintDelegation(t.Context(), ex)
	require.NoError(t, err)
	require.Len(t, f.issuer.issued, 1)
	assert.Equal(t, run, f.issuer.issued[0].BotRun)

	f = newClusterFixture(t)
	ex = f.exchange(t)
	claims, cnf = f.assertionClaims(t)
	ex.BotAssertion = sign(t, f.store.deviceKey, deviceKID, claims, cnf, map[string]any{"bot_run": ""})
	_, err = f.svc.MintDelegation(t.Context(), ex)
	assert.ErrorIs(t, err, bot.ErrBotAssertionRefused)
	assert.Empty(t, f.issuer.issued)
}
