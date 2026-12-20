package botplugin_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"oras.land/oras-go/v2/registry/remote/auth"

	"github.com/garamsh/garam-server/platform/internal/botplugin"
	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/pluginregistry"
)

// heldCredentials keeps each organization's sealed credentials in
// memory, by organization and host.
type heldCredentials map[string]map[string][]byte

func (h heldCredentials) RegistryCredentials(_ context.Context, org grn.GRN) ([]botplugin.SealedCredential, error) {
	var out []botplugin.SealedCredential
	for host, sealed := range h[org.String()] {
		out = append(out, botplugin.SealedCredential{Host: host, Sealed: sealed})
	}
	slices.SortFunc(out, func(a, b botplugin.SealedCredential) int { return strings.Compare(a.Host, b.Host) })
	return out, nil
}

func (h heldCredentials) PutRegistryCredential(_ context.Context, org grn.GRN, c botplugin.SealedCredential) (bool, error) {
	if h[org.String()] == nil {
		h[org.String()] = map[string][]byte{}
	}
	_, held := h[org.String()][c.Host]
	h[org.String()][c.Host] = c.Sealed
	return !held, nil
}

func (h heldCredentials) DeleteRegistryCredential(_ context.Context, org grn.GRN, host string) error {
	if _, ok := h[org.String()][host]; !ok {
		return botplugin.ErrCredentialNotFound
	}
	delete(h[org.String()], host)
	return nil
}

// privateRegistry stands for registries that answer a repository only
// to a caller presenting the credential its host takes. One is made for
// each organization's reader, with that organization's credentials.
type privateRegistry struct {
	credential botplugin.CredentialFunc
	takes      map[string]auth.Credential
	versions   map[string][]pluginregistry.Version
}

func (r *privateRegistry) read(ctx context.Context, repository string) error {
	host, _, _ := strings.Cut(repository, "/")
	c, err := r.credential(ctx, host)
	if err != nil {
		return err
	}
	if want, private := r.takes[host]; private && c != want {
		return errors.New("401 unauthorized")
	}
	return nil
}

func (r *privateRegistry) Versions(ctx context.Context, repository string) ([]pluginregistry.Version, error) {
	if err := r.read(ctx, repository); err != nil {
		return nil, err
	}
	return r.versions[repository], nil
}

func (r *privateRegistry) Resolve(ctx context.Context, repository, reference string) (pluginregistry.Version, error) {
	if err := r.read(ctx, repository); err != nil {
		return pluginregistry.Version{}, err
	}
	for _, v := range r.versions[repository] {
		if v.Tag == reference {
			return v, nil
		}
	}
	return pluginregistry.Version{}, pluginregistry.ErrNotPlugin
}

const privateRepository = "ghcr.io/acme/plugins/terraform"

var (
	other     = grn.Org("other")
	acmeLogin = auth.Credential{Username: "acme-bot", Password: "ghp_acme-secret"}
)

// privateRegistries makes each reader a privateRegistry where ghcr.io
// takes acmeLogin, and keeps the credential each was made with.
func privateRegistries(made *[]botplugin.CredentialFunc) botplugin.Registries {
	return func(credential botplugin.CredentialFunc) botplugin.Registry {
		*made = append(*made, credential)
		return &privateRegistry{credential: credential,
			takes:    map[string]auth.Credential{"ghcr.io": acmeLogin},
			versions: map[string][]pluginregistry.Version{privateRepository: {node("1.0.0", "1.0.0")}}}
	}
}

func newSealer(t *testing.T) ca.Sealer {
	t.Helper()
	key := make([]byte, ca.KeySize)
	_, err := rand.Read(key)
	require.NoError(t, err)
	sealer, err := ca.NewAESGCMSealer(key)
	require.NoError(t, err)
	return sealer
}

