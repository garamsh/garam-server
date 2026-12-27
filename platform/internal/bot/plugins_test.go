package bot_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const nodeDigest = "sha256:" + "aa00000000000000000000000000000000000000000000000000000000000000"

// tagResolver resolves every tag of a repository to one digest, naming
// the plugin by the repository's last segment, and counts its reads and
// the organization each was read as.
type tagResolver struct {
	reads []string
	orgs  []grn.GRN
	err   error
}

func (r *tagResolver) ResolvePlugin(_ context.Context, org grn.GRN, repository, tag string) (bot.ResolvedPlugin, error) {
	r.reads = append(r.reads, repository+":"+tag)
	r.orgs = append(r.orgs, org)
	if r.err != nil {
		return bot.ResolvedPlugin{}, r.err
	}
	return bot.ResolvedPlugin{Ref: repository + "@" + nodeDigest,
		Name: repository[strings.LastIndex(repository, "/")+1:], Version: tag}, nil
}

// aBotWithPlugins is aBot with plugins as its spec.plugins.
func aBotWithPlugins(plugins string) []byte {
	return []byte(`{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot","metadata":{"namespace":"team-a","name":"reviewer"},` +
		`"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"},"plugins":` + plugins + `}}`)
}

// declaredPlugins is the spec.plugins d's object names.
func declaredPlugins(t *testing.T, d bot.Declaration) []map[string]any {
	t.Helper()
	var parsed struct {
		Spec struct {
			Plugins []map[string]any `json:"plugins"`
		} `json:"spec"`
	}
	require.NoError(t, json.Unmarshal(d.Object.JSON(), &parsed))
	return parsed.Spec.Plugins
}

// TestDeclare_PinsEachPluginTagToItsDigest holds bot ADR 0098 decision
// 2: a plugin named by a tag, in its ref or its version, is declared as
// <repository>@<digest> with the tag kept as its version and the
// Feature's id as its name; one already pinned is not read again.
func TestDeclare_PinsEachPluginTagToItsDigest(t *testing.T) {
	store := &heldDeclarations{held: map[string]bot.Declaration{}}
	resolver := &tagResolver{}
	g := grn.New("acme", "instance", "place-1")
	pinned := "ghcr.io/acme/plugins/rust@" + nodeDigest
	d, _, err := bot.Declare(t.Context(), store, resolver, g, "reviewer", aBotWithPlugins(`[`+
		`{"name":"x","ref":"ghcr.io/garamsh/plugins/node:1.2.0","enabled":true},`+
		`{"name":"y","ref":"ghcr.io/garamsh/plugins/go","version":"1.23","enabled":false,"options":{"version":"1.23"}},`+
		`{"name":"rust","ref":"`+pinned+`","version":"1","enabled":true}]`), bot.Reach{})
	require.NoError(t, err)

	assert.Equal(t, []string{"ghcr.io/garamsh/plugins/node:1.2.0", "ghcr.io/garamsh/plugins/go:1.23"}, resolver.reads)
	assert.Equal(t, []grn.GRN{grn.Org("acme"), grn.Org("acme")}, resolver.orgs,
		"each tag is read as the place's organization, with its registry credentials")
	plugins := declaredPlugins(t, d)
	require.Len(t, plugins, 3)
	assert.Equal(t, "node", plugins[0]["name"])
	assert.Equal(t, "ghcr.io/garamsh/plugins/node@"+nodeDigest, plugins[0]["ref"])
	assert.Equal(t, "1.2.0", plugins[0]["version"])
	assert.Equal(t, "go", plugins[1]["name"])
	assert.Equal(t, "1.23", plugins[1]["version"])
	assert.Equal(t, map[string]any{"version": "1.23"}, plugins[1]["options"])
	assert.Equal(t, false, plugins[1]["enabled"])
	assert.Equal(t, pinned, plugins[2]["ref"], "a pinned plugin is kept as it is")
}

// TestDeclare_RefusesPluginsItCannotDeclare holds what a save of
// plugins refuses: a person's instance, a plugin with no tag, the same
// Feature twice, and a tag with no registry to read it from.
func TestDeclare_RefusesPluginsItCannotDeclare(t *testing.T) {
	org := grn.New("acme", "instance", "place-1")
	for _, tc := range []struct {
		name     string
		g        grn.GRN
		resolver bot.PluginResolver
		plugins  string
		is       error
	}{
		{"a personal bot", grn.New("user-0f3c", "instance", "place-1"), &tagResolver{},
			`[{"name":"node","ref":"ghcr.io/garamsh/plugins/node:1","enabled":true}]`, bot.ErrDeclaredObjectInvalid},
		{"no tag", org, &tagResolver{},
			`[{"name":"node","ref":"ghcr.io/garamsh/plugins/node","enabled":true}]`, bot.ErrDeclaredObjectInvalid},
		{"a Feature twice", org, &tagResolver{},
			`[{"name":"a","ref":"ghcr.io/garamsh/plugins/node:1","enabled":true},` +
				`{"name":"b","ref":"ghcr.io/other/node:2","enabled":true}]`, bot.ErrDeclaredObjectInvalid},
		{"no registry", org, nil,
			`[{"name":"node","ref":"ghcr.io/garamsh/plugins/node:1","enabled":true}]`, bot.ErrPluginRegistriesNotConfigured},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &heldDeclarations{held: map[string]bot.Declaration{}}
			_, _, err := bot.Declare(t.Context(), store, tc.resolver, tc.g, "reviewer", aBotWithPlugins(tc.plugins), bot.Reach{})
			assert.ErrorIs(t, err, tc.is)
			assert.Empty(t, store.held, "nothing is written")
		})
	}

	store := &heldDeclarations{held: map[string]bot.Declaration{}}
	unreachable := &tagResolver{err: errorx.New(errorx.KindUnavailable, "registry down")}
	_, _, err := bot.Declare(t.Context(), store, unreachable, org, "reviewer",
		aBotWithPlugins(`[{"name":"node","ref":"ghcr.io/garamsh/plugins/node:1","enabled":true}]`), bot.Reach{})
	assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err), "a registry that cannot be read writes nothing")
	assert.Empty(t, store.held)
}

