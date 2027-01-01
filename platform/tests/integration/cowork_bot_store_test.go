package integration_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// TestCoworkStore_EachBotKeepsItsOwnMemoryAndAPageKnowsItsBacklinks
// holds ADR-0295 against the schema: a bot's home page is made on first
// use, holds what the bot remembers and nothing another bot or a member
// reaches, and a page answers the pages that link it.
func TestCoworkStore_EachBotKeepsItsOwnMemoryAndAPageKnowsItsBacklinks(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworkbots")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	keeper, other := registration.NewBotGRN(w.org, "keeper"), registration.NewBotGRN(w.org, "other")

	none, err := store.Memory(ctx, w.org, keeper, "")
	require.NoError(t, err)
	assert.Empty(t, none, "the home page is made empty")
	home, err := store.Home(ctx, w.org, keeper)
	require.NoError(t, err)
	again, err := store.Home(ctx, w.org, keeper)
	require.NoError(t, err)
	assert.Equal(t, home, again, "a bot has one home page")
	note, err := store.Remember(ctx, w.org, keeper, document.NodeDraft{Title: "Owner", Body: text("prefers mornings")})
	require.NoError(t, err)
	assert.Equal(t, home, note.Parent, "a memory with no parent is under the home page")
	assert.Equal(t, keeper.String(), note.Author)

	listed, err := store.Memory(ctx, w.org, keeper, "")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	found, err := store.SearchMemory(ctx, w.org, keeper, "mornings")
	require.NoError(t, err)
	require.Len(t, found, 1)
	_, err = store.Node(ctx, w.org, note.ID)
	assert.ErrorIs(t, err, document.ErrUnknownNode, "a member's route does not reach it")
	scanned, err := store.Scan(ctx, w.org, document.Cursor{}, document.ScanBatch)
	require.NoError(t, err)
	assert.Empty(t, scanned, "nor does a member's search")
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

	plan, err := store.CreateNode(ctx, w.org, w.owner.String(), document.NodeDraft{Title: "Plan"})
	require.NoError(t, err)
	_, err = store.CreateNode(ctx, w.org, w.owner.String(), document.NodeDraft{
		Title: "Notes", Body: text("see [Plan](node:" + plan.ID + ")"),
	})
	require.NoError(t, err)
	_, err = store.Remember(ctx, w.org, keeper, document.NodeDraft{Title: "Mine", Body: text("[Plan](node:" + plan.ID + ")")})
	require.NoError(t, err)
	pages, err := store.Scan(ctx, w.org, document.Cursor{}, document.ScanBatch)
	require.NoError(t, err)
	var links []document.Node
	for _, n := range pages {
		if n.ID != plan.ID && n.LinksTo(plan.ID) {
			links = append(links, n)
		}
	}
	require.Len(t, links, 1, "a memory's link is not shown")
	assert.Equal(t, "Notes", links[0].Title)
}

// TestCoworkStore_AMeetingPlansAWakeForWhomItNamesWhenItStarts holds
// the meeting wakes of ADR-0295: a meeting that starts later plans one
// wake for each person it names, a change replans them, and a wake is
// taken once, when it is due.
func TestCoworkStore_AMeetingPlansAWakeForWhomItNamesWhenItStarts(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworkwake")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	bot := registration.NewBotGRN(w.org, "keeper").String()

	meetings, err := store.CreateNode(ctx, w.org, w.owner.String(), document.NodeDraft{Title: "Meetings"})
	require.NoError(t, err)
	later := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	meeting, err := store.CreateNode(ctx, w.org, w.owner.String(), document.NodeDraft{
		Parent: meetings.ID, Title: "Standup",
		Properties: document.Properties{"when": whenOf(t, later), "attendees": attendeesOf(t, bot)},
	})
	require.NoError(t, err)
	due, err := store.TakeWakes(ctx, 10, everyWake)
	require.NoError(t, err)
	assert.Empty(t, due, "a wake waits for its meeting")

	soon := time.Now().Add(time.Second).UTC().Truncate(time.Second).Add(time.Second)
	_, err = store.SetProperties(ctx, w.org, w.owner.String(), meeting.ID, 0, map[string]json.RawMessage{
		"when": whenOf(t, soon), "attendees": attendeesOf(t, bot),
	})
	require.NoError(t, err)
	time.Sleep(time.Until(soon) + 100*time.Millisecond)
	due, err = store.TakeWakes(ctx, 10, everyWake)
	require.NoError(t, err)
	require.Len(t, due, 1, "the change replanned the one wake")
	assert.Equal(t, meeting.ID, due[0].Node)
	assert.Equal(t, bot, due[0].Who)
	assert.True(t, due[0].At.Equal(soon))
	assert.Equal(t, w.org.String(), due[0].Org.String())
	again, err := store.TakeWakes(ctx, 10, everyWake)
	require.NoError(t, err)
	assert.Empty(t, again, "a wake is taken once")
}

func whenOf(t *testing.T, at time.Time) json.RawMessage {
	t.Helper()
	return value(t, cowork.DateValue(cowork.Date{Start: at}))
}

func attendeesOf(t *testing.T, who ...string) json.RawMessage {
	t.Helper()
	return value(t, cowork.People(who...))
}

// everyWake takes the wakes of every organization.
func everyWake(context.Context, grn.GRN) error { return nil }
