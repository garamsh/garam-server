package bot

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam-server/platform/internal/workload"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The exchange a cluster's device makes for a bot's token (ADR-0362
// decisions 3 and 4).
const (
	// GrantTypeTokenExchange is RFC 8693's grant.
	GrantTypeTokenExchange = "urn:ietf:params:oauth:grant-type:token-exchange"
	// TokenTypeAccessToken is the subject token's type: the device's
	// own access token.
	TokenTypeAccessToken = "urn:ietf:params:oauth:token-type:access_token"
	// TokenTypeJWT is the type of the token issued.
	TokenTypeJWT = "urn:ietf:params:oauth:token-type:jwt"
	// BotTokensPerInstance bounds the bot tokens one record exchanges
	// for per operator.ExchangeWindow: ten a second, so a device
	// starting a few hundred bots at once is not held back.
	BotTokensPerInstance = 600
	// TokenTypeBotAssertion is the actor token's type: the standard's
	// bot assertion, a JWT the device signs with its own key.
	TokenTypeBotAssertion = TokenTypeJWT
	// MaxBotAssertionLifetime is the longest a bot assertion lives.
	MaxBotAssertionLifetime = 60 * time.Second
)

var (
	// ErrServiceAudienceRefused answers an audience that names no
	// deployment registered in the bot's organization, or none the
	// bot's declaration names a service of.
	ErrServiceAudienceRefused = errorx.New(errorx.KindInvalidArgument,
		"the audience names no deployment the bot's declaration may reach")
	// ErrSubjectTokenRefused is a subject token that is not the live
	// access token of an instance whose key is live (check 1, check 2).
	ErrSubjectTokenRefused = errorx.New(errorx.KindUnauthenticated,
		"the subject token is not a live instance's access token")
	// ErrWorkloadUnproved is a device whose workload proof does not
	// verify against what its registration recorded, or whose
	// registration recorded nothing (check 2, ADR-0362 decision 8).
	ErrWorkloadUnproved = errorx.New(errorx.KindUnauthenticated,
		"the device's workload proof does not verify against its registration")
	// ErrBotAssertionRefused is an actor token that is not a bot
	// assertion the device's live key signed for this endpoint, within
	// a minute, carrying a key to bind and a jti not spent (check 6).
	ErrBotAssertionRefused = errorx.New(errorx.KindInvalidArgument,
		"the actor token is not a bot assertion of the device")
	// ErrScopeRefused is a request with no scope, or one naming
	// something that is no action of the audience's service, or at
	// garam's own audience none of garamActions (check 5).
	ErrScopeRefused = errorx.New(errorx.KindInvalidArgument,
		"each scope is an action of the audience's service, and one is required")
	// ErrDelegationsUnavailable is a process holding no issuer to sign
	// a bot's token with.
	ErrDelegationsUnavailable = errorx.New(errorx.KindUnavailable, "no issuer signs a bot's token")
)

// DelegationExchange is what a cluster's exchange for a bot's token
// carries, its form read by the transport.
type DelegationExchange struct {
	// SubjectToken is the instance's access token.
	SubjectToken string
	// WorkloadProof is the token the device's workload proves itself by,
	// presented under WorkloadProofType.
	WorkloadProof     string
	WorkloadProofType string
	// BotAssertion is the actor token.
	BotAssertion string
	Audience     string
	// Scope is the request's space-separated scope.
	Scope string
}

// Delegated is a bot's exchange as far as garam read it: every name it
// learned, and the token where it issued one. A refused exchange
// answers what it had read with its error, for the credential event
// (ADR-0362 decision 4).
type Delegated struct {
	Owner    grn.GRN
	Bot      grn.GRN
	Device   grn.GRN
	Audience string
	Token    string
	// ExpiresIn is the token's lifetime, ExpiresAt when it ends.
	ExpiresIn time.Duration
	ExpiresAt time.Time
}

