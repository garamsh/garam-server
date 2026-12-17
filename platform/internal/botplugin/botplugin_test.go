package botplugin_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"oras.land/oras-go/v2/errdef"

	"github.com/garamsh/garam-server/platform/internal/botplugin"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/pluginregistry"
)

// heldReferences keeps each organization's repositories in memory.
type heldReferences map[string][]string

func (h heldReferences) References(_ context.Context, org grn.GRN) ([]string, error) {
	return h[org.String()], nil
}

func (h heldReferences) PutReferences(_ context.Context, org grn.GRN, repositories []string) error {
	h[org.String()] = repositories
	return nil
}

// registry answers each repository's versions as it holds them, and
// fails every read once down is set.
type registry struct {
	versions map[string][]pluginregistry.Version
	down     bool
}

func (r *registry) Versions(_ context.Context, repository string) ([]pluginregistry.Version, error) {
	if r.down {
		return nil, errors.New("connection refused")
	}
	return r.versions[repository], nil
}

func (r *registry) Resolve(_ context.Context, repository, reference string) (pluginregistry.Version, error) {
	if r.down {
		return pluginregistry.Version{}, errors.New("connection refused")
	}
	for _, v := range r.versions[repository] {
		if v.Tag == reference {
			return v, nil
		}
	}
	if _, ok := r.versions[repository]; ok {
		return pluginregistry.Version{}, fmt.Errorf("resolve %s:%s: %w", repository, reference, errdef.ErrNotFound)
	}
	return pluginregistry.Version{}, fmt.Errorf("resolve %s:%s: %w", repository, reference, pluginregistry.ErrNotPlugin)
}

var acme = grn.Org("acme")

// only answers r for every organization, as a service that reads every
// registry anonymously would.
func only(r botplugin.Registry) botplugin.Registries {
	return func(botplugin.CredentialFunc) botplugin.Registry { return r }
}

func node(tag, version string) pluginregistry.Version {
	return pluginregistry.Version{Tag: tag, Digest: "sha256:" + strings.Repeat("ab", 32),
		Config: pluginregistry.Config{Name: "node", Version: version}}
}

// TestList_GaramsDefaultsThenTheOrganizations holds garam#3002's list:
// garam's defaults under the configured registry, docker and display
// baked, then the organization's repositories less one a default names.
func TestList_GaramsDefaultsThenTheOrganizations(t *testing.T) {
	store := heldReferences{acme.String(): {"ghcr.io/acme/plugins/terraform", "ghcr.io/garamsh/plugins/node"}}
	s := botplugin.NewService(store, only(&registry{}), botplugin.Config{DefaultPrefix: "ghcr.io/garamsh/plugins/"})

	entries, err := s.List(t.Context(), acme)
	require.NoError(t, err)
	var ids []string
	baked := map[string]bool{}
	for _, e := range entries {
		ids = append(ids, e.ID)
		baked[e.ID] = e.Baked
	}
	assert.Equal(t, []string{"node", "python", "go", "rust", "docker", "display", "terraform"}, ids)
	assert.Equal(t, "ghcr.io/garamsh/plugins/node", entries[0].Repository)
	assert.Equal(t, botplugin.SourceGaram, entries[0].Source)
	assert.NotEmpty(t, entries[0].Description["ko"])
	assert.True(t, baked["docker"] && baked["display"] && !baked["node"])
	assert.Equal(t, botplugin.SourceOrganization, entries[6].Source)

	none := botplugin.NewService(store, only(&registry{}), botplugin.Config{})
	entries, err = none.List(t.Context(), acme)
	require.NoError(t, err)
	require.Len(t, entries, 2, "no registry for the defaults lists the organization's alone")
}

