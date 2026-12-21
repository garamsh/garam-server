// Package identity is garam as an OIDC issuer (ADR-0141): the
// discovery document and key set it publishes, the RFC 8693 exchange
// of a CLI session's access token for a signed token, the RFC 7662
// introspection a service asks of one, and the authorization code flow
// with PKCE its registered clients sign in by (garam ADR 0340). The
// sessions and codes it reads and opens are the sign-in domain's, kept
// through the stores it is given. What a token vouches for is the
// session row it names by `sid`, so revoking the session is deleting
// the row, and the next exchange is refused and the next introspection
// answers inactive.
package identity

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The audiences a token may be issued for: a static list held here and
// not in configuration or a table (ADR-0141 item 4).
const (
	AudiencePolicy  = "policy"
	AudienceCodehub = "codehub"
)

// Audiences is the whole list, in the order the documents name it.
var Audiences = []string{AudiencePolicy, AudienceCodehub}

// The RFC 8693 identifiers the exchange speaks.
const (
	GrantTypeTokenExchange = "urn:ietf:params:oauth:grant-type:token-exchange"
	// TokenTypeAccessToken names the subject token, and is also what the
	// response's issued_token_type says (ADR-0141 item 3).
	TokenTypeAccessToken = "urn:ietf:params:oauth:token-type:access_token"
	TokenTypeJWT         = "urn:ietf:params:oauth:token-type:jwt"
)

// Paths the issuer's operations are served at, beneath the issuer.
const (
	JWKSPath  = "/oauth/jwks"
	TokenPath = "/oauth/token"
)

// What a refusal is. Each is a sentinel the transport translates to
// RFC 6749's code, and none names which part of the subject failed.
var (
	// ErrInvalidRequest is a parameter missing, repeated or of a value
	// the exchange does not take.
	ErrInvalidRequest = errorx.New(errorx.KindInvalidArgument, "identity: invalid request")
	// ErrInvalidTarget is an audience outside [Audiences].
	ErrInvalidTarget = errorx.New(errorx.KindInvalidArgument, "identity: audience is not one the issuer serves")
	// ErrInvalidGrant is a subject token that is not the access token of
	// a CLI session with life left in it: a refresh token, an ID token,
	// a machine token, a browser session, or a session revoked or
	// expired.
	ErrInvalidGrant = errorx.New(errorx.KindUnauthenticated, "identity: subject token is not a live session's access token")
)

// Sessions is what the issuer reads sessions through.
type Sessions interface {
	// Get answers the live session whose access token is token, or
	// authn.ErrSessionNotFound.
	Get(ctx context.Context, token string) (*authn.Session, error)
	// GetByID answers the live session whose row id is id, or
	// authn.ErrSessionNotFound.
	GetByID(ctx context.Context, id string) (*authn.Session, error)
}

// ParseIssuer returns raw where it is an issuer identity of ADR-0141
// item 7: https, a lowercase host, no empty port and no user
// information, the path /api, no trailing slash, query or fragment. The
// identity is compared byte for byte wherever it is read, so only the
// one spelling is accepted and none is normalized. http is accepted on
// a localhost name alone, which a development stack serves its site on
// (garam ADR 0340); the chart renders https only.
func ParseIssuer(raw string) (string, error) {
	invalid := errorx.New(errorx.KindInvalidArgument,
		"issuer: https (http on a localhost name), a lowercase host with no empty port, path /api, no trailing slash")
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil ||
		(u.Scheme != "https" && (u.Scheme != "http" || !localhostName(u.Hostname()))) ||
		u.Host != strings.ToLower(u.Host) || strings.HasSuffix(u.Host, ":") ||
		u.Path != "/api" || u.RawQuery != "" || u.Fragment != "" ||
		raw != u.Scheme+"://"+u.Host+"/api" {
		return "", invalid
	}
	return raw, nil
}