// botAssertion is a bot assertion's claims beyond the registered ones.
type botAssertion struct {
	Cnf struct {
		JWK *jose.JSONWebKey `json:"jwk"`
	} `json:"cnf"`
}

// MintDelegation answers a bot's token for the cluster device whose
// access token is the exchange's subject, where ADR-0362 decision 4's
// six checks pass: the instance's token and key are live and its
// workload proves it as its registration records; the bot assertion is
// the device's, for this endpoint, not replayed and names a key; a live
// declaration places the bot on the instance; the audience is a
// deployment of a service that declaration names, or garam's own; and
// each scope is an action of that service, or at garam's own one of
// garamActions (ADR-0382). The owner is the bot's as the issuer reads
// it: the member who registered a registered bot while they are still
// a member, and the organization for its declared bot. A refusal read
// before the bot names the organization as the owner. The token is
// bound to the assertion's key. Past BotTokensPerInstance it answers
// *operator.Exceeded.
func (s *service) MintDelegation(ctx context.Context, ex DelegationExchange) (Delegated, error) {
	out := Delegated{Audience: ex.Audience}
	if s.cfg.Delegations == nil || s.cfg.Installations == nil {
		return out, ErrDelegationsUnavailable
	}
	if !app.WellFormed(ex.SubjectToken, app.TokenPrefix) {
		return out, ErrSubjectTokenRefused
	}
	holder, err := s.credentials.ResolveToken(ctx, app.HashSecret(ex.SubjectToken))
	if errors.Is(err, app.ErrTokenInvalid) {
		return out, ErrSubjectTokenRefused
	}
	if err != nil {
		return out, err
	}
	device := holder.Instance
	organization := grn.Org(device.Organization)
	out.Device, out.Owner = device, organization
	// The workload proves the device before anything is counted or
	// asked of it, so a caller holding only a stolen access token
	// spends neither the device's bound nor a policy decision.
	now := s.cfg.Now()
	if err := s.proveWorkload(ctx, device, ex, now); err != nil {
		return out, err
	}
	if err := s.botTokenLimit.Check(device.String()); err != nil {
		return out, err
	}
	if err := Hosts(ctx, s.cfg.Decisions, holder.Installation, holder.RequestsBotHosting); err != nil {
		return out, err
	}
	assertion, err := s.readBotAssertion(ctx, device, ex.BotAssertion, now)
	if err != nil {
		return out, err
	}
	bot, err := grn.Parse(assertion.subject)
	if err != nil || bot != BotGRN(device.Organization, bot.Identifier) {
		return out, ErrBotNotPlaced
	}
	out.Bot = bot
	services, err := s.placedServices(ctx, device, bot)
	if err != nil {
		return out, err
	}
	if out.Owner, err = s.cfg.Delegations.OwnerOf(ctx, bot); err != nil {
		out.Owner = organization
		return out, err
	}
	scope, err := s.scopeAt(ctx, organization, out.Owner, services, ex)
	if err != nil {
		return out, err
	}
	if err := s.credentials.SpendJTI(ctx, device, assertion.jti, assertion.expiresAt); err != nil {
		if errors.Is(err, app.ErrJTISpent) {
			return out, ErrBotAssertionRefused
		}
		return out, err
	}
	issued, err := s.cfg.Delegations.IssueDelegation(ctx, identity.Delegation{
		Owner: out.Owner, Bot: bot, Audience: ex.Audience, Scope: scope,
		ClientID: device.String(), KeyThumbprint: assertion.keyThumbprint, Lifetime: signer.MaxDelegationLifetime,
	})
	if err != nil {
		return out, err
	}
	out.Token = issued.Token
	out.ExpiresIn = time.Duration(issued.ExpiresIn) * time.Second
	out.ExpiresAt = now.Add(out.ExpiresIn)
	return out, nil
}

