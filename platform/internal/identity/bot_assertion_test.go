package identity_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam/lib/grn"
)

// desktop is a desktop signed in as a person: its key, the session
// bound to that key, and the access token of that session.
type desktop struct {
	key     *dpoptest.Key
	session *authn.Session
}

const desktopToken = "desktop-access"

// newDesktop is user's desktop, whose session lives an hour.
func newDesktop(t *testing.T, user grn.GRN) desktop {
	t.Helper()
	key := dpoptest.NewKey(t)
	return desktop{key: key, session: &authn.Session{User: user, ID: "sid-desktop", Kind: authn.SessionCLI,
		Name: "garam-desktop", Key: key.Thumbprint(t), ExpiresAt: noon.Add(time.Hour)}}
}

// assertionFixture is an issuer that spends assertions' jtis in memory
// and reads bot owners from [botOwners], over the sessions of each
// desktop given.
func assertionFixture(t *testing.T, desktops ...desktop) *identity.Issuer {
	t.Helper()
	byToken := map[string]*authn.Session{}
	for n, d := range desktops {
		token := desktopToken
		if n > 0 {
			token += string(rune('0' + n))
		}
		byToken[token] = d.session
	}
	issuer, err := identity.NewIssuer(issuerName, newKey(t), &sessions{byToken: byToken},
		func() time.Time { return noon },
		identity.WithDPoP(dpop.NewVerifier(dpoptest.NewStore(func() time.Time { return noon }), func() time.Time { return noon })),
		botOwners())
	require.NoError(t, err)
	return issuer
}

// assertion is the bot assertion d signs for bot, binding bound.
func (d desktop) assertion(t *testing.T, bot grn.GRN, bound *dpoptest.Key, edit ...func(map[string]any)) string {
	t.Helper()
	return d.assertionWith(t, bot, bound, nil, edit...)
}

// assertionWith is [desktop.assertion] with its header edited too.
func (d desktop) assertionWith(t *testing.T, bot grn.GRN, bound *dpoptest.Key, header func(map[string]any),
	edit ...func(map[string]any)) string {
	t.Helper()
	claims := map[string]any{
		"sub": bot.String(), "aud": issuerName + identity.TokenPath, "jti": "assertion-1",
		"iat": noon.Unix(), "exp": noon.Add(60 * time.Second).Unix(),
		"cnf": map[string]any{"jwk": bound.PublicJWK(t)},
	}
	for _, change := range edit {
		change(claims)
	}
	head := map[string]any{"typ": identity.AssertionType, "alg": "ES256", "jwk": d.key.PublicJWK(t)}
	if header != nil {
		header(head)
	}
	return d.key.Sign(t, head, claims)
}

func botExchange(token, assertion string) identity.ExchangeRequest {
	req := exchange(token, identity.AudienceCodehub)
	req.ActorToken, req.ActorTokenType, req.Scope = assertion, identity.TokenTypeJWT, "codehub:repo.read codehub:repo.create"
	return req
}

func TestExchange_ADesktopsAssertionIsAnsweredTheDelegatedTokenOfTheBotsOwner(t *testing.T) {
	d := newDesktop(t, ada)
	issuer := assertionFixture(t, d)
	bound := dpoptest.NewKey(t)

	got, err := issuer.Exchange(t.Context(), botExchange(desktopToken, d.assertion(t, regBot, bound)))

	require.NoError(t, err)
	assert.Equal(t, 600, got.ExpiresIn)
	assert.Equal(t, "DPoP", got.Type)
	claims := body(t, got.Token)
	assert.Equal(t, ada.String(), claims["sub"], "sub is the owner the bot's record names")
	assert.Equal(t, regBot.String(), claims["act"].(map[string]any)["sub"])
	assert.Equal(t, map[string]any{"jkt": bound.Thumbprint(t)}, claims["cnf"], "the assertion's cnf.jwk is bound")
	assert.Equal(t, "garam-desktop", claims["client_id"])
	assert.Equal(t, "sid-desktop", claims["sid"])
	assert.Equal(t, "codehub", claims["aud"])
	assert.Equal(t, "codehub:repo.read codehub:repo.create", claims["scope"])
	assert.Equal(t, float64(600), claims["exp"].(float64)-claims["iat"].(float64))
}