// ClaimsSupported are the claims a token of the issuer may carry, as
// the discovery document lists them (ADR-0334).
var ClaimsSupported = []string{"iss", "sub", "aud", "iat", "exp", "jti", "sid", "org", "act",
	"client_id", "scope", "cnf", "auth_time", "nonce", "name"}

// ErrSameKey is a second key that is the signing key itself.
var ErrSameKey = errorx.New(errorx.KindInvalidArgument,
	"identity: the second key is the signing key; a rotation publishes two different keys")

// Issuer exchanges and introspects. It is built once with the key the
// platform signs with and, while that key is replaced, a second key it
// publishes and accepts beside it (ADR-0334). It is safe for
// concurrent use.
type Issuer struct {
	issuer    string
	key       *signer.Key
	second    *signer.Key
	until     time.Time
	sessions  Sessions
	now       func() time.Time
	discovery []byte
	jwks      []byte
	// jwksBoth is the set while the second key is published: the
	// signing key first, then the second.
	jwksBoth []byte
	// flow is the authorization code flow, nil where no client is
	// registered (garam ADR 0340).
	flow *codeFlow
}

// Option is a setting of [NewIssuer] beyond what every issuer has.
type Option func(*Issuer)

// WithSecondKey has the issuer publish key in its key set beside the
// signing key and accept the tokens key signed, until until (ADR-0334).
// It is the key that will sign next, published before it signs, with
// a zero until, which keeps it with no end; or the key that signed
// before, kept until every token it signed has expired. From until on
// the key is gone from the set and its tokens are refused.
func WithSecondKey(key *signer.Key, until time.Time) Option {
	return func(i *Issuer) { i.second, i.until = key, until }
}

// NewIssuer builds the issuer named by issuer, which [ParseIssuer]
// read, signing with key. A nil now takes time.Now.
func NewIssuer(issuer string, key *signer.Key, sessions Sessions, now func() time.Time,
	opts ...Option) (*Issuer, error) {
	built := &Issuer{issuer: issuer, key: key, sessions: sessions, now: now}
	for _, opt := range opts {
		opt(built)
	}
	if built.now == nil {
		built.now = time.Now
	}
	jwks, err := key.JWKS()
	if err != nil {
		return nil, err
	}
	built.jwks = jwks
	if built.second != nil {
		if built.second.ID() == key.ID() {
			return nil, ErrSameKey
		}
		if built.jwksBoth, err = signer.KeySet(key, built.second); err != nil {
			return nil, err
		}
	}
	discovery, err := json.Marshal(discoveryDocument{
		Issuer:                           issuer,
		AuthorizationEndpoint:            issuer + AuthorizePath,
		JWKSURI:                          issuer + JWKSPath,
		TokenEndpoint:                    issuer + TokenPath,
		UserInfoEndpoint:                 issuer + UserInfoPath,
		GrantTypesSupported:              []string{GrantTypeAuthorizationCode, GrantTypeRefreshToken, GrantTypeTokenExchange},
		ResponseTypesSupported:           []string{"code"},
		ResponseModesSupported:           []string{"query"},
		ScopesSupported:                  []string{ScopeOpenID, ScopeProfile},
		CodeChallengeMethodsSupported:    []string{"S256"},
		SubjectTypesSupported:            []string{"public"},
		IDTokenSigningAlgValuesSupported: []string{"RS256"},
		TokenEndpointAuthMethods:         []string{"none"},
		ClaimsSupported:                  ClaimsSupported,
		IssParameterSupported:            true,
	})
	if err != nil {
		return nil, errorx.Wrap(err, "identity: encode discovery document", errorx.KindInternal)
	}
	built.discovery = discovery
	return built, nil
}

