package identity

import (
	"context"
	"time"

	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/errorx"
)

// ErrPrincipalsOff is what a request that needs the issuer and the
// service keys is refused with where a process was given either none.
var ErrPrincipalsOff = errorx.New(errorx.KindUnavailable, "identity: the issuer or the service keys are not configured")

// Route is an endpoint of the machine listener that authenticates an
// installation. Each has its own per-source bound. An assertion
// may name the issuer and no route, so what keeps one from being
// admitted on both is its jti, spent once per principal in the
// database.
type Route int

const (
	// RouteExchange is the token endpoint, where an installation asks
	// for a token of an audience its app lists.
	RouteExchange Route = iota
	// RouteIntrospect is the introspection endpoint.
	RouteIntrospect
)

// PrincipalsConfig is what [NewPrincipals] is built from.
type PrincipalsConfig struct {
	// Keys is asked for each app's public keys on every
	// authentication, so a change to them takes no restart.
	Keys KeySource
	// Issuer is the issuer identifier (GARAM_IDENTITY_ISSUER), the
	// audience RFC 10070 §4 gives an assertion on either route; empty
	// names nothing.
	Issuer string
	// TokenEndpoint's names are also accepted as the audience of an
	// assertion on [RouteExchange], and on no other route (ADR-0214).
	TokenEndpoint operator.TokenEndpoint
	// Admitter holds the installation's record and the jtis spent.
	Admitter Admitter
	// AppKeys holds the registered apps' keys; nil serves none.
	AppKeys AppKeys
	// Now supplies the time the per-source bound counts in; zero takes
	// time.Now. The assertion's own time is read from the database.
	Now func() time.Time
}

// Principals authenticates an installation by `private_key_jwt`
// (ADR-0192 decision 5) and answers which installation it proved. It
// reuses the client assertion of ADR-0102 unchanged: the same parse,
// the same verification, the same lifetime and skew, each assertion's
// jti spent once in the database, and the per-source bound of the
// operator exchange. The keys are the app's own and the record is the
// organization's: an assertion signed by a key of the app for an
// installation that no longer exists or is revoked is refused.
type Principals struct {
	keys      KeySource
	issuer    string
	endpoint  operator.TokenEndpoint
	admitter  Admitter
	appKeys   AppKeys
	perSource map[Route]*operator.Limiter
}

// NewPrincipals builds the authenticator. A route has its own bound,
// so a flood of one does not spend the other's.
func NewPrincipals(cfg PrincipalsConfig) *Principals {
	limiter := func() *operator.Limiter {
		return operator.NewLimiter(operator.LimiterConfig{
			Limit: operator.ExchangesPerSource, Window: operator.ExchangeWindow,
			MaxKeys: operator.TrackedClients, Now: cfg.Now,
		})
	}
	return &Principals{
		keys:      cfg.Keys,
		issuer:    cfg.Issuer,
		endpoint:  cfg.TokenEndpoint,
		admitter:  cfg.Admitter,
		appKeys:   cfg.AppKeys,
		perSource: map[Route]*operator.Limiter{RouteExchange: limiter(), RouteIntrospect: limiter()},
	}
}

// AuthenticateInstallation returns the installation clientID proved
// itself as with an assertion signed by a key its app's slug holds,
// for a token of audience (ADR-0192 decision 5), once
// [Principals.AdmitExchange] counted the request. A bad signature, an
// app with no key, a wrong identity, audience or time, an installation
// that is gone or revoked and a replayed assertion are one
// [operator.ErrClientInvalid].
// An installation of an organization that is not held is told apart
// only once the signature verified ([ErrOrganizationUnknown]), and
// the installation's app must list audience, which is
// [ErrAudienceNotListed] once the signature verified and spends
// nothing. Keys that cannot be read are [ErrPrincipalsOff]'s kind,
// unavailable, and not a bad client.
func (p *Principals) AuthenticateInstallation(ctx context.Context, clientID, audience, assertion string) (Principal, error) {
	return p.authenticate(ctx, clientID, assertion,
		p.endpoint, func(installation Principal, verified operator.VerifiedAssertion) error {
			return p.admitter.AdmitInstallation(ctx, installation.GRN, audience, verified)
		})
}

// AuthenticateIntrospector returns the installation clientID proved
// itself as, as [Principals.AuthenticateInstallation] does, for the
// introspection of the tokens issued for its own app's audience. Its
// app must introspect them, which is [ErrIntrospectionNotHeld] once the
// signature verified and spends nothing.
func (p *Principals) AuthenticateIntrospector(ctx context.Context, source, clientID, assertion string) (Principal, error) {
	if p.keys == nil {
		return Principal{}, ErrPrincipalsOff
	}
	if err := p.perSource[RouteIntrospect].Check(source); err != nil {
		return Principal{}, err
	}
	return p.authenticate(ctx, clientID, assertion,
		operator.TokenEndpoint{}, func(installation Principal, verified operator.VerifiedAssertion) error {
			return p.admitter.AdmitIntrospector(ctx, installation.GRN, verified)
		})
}

// authenticate verifies assertion's aud against the issuer identifier
// and what endpoint accepts, which is nothing on introspection.
func (p *Principals) authenticate(ctx context.Context, clientID, assertion string,
	endpoint operator.TokenEndpoint, admit func(Principal, operator.VerifiedAssertion) error,
) (Principal, error) {
	if p.keys == nil {
		return Principal{}, ErrPrincipalsOff
	}
	installation, ok := parseInstallation(clientID)
	if !ok {
		return Principal{}, operator.ErrClientInvalid
	}
	parsed, err := operator.ParseServiceAssertion(assertion)
	if err != nil {
		return Principal{}, operator.ErrClientInvalid
	}
	keys, err := p.keys.Keys(ctx, installation.Service, parsed.KID())
	if err != nil {
		return Principal{}, err
	}
	verified, err := verify(keys, parsed, installation, p.issuer, endpoint)
	if err != nil {
		return Principal{}, err
	}
	if err := admit(installation, verified); err != nil {
		return Principal{}, err
	}
	return installation, nil
}

// verify answers the assertion verified under the key of principal's
// keys its `kid` names, `iss` and `sub` the principal and `aud` the
// issuer or one endpoint accepts. Every way of failing is the one
// refusal.
func verify(keys []operator.Key, parsed *operator.ClientAssertion, principal Principal,
	issuer string, endpoint operator.TokenEndpoint) (operator.VerifiedAssertion, error) {
	for _, key := range keys {
		if key.KID != parsed.KID() {
			continue
		}
		key.Operator = principal.GRN
		verified, err := parsed.VerifyService(key, principal.GRN, issuer, endpoint)
		if err != nil {
			return operator.VerifiedAssertion{}, operator.ErrClientInvalid
		}
		return verified, nil
	}
	return operator.VerifiedAssertion{}, operator.ErrClientInvalid
}
