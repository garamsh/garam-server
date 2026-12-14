package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/platform/internal/document"
	documentpg "github.com/garamsh/garam/platform/internal/document/postgres"
	"github.com/garamsh/garam/platform/internal/registration"
)

// TestCoworkStore_EachBotKeepsItsOwnMemoryAndANodeKnowsItsBacklinks
// holds ADR-0295 against the schema: a bot's memory drawer is made on
// first use, holds what the bot remembers and nothing another bot or a
// member reaches, and a node answers the nodes that link it.
func TestCoworkStore_EachBotKeepsItsOwnMemoryAndANodeKnowsItsBacklinks(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworkbots")
	store := documentpg.New(w.pool)
	keeper, other := registration.NewBotGRN(w.org, "keeper"), registration.NewBotGRN(w.org, "other")

	none, err := store.Memory(ctx, w.org, keeper, "", "")
	require.NoError(t, err)
	assert.Empty(t, none, "the drawer is made empty")
	note, err := store.Remember(ctx, w.org, keeper, document.NodeDraft{Name: "Owner", Body: text("prefers mornings")})
	require.NoError(t, err)
	assert.Equal(t, ".memory/keeper/Owner", note.Path)
	assert.Equal(t, keeper.String(), note.Author)

	found, err := store.Memory(ctx, w.org, keeper, "", "mornings")
	require.NoError(t, err)
	require.Len(t, found, 1)
	_, err = store.Node(ctx, w.org, note.ID)
	assert.ErrorIs(t, err, document.ErrUnknownNode, "a member's route does not reach it")
	members, err := store.Search(ctx, w.org, "", "mornings")
	require.NoError(t, err)
	assert.Empty(t, members, "nor does a member's search")
	_, err = store.MemoryNode(ctx, w.org, other, note.ID)
	assert.ErrorIs(t, err, document.ErrUnknownNode, "nor another bot")
	_, err = store.ChangeMemory(ctx, w.org, other, note.ID, document.NodeChange{Body: text("x")})
	assert.ErrorIs(t, err, document.ErrUnknownNode)

	changed, err := store.ChangeMemory(ctx, w.org, keeper, note.ID, document.NodeChange{Body: text("prefers evenings")})
	require.NoError(t, err)
	assert.Equal(t, 2, changed.Version)
	require.NoError(t, store.Forget(ctx, w.org, keeper, note.ID))
	_, err = store.MemoryNode(ctx, w.org, keeper, note.ID)
	assert.ErrorIs(t, err, document.ErrUnknownNode)

	plan, err := store.CreateNode(ctx, w.org, w.owner.String(), document.NodeDraft{Name: "Plan", Type: document.NodePage})
	require.NoError(t, err)
	_, err = store.CreateNode(ctx, w.org, w.owner.String(), document.NodeDraft{
		Name: "Notes", Type: document.NodePage, Body: text("see [Plan](node:" + plan.ID + ")"),
	})
	require.NoError(t, err)
	_, err = store.Remember(ctx, w.org, keeper, document.NodeDraft{Name: "Mine", Body: text("[Plan](node:" + plan.ID + ")")})
	require.NoError(t, err)
	links, err := store.Backlinks(ctx, w.org, plan.ID)
	require.NoError(t, err)
	require.Len(t, links, 1, "a memory's link is not shown")
	assert.Equal(t, "Notes", links[0].Name)
}

// TestCoworkStore_AMeetingPlansAWakeForWhomItNamesWhenItStarts holds
// the meeting wakes of ADR-0295: a meeting that starts later plans one
// wake for each person it names, a change replans them, and a wake is
// taken once, when it is due.
func TestCoworkStore_AMeetingPlansAWakeForWhomItNamesWhenItStarts(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworkwake")
	store := documentpg.New(w.pool)
	bot := registration.NewBotGRN(w.org, "keeper").String()

	_, err := store.CreateNode(ctx, w.org, w.owner.String(), document.NodeDraft{
		Name: "Meetings", Type: document.NodeDrawer, Drawer: &document.Drawer{
			DefaultType: document.NodeSchedule,
			Fields:      []document.Field{{Name: "Start", Kind: document.FieldText}, {Name: "Who", Kind: document.FieldPerson}},
		},
	})
	require.NoError(t, err)
	later := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	meeting, err := store.CreateNode(ctx, w.org, w.owner.String(), document.NodeDraft{
		Parent: "Meetings", Name: "Standup", Properties: document.Properties{"Start": later, "Who": bot},
	})
	require.NoError(t, err)
	due, err := store.TakeWakes(ctx, 10)
	require.NoError(t, err)
	assert.Empty(t, due, "a wake waits for its meeting")

	soon := time.Now().Add(time.Second).UTC().Truncate(time.Second).Add(time.Second)
	_, err = store.ChangeNode(ctx, w.org, w.owner.String(), meeting.ID, document.NodeChange{
		Properties: document.Properties{"Start": soon.Format(time.RFC3339), "Who": bot},
	})
	require.NoError(t, err)
	time.Sleep(time.Until(soon) + 100*time.Millisecond)
	due, err = store.TakeWakes(ctx, 10)
	require.NoError(t, err)
	require.Len(t, due, 1, "the change replanned the one wake")
	assert.Equal(t, meeting.ID, due[0].Node)
	assert.Equal(t, bot, due[0].Who)
	assert.True(t, due[0].At.Equal(soon))
	assert.Equal(t, w.org.String(), due[0].Org.String())
	again, err := store.TakeWakes(ctx, 10)
	require.NoError(t, err)
	assert.Empty(t, again, "a wake is taken once")
}