// discoveryDocument is the body served at the discovery path.
type discoveryDocument struct {
	Issuer                           string   `json:"issuer"`
	AuthorizationEndpoint            string   `json:"authorization_endpoint"`
	JWKSURI                          string   `json:"jwks_uri"`
	TokenEndpoint                    string   `json:"token_endpoint"`
	UserInfoEndpoint                 string   `json:"userinfo_endpoint"`
	GrantTypesSupported              []string `json:"grant_types_supported"`
	ResponseTypesSupported           []string `json:"response_types_supported"`
	ResponseModesSupported           []string `json:"response_modes_supported"`
	ScopesSupported                  []string `json:"scopes_supported"`
	CodeChallengeMethodsSupported    []string `json:"code_challenge_methods_supported"`
	SubjectTypesSupported            []string `json:"subject_types_supported"`
	IDTokenSigningAlgValuesSupported []string `json:"id_token_signing_alg_values_supported"`
	TokenEndpointAuthMethods         []string `json:"token_endpoint_auth_methods_supported"`
	ClaimsSupported                  []string `json:"claims_supported"`
	IssParameterSupported            bool     `json:"authorization_response_iss_parameter_supported"`
}

// Discovery is the discovery document, ready to serve.
// Identifier is the issuer identifier, GARAM_IDENTITY_ISSUER.
func (i *Issuer) Identifier() string { return i.issuer }

func (i *Issuer) Discovery() []byte { return i.discovery }

// JWKS is the key set, ready to serve: the signing key, and the second
// key beside it while that one is published.
func (i *Issuer) JWKS() []byte {
	if i.secondPublished(i.now()) {
		return i.jwksBoth
	}
	return i.jwks
}

// secondPublished reports whether the second key is in the set at now.
func (i *Issuer) secondPublished(now time.Time) bool {
	return i.second != nil && (i.until.IsZero() || now.Before(i.until))
}

// verify answers the claims of a token the signing key signed, or the
// second key while it is published, at now.
func (i *Issuer) verify(token string, now time.Time) (signer.Claims, error) {
	claims, err := i.key.Verify(token, now)
	if err != nil && i.secondPublished(now) {
		return i.second.Verify(token, now)
	}
	return claims, err
}

// ExchangeRequest is an RFC 8693 request as the exchange reads it.
type ExchangeRequest struct {
	SubjectToken       string
	SubjectTokenType   string
	Audience           string
	RequestedTokenType string
}

// Exchanged is the exchange's answer.
type Exchanged struct {
	Token string
	// ExpiresIn is the token's lifetime in whole seconds.
	ExpiresIn int
}

// Exchange answers a token for the CLI session whose access token the
// request presents. Its lifetime is the shorter of [signer.MaxLifetime]
// and what the session has left (ADR-0141 item 5). The session is read
// by its access token, so a token that is not one, a refresh token, an
// ID token or a machine token, finds no row and is refused with the
// rest as [ErrInvalidGrant]; a browser session is refused the same way,
// because only a CLI's access token is a subject here.
func (i *Issuer) Exchange(ctx context.Context, req ExchangeRequest) (Exchanged, error) {
	switch {
	case req.SubjectToken == "":
		return Exchanged{}, ErrInvalidRequest
	case req.SubjectTokenType != TokenTypeAccessToken:
		return Exchanged{}, ErrInvalidRequest
	case req.RequestedTokenType != "" && req.RequestedTokenType != TokenTypeJWT:
		return Exchanged{}, ErrInvalidRequest
	case !knownAudience(req.Audience):
		return Exchanged{}, ErrInvalidTarget
	}
	session, err := i.sessions.Get(ctx, req.SubjectToken)
	switch {
	case errors.Is(err, authn.ErrSessionNotFound):
		return Exchanged{}, ErrInvalidGrant
	case err != nil:
		return Exchanged{}, err
	case session.Kind != authn.SessionCLI:
		return Exchanged{}, ErrInvalidGrant
	}
	now := i.now()
	lifetime := min(signer.MaxLifetime, session.ExpiresAt.Sub(now)).Truncate(time.Second)
	if lifetime < time.Second {
		return Exchanged{}, ErrInvalidGrant
	}
	jti, err := newJTI()
	if err != nil {
		return Exchanged{}, err
	}
	token, err := i.key.Sign(signer.Claims{
		Issuer:    i.issuer,
		Subject:   session.User.String(),
		Audience:  req.Audience,
		IssuedAt:  now,
		Lifetime:  lifetime,
		JTI:       jti,
		SessionID: session.ID,
	})
	if err != nil {
		return Exchanged{}, err
	}
	return Exchanged{Token: token, ExpiresIn: int(lifetime / time.Second)}, nil
}