func TestExchange_ABotTokenNeverOutlivesTheDesktopsSession(t *testing.T) {
	d := newDesktop(t, ada)
	d.session.ExpiresAt = noon.Add(90 * time.Second)
	issuer := assertionFixture(t, d)

	got, err := issuer.Exchange(t.Context(), botExchange(desktopToken, d.assertion(t, regBot, dpoptest.NewKey(t))))

	require.NoError(t, err)
	assert.Equal(t, 90, got.ExpiresIn)
}

func TestExchange_RefusesAnAssertionWhoseJTIWasSpent(t *testing.T) {
	d := newDesktop(t, ada)
	issuer := assertionFixture(t, d)
	assertion := d.assertion(t, regBot, dpoptest.NewKey(t))

	_, err := issuer.Exchange(t.Context(), botExchange(desktopToken, assertion))
	require.NoError(t, err)
	_, err = issuer.Exchange(t.Context(), botExchange(desktopToken, assertion))

	assert.ErrorIs(t, err, identity.ErrInvalidGrant)
}

func TestExchange_RefusesABotThePersonDoesNotOwn(t *testing.T) {
	d := newDesktop(t, ben)
	issuer := assertionFixture(t, d)

	for name, bot := range map[string]grn.GRN{
		"registered by another member": regBot,
		"declared by the organization": orgBot,
		"under no organization":        personsBot,
	} {
		_, err := issuer.Exchange(t.Context(), botExchange(desktopToken, d.assertion(t, bot, dpoptest.NewKey(t),
			func(c map[string]any) { c["jti"] = name })))
		assert.ErrorIs(t, err, identity.ErrInvalidGrant, name)
	}
}

func TestExchange_RefusesABotSwitchedOffByItsRegistration(t *testing.T) {
	d := newDesktop(t, ada)
	issuer := assertionFixture(t, d)

	_, err := issuer.Exchange(t.Context(), botExchange(desktopToken, d.assertion(t, endedBot, dpoptest.NewKey(t))))

	assert.ErrorIs(t, err, identity.ErrInvalidGrant)
}

func TestExchange_RefusesASessionNotBoundToAKey(t *testing.T) {
	d := newDesktop(t, ada)
	d.session.Key = ""
	issuer := assertionFixture(t, d)

	_, err := issuer.Exchange(t.Context(), botExchange(desktopToken, d.assertion(t, regBot, dpoptest.NewKey(t))))

	assert.ErrorIs(t, err, identity.ErrInvalidGrant)
}

func TestExchange_RefusesAnAssertionSignedByAKeyOtherThanTheSessions(t *testing.T) {
	d := newDesktop(t, ada)
	issuer := assertionFixture(t, d)
	other := desktop{key: dpoptest.NewKey(t)}

	_, err := issuer.Exchange(t.Context(), botExchange(desktopToken, other.assertion(t, regBot, dpoptest.NewKey(t))))

	assert.ErrorIs(t, err, identity.ErrInvalidGrant)
}

func TestExchange_RefusesAnAssertionOutsideWhatItIs(t *testing.T) {
	d := newDesktop(t, ada)
	issuer := assertionFixture(t, d)
	bound := dpoptest.NewKey(t)
	for name, edit := range map[string]func(map[string]any){
		"lapsed":           func(c map[string]any) { c["exp"] = noon.Add(-time.Second).Unix() },
		"issued too early": func(c map[string]any) { c["iat"] = noon.Add(-2 * time.Minute).Unix() },
		"living too long":  func(c map[string]any) { c["exp"] = noon.Add(61 * time.Second).Unix() },
		"for another aud":  func(c map[string]any) { c["aud"] = "https://elsewhere.test/oauth/token" },
		"with no jti":      func(c map[string]any) { delete(c, "jti") },
		"naming no bot":    func(c map[string]any) { c["sub"] = ada.String() },
		"binding no key":   func(c map[string]any) { delete(c, "cnf") },
		"binding a private key": func(c map[string]any) {
			c["cnf"] = map[string]any{"jwk": bound.PrivateJWK(t)}
		},
	} {
		_, err := issuer.Exchange(t.Context(), botExchange(desktopToken, d.assertion(t, regBot, bound, edit)))
		assert.ErrorIs(t, err, identity.ErrInvalidGrant, name)
	}
	_, err := issuer.Exchange(t.Context(), botExchange(desktopToken, "not-a-jwt"))
	assert.ErrorIs(t, err, identity.ErrInvalidGrant, "not a JWT")
}