// scopeAt answers the scope ex's token carries at its audience, where
// the bot of owner whose declaration names services may reach it
// (checks 4 and 5). Garam's own audience is read first, so no
// deployment configured under that name is asked in its place.
func (s *service) scopeAt(ctx context.Context, organization, owner grn.GRN, services []declaredService,
	ex DelegationExchange) ([]string, error) {
	if s.cfg.GaramAudience != "" && ex.Audience == s.cfg.GaramAudience {
		// Garam's own routes check the key and ask with the actor
		// (ADR-0374 decision 6).
		if err := identity.CheckOwnerLevel(owner, app.LevelBound); err != nil {
			return nil, err
		}
		return garamActionsOf(ex.Scope)
	}
	deployment, err := s.cfg.Deployments.Registered(ctx, s.cfg.Installations, organization, ex.Audience)
	if errors.Is(err, app.ErrDeploymentNotFound) {
		return nil, ErrServiceAudienceRefused
	}
	if err != nil {
		return nil, err
	}
	if !slices.Contains(services, declaredService{Name: deployment.App(), Audience: deployment.Audience()}) {
		return nil, ErrServiceAudienceRefused
	}
	if err := identity.CheckOwnerLevel(owner, deployment.Level()); err != nil {
		return nil, err
	}
	return actionsOf(deployment.App(), ex.Scope)
}

// proveWorkload answers nil where ex's workload proof verifies against
// what device's registration recorded, for this endpoint.
func (s *service) proveWorkload(ctx context.Context, device grn.GRN, ex DelegationExchange, now time.Time) error {
	id, err := s.credentials.WorkloadIdentity(ctx, device)
	if errors.Is(err, app.ErrWorkloadIdentityNotFound) {
		return ErrWorkloadUnproved
	}
	if err != nil {
		return err
	}
	if ex.WorkloadProofType != id.AssertionType() {
		return ErrWorkloadUnproved
	}
	for _, endpoint := range s.cfg.TokenEndpoint.URLs() {
		if id.Verify(ex.WorkloadProof, endpoint, now) == nil {
			return nil
		}
	}
	return ErrWorkloadUnproved
}

// verifiedAssertion is what a bot assertion that verified names.
type verifiedAssertion struct {
	subject       string
	jti           string
	expiresAt     time.Time
	keyThumbprint string
}

