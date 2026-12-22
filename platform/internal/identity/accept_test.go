package identity_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const botRoute = issuerName + "/orgs/acme/registered-bots/pc-1/mail"

// devices holds the instances a cluster's device still stands through.
type devices map[grn.GRN]bool

func (d devices) GetInstance(_ context.Context, g grn.GRN) (*app.Instance, error) {
	if d[g] {
		return &app.Instance{GRN: g}, nil
	}
	return nil, app.ErrInstanceNotFound
}

func (d devices) ListKeys(_ context.Context, g grn.GRN) ([]app.Key, error) {
	if d[g] {
		return []app.Key{{Instance: g, KID: "k-1", State: app.KeyStateActive}}, nil
	}
	return nil, app.ErrInstanceNotFound
}

// keyedDevice is one instance holding keys.
type keyedDevice struct {
	devices
	keys []app.Key
}

func (d keyedDevice) ListKeys(context.Context, grn.GRN) ([]app.Key, error) { return d.keys, nil }

// acceptor is a bot token, the key it is bound to, and the issuer
// reading it.
type acceptor struct {
	key    *signer.Key
	proof  *dpoptest.Key
	proofs *dpoptest.Store
}

func newAcceptor(t *testing.T) acceptor {
	t.Helper()
	return acceptor{key: newKey(t), proof: dpoptest.NewKey(t),
		proofs: dpoptest.NewStore(func() time.Time { return noon })}
}

// issuer is an issuer of the acceptor's key reading sessions, devices
// and the owners opt gives.
func (a acceptor) issuer(t *testing.T, sessions *sessions, instances identity.Instances, opt identity.Option) *identity.Issuer {
	t.Helper()
	issuer, err := identity.NewIssuer(issuerName, a.key, sessions, func() time.Time { return noon },
		identity.WithDPoP(dpop.NewVerifier(a.proofs, func() time.Time { return noon })),
		identity.WithDevices(instances), opt)
	require.NoError(t, err)
	return issuer
}

// token is the bot's token for audience, bound to the acceptor's key.
func (a acceptor) token(t *testing.T, d identity.Delegation, audience string) string {
	t.Helper()
	d.Audience, d.KeyThumbprint = audience, a.proof.Thumbprint(t)
	issued, err := a.issuer(t, liveSessions(), devices{}, botOwners()).IssueDelegation(context.Background(), d)
	require.NoError(t, err)
	return issued.Token
}

// presenting presents token as DPoP with a proof by proofKey.
func presenting(t *testing.T, token string, proofKey *dpoptest.Key) *http.Request {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, botRoute, nil)
	r.Header.Set("Authorization", dpop.TokenType+" "+token)
	claims := dpoptest.Claims(http.MethodGet, botRoute, noon)
	claims["ath"] = dpop.TokenHash(token)
	r.Header.Set("DPoP", proofKey.Sign(t, proofKey.Header(t), claims))
	return r
}

func sessionOf(user grn.GRN, id string) *sessions {
	return &sessions{byToken: map[string]*authn.Session{
		"x": {User: user, ID: id, Kind: authn.SessionCLI, ExpiresAt: noon.Add(time.Hour)},
	}}
}

func desktopDelegation(owner, bot grn.GRN) identity.Delegation {
	d := delegation(owner, bot)
	d.SessionID = "sid-cli"
	return d
}

func TestAcceptDelegation_AcceptsTheBotsTokenBesideAProofOfItsKey(t *testing.T) {
	a := newAcceptor(t)
	token := a.token(t, desktopDelegation(ada, personsBot), issuerName)
	got, err := a.issuer(t, liveSessions(), devices{}, botOwners()).
		AcceptDelegation(context.Background(), presenting(t, token, a.proof), botRoute, token)
	require.NoError(t, err)
	assert.Equal(t, identity.Accepted{Owner: ada, Bot: personsBot, ClientID: instance.String(), SessionID: "sid-cli",
		Scope: []string{"codehub:repo.read"}, KeyThumbprint: a.proof.Thumbprint(t), IssuedAt: noon}, got)
}