// TestPutReferences_TakesRepositoriesAlone holds that an organization's
// references are repositories with no tag or digest, kept once each, 32
// at most.
func TestPutReferences_TakesRepositoriesAlone(t *testing.T) {
	store := heldReferences{}
	s := botplugin.NewService(store, only(&registry{}), botplugin.Config{})

	kept, err := s.PutReferences(t.Context(), acme, []string{"ghcr.io/acme/a", "ghcr.io/acme/b", "ghcr.io/acme/a"})
	require.NoError(t, err)
	assert.Equal(t, []string{"ghcr.io/acme/a", "ghcr.io/acme/b"}, kept)
	assert.Equal(t, kept, store[acme.String()])

	for _, bad := range []string{"ghcr.io/acme/a:1", "ghcr.io/acme/a@sha256:" + strings.Repeat("0", 64), "not a reference!", ""} {
		_, err := s.PutReferences(t.Context(), acme, []string{bad})
		assert.Equal(t, errorx.KindInvalidArgument, errorx.KindOf(err), bad)
	}
	many := make([]string, botplugin.MaxReferences+1)
	for i := range many {
		many[i] = fmt.Sprintf("ghcr.io/acme/p%d", i)
	}
	_, err = s.PutReferences(t.Context(), acme, many)
	assert.Equal(t, errorx.KindInvalidArgument, errorx.KindOf(err))
	assert.Equal(t, []string{"ghcr.io/acme/a", "ghcr.io/acme/b"}, store[acme.String()], "a refused list writes nothing")
}

// TestVersions_ReadsTheRepositoryAndAnswersTheLastReadStale holds the
// version list: a reference's tag is read past, a repository with no
// built plugin is refused, and a registry that cannot be reached answers
// the last read, stale (garam#3002).
func TestVersions_ReadsTheRepositoryAndAnswersTheLastReadStale(t *testing.T) {
	r := &registry{versions: map[string][]pluginregistry.Version{
		"ghcr.io/garamsh/plugins/node": {node("1.2.0", "1.2.0"), node("1.1.0", "1.1.0")},
		"ghcr.io/acme/notes":           nil,
	}}
	s := botplugin.NewService(heldReferences{}, only(r), botplugin.Config{CacheTTL: time.Nanosecond})

	repository, listing, err := s.Versions(t.Context(), acme, "ghcr.io/garamsh/plugins/node:1.1.0")
	require.NoError(t, err)
	assert.Equal(t, "ghcr.io/garamsh/plugins/node", repository)
	require.Len(t, listing.Versions, 2)
	assert.False(t, listing.Stale)

	_, _, err = s.Versions(t.Context(), acme, "ghcr.io/acme/notes")
	assert.ErrorIs(t, err, botplugin.ErrNotPlugin, "a repository with no built plugin")
	_, _, err = s.Versions(t.Context(), acme, "nope")
	assert.Equal(t, errorx.KindInvalidArgument, errorx.KindOf(err))

	r.down = true
	time.Sleep(time.Millisecond)
	_, listing, err = s.Versions(t.Context(), acme, "ghcr.io/garamsh/plugins/node")
	require.NoError(t, err)
	assert.True(t, listing.Stale, "the last read, marked stale")
	assert.Len(t, listing.Versions, 2)

	_, _, err = s.Versions(t.Context(), acme, "ghcr.io/garamsh/plugins/python")
	assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err), "nothing kept and nothing read")
}

// TestResolvePlugin_PinsATagOrRefusesWhatIsNoPlugin holds that a tag is
// resolved to <repository>@<digest> named by its Feature's id, and that
// a missing tag or a repository that is not a plugin is the caller's.
func TestResolvePlugin_PinsATagOrRefusesWhatIsNoPlugin(t *testing.T) {
	r := &registry{versions: map[string][]pluginregistry.Version{
		"ghcr.io/garamsh/plugins/node": {node("1.2.0", "1.2.0")},
	}}
	s := botplugin.NewService(heldReferences{}, only(r), botplugin.Config{})

	p, err := s.ResolvePlugin(t.Context(), acme, "ghcr.io/garamsh/plugins/node", "1.2.0")
	require.NoError(t, err)
	assert.Equal(t, "ghcr.io/garamsh/plugins/node@sha256:"+strings.Repeat("ab", 32), p.Ref)
	assert.Equal(t, "node", p.Name)
	assert.Equal(t, "1.2.0", p.Version)

	_, err = s.ResolvePlugin(t.Context(), acme, "ghcr.io/garamsh/plugins/node", "9")
	assert.ErrorIs(t, err, botplugin.ErrNotPlugin, "a tag the repository does not hold")
	_, err = s.ResolvePlugin(t.Context(), acme, "ghcr.io/acme/image", "1")
	assert.ErrorIs(t, err, botplugin.ErrNotPlugin, "a manifest that is not a plugin")
	r.down = true
	_, err = s.ResolvePlugin(t.Context(), acme, "ghcr.io/garamsh/plugins/node", "1.2.0")
	assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err))
}