// IssueFor answers a token for the installation subject to present to
// audience: this issuer's, `sub` the installation's GRN, `aud` the
// audience, and no session behind it, which is what tells it from a CLI
// user's token. Its lifetime is [signer.MaxLifetime], and the
// installation has proved itself before this is asked (ADR-0192
// decision 7). An audience outside [Audiences] is [ErrInvalidTarget].
func (i *Issuer) IssueFor(subject grn.GRN, audience string) (Exchanged, error) {
	if !knownAudience(audience) {
		return Exchanged{}, ErrInvalidTarget
	}
	jti, err := newJTI()
	if err != nil {
		return Exchanged{}, err
	}
	token, err := i.key.Sign(signer.Claims{
		Issuer:   i.issuer,
		Subject:  subject.String(),
		Audience: audience,
		IssuedAt: i.now(),
		Lifetime: signer.MaxLifetime,
		JTI:      jti,
		Org:      organizationOf(subject),
	})
	if err != nil {
		return Exchanged{}, err
	}
	return Exchanged{Token: token, ExpiresIn: int(signer.MaxLifetime / time.Second)}, nil
}

// IssueDelegated answers a token of subject for audience that actor
// holds, living lifetime (ADR-0209). It names no session and binds no
// key. The caller decides the audience: unlike [Issuer.IssueFor] it is
// not one of [Audiences].
func (i *Issuer) IssueDelegated(subject, actor grn.GRN, audience string,
	lifetime time.Duration) (string, error) {
	jti, err := newJTI()
	if err != nil {
		return "", err
	}
	return i.key.SignDelegated(signer.Claims{
		Issuer:   i.issuer,
		Subject:  subject.String(),
		Actor:    actor.String(),
		Audience: audience,
		IssuedAt: i.now(),
		Lifetime: lifetime,
		JTI:      jti,
		Org:      organizationOf(subject),
	})
}

// Delegation is what a bot's token is issued for (ADR-0362 decision
// 2). The exchange that asks has made decision 4's checks.
type Delegation struct {
	// Owner is the person or organization the bot acts for, read from
	// the bot's record.
	Owner grn.GRN
	Bot   grn.GRN
	// Audience is the one service the token is for.
	Audience string
	// Scope is the audience's action names granted, at least one.
	Scope []string
	// ClientID is the device that asked: a cluster's instance GRN or a
	// desktop's registered client.
	ClientID string
	// SessionID is the desktop session the token is exchanged from,
	// empty for a cluster.
	SessionID string
	// KeyThumbprint is the RFC 7638 thumbprint of the key to bind.
	KeyThumbprint string
	// Lifetime is at most [signer.MaxDelegationLifetime].
	Lifetime time.Duration
	// PriorActor is the `act` of the token exchanged from, where a bot
	// acts for another bot.
	PriorActor *signer.Actor
}

// ErrNotDelegable is a delegation whose actor is not a bot, or whose
// owner is not the one the bot's scope admits: the organization for a
// bot under an organization, and a person for a bot under the root
// owner.
var ErrNotDelegable = errorx.New(errorx.KindInvalidArgument,
	"identity: a bot's token is acted by a bot and owned by the owner its scope admits")

