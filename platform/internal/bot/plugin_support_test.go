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
type releaseOf map[string]string

func (r releaseOf) DefinitionsRelease(_ context.Context, place grn.GRN) (string, bool, error) {
	release, ok := r[place.String()]
	return release, ok, nil
}

// TestReadPluginSupport_TakesOnlyAPlaceKnownToCarryRelease0150 holds
// that a place's plugins are written only where its definitions are
// known to be of release 0.15.0 or later: an older release, one that
// does not parse, and one garam cannot tell are refused, saying why.
func TestReadPluginSupport_TakesOnlyAPlaceKnownToCarryRelease0150(t *testing.T) {
	g := grn.New("acme", "instance", "place-1")
	for _, tc := range []struct {
		releases  bot.DefinitionsReleases
		supported bool
		reason    string
	}{
		{releaseOf{g.String(): "0.15.0"}, true, ""},
		{releaseOf{g.String(): "0.16.1"}, true, ""},
		{releaseOf{g.String(): "1.0.0"}, true, ""},
		{releaseOf{g.String(): "0.14.9"}, false, "release 0.14.9, before 0.15.0"},
		{releaseOf{g.String(): "v0.15.0"}, false, "before 0.15.0"},
		{releaseOf{}, false, "cannot tell"},
		{nil, false, "cannot tell"},
	} {
		support, err := bot.ReadPluginSupport(t.Context(), tc.releases, g)
		require.NoError(t, err)
		assert.Equal(t, tc.supported, support.Supported, "%v", tc.releases)
		if tc.supported {
			assert.NoError(t, support.Check())
			continue
		}
		assert.Contains(t, support.Reason, tc.reason)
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