// readBotAssertion verifies token as a bot assertion device's live key
// signed: RS256 under the key's thumbprint as kid, `iss` the device,
// `aud` this endpoint, `exp` within [MaxBotAssertionLifetime] of `iat`
// and not passed, a `jti`, and `cnf.jwk` the public key to bind. The
// jti is spent by the caller once every other check passed.
func (s *service) readBotAssertion(ctx context.Context, device grn.GRN, token string,
	now time.Time) (verifiedAssertion, error) {
	parsed, err := jwt.ParseSigned(token, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil || len(parsed.Headers) != 1 || parsed.Headers[0].KeyID == "" {
		return verifiedAssertion{}, ErrBotAssertionRefused
	}
	key, err := s.credentials.VerificationKey(ctx, device, parsed.Headers[0].KeyID)
	if errors.Is(err, operator.ErrClientInvalid) {
		return verifiedAssertion{}, ErrBotAssertionRefused
	}
	if err != nil {
		return verifiedAssertion{}, err
	}
	var claims jwt.Claims
	var extra botAssertion
	if err := parsed.Claims(key.Public, &claims, &extra); err != nil {
		return verifiedAssertion{}, ErrBotAssertionRefused
	}
	if claims.Issuer != device.String() || claims.Subject == "" || claims.ID == "" ||
		claims.IssuedAt == nil || claims.Expiry == nil ||
		claims.Expiry.Time().Sub(claims.IssuedAt.Time()) > MaxBotAssertionLifetime ||
		!slices.ContainsFunc(claims.Audience, s.cfg.TokenEndpoint.Accepts) ||
		claims.ValidateWithLeeway(jwt.Expected{Time: now}, workload.ClockSkew) != nil {
		return verifiedAssertion{}, ErrBotAssertionRefused
	}
	thumbprint, ok := bindableKey(extra.Cnf.JWK)
	if !ok {
		return verifiedAssertion{}, ErrBotAssertionRefused
	}
	return verifiedAssertion{subject: claims.Subject, jti: claims.ID,
		expiresAt: claims.Expiry.Time().Add(workload.ClockSkew), keyThumbprint: thumbprint}, nil
}

// bindableKey answers the RFC 7638 thumbprint of key where it is the
// public half of a signing key a DPoP proof may be signed by.
func bindableKey(key *jose.JSONWebKey) (string, bool) {
	if key == nil || !key.Valid() {
		return "", false
	}
	switch key.Key.(type) {
	case *ecdsa.PublicKey, *rsa.PublicKey, ed25519.PublicKey:
	default:
		return "", false
	}
	sum, err := key.Thumbprint(crypto.SHA256)
	if err != nil {
		return "", false
	}
	return base64.RawURLEncoding.EncodeToString(sum), true
}

// placedServices answers the services the live declaration of bot on
// device names, or ErrBotNotPlaced where none places it (check 3).
func (s *service) placedServices(ctx context.Context, device, bot grn.GRN) ([]declaredService, error) {
	declaration, err := s.declarations.GetDeclaration(ctx, device, bot.Identifier)
	if errors.Is(err, ErrDeclarationNotFound) {
		return nil, ErrBotNotPlaced
	}
	if err != nil {
		return nil, err
	}
	if declaration.Object.Kind() != BotKind {
		return nil, ErrBotNotPlaced
	}
	return declaration.Object.services()
}

// garamActions are the actions a cluster's bot may be signed a token
// for at garam's own routes (ADR-0382 decision 2). Each is listed by
// name: another iam action is refused until it is added here.
var garamActions = []string{message.ActionSend, document.ActionRead, document.ActionWrite}

// garamActionsOf answers scope's names, each one of garamActions, or
// ErrScopeRefused where scope names none or anything else.
func garamActionsOf(scope string) ([]string, error) {
	names := strings.Fields(scope)
	if len(names) == 0 {
		return nil, ErrScopeRefused
	}
	for _, name := range names {
		if !slices.Contains(garamActions, name) {
			return nil, ErrScopeRefused
		}
	}
	return names, nil
}

// actionsOf answers scope's names, each an action the catalogue holds
// under service, or ErrScopeRefused where scope names none or anything
// else (check 5).
func actionsOf(service, scope string) ([]string, error) {
	names := strings.Fields(scope)
	if len(names) == 0 {
		return nil, ErrScopeRefused
	}
	known := map[string]bool{}
	for _, action := range grn.Actions() {
		known[action.Name] = true
	}
	for _, name := range names {
		if !strings.HasPrefix(name, service+":") || !known[name] {
			return nil, ErrScopeRefused
		}
	}
	return names, nil
}

// declaredService is what an entry of a declaration's
// permissions.services names of the app it reaches.
type declaredService struct {
	Name     string `json:"name"`
	Audience string `json:"audience"`
}

// services are the apps' services a Bot's declaration names.
func (o DeclaredObject) services() ([]declaredService, error) {
	var parsed struct {
		Spec struct {
			Permissions struct {
				Services []struct {
					Name     string `json:"name"`
					Audience string `json:"audience"`
				} `json:"services"`
			} `json:"permissions"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(o.raw, &parsed); err != nil {
		return nil, errorx.Wrap(err, "decode a stored declaration", errorx.KindInternal)
	}
	out := make([]declaredService, 0, len(parsed.Spec.Permissions.Services))
	for _, entry := range parsed.Spec.Permissions.Services {
		out = append(out, declaredService(entry))
	}
	return out, nil
}
