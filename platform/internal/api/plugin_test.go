package api_test

import (
	"context"
	"crypto/rand"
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
	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/org"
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
// (garam#3002, garam-bot ADR 0098) on a place that carries interface 1
// release 0.15.0, the default cluster's as the deployment sets it: the
// list holds garam's defaults and the organization's repositories, a
// repository's versions are read and one that holds no plugin is 422, a
// bot's plugins are written with each tag pinned to its digest and read
// back, and a restart writes the bot's spec.workspaceRestart.
func TestPlugins_ListVersionsDeclareAndRestart(t *testing.T) {
	f := newDefaultClusterFixture(t)
	f.server.WithPlugins(botplugin.NewService(memPluginReferences{}, anyOrganization(onePluginRegistry{}),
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
// interface 1 release 0.15.0. A cluster whose report names an older
// release (REP-12), even the default cluster's where the deployment
// sets a later one, a cluster of the organization's own connector whose
// report names none, and the default cluster where neither its report
// nor the deployment names one or the deployment an older one, answer
// the plugins with pluginsSupported false and saying whether the
// cluster reported an earlier release or none, and refuse a plugin, a
// restart and a declaration naming either 409 plugins_unsupported,
// writing nothing; an empty list is taken.
func TestPlugins_AreKeptOffAPlaceNotKnownToCarryRelease0150(t *testing.T) {
	const reportedNone = "the cluster reported no release of interface 1 for its definitions"
	for _, tc := range []struct {
		name     string
		release  string
		own      bool
		reported string
		reason   string
	}{
		{"an own connector's cluster that reported none", "0.15.0", true, "", reportedNone},
		{"an own connector's cluster that reported an earlier release", "", true, "0.14.0",
			"the cluster reported its definitions at interface 1 release 0.14.0, before 0.15.0"},
		{"the default cluster, its release not set", "", false, "", reportedNone},
		{"the default cluster of an older release", "0.14.2", false, "",
			reportedNone + ", and garam's deployment sets them at release 0.14.2, before 0.15.0"},
		{"the default cluster reporting an earlier release than the deployment's", "0.15.0", false, "0.14.1",
			"the cluster reported its definitions at interface 1 release 0.14.1, before 0.15.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDefaultClusterFixture(t)
			f.server.WithPlugins(botplugin.NewService(memPluginReferences{}, anyOrganization(onePluginRegistry{}),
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
			if tc.reported != "" {
				keepDefinitionsRelease(f, place, tc.reported)
			}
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

// TestPlugins_AreWrittenWhereTheClusterReportsRelease0150 holds that a
// place's release is read from its latest report (REP-12): an own
// connector's cluster, which no deployment setting names, takes a bot's
// plugins once it reports 0.15.0 or later, and the default cluster
// where the deployment sets none.
func TestPlugins_AreWrittenWhereTheClusterReportsRelease0150(t *testing.T) {
	for _, own := range []bool{true, false} {
		t.Run(fmt.Sprintf("own connector %v", own), func(t *testing.T) {
			f := newDefaultClusterFixture(t)
			f.server.WithPlugins(botplugin.NewService(memPluginReferences{}, anyOrganization(onePluginRegistry{}),
				botplugin.Config{DefaultPrefix: "ghcr.io/garamsh/plugins"}))
			owner, slug, instancePath := defaultClusterOrg(t, f)
			if own {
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
			assert.False(t, decodeBody[apigen.BotPlugins](t, rec).PluginsSupported, "control: no release reported")

			keepDefinitionsRelease(f, place, "0.16.0")
			rec = f.do(t, "GET", path, "", owner)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			read := decodeBody[apigen.BotPlugins](t, rec)
			assert.True(t, read.PluginsSupported)
			assert.Nil(t, read.PluginsUnsupportedReason)
			rec = f.do(t, "PUT", path, `{"plugins":[{"reference":"ghcr.io/garamsh/plugins/node:1.2.0","enabled":true}]}`, owner)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		})
	}
}

// keepDefinitionsRelease keeps a report of place naming release as its
// cluster's definitions' (REP-12).
func keepDefinitionsRelease(f *fixture, place grn.GRN, release string) {
	f.reports.kept[place.String()] = bot.KeptReport{Instance: place, Report: &bot.Report{
		ObservedAt: time.Now(),
		Connector: bot.ReportConnector{Version: "0.1.0", Mode: "apply", Namespaces: []string{},
			Definitions: &bot.ReportDefinitions{Release: release}},
	}}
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