// IssueDelegation answers a bot's token (ADR-0362 decision 2): `sub`
// the owner, `act` the bot, bound to the key d names, and `org` the
// organization the bot is under, none for a bot under the root owner.
// An audience outside [Audiences] is [ErrInvalidTarget].
func (i *Issuer) IssueDelegation(d Delegation) (Exchanged, error) {
	if !isGRNOf(d.Bot, "bot") || !owns(d.Owner, d.Bot) {
		return Exchanged{}, ErrNotDelegable
	}
	if !knownAudience(d.Audience) {
		return Exchanged{}, ErrInvalidTarget
	}
	jti, err := newJTI()
	if err != nil {
		return Exchanged{}, err
	}
	token, err := i.key.SignDelegation(signer.Delegation{
		Issuer:        i.issuer,
		Subject:       d.Owner.String(),
		Audience:      d.Audience,
		IssuedAt:      i.now(),
		Lifetime:      d.Lifetime,
		JTI:           jti,
		ClientID:      d.ClientID,
		SessionID:     d.SessionID,
		Org:           organizationOf(d.Bot),
		Scope:         d.Scope,
		Actor:         d.Bot.String(),
		PriorActor:    d.PriorActor,
		KeyThumbprint: d.KeyThumbprint,
	})
	if err != nil {
		return Exchanged{}, err
	}
	return Exchanged{Token: token, ExpiresIn: int(d.Lifetime / time.Second)}, nil
}

// owns reports whether owner is the owner bot's scope admits: a bot
// under an organization is owned by that organization and a bot under
// the root owner by a person, so no token carries one organization's
// `sub` and another's `org`. Which person owns a personal bot is the
// bot's record's, read by the exchange.
func owns(owner, bot grn.GRN) bool {
	if bot.Organization == grn.RootOwner {
		return isGRNOf(owner, "user")
	}
	return isGRNOf(owner, grn.ServiceTypeOrg) && owner.Identifier == bot.Organization
}

// isGRNOf reports whether g is a valid GRN of the iam type serviceType
// with no locator.
func isGRNOf(g grn.GRN, serviceType string) bool {
	return g.Validate() == nil && g.Service == "iam" && g.ServiceType == serviceType && g.Locator == ""
}

// organizationOf is the `org` claim of a token whose subject is
// subject: the organization its GRN is under, and none for a subject
// under the root owner, which belongs to no one organization, as a
// person does (ADR-0334).
func organizationOf(subject grn.GRN) string {
	if subject.Organization == grn.RootOwner {
		return ""
	}
	return subject.Organization
}

// IsAudience reports whether audience is one of [Audiences].
func IsAudience(audience string) bool { return knownAudience(audience) }

func knownAudience(audience string) bool {
	for _, known := range Audiences {
		if audience == known {
			return true
		}
	}
	return false
}

// newJTI returns a random identifier for one token.
func newJTI() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", errorx.Wrap(err, "identity: jti", errorx.KindInternal)
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// Introspect answers the claims of token where it is active for
// audience, and ok false where it is not. A token is active when this
// issuer signed it, it names audience, it has not expired, and its
// `sid` names a session row that is still live and belongs to its
// `sub`. Every way of not being active is the same answer, so it says
// nothing about which it was, and a token of another audience is one
// of them: a service learns nothing about tokens that are not its own
// (ADR-0141 item 3). An error is a store that could not be read.
func (i *Issuer) Introspect(ctx context.Context, audience, token string) (signer.Claims, bool, error) {
	claims, err := i.verify(token, i.now())
	if err != nil || claims.Issuer != i.issuer || claims.Audience != audience || claims.SessionID == "" {
		return signer.Claims{}, false, nil
	}
	session, err := i.sessions.GetByID(ctx, claims.SessionID)
	switch {
	case errors.Is(err, authn.ErrSessionNotFound):
		return signer.Claims{}, false, nil
	case err != nil:
		return signer.Claims{}, false, err
	case session.User.String() != claims.Subject:
		return signer.Claims{}, false, nil
	}
	return claims, true, nil
}
