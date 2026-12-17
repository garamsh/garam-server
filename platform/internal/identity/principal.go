package identity

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"os"

	"github.com/go-jose/go-jose/v4"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// installationService is the service installations' GRNs belong to
// (ADR-0192 decision 1).
const installationService = "iam"

// MaxServiceKeys is how many public keys a service may hold at once:
// the one it signs with and its successor while one is rotated in.
const MaxServiceKeys = 2

// Principal is the installation an assertion proved.
type Principal struct {
	GRN grn.GRN
	// Service is the name its keys are held under, the last segment of
	// GRN: its app's slug.
	Service string
}

// parseInstallation reads a client_id as the GRN of an installation in
// an organization, `grn:<org>/iam/installation/<slug>`, and reports
// false for any other (ADR-0192 decision 5). The installation's
// identifier is its app's slug, so the keys are found with no lookup.
func parseInstallation(clientID string) (Principal, bool) {
	g, err := grn.Parse(clientID)
	if err != nil || g.Organization == "" || g.Organization == grn.RootOwner ||
		g != grn.NewIn(g.Organization, installationService, app.InstallationType, g.Identifier) {
		return Principal{}, false
	}
	return Principal{GRN: g, Service: g.Identifier}, true
}

// IsInstallationClient reports whether clientID names an installation:
// a GRN of service iam and type installation. It decides which
// authentication a request takes and says nothing of whether the
// installation exists.
func IsInstallationClient(clientID string) bool {
	g, err := grn.Parse(clientID)
	return err == nil && g.Service == installationService && g.ServiceType == app.InstallationType
}

// ServiceKeys are the public keys each platform app signs its
// assertions with, by the app's slug (ADR-0192 decision 5).
type ServiceKeys map[string][]operator.Key

// ParseServiceKeys reads the service keys file: a JSON object from the
// slug of each platform app to the JSON Web Key Set of its public
// keys, at most [MaxServiceKeys] of them. A set named by what is not a
// slug, holding more keys than that, or holding a key
// that is not a public RSA key is refused. A key's identity is
// its RFC 7638 thumbprint, which is what an assertion's `kid` names.
func ParseServiceKeys(raw []byte) (ServiceKeys, error) {
	var sets map[string]jose.JSONWebKeySet
	if err := json.Unmarshal(raw, &sets); err != nil {
		return nil, errorx.Wrap(err, "identity: service keys are a JSON object of key sets", errorx.KindInvalidArgument)
	}
	keys := make(ServiceKeys, len(sets))
	for service, set := range sets {
		if _, err := app.AppGRN(grn.RootOwner, service); err != nil {
			return nil, errorx.New(errorx.KindInvalidArgument, "identity: service keys name a set that is not a slug")
		}
		if len(set.Keys) > MaxServiceKeys {
			return nil, errorx.New(errorx.KindInvalidArgument, "identity: a service holds at most two keys")
		}
		for _, k := range set.Keys {
			public, ok := k.Key.(*rsa.PublicKey)
			if !ok || !k.IsPublic() {
				return nil, errorx.New(errorx.KindInvalidArgument, "identity: a service key is not a public RSA key")
			}
			kid, err := operator.Thumbprint(public)
			if err != nil {
				return nil, err
			}
			keys[service] = append(keys[service], operator.Key{KID: kid, Algorithm: operator.KeyAlgorithm, Public: public})
		}
	}
	return keys, nil
}

// KeySource answers the public keys of the platform app slug. It is
// asked on every authentication with the `kid` the assertion names,
// which nothing has verified yet; a source may use it to learn that
// its copy is behind, and answers every key it holds for slug. An app
// with no key is an empty answer. An error is the source's own
// failure, of the kind unavailable.
type KeySource interface {
	Keys(ctx context.Context, slug, kid string) ([]operator.Key, error)
}

// FixedKeys is a [KeySource] that always answers keys.
type FixedKeys ServiceKeys

// Keys answers the keys the source holds for slug.
func (f FixedKeys) Keys(_ context.Context, slug, _ string) ([]operator.Key, error) {
	return f[slug], nil
}

// KeysFile is a [KeySource] that reads and parses the file at the path
// on every call (ADR-0129 item 2), so removing a compromised key is an
// edit to the file and not a restart. The file holds at most two keys
// an app, so the read is small. A file that is gone or does not parse
// is unavailable.
type KeysFile string

// Keys reads and parses the file and answers slug's keys.
func (f KeysFile) Keys(_ context.Context, slug, _ string) ([]operator.Key, error) {
	raw, err := os.ReadFile(string(f))
	if err != nil {
		return nil, errorx.Wrap(err, "identity: service keys file", errorx.KindUnavailable)
	}
	keys, err := ParseServiceKeys(raw)
	if err != nil {
		return nil, errorx.Wrap(err, "identity: service keys file", errorx.KindUnavailable)
	}
	return keys[slug], nil
}
