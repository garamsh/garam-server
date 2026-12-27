package bot_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam/lib/grn"
)

// heldDeclarations keeps the live declarations of records in memory, by
// identifier, for the writes Declare and StartWorkspace make.
type heldDeclarations struct {
	bot.DeclarationStore
	mu   sync.Mutex
	held map[string]bot.Declaration
}

func (s *heldDeclarations) Declare(_ context.Context, g grn.GRN, id string, object bot.DeclaredObject,
	admits ...func(json.RawMessage) error) (bot.Declaration, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, exists := s.held[id]
	var held json.RawMessage
	if exists {
		held = d.Object.JSON()
	}
	for _, admit := range admits {
		if err := admit(held); err != nil {
			return bot.Declaration{}, false, err
		}
	}
	d.ID, d.Instance, d.Object = id, g, object
	d.Generation++
	s.held[id] = d
	return d, !exists, nil
}

func (s *heldDeclarations) GetDeclaration(_ context.Context, g grn.GRN, id string) (bot.Declaration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.held[id]
	if !ok || d.Instance != g {
		return bot.Declaration{}, bot.ErrDeclarationNotFound
	}
	return d, nil
}

// workspaceStartOf is the spec.workspaceStart d's object names, and ""
// where it names none.
func workspaceStartOf(t *testing.T, d bot.Declaration) string {
	t.Helper()
	var parsed struct {
		Spec struct {
			WorkspaceStart string `json:"workspaceStart"`
		} `json:"spec"`
	}
	require.NoError(t, json.Unmarshal(d.Object.JSON(), &parsed))
	return parsed.Spec.WorkspaceStart
}

// TestStartWorkspace_WritesTheWordAsTheNextGeneration holds that a
// start writes its time, in whole seconds, as the Bot's
// spec.workspaceStart at the declaration's next generation (START-1).
func TestStartWorkspace_WritesTheWordAsTheNextGeneration(t *testing.T) {
	store := &heldDeclarations{held: map[string]bot.Declaration{}}
	g := grn.New("acme", "instance", "place-1")
	_, _, err := bot.Declare(t.Context(), store, nil, g, "reviewer", []byte(aBot), bot.Reach{})
	require.NoError(t, err)

	at := time.Date(2026, 12, 15, 10, 4, 5, 600, time.FixedZone("KST", 9*3600))
	d, err := bot.StartWorkspace(t.Context(), store, current(g), g, "reviewer", at)
	require.NoError(t, err)

	assert.Equal(t, int64(2), d.Generation)
	assert.Equal(t, "2026-12-15T01:04:05Z", workspaceStartOf(t, d))
	_, err = bot.StartWorkspace(t.Context(), store, current(g), grn.New("acme", "instance", "place-2"), "reviewer", at)
	assert.ErrorIs(t, err, bot.ErrDeclarationNotFound, "a declaration of another record is none")
}

// TestDeclare_KeepsTheWorkspaceStartAWriteDoesNotName holds that a
// write of a Bot that names no spec.workspaceStart keeps the one held,
// and that one that names it replaces it (START-1).
func TestDeclare_KeepsTheWorkspaceStartAWriteDoesNotName(t *testing.T) {
	store := &heldDeclarations{held: map[string]bot.Declaration{}}
	g := grn.New("acme", "instance", "place-1")
	_, _, err := bot.Declare(t.Context(), store, nil, g, "reviewer", []byte(aBot), bot.Reach{})
	require.NoError(t, err)
	_, err = bot.StartWorkspace(t.Context(), store, current(g), g, "reviewer", time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC))
	require.NoError(t, err)

	d, _, err := bot.Declare(t.Context(), store, nil, g, "reviewer", []byte(aBot), bot.Reach{})
	require.NoError(t, err)
	assert.Equal(t, "2026-12-15T01:00:00Z", workspaceStartOf(t, d), "a write that does not name it keeps it")

	named := []byte(`{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot","metadata":{"namespace":"team-a","name":"reviewer"},` +
		`"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"},"workspaceStart":"2026-12-15T02:00:00Z"}}`)
	d, _, err = bot.Declare(t.Context(), store, nil, g, "reviewer", named, bot.Reach{})
	require.NoError(t, err)
	assert.Equal(t, "2026-12-15T02:00:00Z", workspaceStartOf(t, d), "a write that names it replaces it")

	d, _, err = bot.Declare(t.Context(), store, nil, g, "other", []byte(aBot), bot.Reach{})
	require.NoError(t, err)
	assert.Empty(t, workspaceStartOf(t, d), "a new declaration keeps none")
}

func TestStartsWorkspace_OnlyForAStopByThePlace(t *testing.T) {
	assert.True(t, bot.StartsWorkspace(bot.ReasonEgressLimit))
	assert.True(t, bot.StartsWorkspace(bot.ReasonDiskFull))
	assert.False(t, bot.StartsWorkspace("Available"))
	assert.False(t, bot.StartsWorkspace(bot.ReasonQueued))
}
