package authn

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"golang.org/x/oauth2"

	"github.com/garamsh/garam-server/platform/internal/naming"
	"github.com/garamsh/garam/lib/errorx"
)

// AppleConfig configures Sign in with Apple (ADR-0235). ClientID is the
// Services ID, TeamID and KeyID name the team and the Sign in with
// Apple key, and PrivateKey is that key's .p8 file as read, PEM PKCS#8.
// Issuer defaults to https://appleid.apple.com and exists for tests,
// as Now does.
type AppleConfig struct {
	ClientID    string
	TeamID      string
	KeyID       string
	PrivateKey  []byte
	RedirectURL string
	Issuer      string
	Now         func() time.Time
}

const (
	// appleIssuer is the OIDC issuer for Apple accounts, and the
	// audience a client secret names.
	appleIssuer = "https://appleid.apple.com"
	// AppleSubjectPrefix opens every subject the Apple provider
	// asserts. No other provider may assert one under it (ADR-0235).
	AppleSubjectPrefix = "apple-"
	// appleSubjectHexLen is how much of the SHA-256 of Apple's subject
	// the identifier keeps: 128 bits, within a GRN segment beside the
	// prefix whatever form Apple's subject takes.
	appleSubjectHexLen = 32
	// appleClientSecretTTL bounds each client secret. One is signed
	// per exchange, so it need outlive only that request.
	appleClientSecretTTL = 5 * time.Minute
	// appleIssuedAtLeeway is the clock skew an ID token's iat may run
	// ahead of this server's clock by.
	appleIssuedAtLeeway = time.Minute
	// applePrivateRelayDomain is the domain of the addresses Apple
	// hands out when a person hides their own.
	applePrivateRelayDomain = "privaterelay.appleid.com"
	// maxFormNickname bounds the name a form post may set, in runes.
	maxFormNickname = 64
)

// FormPostProvider is a Provider that answers its callback by form
// post (response_mode=form_post), and whose post may carry a profile
// its ID token does not.
type FormPostProvider interface {
	Provider
	// FormNickname reads the nickname the provider's form post
	// carries, or "" where it carries none. The value is not signed:
	// it names a new account and decides nothing else.
	FormNickname(form url.Values) string
	// FormCancelled reports whether a form post that carries an error
	// says the person cancelled at the provider, rather than the
	// provider refusing the sign-in.
	FormCancelled(form url.Values) bool
}

// RevokingProvider is a Provider that ends garam's access where it is
// given back the Identity's Grant.
type RevokingProvider interface {
	Provider
	Revoke(ctx context.Context, grant string) error
}

type appleProvider struct {
	oauth2   oauth2.Config
	verifier *oidc.IDTokenVerifier
	signer   jose.Signer
	teamID   string
	audience string
	// revocation is where a token is revoked, empty where the issuer names
	// none.
	revocation string
	now        func() time.Time
}

// NewAppleProvider constructs the Apple Provider. It parses the key
// first, so a key that cannot sign stops construction before any
// round trip, then discovers OIDC metadata from the issuer.
func NewAppleProvider(ctx context.Context, cfg AppleConfig) (FormPostProvider, error) {
	if cfg.ClientID == "" || cfg.TeamID == "" || cfg.KeyID == "" {
		return nil, errorx.New(errorx.KindInvalidArgument, "apple: client id, team id and key id are required")
	}
	key, err := parseAppleKey(cfg.PrivateKey)
	if err != nil {
		return nil, err
	}
	signer, err := jose.NewSigner(
		jose.SigningKey{Algorithm: jose.ES256, Key: jose.JSONWebKey{Key: key, KeyID: cfg.KeyID}},
		(&jose.SignerOptions{}).WithType("JWT"),
	)
	if err != nil {
		return nil, errorx.Wrap(err, "apple: signer", errorx.KindInvalidArgument)
	}
	issuer := cfg.Issuer
	if issuer == "" {
		issuer = appleIssuer
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	p, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, errorx.Wrap(err, "oidc discovery", errorx.KindUnavailable)
	}
	var metadata struct {
		Revocation string `json:"revocation_endpoint"`
	}
	if err := p.Claims(&metadata); err != nil {
		return nil, errorx.Wrap(err, "oidc discovery", errorx.KindUnavailable)
	}
	endpoint := p.Endpoint()
	// Apple reads the client credentials from the form body.
	endpoint.AuthStyle = oauth2.AuthStyleInParams
	return &appleProvider{
		oauth2: oauth2.Config{
			ClientID:    cfg.ClientID,
			RedirectURL: cfg.RedirectURL,
			Endpoint:    endpoint,
			Scopes:      []string{"name", "email"},
		},
		// Apple signs ID tokens with RS256 alone. Pinned here rather
		// than read from discovery, so a document that listed another
		// algorithm would not widen what the verifier accepts.
		verifier: p.Verifier(&oidc.Config{
			ClientID:             cfg.ClientID,
			Now:                  now,
			SupportedSigningAlgs: []string{oidc.RS256},
		}),
		signer:     signer,
		teamID:     cfg.TeamID,
		audience:   issuer,
		revocation: metadata.Revocation,
		now:        now,
	}, nil
}