// TestAcceptDelegation_RefusesWhatIsNotTheBotsTokenForThisRoute holds
// each of the rules of the acceptance: the key, the audience, and the
// three switches. The control accepts, so a refusal is the rule's.
func TestAcceptDelegation_RefusesWhatIsNotTheBotsTokenForThisRoute(t *testing.T) {
	a := newAcceptor(t)
	other := dpoptest.NewKey(t)
	for name, tc := range map[string]struct {
		d        identity.Delegation
		audience string
		proof    *dpoptest.Key
		sessions *sessions
		owners   identity.Option
	}{
		"control":                {desktopDelegation(ada, personsBot), issuerName, a.proof, liveSessions(), botOwners()},
		"a proof of another key": {desktopDelegation(ada, personsBot), issuerName, other, liveSessions(), botOwners()},
		"another audience":       {desktopDelegation(ada, personsBot), identity.AudienceCodehub, a.proof, liveSessions(), botOwners()},
		"a cut session":          {desktopDelegation(ada, personsBot), issuerName, a.proof, &sessions{byToken: map[string]*authn.Session{}}, botOwners()},
		"another users session":  {desktopDelegation(ada, personsBot), issuerName, a.proof, sessionOf(ben, "sid-cli"), botOwners()},
		"a bot switched off":     {desktopDelegation(ada, personsBot), issuerName, a.proof, liveSessions(), botOwnersWith([]grn.GRN{personsBot})},
		"a suspended owner":      {desktopDelegation(ada, regBot), issuerName, a.proof, liveSessions(), botOwnersWith(nil, ada)},
	} {
		d := tc.d
		issuedBy := a.issuer(t, liveSessions(), devices{}, botOwnersWith(nil))
		d.Audience, d.KeyThumbprint = tc.audience, a.proof.Thumbprint(t)
		issued, err := issuedBy.IssueDelegation(context.Background(), d)
		require.NoError(t, err, name)
		_, err = a.issuer(t, tc.sessions, devices{}, tc.owners).
			AcceptDelegation(context.Background(), presenting(t, issued.Token, tc.proof), botRoute, issued.Token)
		if name == "control" {
			assert.NoError(t, err, name)
			continue
		}
		assert.Error(t, err, name)
	}
}

// TestAcceptDelegation_AnOwnerThatChangedIsRefused: the registrant a
// token named is no longer the owner of the bot.
func TestAcceptDelegation_AnOwnerThatChangedIsRefused(t *testing.T) {
	a := newAcceptor(t)
	token := a.token(t, desktopDelegation(ada, regBot), issuerName)
	moved := identity.WithBotOwners(registrations{
		regBot: {GRN: regBot, Organization: acme, Owner: ben, State: registration.StateActive},
	}, members{acme: {ada, ben}}, adasRecords())
	_, err := a.issuer(t, liveSessions(), devices{}, moved).
		AcceptDelegation(context.Background(), presenting(t, token, a.proof), botRoute, token)
	assert.ErrorIs(t, err, identity.ErrDelegationRefused)
}

// TestAcceptDelegation_ReadsAClustersDeviceFromItsInstance: a token no
// session stands behind lives as long as its instance does.
func TestAcceptDelegation_ReadsAClustersDeviceFromItsInstance(t *testing.T) {
	a := newAcceptor(t)
	token := a.token(t, delegation(acme, orgBot), issuerName)
	_, err := a.issuer(t, liveSessions(), devices{instance: true}, botOwners()).
		AcceptDelegation(context.Background(), presenting(t, token, a.proof), botRoute, token)
	require.NoError(t, err, "control: the instance stands")

	a.proofs = dpoptest.NewStore(func() time.Time { return noon })
	_, err = a.issuer(t, liveSessions(), devices{}, botOwners()).
		AcceptDelegation(context.Background(), presenting(t, token, a.proof), botRoute, token)
	assert.ErrorIs(t, err, identity.ErrDelegationRefused, "an instance that is gone")

	_, err = a.issuer(t, liveSessions(), nil, botOwners()).
		AcceptDelegation(context.Background(), presenting(t, token, a.proof), botRoute, token)
	assert.ErrorIs(t, err, identity.ErrDelegationRefused, "no device records read")
}

