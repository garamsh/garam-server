package bot_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam/bot/api/declaration/v1alpha1/conformance/writer"
	"github.com/garamsh/garam/lib/grn"
)

// workspaceStopOf is the spec.workspaceStop d's object names, and ""
// where it names none.
func workspaceStopOf(t *testing.T, d bot.Declaration) string {
	t.Helper()
	var parsed struct {
		Spec struct {
			WorkspaceStop string `json:"workspaceStop"`
		} `json:"spec"`
	}
	require.NoError(t, json.Unmarshal(d.Object.JSON(), &parsed))
	return parsed.Spec.WorkspaceStop
}

// TestStopWorkspace_HoldsTheBotUntilAStartAfterIt holds the word a
// person stops a bot with (PAUSE-1): it is the declaration's next
// generation, a second one writes nothing, and a start ends it, later
// than it even when both are asked in one second.
func TestStopWorkspace_HoldsTheBotUntilAStartAfterIt(t *testing.T) {
	store := &heldDeclarations{held: map[string]bot.Declaration{}}
	g := grn.New("acme", "instance", "place-1")
	_, _, err := bot.Declare(t.Context(), store, nil, g, "reviewer", []byte(aBot), bot.Reach{})
	require.NoError(t, err)
	paused := func() bool {
		t.Helper()
		answer, err := bot.WorkspacePaused(t.Context(), store, g, "reviewer")
		require.NoError(t, err)
		return answer
	}
	require.False(t, paused())

	at := time.Date(2027, 1, 1, 10, 4, 5, 600, time.FixedZone("KST", 9*3600))
	d, err := bot.StopWorkspace(t.Context(), store, stops(g), g, "reviewer", at)
	require.NoError(t, err)
	assert.Equal(t, int64(2), d.Generation)
	assert.Equal(t, "2027-01-01T01:04:05Z", workspaceStopOf(t, d))
	assert.True(t, paused())

	d, err = bot.StopWorkspace(t.Context(), store, stops(g), g, "reviewer", at.Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, int64(2), d.Generation, "a bot that is stopped stays as it is")
	assert.Equal(t, "2027-01-01T01:04:05Z", workspaceStopOf(t, d))

	d, err = bot.StartWorkspace(t.Context(), store, current(g), g, "reviewer", at)
	require.NoError(t, err)
	assert.Equal(t, int64(3), d.Generation)
	assert.Equal(t, "2027-01-01T01:04:06Z", workspaceStartOf(t, d), "later than the stop it ends")
	assert.False(t, paused())

	d, err = bot.StopWorkspace(t.Context(), store, stops(g), g, "reviewer", at)
	require.NoError(t, err)
	assert.Equal(t, "2027-01-01T01:04:06Z", workspaceStopOf(t, d), "no earlier than the start before it")
	assert.True(t, paused())

	_, err = bot.StopWorkspace(t.Context(), store, stops(g), grn.New("acme", "instance", "place-2"), "reviewer", at)
	assert.ErrorIs(t, err, bot.ErrDeclarationNotFound, "a declaration of another record is none")
}

// stops knows place to carry the release that stops a bot.
func stops(place grn.GRN) releaseOf {
	return releaseOf{place.String(): {Release: bot.StopRelease, Source: bot.ReleaseReported}}
}

// A cluster that does not know the word would leave the bot running, so
// it is asked for only where the word is read.
func TestStopWorkspace_IsWrittenOnlyWhereTheClusterStopsABot(t *testing.T) {
	g := grn.New("acme", "instance", "place-1")
	store := &heldDeclarations{held: map[string]bot.Declaration{}}
	_, _, err := bot.Declare(t.Context(), store, nil, g, "reviewer", []byte(aBot), bot.Reach{})
	require.NoError(t, err)

	_, err = bot.StopWorkspace(t.Context(), store, current(g), g, "reviewer", time.Now())
	assert.ErrorIs(t, err, bot.ErrStopNeedsClusterUpdate)
	assert.ErrorContains(t, err, "0.20.0")
	_, err = bot.StopWorkspace(t.Context(), store, releaseOf{}, g, "reviewer", time.Now())
	assert.ErrorIs(t, err, bot.ErrStopReleaseUnread)
	assert.Equal(t, int64(1), store.held["reviewer"].Generation, "nothing is written")
}

// rewriter is Declare as interface 1's writer suite drives it.
type rewriter struct{}

func (rewriter) Rewrite(ctx context.Context, held, written []byte) ([]byte, error) {
	g := grn.New("acme", "instance", "place-1")
	store := &heldDeclarations{held: map[string]bot.Declaration{}}
	var declared bot.Declaration
	for _, raw := range [][]byte{held, written} {
		// A hand that writes to garam names the namespace (DECL-7).
		var object map[string]any
		if err := json.Unmarshal(raw, &object); err != nil {
			return nil, err
		}
		object["metadata"].(map[string]any)["namespace"] = "team-a"
		named, err := json.Marshal(object)
		if err != nil {
			return nil, err
		}
		if declared, _, err = bot.Declare(ctx, store, nil, g, "reviewer", named, bot.Reach{}); err != nil {
			return nil, err
		}
	}
	return declared.Object.JSON(), nil
}

func TestDeclare_ConformsAsAWriterOfInterface1(t *testing.T) {
	writer.Run(t, rewriter{})
}
