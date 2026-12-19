package bot_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// releaseOf knows the release of one place's definitions.
type releaseOf map[string]bot.ClusterRelease

func (r releaseOf) DefinitionsRelease(_ context.Context, place grn.GRN) (bot.ClusterRelease, error) {
	return r[place.String()], nil
}

// TestReadPluginSupport_TakesOnlyAPlaceKnownToCarryRelease0150 holds
// that a place's plugins are written only where its definitions are
// known to be of release 0.15.0 or later: an older release, one that
// does not parse, and one garam cannot tell are refused, saying whether
// the cluster reported an earlier release or none.
func TestReadPluginSupport_TakesOnlyAPlaceKnownToCarryRelease0150(t *testing.T) {
	g := grn.New("acme", "instance", "place-1")
	reported := func(release string) releaseOf {
		return releaseOf{g.String(): {Release: release, Source: bot.ReleaseReported}}
	}
	set := func(release string) releaseOf {
		return releaseOf{g.String(): {Release: release, Source: bot.ReleaseDeployment}}
	}
	for _, tc := range []struct {
		releases  bot.DefinitionsReleases
		supported bool
		why       bot.UnsupportedWhy
		reason    string
	}{
		{reported("0.15.0"), true, "", ""},
		{reported("0.16.1"), true, "", ""},
		{reported("1.0.0"), true, "", ""},
		{set("0.15.0"), true, "", ""},
		{reported("0.14.9"), false, bot.UnsupportedReportedEarlier, "the cluster reported its definitions at interface 1 release 0.14.9, before 0.15.0"},
		{reported("v0.15.0"), false, bot.UnsupportedReportedEarlier, "before 0.15.0"},
		{set("0.14.0"), false, bot.UnsupportedDeploymentEarlier, "reported no release of interface 1 for its definitions, and garam's deployment sets them at release 0.14.0"},
		{releaseOf{}, false, bot.UnsupportedNoRelease, "the cluster reported no release of interface 1 for its definitions"},
		{nil, false, bot.UnsupportedNoRelease, "the cluster reported no release of interface 1 for its definitions"},
	} {
		support, err := bot.ReadPluginSupport(t.Context(), tc.releases, g)
		require.NoError(t, err)
		assert.Equal(t, tc.supported, support.Supported, "%v", tc.releases)
		if tc.supported {
			assert.NoError(t, support.Check())
			continue
		}
		assert.Equal(t, tc.why, support.Why)
		assert.Contains(t, support.Reason(), tc.reason)
		err = support.Check()
		assert.ErrorIs(t, err, bot.ErrPluginsUnsupported)
		assert.Equal(t, errorx.KindFailedPrecondition, errorx.KindOf(err))
		reason, ok := errorx.ReasonOf(err)
		require.True(t, ok)
		assert.Equal(t, bot.ReasonPluginsUnsupported, reason.Code)
	}
}

// TestNamesPluginFields_IsABotNamingAPluginOrARestart holds which
// objects carry release 0.15.0's fields: a Bot naming a plugin or a
// restart, and not one whose list of plugins is empty or null, nor
// another kind.
func TestNamesPluginFields_IsABotNamingAPluginOrARestart(t *testing.T) {
	assert.True(t, bot.NamesPluginFields(aBotWithPlugins(`[{"name":"node","ref":"ghcr.io/x/node:1","enabled":true}]`)))
	assert.True(t, bot.NamesPluginFields([]byte(`{"kind":"Bot","spec":{"workspaceRestart":"2026-12-17T00:00:00Z"}}`)))
	assert.False(t, bot.NamesPluginFields(aBotWithPlugins(`[]`)))
	assert.False(t, bot.NamesPluginFields(aBotWithPlugins(`null`)))
	assert.False(t, bot.NamesPluginFields(aBotWithAgent(`{"harness":"claude-code"}`)))
	assert.False(t, bot.NamesPluginFields([]byte(`{"kind":"WorkspaceClass","spec":{"plugins":[1]}}`)))
}
