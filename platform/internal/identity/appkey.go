package identity

import (
	"context"
	"time"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// AppKeys holds the keys the owners of registered apps set, and the
// tokens exchanged under them (ADR-0192 decision 5).
type AppKeys interface {
	// RegisteredApp reports whether an organization registered an app
	// under slug.
	RegisteredApp(ctx context.Context, slug string) (bool, error)
	// AppKey returns the key kid of the installation's app, and false
	// where the app holds none.
	AppKey(ctx context.Context, installation grn.GRN, kid string) (operator.Key, bool, error)
	// AdmitAppKey holds the installation's record and the key a verified
	// the assertion with, spends its jti and records the hash of a token
	// living ttl from the database's time, in one transaction, and
	// answers when it expires. A record or key that is gone is
	// [operator.ErrClientInvalid].
	AdmitAppKey(ctx context.Context, installation grn.GRN, a operator.VerifiedAssertion,
		tokenHash string, ttl time.Duration) (time.Time, error)
	// TokenInstallation returns the installation the live token of hash
	// was issued to, or [app.ErrTokenInvalid].
	TokenInstallation(ctx context.Context, tokenHash string) (grn.GRN, error)
}

// InstallationToken is a token an app key was exchanged for. It exists
// in this value alone, and what is stored is its hash.
type InstallationToken struct {
	Value        string
	Installation grn.GRN
	ExpiresAt    time.Time
}

// errAppKeysOff answers the exchange of a registered app's key on a
// listener that cannot verify one.
var errAppKeysOff = errorx.Wrap(ErrPrincipalsOff, "app keys", errorx.KindUnavailable)

// AdmitExchange counts source against the exchange's bound, before
// anything is read, and reports whether clientID names an installation
// of an app an organization registered, whose assertion its owner's key
// signs and not the service keys file's. Past the bound it is an
// [*operator.Exceeded]. An installation's exchange goes through it
// first: neither [Principals.AuthenticateInstallation] nor
// [Principals.ExchangeAppKey] counts again.
func (p *Principals) AdmitExchange(ctx context.Context, source, clientID string) (bool, error) {
	if err := p.perSource[RouteExchange].Check(source); err != nil {
		return false, err
	}
	installation, ok := parseInstallation(clientID)
	if !ok || p.appKeys == nil {
		return false, nil
	}
	return p.appKeys.RegisteredApp(ctx, installation.Service)
}

// ExchangeAppKey answers an assertion signed by a key of a registered
// app with a token of the installation clientID names, which garam
// alone accepts. It refuses as [Principals.AuthenticateInstallation]
// does.
func (p *Principals) ExchangeAppKey(ctx context.Context, clientID, assertion string) (InstallationToken, error) {
	if p.appKeys == nil || p.issuer == "" {
		return InstallationToken{}, errAppKeysOff
	}
	installation, ok := parseInstallation(clientID)
	if !ok {
		return InstallationToken{}, operator.ErrClientInvalid
	}
	parsed, err := operator.ParseServiceAssertion(assertion)
	if err != nil {
		return InstallationToken{}, operator.ErrClientInvalid
	}
	key, held, err := p.appKeys.AppKey(ctx, installation.GRN, parsed.KID())
	if err != nil {
		return InstallationToken{}, err
	}
	if !held {
		return InstallationToken{}, operator.ErrClientInvalid
	}
	verified, err := verify([]operator.Key{key}, parsed, installation, p.issuer, p.endpoint)
	if err != nil {
		return InstallationToken{}, err
	}
	verified.KeyID = key.ID
	value, err := app.NewSecret(app.InstallationTokenPrefix)
	if err != nil {
		return InstallationToken{}, err
	}
	expires, err := p.appKeys.AdmitAppKey(ctx, installation.GRN, verified, app.HashSecret(value), app.TokenTTL)
	if err != nil {
		return InstallationToken{}, err
	}
	return InstallationToken{Value: value, Installation: installation.GRN, ExpiresAt: expires}, nil
}

// ResolveInstallationToken returns the installation a live token was
// issued to, or [app.ErrTokenInvalid]. It reads the database on every
// call, so a withdrawn key, an uninstall and a deleted app refuse the
// next one.
func (p *Principals) ResolveInstallationToken(ctx context.Context, value string) (grn.GRN, error) {
	if p.appKeys == nil {
		return grn.GRN{}, errAppKeysOff
	}
	if !app.WellFormed(value, app.InstallationTokenPrefix) {
		return grn.GRN{}, app.ErrTokenInvalid
	}
	g, err := p.appKeys.TokenInstallation(ctx, app.HashSecret(value))
	return g, err
}