// TestStillAccepted_ReadsTheKeyTheDeviceAskedWith holds the device
// switch of a request held open: a cluster's key withdrawn since the
// token was issued ends it, by hand or by a rotation, and one withdrawn
// before does not; a desktop's session holds its key; and the token's
// expiry alone ends neither.
func TestStillAccepted_ReadsTheKeyTheDeviceAskedWith(t *testing.T) {
	at := func(d time.Duration) *time.Time { v := noon.Add(d); return &v }
	live := app.Key{KID: "k-live", State: app.KeyStateActive}
	cluster := identity.Accepted{Owner: acme, Bot: orgBot, ClientID: instance.String(), IssuedAt: noon}
	desktop := identity.Accepted{Owner: ada, Bot: personsBot, ClientID: instance.String(), SessionID: "sid-cli", IssuedAt: noon}
	longAgo := cluster
	longAgo.IssuedAt = noon.Add(-24 * time.Hour)
	keyed := func(key string) *sessions {
		s := sessionOf(ada, "sid-cli")
		s.byToken["x"].Key = key
		return s
	}
	for name, tc := range map[string]struct {
		asked    identity.Accepted
		sessions *sessions
		keys     []app.Key
		refused  bool
	}{
		"a cluster's live key":                {cluster, liveSessions(), []app.Key{live}, false},
		"a token long past its expiry":        {longAgo, liveSessions(), []app.Key{live}, false},
		"a key withdrawn since":               {cluster, liveSessions(), []app.Key{live, {State: app.KeyStateRevoked, RevokedAt: at(time.Minute)}}, true},
		"a key withdrawn as it was signed":    {cluster, liveSessions(), []app.Key{live, {State: app.KeyStateRevoked, RevokedAt: at(-time.Second)}}, true},
		"a key withdrawn before":              {cluster, liveSessions(), []app.Key{live, {State: app.KeyStateRevoked, RevokedAt: at(-time.Hour)}}, false},
		"a rotation that ended since":         {cluster, liveSessions(), []app.Key{live, {State: app.KeyStateRevoked, RetiresAt: at(time.Minute)}}, true},
		"a rotation that is not over":         {cluster, liveSessions(), []app.Key{live, {State: app.KeyStateRetiring, RetiresAt: at(time.Hour)}}, false},
		"a desktop's session with its key":    {desktop, keyed("thumbprint"), nil, false},
		"a desktop's session without its key": {desktop, keyed(""), nil, true},
	} {
		err := newAcceptor(t).issuer(t, tc.sessions, keyedDevice{devices{instance: true}, tc.keys}, botOwners()).
			StillAccepted(context.Background(), tc.asked)
		if tc.refused {
			assert.ErrorIs(t, err, identity.ErrDelegationRefused, name)
			continue
		}
		assert.NoError(t, err, name)
	}
}

// TestAcceptDelegation_SpendsTheProofOnlyOnceTheRestHolds: a request
// refused for another reason leaves the proof unspent, and one accepted
// spends it, so a replay is refused.
func TestAcceptDelegation_SpendsTheProofOnlyOnceTheRestHolds(t *testing.T) {
	a := newAcceptor(t)
	token := a.token(t, desktopDelegation(ada, personsBot), issuerName)
	r := presenting(t, token, a.proof)
	_, err := a.issuer(t, &sessions{byToken: map[string]*authn.Session{}}, devices{}, botOwners()).
		AcceptDelegation(context.Background(), r, botRoute, token)
	require.ErrorIs(t, err, identity.ErrDelegationRefused)
	jtis, _ := a.proofs.Held()
	assert.Zero(t, jtis, "a refused request spends no proof")

	live := a.issuer(t, liveSessions(), devices{}, botOwners())
	_, err = live.AcceptDelegation(context.Background(), r, botRoute, token)
	require.NoError(t, err)
	_, err = live.AcceptDelegation(context.Background(), r, botRoute, token)
	assert.Error(t, err, "a replayed proof")
}