// TestCredentials_ReadAnOrganizationsPrivateRepositoryWithItsOwn holds
// garam-server#29 and ADR 0335: an organization's credential reads its
// private repository; another organization reading the same repository
// gets neither the credential nor the listing it read, which the cache
// keeps for an hour; the credential goes to its host alone; and a
// credential removed reads nothing more, not even the listing it read.
func TestCredentials_ReadAnOrganizationsPrivateRepositoryWithItsOwn(t *testing.T) {
	var made []botplugin.CredentialFunc
	s := botplugin.NewService(heldReferences{}, privateRegistries(&made), botplugin.Config{
		CacheTTL: time.Hour, Credentials: heldCredentials{}, Sealer: newSealer(t)})

	_, _, err := s.Versions(t.Context(), acme, privateRepository)
	assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err), "anonymous, the private repository does not answer")

	created, err := s.PutRegistryCredential(t.Context(), acme, "ghcr.io", acmeLogin.Username, acmeLogin.Password)
	require.NoError(t, err)
	assert.True(t, created)
	created, err = s.PutRegistryCredential(t.Context(), acme, "ghcr.io", acmeLogin.Username, acmeLogin.Password)
	require.NoError(t, err)
	assert.False(t, created, "a second write replaces")

	repository, listing, err := s.Versions(t.Context(), acme, privateRepository+":1.0.0")
	require.NoError(t, err)
	assert.Equal(t, privateRepository, repository)
	require.Len(t, listing.Versions, 1)
	p, err := s.ResolvePlugin(t.Context(), acme, privateRepository, "1.0.0")
	require.NoError(t, err)
	assert.Equal(t, privateRepository+"@"+listing.Versions[0].Digest, p.Ref)

	_, _, err = s.Versions(t.Context(), other, privateRepository)
	assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err),
		"another organization is answered neither acme's listing nor with acme's credential")
	_, err = s.ResolvePlugin(t.Context(), other, privateRepository, "1.0.0")
	assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err))

	acmeCredential := made[len(made)-2]
	c, err := acmeCredential(t.Context(), "GHCR.IO")
	require.NoError(t, err)
	assert.Equal(t, acmeLogin, c, "a host is matched in any case")
	c, err = acmeCredential(t.Context(), "registry.example.com")
	require.NoError(t, err)
	assert.Equal(t, auth.EmptyCredential, c, "the credential goes to its host alone")

	require.NoError(t, s.DeleteRegistryCredential(t.Context(), acme, "ghcr.io"))
	_, _, err = s.Versions(t.Context(), acme, privateRepository)
	assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err),
		"a removed credential reads nothing, and what it read is not answered stale")
	assert.ErrorIs(t, s.DeleteRegistryCredential(t.Context(), acme, "ghcr.io"), botplugin.ErrCredentialNotFound)
}

// TestReaders_AreDroppedWhenIdleAndKeptWhenUsed holds that the readers
// held by organization do not grow without bound: a reader unused for
// the idle time is dropped when a new reader is made, and one read
// lately is kept, with the listings it holds.
func TestReaders_AreDroppedWhenIdleAndKeptWhenUsed(t *testing.T) {
	var made []botplugin.CredentialFunc
	now := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	const public = "registry.example.com/acme/plugins/terraform"
	registries := func(credential botplugin.CredentialFunc) botplugin.Registry {
		made = append(made, credential)
		return &privateRegistry{credential: credential,
			versions: map[string][]pluginregistry.Version{public: {node("1.0.0", "1.0.0")}}}
	}
	s := botplugin.NewService(heldReferences{}, registries, botplugin.Config{
		CacheTTL: time.Hour, ReaderIdle: 30 * time.Minute, Now: func() time.Time { return now }})
	read := func(org grn.GRN) {
		t.Helper()
		_, _, err := s.Versions(t.Context(), org, public)
		require.NoError(t, err)
	}
	read(acme)
	read(other)
	require.Len(t, made, 2)

	now = now.Add(20 * time.Minute)
	read(acme)
	assert.Len(t, made, 2, "a reader used within the idle time is kept")

	now = now.Add(20 * time.Minute)
	read(grn.Org("third"))
	require.Len(t, made, 3)
	read(acme)
	assert.Len(t, made, 3, "acme was read 20 minutes ago, so its reader stays")
	read(other)
	assert.Len(t, made, 4, "other was idle 40 minutes, so its reader was dropped and is made again")
}

