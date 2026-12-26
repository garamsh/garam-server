package integration_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
)

// TestCoworkRoom_PeopleBotsMeetingsAndActionItemsHoldAgainstTheSchema
// holds ADR-0293 against the schema: a room holds members and active
// bots of its organization, a member who writes joins it, its messages
// page oldest first, a room holds one live meeting whose page is the
// notes, an action item is a to-do linked from them, and the trash
// closes the room to writing.
func TestCoworkRoom_PeopleBotsMeetingsAndActionItemsHoldAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworkroom")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	ada, bob := w.owner.String(), w.sender.String()

	requested, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	bot, err := w.store.Approve(ctx, requested.GRN, requested.SoulVersion)
	require.NoError(t, err)
	reviewer := bot.GRN.String()

	meetings, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: "Meetings"})
	require.NoError(t, err)
	room, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: "Ops", Kind: document.NodeChatRoom})
	require.NoError(t, err)
	page, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: "Plain"})
	require.NoError(t, err)

	_, err = store.Room(ctx, w.org, page.ID)
	assert.ErrorIs(t, err, document.ErrNotRoom)
	_, err = store.SetRoomMembers(ctx, w.org, room.ID, []string{ada, "grn:elsewhere/iam/user/eve"})
	assert.ErrorIs(t, err, document.ErrRoomMember, "only the organization's people and bots join")
	set, err := store.SetRoomMembers(ctx, w.org, room.ID, []string{ada, reviewer})
	require.NoError(t, err)
	require.Len(t, set.Members, 2)
	assert.Equal(t, "Ada", set.Members[0].Name)
	assert.True(t, set.Members[1].Bot)
	assert.Equal(t, "Reviewer", set.Members[1].Name)
	assert.Len(t, set.Joinable, 3, "two members and the bot may join")

	amber := botlook.Look{Color: "amber", Face: "glasses"}
	told, err := w.store.SetLook(ctx, bot.GRN, amber)
	require.NoError(t, err)
	assert.Equal(t, amber, told.Look)
	drawn, err := store.Room(ctx, w.org, room.ID)
	require.NoError(t, err)
	assert.Zero(t, drawn.Members[0].Look, "a person has none")
	assert.Equal(t, amber, drawn.Members[1].Look)
	assert.Contains(t, drawn.Joinable, document.RoomMember{ID: reviewer, Name: "Reviewer", Bot: true, Look: amber})

	in, err := store.InRoom(ctx, w.org, room.ID, reviewer)
	require.NoError(t, err)
	assert.True(t, in)
	for i := range document.RoomMessagesPerPage + 1 {
		_, err := store.PostRoomMessage(ctx, w.org, room.ID, bob, "line "+strings.Repeat("x", i%3+1), true)
		require.NoError(t, err)
	}
	said, err := store.PostRoomMessage(ctx, w.org, room.ID, reviewer, "notes are on the right", false)
	require.NoError(t, err)
	latest, err := store.RoomMessages(ctx, w.org, room.ID, listfilter.Page{Size: document.RoomMessagesPerPage})
	require.NoError(t, err)
	require.Len(t, latest.Messages, document.RoomMessagesPerPage)
	assert.Equal(t, said.ID, latest.Messages[len(latest.Messages)-1].ID, "the latest page ends with the latest message")
	require.NotNil(t, latest.Next)
	next, err := listfilter.ParsePage(nil, latest.Next, document.RoomMessagesPerPage)
	require.NoError(t, err)
	older, err := store.RoomMessages(ctx, w.org, room.ID, next)
	require.NoError(t, err)
	require.Len(t, older.Messages, 2)
	assert.Nil(t, older.Next)
	seen := map[string]bool{}
	for _, m := range append(older.Messages, latest.Messages...) {
		assert.False(t, seen[m.ID], "no message is on both pages")
		seen[m.ID] = true
	}
	assert.Len(t, seen, document.RoomMessagesPerPage+2, "and none is on neither")
	_, err = store.RoomMessages(ctx, w.org, room.ID, listfilter.Page{Size: 1, After: listfilter.Cursor{Key: "nope", ID: "x"}})
	assert.ErrorIs(t, err, listfilter.ErrToken)
	joined, err := store.Room(ctx, w.org, room.ID)
	require.NoError(t, err)
	assert.Len(t, joined.Members, 3, "a member who writes joins the room")

	notes := "## Notes\n"
	parent := meetings.ID
	m, err := store.StartMeeting(ctx, w.org, ada, room.ID, document.MeetingDraft{
		Page: document.NodeDraft{Title: "Weekly sync", Body: &notes}, Parent: &parent, NoteTaker: reviewer,
	})
	require.NoError(t, err)
	trail, err := store.Trail(ctx, w.org, m.Page)
	require.NoError(t, err)
	assert.Equal(t, []document.Crumb{{ID: meetings.ID, Title: "Meetings"}, {ID: m.Page, Title: "Weekly sync"}}, trail)
	_, err = store.StartMeeting(ctx, w.org, ada, room.ID, document.MeetingDraft{Page: document.NodeDraft{Title: "Second"}})
	assert.ErrorIs(t, err, document.ErrMeetingLive, "a room holds one meeting at a time")
	live, err := store.Room(ctx, w.org, room.ID)
	require.NoError(t, err)
	require.NotNil(t, live.Live)
	assert.Equal(t, m.ID, live.Live.ID)
	assert.Equal(t, reviewer, live.Live.NoteTaker)

	todo, err := store.AddActionItem(ctx, w.org, ada, room.ID, m.ID, document.ActionItem{Todo: document.NodeDraft{Title: "Check the copy"}})
	require.NoError(t, err)
	assert.Equal(t, document.NodePage, todo.Kind)
	assert.Equal(t, meetings.ID, todo.Parent, "an action item goes under the meeting page's parent")
	notesPage, err := store.Node(ctx, w.org, m.Page)
	require.NoError(t, err)
	assert.Equal(t, "## Notes\n- [ ] [Check the copy](node:"+todo.ID+")\n", notesPage.Body)
	assert.Equal(t, 2, notesPage.Version, "the link is a version of the meeting page")

	ended, err := store.EndMeeting(ctx, w.org, room.ID, m.ID)
	require.NoError(t, err)
	assert.NotNil(t, ended.EndedAt)
	_, err = store.EndMeeting(ctx, w.org, room.ID, m.ID)
	assert.ErrorIs(t, err, document.ErrMeetingEnded)
	_, err = store.EndMeeting(ctx, w.org, room.ID, page.ID)
	assert.ErrorIs(t, err, document.ErrNoMeeting)
	after, err := store.Room(ctx, w.org, room.ID)
	require.NoError(t, err)
	assert.Nil(t, after.Live)
	require.Len(t, after.Meetings, 1)

	_, err = store.TrashNode(ctx, w.org, ada, room.ID, nil)
	require.NoError(t, err)
	_, err = store.PostRoomMessage(ctx, w.org, room.ID, ada, "late", true)
	assert.ErrorIs(t, err, document.ErrReserved, "a room in the trash is read, not written")
	kept, err := store.RoomMessages(ctx, w.org, room.ID, listfilter.Page{Size: document.RoomMessagesPerPage})
	require.NoError(t, err)
	assert.Len(t, kept.Messages, document.RoomMessagesPerPage)
	require.NoError(t, store.PurgeNode(ctx, w.org, ada, room.ID, false, nil))
	in, err = store.InRoom(ctx, w.org, room.ID, reviewer)
	require.NoError(t, err)
	assert.False(t, in, "the room's people go with it")
}
