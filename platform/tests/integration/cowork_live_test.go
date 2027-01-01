package integration_test

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/document/yjs"
	"github.com/garamsh/garam-server/platform/internal/seal"
	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
)

// spaceKeys opens the space keys under one key-encryption key, so every
// store of a test opens what another sealed.
// The words a deployment seals once every server reads them are sealed,
// beside those the tests' own rows have in plaintext.
func spaceKeys(t testing.TB) *seal.Keyring {
	t.Helper()
	return seal.NewKeyring(fileRoot(t)).SealingWords(os.Getenv("WORDS") != "off")
}

// keySpace is the space keys as a store of another domain takes them.
func keySpace(t testing.TB, p *pgxpool.Pool) *sealpg.KeySpace {
	t.Helper()
	return sealpg.NewKeySpace(p, spaceKeys(t))
}

// yjsEngine is the engine the platform runs pages' Yjs state on.
func yjsEngine(t testing.TB) document.Engine {
	t.Helper()
	e, err := yjs.New()
	require.NoError(t, err)
	return e
}

// TestCoworkLive_EditorsPushesAndABotsWholeWriteMeetInOneStateAgainstTheSchema
// holds ADR-0338 against the schema: a page written before it had Yjs
// state is seeded from its body, an editor's pushes become its body and
// one automatic version, and a bot's whole write over the version it
// read, which later pushes were taken into since, is merged and made
// one update the editor receives.
func TestCoworkLive_EditorsPushesAndABotsWholeWriteMeetInOneStateAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworklive")
	engine := yjsEngine(t)
	store := documentpg.New(w.pool, engine, spaceKeys(t))
	ada, bot := w.owner.String(), w.sender.String()

	page, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: "Plan", Kind: document.NodePage, Body: text("one\n")})
	require.NoError(t, err)

	joined, err := store.JoinLive(ctx, w.org, page.ID)
	require.NoError(t, err)
	assert.Zero(t, joined.Revision)
	ed, err := engine.Open(joined.Update)
	require.NoError(t, err)
	defer ed.Close()
	got, err := ed.Text()
	require.NoError(t, err)
	assert.Equal(t, "one\n", got, "a page without state is seeded from its body")

	first, err := ed.Edit([]document.Op{{Retain: 4}, {Insert: "two\n"}})
	require.NoError(t, err)
	pushed, err := store.PushLive(ctx, w.org, ada, page.ID, first)
	require.NoError(t, err)
	assert.Equal(t, int64(1), pushed.Revision)
	assert.Equal(t, "one\ntwo\n", pushed.Node.Body)
	assert.Equal(t, page.Version+1, pushed.Node.Version)
	readVersion := pushed.Node.Version

	second, err := ed.Edit([]document.Op{{Retain: 8}, {Insert: "three\n"}})
	require.NoError(t, err)
	pushed, err = store.PushLive(ctx, w.org, ada, page.ID, second)
	require.NoError(t, err)
	versions, err := store.Versions(ctx, w.org, page.ID, "")
	require.NoError(t, err)
	var kept []int
	for _, v := range versions {
		kept = append(kept, v.Version)
	}
	assert.NotContains(t, kept, readVersion, "the editor's next push is taken into the open version")
	assert.Contains(t, kept, pushed.Node.Version)

	changed, err := store.ChangeNode(ctx, w.org, bot, page.ID, document.NodeChange{Body: text("ONE\ntwo\n"), Version: readVersion})
	require.NoError(t, err, "a version taken over is still one a write is merged over")
	assert.Equal(t, "ONE\ntwo\nthree\n", changed.Body)

	vector, err := ed.StateVector()
	require.NoError(t, err)
	missed, err := store.LiveSince(ctx, w.org, page.ID, vector)
	require.NoError(t, err)
	assert.Equal(t, int64(3), missed.Revision, "the bot's write is one update after the two pushes")
	require.NoError(t, ed.Apply(missed.Update))
	got, err = ed.Text()
	require.NoError(t, err)
	assert.Equal(t, changed.Body, got)

	todo, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: "Chore", Kind: document.NodeFile})
	require.NoError(t, err)
	_, err = store.JoinLive(ctx, w.org, todo.ID)
	assert.ErrorIs(t, err, document.ErrNotLive)
	_, err = store.PushLive(ctx, w.org, ada, page.ID, []byte{0xff})
	assert.ErrorIs(t, err, document.ErrLiveUpdate)
}
