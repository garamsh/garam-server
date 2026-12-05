package identity

import (
	"crypto/rsa"
	"encoding/json"
	"os"

	"github.com/go-jose/go-jose/v4"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/platform/internal/app"
	"github.com/garamsh/garam/platform/internal/operator"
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
// an organization, `grn:<org>/iam/installation/<slug>`, of an app whose
// slug holds keys, and reports false for any other (ADR-0192 decision
// 5). The installation's identifier is its app's slug, so the keys are
// found with no lookup.
func parseInstallation(clientID string, slugs func(string) bool) (Principal, bool) {
	g, err := grn.Parse(clientID)
	if err != nil || g.Organization == "" || g.Organization == grn.RootOwner ||
		g != grn.NewIn(g.Organization, installationService, app.InstallationType, g.Identifier) || !slugs(g.Identifier) {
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

// KeySource answers each platform app's public keys. It is asked on
// every authentication (ADR-0129 item 2), so removing a
// compromised key is an edit to the source and not a restart. An error
// is the source's own failure, of the kind unavailable.
type KeySource interface {
	ServiceKeys() (ServiceKeys, error)
}

// FixedKeys is a [KeySource] that always answers keys.
type FixedKeys ServiceKeys

// ServiceKeys answers the keys the source holds.
func (f FixedKeys) ServiceKeys() (ServiceKeys, error) { return ServiceKeys(f), nil }

// KeysFile is a [KeySource] that reads and parses the file at the path
// on every call. The file holds at most two keys a service, so the
// read is small. A file that is gone or does not parse is unavailable.
type KeysFile string

// ServiceKeys reads and parses the file.
func (f KeysFile) ServiceKeys() (ServiceKeys, error) {
	raw, err := os.ReadFile(string(f))
	if err != nil {
		return nil, errorx.Wrap(err, "identity: service keys file", errorx.KindUnavailable)
	}
	keys, err := ParseServiceKeys(raw)
	if err != nil {
		return nil, errorx.Wrap(err, "identity: service keys file", errorx.KindUnavailable)
	}
	return keys, nil
}
