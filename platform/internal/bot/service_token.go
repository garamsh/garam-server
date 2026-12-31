package bot

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The further exchange a bot's process makes of its own token for a
// token a platform app's deployment accepts (ADR-0209).
const (
	// TokenTypeJWT is the type of the token issued.
	TokenTypeJWT = "urn:ietf:params:oauth:token-type:jwt"
	// ServiceTokenTTL is the longest such a token lives; it also ends
	// no later than the bot token it was exchanged from.
	ServiceTokenTTL = time.Hour
	// ServiceTokensPerBot bounds one bot's exchanges per
	// operator.ExchangeWindow, far past a process renewing every 40
	// minutes.
	ServiceTokensPerBot = 30
)

var (
	// ErrServiceAudienceRefused answers an audience that names no
	// deployment registered in the bot's organization, or none the
	// bot's declaration names a service of.
	ErrServiceAudienceRefused = errorx.New(errorx.KindInvalidArgument,
		"the audience names no deployment the bot's declaration may reach")
	// ErrServiceTokensUnavailable answers a process holding no OIDC
	// issuer to sign with.
	ErrServiceTokensUnavailable = errorx.New(errorx.KindUnavailable, "no issuer signs a service token")
	// ErrProofKeyNotBound answers a proof signed by a key other than
	// the one the subject token is bound to.
	ErrProofKeyNotBound = errorx.New(errorx.KindInvalidArgument,
		"the proof's key is not the one the bot token is bound to")
)

// ServiceExchange is what a bot's process's exchange carries.
type ServiceExchange struct {
	// SubjectToken is the bot's token.
	SubjectToken string
	// Audience is the deployment's audience asked for.
	Audience string
	// KeyThumbprint names the key of the exchange's DPoP proof, which
	// the transport verified, and SpendProof spends the proof's jti.
	KeyThumbprint string
	SpendProof    func(context.Context) error
}

// ServiceToken is a bot's token for a deployment as issued.
type ServiceToken struct {
	Value string
	// Bot is the token's sub, and Place its act.sub.
	Bot       grn.GRN
	Place     grn.GRN
	ExpiresIn time.Duration
	ExpiresAt time.Time
}

// MintServiceToken answers a JWT of the audience asked for the bot
// whose live token exchange presents with a proof of its key
// (ADR-0191 decision 3). The audience names a deployment registered in
// the bot's organization, of a service its live declaration names
// (ADR-0209). The token is bound to no key.
func (s *service) MintServiceToken(ctx context.Context, exchange ServiceExchange) (*ServiceToken, error) {
	if s.cfg.ServiceTokens == nil || s.cfg.Installations == nil || s.cfg.Runs == nil {
		return nil, ErrServiceTokensUnavailable
	}
	if exchange.KeyThumbprint == "" || exchange.SpendProof == nil {
		return nil, errorx.New(errorx.KindInvalidArgument, "the exchange carries a DPoP proof")
	}
	held, err := s.ResolveBotToken(ctx, exchange.SubjectToken)
	if err != nil {
		return nil, err
	}
	if exchange.KeyThumbprint != held.KeyThumbprint {
		return nil, ErrProofKeyNotBound
	}
	if err := s.serviceTokenLimit.Check(held.Bot.String()); err != nil {
		return nil, err
	}
	if err := s.refuseSwitchedOff(ctx, held.Bot); err != nil {
		return nil, err
	}
	names, err := s.cfg.Runs.Names(ctx, botrun.Place{Instance: held.Place})
	if err != nil {
		return nil, err
	}
	if names {
		return nil, botrun.ErrNone
	}
	if err := exchange.SpendProof(ctx); err != nil {
		return nil, err
	}
	deployment, err := s.cfg.Deployments.Registered(ctx, s.cfg.Installations,
		grn.Org(held.Place.Organization), exchange.Audience)
	if errors.Is(err, app.ErrDeploymentNotFound) {
		return nil, ErrServiceAudienceRefused
	}
	if err != nil {
		return nil, err
	}
	declaration, err := s.declarations.GetDeclaration(ctx, held.Place, held.Bot.Identifier)
	if errors.Is(err, ErrDeclarationNotFound) {
		return nil, ErrBotNotPlaced
	}
	if err != nil {
		return nil, err
	}
	if declaration.Object.Kind() != BotKind {
		return nil, ErrBotNotPlaced
	}
	services, err := declaration.Object.services()
	if err != nil {
		return nil, err
	}
	if !slices.Contains(services, declaredService{Name: deployment.App(), Audience: deployment.Audience()}) {
		return nil, ErrServiceAudienceRefused
	}
	now := s.cfg.Now()
	lifetime := min(ServiceTokenTTL, held.ExpiresAt.Sub(now)).Truncate(time.Second)
	if lifetime < time.Second {
		return nil, ErrBotTokenInvalid
	}
	issued, err := s.cfg.ServiceTokens.IssueDelegated(held.Bot, held.Place, deployment.Audience(), lifetime)
	if err != nil {
		return nil, err
	}
	return &ServiceToken{Value: issued, Bot: held.Bot, Place: held.Place,
		ExpiresIn: lifetime, ExpiresAt: now.Add(lifetime)}, nil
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
