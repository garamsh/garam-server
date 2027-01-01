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
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam-server/platform/internal/user"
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
	// TokenTypeBearer is the token_type of a token bound to no key.
	TokenTypeBearer = "Bearer"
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

// noSession reports whether err is of a session that stands behind
// nothing: one that ended, or one of an account being deleted, which the
// store refuses with a reason only a person's own request is told.
func noSession(err error) bool {
	return errors.Is(err, authn.ErrSessionNotFound) || errors.Is(err, user.ErrAccountClosing)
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
	"client_id", "scope", "cnf", "bot_run", "auth_time", "nonce", "name"}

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
	// botOwners reads who owns a bot under an organization, nil where
	// the issuer is given none (ADR-0362 decision 1).
	botOwners *botOwners
	// proofs verifies the DPoP proofs a native client's token requests
	// carry (ADR-0362 decision 8), nil where the issuer is given none.
	proofs *dpop.Verifier
	// instances reads a cluster's device where a token it asked for is
	// accepted, nil where the issuer is given none (ADR-0374).
	instances Instances
	// errands reads the run a token is asked for of an errand.
	errands     Errands
	taskErrands TaskErrands
	// runs reads the runs of the bots of organizations, nil where the
	// issuer is given none.
	runs botrun.Runs
	// placed reads whether an organization's declared bot is still
	// declared, nil where the issuer is given none.
	placed PlacedBots
}

// Option is a setting of [NewIssuer] beyond what every issuer has.
type Option func(*Issuer)

// WithDPoP gives the issuer the verifier of the proofs a native
// client's code redemption and refreshes carry, which bind its session
// to a key (ADR-0362 decision 8). An issuer that registers a native
// client without it is refused at construction.
func WithDPoP(proofs *dpop.Verifier) Option {
	return func(i *Issuer) { i.proofs = proofs }
}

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
	if built.flow != nil && built.proofs == nil && built.flow.hasNative() {
		return nil, errorx.New(errorx.KindInvalidArgument,
			"identity: a native client's session is bound to a key, so the issuer needs the DPoP verifier")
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
// second key while it is published, at now: a bearer token where
// proofKey is empty, and otherwise one bound to the key proofKey is the
// thumbprint of.
func (i *Issuer) verify(token string, now time.Time, proofKey string) (signer.Claims, error) {
	check := func(key *signer.Key) (signer.Claims, error) {
		if proofKey == "" {
			return key.Verify(token, now)
		}
		return key.VerifyBound(token, now, proofKey)
	}
	claims, err := check(i.key)
	if err != nil && i.secondPublished(now) {
		return check(i.second)
	}
	return claims, err
}

// requestedTypeTaken reports whether requested names what the exchange
// issues: nothing, or either of the types the token answers to, a JWT
// that is the access token.
func requestedTypeTaken(requested string) bool {
	return requested == "" || requested == TokenTypeJWT || requested == TokenTypeAccessToken
}

// ExchangeRequest is an RFC 8693 request as the exchange reads it.
type ExchangeRequest struct {
	SubjectToken       string
	SubjectTokenType   string
	Audience           string
	RequestedTokenType string
	// ActorToken is a bot assertion signed by the session's key, which
	// makes the exchange a desktop's for a bot (ADR-0372); with it
	// ActorTokenType is [TokenTypeJWT] and Scope names at least one
	// action. Without it both are empty.
	ActorToken     string
	ActorTokenType string
	Scope          string
	// Errand is the errand a personal bot's token is for (ADR-0395
	// decision 12). It is taken with an ActorToken and garam's own
	// audience alone.
	Errand string
}

// Exchanged is the exchange's answer.
type Exchanged struct {
	Token string
	// Type is the token_type the token is answered with: dpop.TokenType
	// for one bound to a key by cnf.jkt (RFC 9449 §5), and
	// [TokenTypeBearer] for any other.
	Type string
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
//
// A request with an actor token is a desktop's for a bot (ADR-0372):
// the answer is the bot's token of [Issuer.IssueDelegation], which
// lives at most [signer.MaxDelegationLifetime].
func (i *Issuer) Exchange(ctx context.Context, req ExchangeRequest) (Exchanged, error) {
	switch {
	case req.SubjectToken == "":
		return Exchanged{}, ErrInvalidRequest
	case req.SubjectTokenType != TokenTypeAccessToken:
		return Exchanged{}, ErrInvalidRequest
	case !requestedTypeTaken(req.RequestedTokenType):
		return Exchanged{}, ErrInvalidRequest
	case req.ActorToken == "" && (req.ActorTokenType != "" || req.Scope != ""):
		return Exchanged{}, ErrInvalidRequest
	case req.Errand != "" && req.ActorToken == "":
		return Exchanged{}, ErrInvalidRequest
	case req.Errand != "" && req.Audience != i.issuer:
		return Exchanged{}, ErrInvalidTarget
	case req.ActorToken != "" && req.ActorTokenType != TokenTypeJWT:
		return Exchanged{}, ErrInvalidRequest
	case !knownAudience(req.Audience) && !(req.ActorToken != "" && req.Audience == i.issuer):
		return Exchanged{}, ErrInvalidTarget
	}
	session, err := i.sessions.Get(ctx, req.SubjectToken)
	switch {
	case noSession(err):
		return Exchanged{}, ErrInvalidGrant
	case err != nil:
		return Exchanged{}, err
	case session.Kind != authn.SessionCLI:
		return Exchanged{}, ErrInvalidGrant
	}
	now := i.now()
	if req.ActorToken != "" {
		return i.exchangeForBot(ctx, req, session, now)
	}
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
	return Exchanged{Token: token, Type: TokenTypeBearer, ExpiresIn: int(lifetime / time.Second)}, nil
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
	return Exchanged{Token: token, Type: TokenTypeBearer, ExpiresIn: int(signer.MaxLifetime / time.Second)}, nil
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
// (ADR-0141 item 3). proofKey is the thumbprint of the key the DPoP
// proof presented with token was signed by, empty where none was: a
// token bound by `cnf` is active only beside a proof of its key, and a
// bearer token only without one (RFC 9449 §7.1). A bot's token, which
// is bound, is active where [Issuer.acceptBound]'s switches hold, and
// its claims carry the actor, the client and the scope (ADR-0374
// decision 7). An error is a store that could not be read.
func (i *Issuer) Introspect(ctx context.Context, audience, token, proofKey string) (signer.Claims, bool, error) {
	if proofKey != "" {
		if i.botOwners == nil {
			return signer.Claims{}, false, nil
		}
		claims, _, err := i.acceptBound(ctx, token, proofKey, audience, false)
		if errors.Is(err, ErrDelegationRefused) || errors.Is(err, botrun.ErrOver) || errors.Is(err, botrun.ErrNone) {
			return signer.Claims{}, false, nil
		}
		return claims, err == nil, err
	}
	claims, err := i.verify(token, i.now(), proofKey)
	if err != nil || claims.Issuer != i.issuer || claims.Audience != audience || claims.SessionID == "" {
		return signer.Claims{}, false, nil
	}
	session, err := i.sessions.GetByID(ctx, claims.SessionID)
	switch {
	case noSession(err):
		return signer.Claims{}, false, nil
	case err != nil:
		return signer.Claims{}, false, err
	case session.User.String() != claims.Subject:
		return signer.Claims{}, false, nil
	}
	return claims, true, nil
}