func TestExchange_RefusesAnActorRequestOutsideTheForm(t *testing.T) {
	d := newDesktop(t, ada)
	issuer := assertionFixture(t, d)
	assertion := d.assertion(t, regBot, dpoptest.NewKey(t))
	for name, edit := range map[string]func(*identity.ExchangeRequest){
		"another actor token type": func(r *identity.ExchangeRequest) { r.ActorTokenType = identity.TokenTypeAccessToken },
		"no scope":                 func(r *identity.ExchangeRequest) { r.Scope = "" },
		"a type without a token":   func(r *identity.ExchangeRequest) { r.ActorToken = "" },
		"a scope without a token":  func(r *identity.ExchangeRequest) { r.ActorToken, r.ActorTokenType = "", "" },
		"an audience outside list": func(r *identity.ExchangeRequest) { r.Audience = "billing" },
	} {
		req := botExchange(desktopToken, assertion)
		edit(&req)
		_, err := issuer.Exchange(t.Context(), req)
		assert.Error(t, err, name)
		assert.NotErrorIs(t, err, identity.ErrInvalidGrant, name)
	}
}

func TestExchange_AnIssuerWithoutADPoPVerifierRefusesADesktopsExchange(t *testing.T) {
	d := newDesktop(t, ada)
	issuer, err := identity.NewIssuer(issuerName, newKey(t),
		&sessions{byToken: map[string]*authn.Session{desktopToken: d.session}}, func() time.Time { return noon }, botOwners())
	require.NoError(t, err)

	_, err = issuer.Exchange(t.Context(), botExchange(desktopToken, d.assertion(t, regBot, dpoptest.NewKey(t))))

	assert.Error(t, err)
	assert.NotErrorIs(t, err, identity.ErrInvalidGrant)
}

// p384JWK is a public P-384 key, which no assertion may use.
func p384JWK(t *testing.T) map[string]any {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	require.NoError(t, err)
	raw, err := private.PublicKey.Bytes()
	require.NoError(t, err)
	return map[string]any{"kty": "EC", "crv": "P-384",
		"x": base64.RawURLEncoding.EncodeToString(raw[1:49]), "y": base64.RawURLEncoding.EncodeToString(raw[49:])}
}

func TestExchange_RefusesAnAssertionWhoseHeaderIsNotABotAssertionsByTheSessionsKey(t *testing.T) {
	d := newDesktop(t, ada)
	issuer := assertionFixture(t, d)
	bound := dpoptest.NewKey(t)
	for name, edit := range map[string]func(map[string]any){
		"another typ":                 func(h map[string]any) { h["typ"] = "JWT" },
		"no typ":                      func(h map[string]any) { delete(h, "typ") },
		"an alg other than ES256":     func(h map[string]any) { h["alg"] = "RS256" },
		"no jwk":                      func(h map[string]any) { delete(h, "jwk") },
		"a jwk not P-256":             func(h map[string]any) { h["jwk"] = p384JWK(t) },
		"a jwk with a private member": func(h map[string]any) { h["jwk"] = d.key.PrivateJWK(t) },
	} {
		_, err := issuer.Exchange(t.Context(), botExchange(desktopToken, d.assertionWith(t, regBot, bound, edit)))
		assert.ErrorIs(t, err, identity.ErrInvalidGrant, name)
	}
}

func TestExchange_RefusesAnAssertionBindingAKeyNotP256(t *testing.T) {
	d := newDesktop(t, ada)
	issuer := assertionFixture(t, d)

	_, err := issuer.Exchange(t.Context(), botExchange(desktopToken, d.assertion(t, regBot, dpoptest.NewKey(t),
		func(c map[string]any) { c["cnf"] = map[string]any{"jwk": p384JWK(t)} })))

	assert.ErrorIs(t, err, identity.ErrInvalidGrant)
}

func TestExchange_RefusesARevokedOrExpiredSession(t *testing.T) {
	d := newDesktop(t, ada)
	issuer := assertionFixture(t, d)
	assertion := d.assertion(t, regBot, dpoptest.NewKey(t))

	_, err := issuer.Exchange(t.Context(), botExchange("revoked-access", assertion))
	assert.ErrorIs(t, err, identity.ErrInvalidGrant, "revoked")

	d.session.ExpiresAt = noon
	_, err = issuer.Exchange(t.Context(), botExchange(desktopToken, assertion))
	assert.ErrorIs(t, err, identity.ErrInvalidGrant, "expired")
}

