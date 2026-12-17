package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botplugin"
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
// (garam#3002, garam-bot ADR 0098) on a place that carries interface 1
// release 0.15.0, the default cluster's as the deployment sets it: the
// list holds garam's defaults and the organization's repositories, a
// repository's versions are read and one that holds no plugin is 422, a
// bot's plugins are written with each tag pinned to its digest and read
// back, and a restart writes the bot's spec.workspaceRestart.
func TestPlugins_ListVersionsDeclareAndRestart(t *testing.T) {
	f := newFixture(t)
	f.server.WithPlugins(botplugin.NewService(memPluginReferences{}, onePluginRegistry{},
		botplugin.Config{DefaultPrefix: "ghcr.io/garamsh/plugins"})).WithDefaultClusterDefinitionsRelease("0.15.0")
	owner, slug, instancePath := defaultClusterOrg(t, f)
	place := botOnInstance(t, f, slug, instancePath, "rev")

	rec := f.do(t, "GET", "/orgs/"+slug+"/bots/rev/plugins", "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	support := decodeBody[apigen.BotPlugins](t, rec)
	assert.True(t, support.PluginsSupported)
	assert.Nil(t, support.PluginsUnsupportedReason)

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

// botOnInstance declares a bot id on the instance at instancePath of
// slug, available there, and answers the instance's GRN.
func botOnInstance(t *testing.T, f *fixture, slug, instancePath, id string) grn.GRN {
	t.Helper()
	place, err := app.InstanceGRN(orgGRNOf(slug), instancePath[strings.LastIndex(instancePath, "/")+1:])
	require.NoError(t, err)
	f.declare(t, place.String(), id, "reviewer")
	f.availability.set(bot.Availability{Bot: bot.BotGRN(slug, id), Place: place, Since: time.Now(), Version: 1,
		Verdict: bot.Verdict{Status: bot.AvailabilityTrue, Reason: "Available"}})
	return place
}

// TestPlugins_AreKeptOffAPlaceNotKnownToCarryRelease0150 holds garam-bot
// ADR 0098's rule that a writer names spec.plugins and
// spec.workspaceRestart only for a cluster whose definitions carry
// interface 1 release 0.15.0. A cluster of the organization's own
// connector, whose report names no release of its definitions
// (garam#3083), and the default cluster where the deployment names an
// older release or none, answer the plugins with pluginsSupported false
// and why, and refuse a plugin, a restart and a declaration naming
// either 409 plugins_unsupported, writing nothing; an empty list is
// taken.
func TestPlugins_AreKeptOffAPlaceNotKnownToCarryRelease0150(t *testing.T) {
	for _, tc := range []struct {
		name    string
		release string
		own     bool
		reason  string
	}{
		{"an own connector's cluster", "0.15.0", true, "cannot tell"},
		{"the default cluster, its release not set", "", false, "cannot tell"},
		{"the default cluster of an older release", "0.14.2", false, "release 0.14.2, before 0.15.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.server.WithPlugins(botplugin.NewService(memPluginReferences{}, onePluginRegistry{},
				botplugin.Config{DefaultPrefix: "ghcr.io/garamsh/plugins"})).WithDefaultClusterDefinitionsRelease(tc.release)
			owner, slug, instancePath := defaultClusterOrg(t, f)
			if tc.own {
				installConnector(t, f, slug, owner)
				rec := f.do(t, "POST", connectorPath(slug)+"/instances", `{}`, owner)
				require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
				instance, err := grn.Parse(decodeBody[apigen.CreatedInstance](t, rec).Instance.Grn)
				require.NoError(t, err)
				instancePath = connectorPath(slug) + "/instances/" + instance.Identifier
			}
			place := botOnInstance(t, f, slug, instancePath, "rev")
			path := "/orgs/" + slug + "/bots/rev/plugins"

			rec := f.do(t, "GET", path, "", owner)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			read := decodeBody[apigen.BotPlugins](t, rec)
			assert.False(t, read.PluginsSupported)
			require.NotNil(t, read.PluginsUnsupportedReason)
			assert.Contains(t, *read.PluginsUnsupportedReason, tc.reason)

			refused := func(rec *httptest.ResponseRecorder, what string) {
				t.Helper()
				require.Equal(t, http.StatusConflict, rec.Code, what+": "+rec.Body.String())
				problem := decodeBody[apigen.Error](t, rec)
				require.NotNil(t, problem.Reason, what)
				assert.Equal(t, bot.ReasonPluginsUnsupported, *problem.Reason, what)
				assert.Contains(t, *problem.Detail, tc.reason, what)
			}
			refused(f.do(t, "PUT", path, `{"plugins":[{"reference":"ghcr.io/garamsh/plugins/node:1.2.0","enabled":true}]}`, owner),
				"a plugin")
			refused(f.do(t, "POST", "/orgs/"+slug+"/bots/rev/restart", "", owner), "a restart")
			refused(f.do(t, "PUT", instancePath+"/declarations/rev", `{"object":`+string(aBotNaming(t, f, place,
				`"plugins":[{"name":"node","ref":"ghcr.io/garamsh/plugins/node@`+pinnedNode.Digest+`","version":"1.2.0","enabled":true}]`))+`}`,
				owner), "a declaration naming a plugin")
			refused(f.do(t, "PUT", instancePath+"/declarations/rev", `{"object":`+string(aBotNaming(t, f, place,
				`"workspaceRestart":"2026-12-17T00:00:00Z"`))+`}`, owner), "a declaration naming a restart")

			held, err := f.declared.GetDeclaration(testCtx(t), place, "rev")
			require.NoError(t, err)
			assert.False(t, bot.NamesPluginFields(held.Object.JSON()), "nothing refused was written")
			assert.Equal(t, int64(1), held.Generation)

			rec = f.do(t, "PUT", path, `{"plugins":[]}`, owner)
			require.Equal(t, http.StatusOK, rec.Code, "an empty list names no plugin: "+rec.Body.String())
		})
	}
}

// aBotNaming is the bot declared as id rev on place, with field added
// to its spec, in the namespace its instance takes.
func aBotNaming(t *testing.T, f *fixture, place grn.GRN, field string) []byte {
	t.Helper()
	held, err := f.declared.GetDeclaration(testCtx(t), place, "rev")
	require.NoError(t, err)
	raw := string(held.Object.JSON())
	i := strings.Index(raw, `"spec":{`)
	require.GreaterOrEqual(t, i, 0)
	i += len(`"spec":{`)
	return []byte(raw[:i] + field + "," + raw[i:])
}
