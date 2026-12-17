package api_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botplugin"
	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/pluginregistry"
)

// memPluginReferences keeps each organization's repositories in memory.
type memPluginReferences map[string][]string

func (m memPluginReferences) References(_ context.Context, org grn.GRN) ([]string, error) {
	return m[org.String()], nil
}

func (m memPluginReferences) PutReferences(_ context.Context, org grn.GRN, repositories []string) error {
	m[org.String()] = repositories
	return nil
}

// onePluginRegistry holds node 1.2.0 under ghcr.io/garamsh/plugins and
// no plugin anywhere else.
type onePluginRegistry struct{}

var pinnedNode = pluginregistry.Version{Tag: "1.2.0", Digest: "sha256:" + strings.Repeat("cd", 32),
	Config: pluginregistry.Config{Name: "node", Version: "1.2.0"}}

func (onePluginRegistry) Versions(_ context.Context, repository string) ([]pluginregistry.Version, error) {
	if repository == "ghcr.io/garamsh/plugins/node" {
		return []pluginregistry.Version{pinnedNode}, nil
	}
	return nil, nil
}

func (onePluginRegistry) Resolve(_ context.Context, repository, reference string) (pluginregistry.Version, error) {
	if repository == "ghcr.io/garamsh/plugins/node" && reference == pinnedNode.Tag {
		return pinnedNode, nil
	}
	return pluginregistry.Version{}, fmt.Errorf("resolve: %w", pluginregistry.ErrNotPlugin)
}

// anyOrganization reads every organization's registries through r.
func anyOrganization(r botplugin.Registry) botplugin.Registries {
	return func(botplugin.CredentialFunc) botplugin.Registry { return r }
}

// memRegistryCredentials keeps each organization's sealed registry
// credentials in memory, by organization and host.
type memRegistryCredentials map[string]map[string][]byte

func (m memRegistryCredentials) RegistryCredentials(_ context.Context, g grn.GRN) ([]botplugin.SealedCredential, error) {
	var out []botplugin.SealedCredential
	for host, sealed := range m[g.String()] {
		out = append(out, botplugin.SealedCredential{Host: host, Sealed: sealed})
	}
	return out, nil
}

func (m memRegistryCredentials) PutRegistryCredential(_ context.Context, g grn.GRN, c botplugin.SealedCredential) (bool, error) {
	if m[g.String()] == nil {
		m[g.String()] = map[string][]byte{}
	}
	_, held := m[g.String()][c.Host]
	m[g.String()][c.Host] = c.Sealed
	return !held, nil
}

func (m memRegistryCredentials) DeleteRegistryCredential(_ context.Context, g grn.GRN, host string) error {
	if _, ok := m[g.String()][host]; !ok {
		return botplugin.ErrCredentialNotFound
	}
	delete(m[g.String()], host)
	return nil
}

// TestPluginRegistryCredentials_AreSetByAnAdministratorAndNeverAnswered
// holds ADR 0335 at the browser routes: a person without iam:org.update
// sets no credential; an administrator sets one, which is answered as
// its host alone, replaced, listed beside the hosts the organization's
// repositories name and removed; and a platform with no key for
// registry credentials answers 503.
func TestPluginRegistryCredentials_AreSetByAnAdministratorAndNeverAnswered(t *testing.T) {
	f := newFixture(t)
	key := make([]byte, ca.KeySize)
	_, err := rand.Read(key)
	require.NoError(t, err)
	sealer, err := ca.NewAESGCMSealer(key)
	require.NoError(t, err)
	held := memRegistryCredentials{}
	f.server.WithPlugins(botplugin.NewService(memPluginReferences{}, anyOrganization(onePluginRegistry{}),
		botplugin.Config{Credentials: held, Sealer: sealer}))
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit(permission{userGRNOf("owner-sub"), org.ActionOrgUpdate}, permission{userGRNOf("owner-sub"), org.ActionOrgRead})
	path := "/orgs/" + slug + "/plugin-registry-credentials"
	body := `{"username":"acme-bot","password":"ghp_acme-secret"}`

	other := f.sessionCookieFor(t, "other-sub", "Other")
	assert.Equal(t, http.StatusForbidden, f.do(t, "PUT", path+"/ghcr.io", body, other).Code)
	assert.Empty(t, held)

	rec := f.do(t, "PUT", path+"/ghcr.io", body, owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"host":"ghcr.io","set":true}`, rec.Body.String(), "the host alone, no credential")
	assert.Equal(t, http.StatusOK, f.do(t, "PUT", path+"/ghcr.io", body, owner).Code, "a credential replaced")
	rec = f.do(t, "PUT", path+"/ghcr.io", `{"username":"a:b","password":"ghp_other-secret"}`, owner)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.NotContains(t, rec.Body.String(), "ghp_other-secret")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "PUT", path+"/Not.A.Host", body, owner).Code)

	require.Equal(t, http.StatusOK,
		f.do(t, "PUT", "/orgs/"+slug+"/plugin-references", `{"repositories":["registry.example.com/acme/x"]}`, owner).Code)
	rec = f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"credentials":[{"host":"ghcr.io","set":true},{"host":"registry.example.com","set":false}]}`,
		rec.Body.String())

	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", path+"/ghcr.io", "", owner).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "DELETE", path+"/ghcr.io", "", owner).Code)

	f.server.WithPlugins(botplugin.NewService(memPluginReferences{}, anyOrganization(onePluginRegistry{}), botplugin.Config{}))
	assert.Equal(t, http.StatusServiceUnavailable, f.do(t, "PUT", path+"/ghcr.io", body, owner).Code,
		"no key for registry credentials")
}

