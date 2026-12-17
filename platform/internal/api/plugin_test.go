package api_test

import (
	"context"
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

// TestPlugins_ListVersionsDeclareAndRestart holds the plugin routes
// (garam#3002, garam-bot ADR 0098): the list holds garam's defaults and
// the organization's repositories, a repository's versions are read and
// one that holds no plugin is 422, a bot's plugins are written with each
// tag pinned to its digest and read back, and a restart writes the
// bot's spec.workspaceRestart.
func TestPlugins_ListVersionsDeclareAndRestart(t *testing.T) {
	f := newFixture(t)
	f.server.WithPlugins(botplugin.NewService(memPluginReferences{}, onePluginRegistry{},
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