func TestExchange_RefusesAScopeThatIsNotKnownActionsOfTheAudience(t *testing.T) {
	d := newDesktop(t, ada)
	issuer := assertionFixture(t, d)
	names := make([]string, 0, 33)
	for _, action := range grn.Actions() {
		names = append(names, action.Name)
	}
	require.GreaterOrEqual(t, len(names), 33)
	for name, scope := range map[string]string{
		"an unknown name":           "codehub:repo.read codehub:nothing.do",
		"an action no bot may ask":  "codehub:repo.read codehub:repo.secrets",
		"a repeated name":           "codehub:repo.read codehub:repo.read",
		"a name of another service": "codehub:repo.read sandbox:" + "x",
		"more than 32 names":        strings.Join(names[:33], " "),
		"only blanks":               "  ",
	} {
		req := botExchange(desktopToken, d.assertion(t, regBot, dpoptest.NewKey(t),
			func(c map[string]any) { c["jti"] = name }))
		req.Scope = scope
		_, err := issuer.Exchange(t.Context(), req)
		assert.ErrorIs(t, err, identity.ErrInvalidRequest, name)
	}
}

func TestExchange_AnActionOfAnotherServiceIsNotAskedForCodehub(t *testing.T) {
	d := newDesktop(t, ada)
	issuer := assertionFixture(t, d)
	var other string
	for _, action := range grn.Actions() {
		if !strings.HasPrefix(action.Name, "codehub:") {
			other = action.Name
			break
		}
	}
	req := botExchange(desktopToken, d.assertion(t, regBot, dpoptest.NewKey(t)))
	req.Scope = other

	_, err := issuer.Exchange(t.Context(), req)

	assert.ErrorIs(t, err, identity.ErrInvalidRequest)
}

// desktopIssuer is assertionFixture with the bot owners given.
func desktopIssuer(t *testing.T, d desktop, owners identity.Option) *identity.Issuer {
	t.Helper()
	issuer, err := identity.NewIssuer(issuerName, newKey(t),
		&sessions{byToken: map[string]*authn.Session{desktopToken: d.session}}, func() time.Time { return noon },
		identity.WithDPoP(dpop.NewVerifier(dpoptest.NewStore(func() time.Time { return noon }), func() time.Time { return noon })),
		owners)
	require.NoError(t, err)
	return issuer
}

func TestExchange_RefusesABotSwitchedOffAsInvalidGrant(t *testing.T) {
	d := newDesktop(t, ada)
	for name, owners := range map[string]identity.Option{
		"switched off": botOwnersWith([]grn.GRN{regBot}),
		"control":      botOwnersWith(nil),
	} {
		_, err := desktopIssuer(t, d, owners).Exchange(t.Context(),
			botExchange(desktopToken, d.assertion(t, regBot, dpoptest.NewKey(t))))
		if name == "control" {
			require.NoError(t, err, name)
			continue
		}
		assert.ErrorIs(t, err, identity.ErrInvalidGrant, name)
		assert.NotErrorIs(t, err, identity.ErrBotSwitchedOff, "a desktop is not told which bots are off")
	}
}

func TestExchange_RefusesABotOfASuspendedOwner(t *testing.T) {
	d := newDesktop(t, ada)

	_, err := desktopIssuer(t, d, botOwnersWith(nil, ada)).Exchange(t.Context(),
		botExchange(desktopToken, d.assertion(t, regBot, dpoptest.NewKey(t))))

	assert.ErrorIs(t, err, identity.ErrInvalidGrant)
}

// TestBotMayAsk_EveryCodehubActionWasReviewed fails when the catalogue
// gains a codehub action nobody has decided a bot may ask: add it here,
// or to the list [identity.BotMayAsk] reads (ADR-0407).
func TestBotMayAsk_EveryCodehubActionWasReviewed(t *testing.T) {
	askable := []string{
		"codehub:org.delete", "codehub:org.use", "codehub:repo.create", "codehub:repo.delete",
		"codehub:repo.image_pull", "codehub:repo.image_push", "codehub:repo.propose",
		"codehub:repo.read", "codehub:repo.release", "codehub:repo.run", "codehub:repo.write",
		"codehub:runner.administer",
	}
	var found []string
	for _, action := range grn.Actions() {
		if strings.HasPrefix(action.Name, "codehub:") && identity.BotMayAsk(action.Name) {
			found = append(found, action.Name)
		}
	}

	assert.ElementsMatch(t, askable, found)
	assert.False(t, identity.BotMayAsk("codehub:repo.secrets"))
}