// TestCredentials_AreSealedBoundAndNeverAnswered holds that what the
// store keeps is sealed, opens only on its own organization's and host's
// row, and that neither the list nor a refusal carries a credential.
func TestCredentials_AreSealedBoundAndNeverAnswered(t *testing.T) {
	var made []botplugin.CredentialFunc
	store := heldCredentials{}
	references := heldReferences{acme.String(): {"ghcr.io/acme/a", "registry.example.com:5000/acme/b"}}
	s := botplugin.NewService(references, privateRegistries(&made), botplugin.Config{
		Credentials: store, Sealer: newSealer(t)})

	_, err := s.PutRegistryCredential(t.Context(), acme, "ghcr.io", acmeLogin.Username, acmeLogin.Password)
	require.NoError(t, err)
	sealed := store[acme.String()]["ghcr.io"]
	require.NotEmpty(t, sealed)
	assert.False(t, bytes.Contains(sealed, []byte(acmeLogin.Password)), "the password is not kept in the clear")
	assert.False(t, bytes.Contains(sealed, []byte(acmeLogin.Username)), "nor the user name")

	hosts, err := s.RegistryHosts(t.Context(), acme)
	require.NoError(t, err)
	assert.Equal(t, []botplugin.RegistryHost{{Host: "ghcr.io", Set: true}, {Host: "registry.example.com:5000", Set: false}}, hosts)

	_, err = s.PutRegistryCredential(t.Context(), other, "ghcr.io", "x", "y")
	require.NoError(t, err)
	store[other.String()]["ghcr.io"] = sealed
	_, _, err = s.Versions(t.Context(), other, privateRepository)
	require.Error(t, err, "acme's sealed credential moved to another organization's row does not open there")
	assert.NotContains(t, err.Error(), acmeLogin.Password)

	for _, host := range []string{"", "GHCR.io", "ghcr.io/acme", "ghcr.io:x", strings.Repeat("a", 260)} {
		_, err := s.PutRegistryCredential(t.Context(), acme, host, "u", "p")
		assert.ErrorIs(t, err, botplugin.ErrRegistryHost, host)
	}
	const pw = "pw-7f3a9c"
	for _, login := range [][2]string{{"", pw}, {"a:b", pw}, {"a\nb", pw}, {"u", ""},
		{"u", strings.Repeat(pw, 1024)}, {strings.Repeat("u", 257), pw}} {
		_, err := s.PutRegistryCredential(t.Context(), acme, "ghcr.io", login[0], login[1])
		require.ErrorIs(t, err, botplugin.ErrCredential, login[0])
		if login[1] != "" {
			assert.NotContains(t, err.Error(), login[1], "a refusal quotes nothing entered")
		}
	}
	assert.Equal(t, sealed, store[acme.String()]["ghcr.io"], "a refused write changes nothing")
}

// TestCredentials_WithoutAKeyAreRefusedAndNotReadAround holds that a
// platform holding no registry credential key refuses a credential, and
// that a host one is already set for is refused rather than read
// anonymously.
func TestCredentials_WithoutAKeyAreRefusedAndNotReadAround(t *testing.T) {
	var made []botplugin.CredentialFunc
	store := heldCredentials{acme.String(): {"ghcr.io": []byte("sealed elsewhere")}}
	s := botplugin.NewService(heldReferences{}, privateRegistries(&made), botplugin.Config{Credentials: store})

	_, err := s.PutRegistryCredential(t.Context(), acme, "ghcr.io", "u", "p")
	assert.ErrorIs(t, err, botplugin.ErrCredentialsNotConfigured)
	_, _, err = s.Versions(t.Context(), acme, privateRepository)
	assert.ErrorIs(t, err, botplugin.ErrCredentialsNotConfigured)

	hosts, err := botplugin.NewService(heldReferences{}, privateRegistries(&made), botplugin.Config{}).RegistryHosts(t.Context(), acme)
	require.NoError(t, err)
	assert.Empty(t, hosts, "no store, no credential")
}