// TestPlugins_ListVersionsDeclareAndRestart holds the plugin routes
// (garam#3002, garam-bot ADR 0098): the list holds garam's defaults and
// the organization's repositories, a repository's versions are read and
// one that holds no plugin is 422, a bot's plugins are written with each
// tag pinned to its digest and read back, and a restart writes the
// bot's spec.workspaceRestart.
func TestPlugins_ListVersionsDeclareAndRestart(t *testing.T) {
	f := newFixture(t)
	f.server.WithPlugins(botplugin.NewService(memPluginReferences{}, anyOrganization(onePluginRegistry{}),
		botplugin.Config{DefaultPrefix: "ghcr.io/garamsh/plugins"}))
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.answers(func(policydecision.Question) (bool, error) { return true, nil })
	installConnector(t, f, slug, owner)
	rec := f.do(t, "POST", connectorPath(slug)+"/instances", `{}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code)
	instance := decodeBody[apigen.CreatedInstance](t, rec).Instance.Grn
	f.declare(t, instance, "rev", "reviewer")
	place, err := grn.Parse(instance)
	require.NoError(t, err)
	f.availability.set(bot.Availability{Bot: bot.BotGRN(slug, "rev"), Place: place, Since: time.Now(), Version: 1,
		Verdict: bot.Verdict{Status: bot.AvailabilityTrue, Reason: "Available"}})

	rec = f.do(t, "PUT", "/orgs/"+slug+"/plugin-references", `{"repositories":["ghcr.io/acme/terraform"]}`, owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = f.do(t, "GET", "/orgs/"+slug+"/plugins", "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	catalog := decodeBody[apigen.PluginCatalog](t, rec)
	require.Len(t, catalog.Plugins, 7)
	assert.Equal(t, "ghcr.io/garamsh/plugins/node", catalog.Plugins[0].Repository)
	assert.Equal(t, apigen.PluginCatalogEntrySource("organization"), catalog.Plugins[6].Source)

	rec = f.do(t, "GET", "/orgs/"+slug+"/plugin-versions?reference=ghcr.io/garamsh/plugins/node", "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	versions := decodeBody[apigen.PluginVersionList](t, rec)
	require.Len(t, versions.Versions, 1)
	assert.True(t, versions.Versions[0].Stable)
	assert.False(t, versions.Stale)
	assert.Equal(t, http.StatusUnprocessableEntity,
		f.do(t, "GET", "/orgs/"+slug+"/plugin-versions?reference=ghcr.io/acme/image", "", owner).Code)

	path := "/orgs/" + slug + "/bots/rev/plugins"
	rec = f.do(t, "PUT", path, `{"plugins":[{"reference":"ghcr.io/garamsh/plugins/node:1.2.0","enabled":true}]}`, owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	plugins := decodeBody[apigen.BotPlugins](t, rec)
	require.Len(t, plugins.Plugins, 1)
	assert.Equal(t, "ghcr.io/garamsh/plugins/node@"+pinnedNode.Digest, plugins.Plugins[0].Ref)
	assert.Equal(t, "node", plugins.Plugins[0].Name)
	assert.Equal(t, "1.2.0", plugins.Plugins[0].Version)
	assert.Equal(t, http.StatusUnprocessableEntity,
		f.do(t, "PUT", path, `{"plugins":[{"reference":"ghcr.io/acme/image:1","enabled":true}]}`, owner).Code,
		"a reference that is not a built plugin")

	rec = f.do(t, "POST", "/orgs/"+slug+"/bots/rev/restart", "", owner)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	held, err := f.declared.GetDeclaration(testCtx(t), place, "rev")
	require.NoError(t, err)
	var object struct {
		Spec struct {
			WorkspaceRestart time.Time         `json:"workspaceRestart"`
			Plugins          []json.RawMessage `json:"plugins"`
		} `json:"spec"`
	}
	require.NoError(t, json.Unmarshal(held.Object.JSON(), &object))
	assert.False(t, object.Spec.WorkspaceRestart.IsZero())
	assert.Len(t, object.Spec.Plugins, 1, "a restart keeps the plugins")
	rec = f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotNil(t, decodeBody[apigen.BotPlugins](t, rec).WorkspaceRestart)

	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", "/orgs/"+slug+"/bots/nobody/restart", "", owner).Code)
}
