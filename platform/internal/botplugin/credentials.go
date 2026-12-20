package botplugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/pluginregistry"
	"oras.land/oras-go/v2/registry/remote/auth"
)

// The bounds of a registry credential, as the browser API takes it.
const (
	maxHostLength     = 259
	maxUsernameLength = 256
	maxPasswordBytes  = 8192
)

// hostPattern is a registry host as a plugin reference names it: lower
// case, with its port where it has one.
var hostPattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?(:[0-9]{1,5})?$`)

// The refusals of a registry credential. None quotes what was entered.
var (
	ErrRegistryHost = errorx.NewWithCode(errorx.KindInvalidArgument, "plugin_registry_credential.host",
		"a registry host is a lower-case host name of at most 259 characters, with its port where it has one", nil)
	ErrCredential = errorx.NewWithCode(errorx.KindInvalidArgument, "plugin_registry_credential.value",
		"a registry credential is a user name of 1 to 256 characters with no colon or control character, and a password of 1 to 8192 bytes", nil)
	ErrCredentialNotFound = errorx.NewWithCode(errorx.KindNotFound, "plugin_registry_credential.not_found",
		"no credential is set for that registry", nil)
	// ErrCredentialsNotConfigured is a platform that holds no key to
	// seal or open registry credentials.
	ErrCredentialsNotConfigured = errorx.NewWithCode(errorx.KindUnavailable, "plugin_registry_credential.not_configured",
		"registry credentials are not configured on this platform", nil)
)

// SealedCredential is one host's credential as the store keeps it.
type SealedCredential struct {
	Host   string
	Sealed []byte
}

// CredentialStore keeps each organization's sealed registry
// credentials.
type CredentialStore interface {
	// RegistryCredentials answers the organization's credentials by
	// host.
	RegistryCredentials(ctx context.Context, org grn.GRN) ([]SealedCredential, error)
	// PutRegistryCredential writes or replaces the host's credential,
	// answering whether this made it.
	PutRegistryCredential(ctx context.Context, org grn.GRN, c SealedCredential) (bool, error)
	// DeleteRegistryCredential removes the host's credential,
	// ErrCredentialNotFound where there was none.
	DeleteRegistryCredential(ctx context.Context, org grn.GRN, host string) error
}

// Sealer seals a credential under a key the process holds, bound to
// where it belongs; a ca.Sealer is one.
type Sealer interface {
	Seal(ctx context.Context, binding, plaintext []byte) ([]byte, error)
	Open(ctx context.Context, binding, sealed []byte) ([]byte, error)
}

// CredentialFunc answers a registry host's credential, as
// pluginregistry.Options.Credential takes it.
type CredentialFunc = func(ctx context.Context, host string) (auth.Credential, error)

// Registries makes the Registry one organization's reads go through,
// asking credential for each host it reads; pluginregistry.New with
// Options.Credential makes one.
type Registries func(credential CredentialFunc) Registry

// RegistryHost is a registry an organization's plugins are read from:
// one it set a credential for, or one of its repositories names.
type RegistryHost struct {
	Host string
	Set  bool
}

// sealedValue is what a credential seals: the user name and password,
// the two auth.Credential sends as basic authentication.
type sealedValue struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// binding names where a sealed credential belongs, so the bytes moved
// to another organization's or host's row do not open there.
func binding(org grn.GRN, host string) []byte {
	return []byte("plugin-registry-credential\x00" + org.String() + "\x00" + host)
}

// RegistryHosts answers, by host, each host the organization set a
// credential for and each one of its repositories names, with whether
// a credential is set. It never answers a credential.
func (s *Service) RegistryHosts(ctx context.Context, org grn.GRN) ([]RegistryHost, error) {
	set := map[string]bool{}
	if s.credentials != nil {
		held, err := s.credentials.RegistryCredentials(ctx, org)
		if err != nil {
			return nil, err
		}
		for _, c := range held {
			set[c.Host] = true
		}
	}
	references, err := s.store.References(ctx, org)
	if err != nil {
		return nil, err
	}
	hosts := map[string]bool{}
	for h := range set {
		hosts[h] = true
	}
	for _, repository := range references {
		hosts[hostOf(repository)] = true
	}
	out := make([]RegistryHost, 0, len(hosts))
	for h := range hosts {
		out = append(out, RegistryHost{Host: h, Set: set[h]})
	}
	slices.SortFunc(out, func(a, b RegistryHost) int { return strings.Compare(a.Host, b.Host) })
	return out, nil
}

// PutRegistryCredential seals username and password for the host and
// keeps them as the organization's credential there, answering whether
// this set it rather than replaced it. Neither is kept in the clear,
// and no refusal quotes them.
func (s *Service) PutRegistryCredential(ctx context.Context, org grn.GRN, host, username, password string) (bool, error) {
	if s.credentials == nil || s.sealer == nil {
		return false, ErrCredentialsNotConfigured
	}
	if !validHost(host) {
		return false, ErrRegistryHost
	}
	if !validUsername(username) || password == "" || len(password) > maxPasswordBytes {
		return false, ErrCredential
	}
	plaintext, err := json.Marshal(sealedValue{Username: username, Password: password})
	if err != nil {
		return false, errorx.Wrap(err, "encode a registry credential", errorx.KindInternal)
	}
	sealed, err := s.sealer.Seal(ctx, binding(org, host), plaintext)
	clear(plaintext)
	if err != nil {
		return false, errorx.Wrap(err, "seal a registry credential", errorx.KindInternal)
	}
	return s.credentials.PutRegistryCredential(ctx, org, SealedCredential{Host: host, Sealed: sealed})
}

// DeleteRegistryCredential removes the organization's credential for
// the host, ErrCredentialNotFound where none is set.
func (s *Service) DeleteRegistryCredential(ctx context.Context, org grn.GRN, host string) error {
	if s.credentials == nil {
		return ErrCredentialsNotConfigured
	}
	if !validHost(host) {
		return ErrRegistryHost
	}
	return s.credentials.DeleteRegistryCredential(ctx, org, host)
}

// reader is one organization's way to its registries: its Registry,
// which keeps the tokens the organization's credentials earned, and
// the cache of what was read with them.
type reader struct {
	revision string
	registry Registry
	cache    *pluginregistry.Cache
	lastUsed time.Time
}

// readerFor answers the organization's reader, made anew where the
// organization's credentials changed since it was made, so a credential
// set or removed takes effect on the next read, in every replica, and
// what was read with the old one is not answered again.
func (s *Service) readerFor(ctx context.Context, org grn.GRN) (*reader, error) {
	var held []SealedCredential
	if s.credentials != nil {
		var err error
		if held, err = s.credentials.RegistryCredentials(ctx, org); err != nil {
			return nil, err
		}
	}
	revision := revisionOf(held)
	key := org.String()
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if r, ok := s.readers[key]; ok && r.revision == revision {
		r.lastUsed = now
		return r, nil
	}
	for k, r := range s.readers {
		if now.Sub(r.lastUsed) > s.idle {
			delete(s.readers, k)
		}
	}
	sealed := make(map[string][]byte, len(held))
	for _, c := range held {
		sealed[c.Host] = c.Sealed
	}
	registry := s.registries(s.credentialFunc(org, sealed))
	r := &reader{revision: revision, registry: registry, cache: pluginregistry.NewCache(registry, s.ttl), lastUsed: now}
	s.readers[key] = r
	return r, nil
}

// credentialFunc answers the organization's credential for each host
// it holds one for, opened when the registry asks for it, and the
// empty credential, an anonymous read, for any other host.
func (s *Service) credentialFunc(org grn.GRN, sealed map[string][]byte) CredentialFunc {
	return func(ctx context.Context, host string) (auth.Credential, error) {
		host = strings.ToLower(host)
		bytes, ok := sealed[host]
		if !ok {
			return auth.EmptyCredential, nil
		}
		if s.sealer == nil {
			return auth.EmptyCredential, ErrCredentialsNotConfigured
		}
		plaintext, err := s.sealer.Open(ctx, binding(org, host), bytes)
		if err != nil {
			return auth.EmptyCredential, errorx.Wrap(err, "open the registry credential for "+host)
		}
		var v sealedValue
		err = json.Unmarshal(plaintext, &v)
		clear(plaintext)
		if err != nil {
			return auth.EmptyCredential, errorx.New(errorx.KindDataLoss,
				"the registry credential for "+host+" is not a credential once opened")
		}
		return auth.Credential{Username: v.Username, Password: v.Password}, nil
	}
}

// revisionOf names a set of sealed credentials: it changes when one is
// set, replaced or removed, and reveals nothing of any.
func revisionOf(held []SealedCredential) string {
	if len(held) == 0 {
		return ""
	}
	h := sha256.New()
	for _, c := range held {
		h.Write([]byte(c.Host))
		h.Write([]byte{0})
		h.Write([]byte(strconv.Itoa(len(c.Sealed))))
		h.Write([]byte{0})
		h.Write(c.Sealed)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// hostOf is the registry host of a repository, <registry>/<path>.
func hostOf(repository string) string {
	host, _, _ := strings.Cut(repository, "/")
	return strings.ToLower(host)
}

func validHost(host string) bool {
	return len(host) <= maxHostLength && hostPattern.MatchString(host)
}

// validUsername is a user name basic authentication carries: one with
// a colon would be split there.
func validUsername(username string) bool {
	if username == "" || len([]rune(username)) > maxUsernameLength {
		return false
	}
	return !strings.ContainsFunc(username, func(r rune) bool { return r == ':' || unicode.IsControl(r) })
}