// parseAppleKey reads a .p8 file: one PEM block holding a PKCS#8 P-256
// key. Errors name the failure and never the bytes.
func parseAppleKey(raw []byte) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(raw)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, errorx.New(errorx.KindInvalidArgument, "apple: key is not a PEM private key")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errorx.New(errorx.KindInvalidArgument, "apple: key is not PKCS#8")
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, errorx.New(errorx.KindInvalidArgument, "apple: key is not a P-256 key")
	}
	return key, nil
}

// Name returns the provider key used in API paths.
func (a *appleProvider) Name() string { return "apple" }

// AuthCodeURL returns Apple's authorization URL: the PKCE S256
// challenge and the nonce derive from the verifier, and the answer
// comes by form post, which Apple requires once a scope is asked for.
func (a *appleProvider) AuthCodeURL(state, verifier string) string {
	return a.oauth2.AuthCodeURL(state,
		oauth2.S256ChallengeOption(verifier),
		oauth2.SetAuthURLParam("response_mode", "form_post"),
		oauth2.SetAuthURLParam("nonce", nonceFor(verifier)),
	)
}

// Exchange signs a client secret, trades the code for tokens, and
// verifies the ID token: an RS256 signature against the issuer's keys,
// issuer, audience, expiry, an issued-at not in the future, and the
// nonce this flow's verifier derives.
func (a *appleProvider) Exchange(ctx context.Context, code, verifier string) (*Identity, error) {
	secret, err := a.clientSecret()
	if err != nil {
		return nil, err
	}
	conf := a.oauth2
	conf.ClientSecret = secret
	token, err := conf.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, errorx.Wrap(err, "token exchange", errorx.KindUnauthenticated)
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok {
		return nil, errorx.New(errorx.KindUnauthenticated, "missing id_token")
	}
	idToken, err := a.verifier.Verify(ctx, raw)
	if err != nil {
		return nil, errorx.Wrap(err, "id token verify", errorx.KindUnauthenticated)
	}
	// go-oidc checks expiry and not issuance: a token claiming to be
	// issued later than now, or not saying when, is not one Apple
	// issued for this exchange.
	if idToken.IssuedAt.IsZero() || idToken.IssuedAt.After(a.now().Add(appleIssuedAtLeeway)) {
		return nil, errorx.New(errorx.KindUnauthenticated, "id token issued-at is missing or in the future")
	}
	want := nonceFor(verifier)
	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(want)) != 1 {
		return nil, errorx.New(errorx.KindUnauthenticated, "id token nonce mismatch")
	}
	if idToken.Subject == "" {
		return nil, errorx.New(errorx.KindUnauthenticated, "id token names no subject")
	}
	var claims struct {
		Email         string    `json:"email"`
		EmailVerified appleBool `json:"email_verified"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return nil, errorx.Wrap(err, "id token claims", errorx.KindUnauthenticated)
	}
	subject := AppleSubject(idToken.Subject)
	// The token names nobody, and an email address is nobody's name to
	// show (ADR-0394 decision 6): FormNickname has the name, where
	// there is one.
	identity := &Identity{Subject: subject}
	setAppleEmail(identity, claims.Email, bool(claims.EmailVerified))
	if a.revocation != "" {
		identity.Grant = token.AccessToken
	}
	return identity, nil
}

// setAppleEmail gives identity the address Apple verified. One it gives in
// place of the person's reaches them too, and is told apart: nobody mails
// an invitation to it.
func setAppleEmail(identity *Identity, email string, verified bool) {
	if !verified || email == "" {
		return
	}
	identity.VerifiedEmail, identity.EmailVouched, identity.EmailRelayed = email, true, isPrivateRelay(email)
}

// appleBool reads a claim Apple sends as a JSON boolean or as the
// string "true" or "false".
type appleBool bool

// UnmarshalJSON takes true, false, "true" and "false"; anything else
// is refused rather than read as false.
func (b *appleBool) UnmarshalJSON(data []byte) error {
	switch string(data) {
	case "true", `"true"`:
		*b = true
	case "false", `"false"`, "null":
		*b = false
	default:
		return errorx.New(errorx.KindUnauthenticated, "id token email_verified is neither true nor false")
	}
	return nil
}

// clientSecret signs the ES256 JWT Apple takes as the client secret:
// the team as issuer, the Services ID as subject, the issuer as
// audience, and the key's ID in the header.
func (a *appleProvider) clientSecret() (string, error) {
	now := a.now()
	secret, err := jwt.Signed(a.signer).Claims(jwt.Claims{
		Issuer:   a.teamID,
		Subject:  a.oauth2.ClientID,
		Audience: jwt.Audience{a.audience},
		IssuedAt: jwt.NewNumericDate(now),
		Expiry:   jwt.NewNumericDate(now.Add(appleClientSecretTTL)),
	}).Serialize()
	if err != nil {
		return "", errorx.Wrap(err, "apple: client secret")
	}
	return secret, nil
}

// maxRevocationAnswer bounds what is read of Apple's answer.
const maxRevocationAnswer = 4 << 10

// Revoke asks Apple to end garam's access by a token it gave at a sign-in
// ("Revoke tokens" of the Sign in with Apple REST API).
func (a *appleProvider) Revoke(ctx context.Context, grant string) error {
	secret, err := a.clientSecret()
	if err != nil {
		return err
	}
	form := url.Values{"client_id": {a.oauth2.ClientID}, "client_secret": {secret},
		"token": {grant}, "token_type_hint": {"access_token"}}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, a.revocation, strings.NewReader(form.Encode()))
	if err != nil {
		return errorx.Wrap(err, "apple: revocation")
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	answer, err := http.DefaultClient.Do(r)
	if err != nil {
		return errorx.Wrap(err, "apple: revocation", errorx.KindUnavailable)
	}
	defer func() { _ = answer.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(answer.Body, maxRevocationAnswer))
	if answer.StatusCode != http.StatusOK {
		return errorx.New(errorx.KindUnavailable, "apple: revocation answered "+answer.Status)
	}
	return nil
}

// appleUserCancelled is the error Apple posts when the person cancels
// at its sign-in page.
const appleUserCancelled = "user_cancelled_authorize"

// FormCancelled reports whether Apple's post says the person cancelled.
func (a *appleProvider) FormCancelled(form url.Values) bool {
	return form.Get("error") == appleUserCancelled
}

// FormNickname reads the name Apple posts in the `user` field, which
// it sends on the first authorization alone. The JSON is
// {"name":{"firstName":"…","lastName":"…"},"email":"…"}; the name is
// trimmed, stripped of control characters and bounded.
func (a *appleProvider) FormNickname(form url.Values) string {
	raw := form.Get("user")
	if raw == "" {
		return ""
	}
	var user struct {
		Name struct {
			FirstName string `json:"firstName"`
			LastName  string `json:"lastName"`
		} `json:"name"`
	}
	if err := json.Unmarshal([]byte(raw), &user); err != nil {
		return ""
	}
	return CleanNickname(user.Name.FirstName + " " + user.Name.LastName)
}

// CleanNickname strips what nobody sees, collapses the space around the
// rest, and bounds the result to maxFormNickname runes. An email address
// is cleaned to nothing.
func CleanNickname(s string) string {
	s = naming.OfPerson(s)
	s = strings.Join(strings.Fields(s), " ")
	if runes := []rune(s); len(runes) > maxFormNickname {
		s = strings.TrimSpace(string(runes[:maxFormNickname]))
	}
	return s
}

// AppleSubject is the identifier a user signed in with Apple holds:
// the prefix and 128 bits of the SHA-256 of Apple's team-scoped
// subject. Hashing fits any form Apple's subject takes into a GRN
// segment (ADR-0235).
func AppleSubject(sub string) string {
	sum := sha256.Sum256([]byte(sub))
	return AppleSubjectPrefix + hex.EncodeToString(sum[:])[:appleSubjectHexLen]
}

// nonceFor derives the nonce a flow sends from its PKCE verifier, so
// the nonce is held where the verifier is and needs no store of its
// own. It is a hash under a label of its own, so it is not the S256
// challenge and reveals nothing of the verifier.
func nonceFor(verifier string) string {
	sum := sha256.Sum256([]byte("garam-oidc-nonce\x00" + verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// isPrivateRelay reports whether email is an address Apple relays for
// a person who hid their own. It reaches them, and names nobody.
func isPrivateRelay(email string) bool {
	_, domain, ok := strings.Cut(email, "@")
	return ok && strings.EqualFold(domain, applePrivateRelayDomain)
}