// TestRestartWorkspaces_WritesTheWordAndLaterSavesKeepIt holds PLUG-3:
// a restart writes its time as spec.workspaceRestart at the next
// generation, a later write that does not name it keeps it, and the
// plugins set later keep it too.
func TestRestartWorkspaces_WritesTheWordAndLaterSavesKeepIt(t *testing.T) {
	store := &heldDeclarations{held: map[string]bot.Declaration{}}
	g := grn.New("acme", "instance", "place-1")
	_, _, err := bot.Declare(t.Context(), store, nil, g, "reviewer", []byte(aBot), bot.Reach{})
	require.NoError(t, err)

	d, err := bot.RestartWorkspaces(t.Context(), store, current(g), g, "reviewer", time.Date(2026, 12, 17, 3, 4, 5, 9, time.UTC))
	require.NoError(t, err)
	assert.Equal(t, int64(2), d.Generation)
	restart := func(d bot.Declaration) string {
		var parsed struct {
			Spec struct {
				WorkspaceRestart string `json:"workspaceRestart"`
			} `json:"spec"`
		}
		require.NoError(t, json.Unmarshal(d.Object.JSON(), &parsed))
		return parsed.Spec.WorkspaceRestart
	}
	assert.Equal(t, "2026-12-17T03:04:05Z", restart(d))

	d, _, err = bot.Declare(t.Context(), store, nil, g, "reviewer", []byte(aBot), bot.Reach{})
	require.NoError(t, err)
	assert.Equal(t, "2026-12-17T03:04:05Z", restart(d), "a write that does not name it keeps it")

	d, err = bot.SetPlugins(t.Context(), store, current(g), &tagResolver{}, g, "reviewer",
		[]bot.PluginWrite{{Reference: "ghcr.io/garamsh/plugins/node:1", Enabled: true}})
	require.NoError(t, err)
	assert.Equal(t, "2026-12-17T03:04:05Z", restart(d), "setting the plugins keeps it")
	assert.Len(t, declaredPlugins(t, d), 1)

	d, err = bot.SetPlugins(t.Context(), store, current(g), nil, g, "reviewer", nil)
	require.NoError(t, err)
	assert.NotContains(t, string(d.Object.JSON()), `"plugins"`, "no plugin leaves the field out")
}

// heldReport answers one kept report.
type heldReport struct {
	bot.ReportStore
	report *bot.Report
}

func (s heldReport) LatestReport(_ context.Context, g grn.GRN) (bot.KeptReport, error) {
	return bot.KeptReport{Instance: g, Report: s.report}, nil
}

// TestReadPlugins_JoinsTheDeclarationWithTheReportedStates holds that a
// bot's plugins are read with the states its place reported of each
// (PLUG-2), and that a restart is required only while a plugin waits for
// one and none was asked since the latest observed (PLUG-3).
func TestReadPlugins_JoinsTheDeclarationWithTheReportedStates(t *testing.T) {
	store := &heldDeclarations{held: map[string]bot.Declaration{}}
	g := grn.New("acme", "instance", "place-1")
	_, _, err := bot.Declare(t.Context(), store, &tagResolver{}, g, "reviewer",
		aBotWithPlugins(`[{"name":"node","ref":"ghcr.io/garamsh/plugins/node:1","enabled":true}]`), bot.Reach{})
	require.NoError(t, err)
	report := &bot.Report{Objects: []bot.ReportedObject{
		{Kind: "Bot", Owner: bot.OwnerGaram, DeclarationID: "other", Status: json.RawMessage(`{"plugins":[{"attachment":"main","name":"node","state":"Applied"}]}`)},
		{Kind: "Bot", Owner: bot.OwnerGaram, DeclarationID: "reviewer", Status: json.RawMessage(
			`{"plugins":[{"attachment":"main","name":"node","state":"RestartRequired","reason":"NeedsGPU"}],` +
				`"workspaceRestartObserved":"2026-12-17T01:00:00Z"}`)},
	}}

	p, err := bot.ReadPlugins(t.Context(), store, heldReport{report: report}, g, "reviewer")
	require.NoError(t, err)
	require.Len(t, p.Plugins, 1)
	assert.Equal(t, "ghcr.io/garamsh/plugins/node", p.Plugins[0].Repository)
	assert.Equal(t, "1", p.Plugins[0].Version)
	require.Len(t, p.Plugins[0].States, 1)
	assert.Equal(t, "RestartRequired", p.Plugins[0].States[0].State)
	assert.Equal(t, "NeedsGPU", p.Plugins[0].States[0].Reason)
	assert.True(t, p.RestartRequired())

	_, err = bot.RestartWorkspaces(t.Context(), store, current(g), g, "reviewer", time.Date(2026, 12, 17, 2, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	p, err = bot.ReadPlugins(t.Context(), store, heldReport{report: report}, g, "reviewer")
	require.NoError(t, err)
	assert.False(t, p.RestartRequired(), "a restart asked after the latest observed is under way")

	p, err = bot.ReadPlugins(t.Context(), store, heldReport{}, g, "reviewer")
	require.NoError(t, err)
	assert.Empty(t, p.Plugins[0].States, "no report, no state")
}
