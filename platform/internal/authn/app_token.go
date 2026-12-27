package authn

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"slices"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/garamsh/garam-server/platform/internal/naming"
	"github.com/garamsh/garam/lib/errorx"
)

// ReasonIDTokenRejected is the code a refused ID token carries.
const ReasonIDTokenRejected = "id_token_rejected"

// ErrIDTokenRejected refuses an ID token a phone sent, whatever is wrong
// with it (ADR-0452).
var ErrIDTokenRejected = errorx.NewWithReason(errorx.KindUnauthenticated,
	errorx.Reason{Code: ReasonIDTokenRejected}, "the ID token was not accepted")

// AppNonce is the nonce an ID token for garam's own app carries: it
// names the provider and the key the session will be bound to, so a
// token taken from one phone opens nothing with another's key.
func AppNonce(provider, thumbprint string) string {
	sum := sha256.Sum256([]byte("garam-app-sign-in\x00" + provider + "\x00" + thumbprint))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// AppTokens verifies the ID tokens one provider gives garam's own app.
type AppTokens struct {
	provider  string
	audiences []string
	verifier  *oidc.IDTokenVerifier
	now       func() time.Time
}

// NewAppTokens discovers provider, "google" or "apple", and takes its ID
// tokens whose audience is one of audiences. issuer defaults to the
// provider's own and exists for tests.
func NewAppTokens(ctx context.Context, provider string, audiences []string, issuer string) (*AppTokens, error) {
	if issuer == "" {
		switch provider {
		case "google":
			issuer = googleIssuer
		case "apple":
			issuer = appleIssuer
		}
	}
	if issuer == "" || len(audiences) == 0 || slices.Contains(audiences, "") {
		return nil, errorx.New(errorx.KindInvalidArgument, "app tokens: a known provider and its audiences are required")
	}
	p, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, errorx.Wrap(err, "oidc discovery", errorx.KindUnavailable)
	}
	// The audience is checked against the list below.
	return &AppTokens{provider: provider, audiences: audiences, now: time.Now, verifier: p.Verifier(&oidc.Config{
		SkipClientIDCheck: true, SupportedSigningAlgs: []string{oidc.RS256},
	})}, nil
}

// Provider is the provider's name.
func (a *AppTokens) Provider() string { return a.provider }

// Verify checks raw's signature, issuer, expiry, issue time, audience and
// nonce, and answers who it names, or ErrIDTokenRejected.
func (a *AppTokens) Verify(ctx context.Context, raw, nonce string) (*Identity, error) {
	token, err := a.verifier.Verify(ctx, raw)
	if err != nil {
		return nil, ErrIDTokenRejected
	}
	if len(token.Audience) != 1 || !slices.Contains(a.audiences, token.Audience[0]) ||
		token.IssuedAt.IsZero() || token.IssuedAt.After(a.now().Add(appleIssuedAtLeeway)) ||
		subtle.ConstantTimeCompare([]byte(token.Nonce), []byte(nonce)) != 1 || token.Subject == "" {
		return nil, ErrIDTokenRejected
	}
	var claims struct {
		Name          string    `json:"name"`
		Email         string    `json:"email"`
		EmailVerified appleBool `json:"email_verified"`
		HostedDomain  string    `json:"hd"`
	}
	if err := token.Claims(&claims); err != nil {
		return nil, ErrIDTokenRejected
	}
	identity := &Identity{Subject: token.Subject, Nickname: naming.OfPerson(claims.Name)}
	if a.provider == "apple" {
		identity.Subject = AppleSubject(token.Subject)
		identity.Nickname = ""
	}
	switch {
	case a.provider == "apple":
		setAppleEmail(identity, claims.Email, bool(claims.EmailVerified))
	case bool(claims.EmailVerified) && claims.Email != "":
		identity.VerifiedEmail, identity.EmailVouched = claims.Email, googleVouches(claims.Email, claims.HostedDomain)
	}
	return identity, nil
}
