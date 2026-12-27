package bot_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam/lib/grn"
)

// current knows place to carry the release the declarations are of.
func current(place grn.GRN) releaseOf {
	return releaseOf{place.String(): {Release: bot.DeclarationsRelease, Source: bot.ReleaseReported}}
}

// The writes beside a declaration's own are held to the same release
// (ADR-0431 decision 2): a start, a restart and the plugins.
func TestWritesBesideADeclaration_AreHeldToTheDeclarationsRelease(t *testing.T) {
	g := grn.New("acme", "instance", "place-1")
	store := &heldDeclarations{held: map[string]bot.Declaration{}}
	_, _, err := bot.Declare(t.Context(), store, nil, g, "reviewer", []byte(aBot), bot.Reach{})
	require.NoError(t, err)
	writes := map[string]func(bot.DefinitionsReleases) error{
		"start": func(r bot.DefinitionsReleases) error {
			_, err := bot.StartWorkspace(t.Context(), store, r, g, "reviewer", time.Now())
			return err
		},
		"restart": func(r bot.DefinitionsReleases) error {
			_, err := bot.RestartWorkspaces(t.Context(), store, r, g, "reviewer", time.Now())
			return err
		},
		"plugins": func(r bot.DefinitionsReleases) error {
			_, err := bot.SetPlugins(t.Context(), store, r, nil, g, "reviewer", nil)
			return err
		},
	}
	earlier := releaseOf{g.String(): {Release: "0.17.0", Source: bot.ReleaseReported}}

	for name, write := range writes {
		held := store.held["reviewer"].Generation
		assert.ErrorIs(t, write(earlier), bot.ErrClusterUpdateNeeded, name)
		assert.ErrorIs(t, write(releaseOf{}), bot.ErrClusterReleaseUnread, "%s, no release", name)
		assert.Equal(t, held, store.held["reviewer"].Generation, "%s writes nothing", name)
		assert.NoError(t, write(current(g)), name)
	}
}