// TestAcceptDelegation_NamesTheBotOfARefusalItCanRecord: the refusal
// of a token after its parties were read answers them, and one before
// does not.
func TestAcceptDelegation_NamesTheBotOfARefusalItCanRecord(t *testing.T) {
	a := newAcceptor(t)
	token := a.token(t, desktopDelegation(ada, personsBot), issuerName)
	got, err := a.issuer(t, &sessions{byToken: map[string]*authn.Session{}}, devices{}, botOwners()).
		AcceptDelegation(context.Background(), presenting(t, token, a.proof), botRoute, token)
	require.Error(t, err)
	assert.Equal(t, personsBot, got.Bot)
	assert.Equal(t, ada, got.Owner)

	got, err = a.issuer(t, liveSessions(), devices{}, botOwners()).
		AcceptDelegation(context.Background(), presenting(t, "not.a.token", a.proof), botRoute, "not.a.token")
	require.Error(t, err)
	assert.True(t, got.Bot.IsZero())
}

func TestAcceptDelegation_NeedsTheProofsAndTheOwnersItReads(t *testing.T) {
	issuer, err := identity.NewIssuer(issuerName, newKey(t), liveSessions(), func() time.Time { return noon })
	require.NoError(t, err)
	_, err = issuer.AcceptDelegation(context.Background(),
		httptest.NewRequest(http.MethodGet, botRoute, nil), botRoute, "token")
	assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
}

func TestCheckOwnerLevel_AnOrganizationOwnsOnlyAtLevelTwo(t *testing.T) {
	for level, want := range map[int]bool{app.LevelUnaware: false, app.LevelActor: false, app.LevelBound: true} {
		assert.Equal(t, want, identity.CheckOwnerLevel(acme, level) == nil, "an organization at level %d", level)
		assert.NoError(t, identity.CheckOwnerLevel(ada, level), "a person at level %d", level)
	}
	assert.ErrorIs(t, identity.CheckOwnerLevel(acme, app.LevelActor), identity.ErrOwnerLevel)
}

// TestIntrospect_AnswersTheActorOnlyBesideAMatchingProof holds the
// introspection of a bot's token (ADR-0374 decision 7): the thumbprint
// of the proof the calling service verified must be the token's, and
// the three switches are read again.
func TestIntrospect_AnswersTheActorOnlyBesideAMatchingProof(t *testing.T) {
	a := newAcceptor(t)
	token := a.token(t, desktopDelegation(ada, personsBot), identity.AudienceCodehub)
	issuer := a.issuer(t, liveSessions(), devices{}, botOwners())
	claims, active, err := issuer.Introspect(context.Background(), identity.AudienceCodehub, token, a.proof.Thumbprint(t))
	require.NoError(t, err)
	require.True(t, active, "control: a matching proof")
	assert.Equal(t, personsBot.String(), claims.Actor)
	assert.Equal(t, ada.String(), claims.Subject)

	_, active, err = issuer.Introspect(context.Background(), identity.AudienceCodehub, token, dpoptest.NewKey(t).Thumbprint(t))
	require.NoError(t, err)
	assert.False(t, active, "a proof of another key")

	cut := a.issuer(t, &sessions{byToken: map[string]*authn.Session{}}, devices{}, botOwners())
	_, active, err = cut.Introspect(context.Background(), identity.AudienceCodehub, token, a.proof.Thumbprint(t))
	require.NoError(t, err)
	assert.False(t, active, "a cut session")

	off := a.issuer(t, liveSessions(), devices{}, botOwnersWith([]grn.GRN{personsBot}))
	_, active, err = off.Introspect(context.Background(), identity.AudienceCodehub, token, a.proof.Thumbprint(t))
	require.NoError(t, err)
	assert.False(t, active, "a bot switched off")
}
