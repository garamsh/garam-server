package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam/lib/grn"
)

// groupPost keeps a message to a group the way one was kept before
// ADR-0321 refused any, since what a group was told stays to read.
func groupPost(t *testing.T, w registrationWorld, sender, group, body string) {
	t.Helper()
	_, err := w.pool.Exec(context.Background(), `INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, to_group, body) VALUES ($1, $2, $3, true, $4)`,
		w.org.String(), sender, group, body)
	require.NoError(t, err)
}

// TestChatStore_ConversationsAndUnreadHoldAgainstTheSchema holds
// ADR-0274 against the schema: a direct chat is the two participants'
// alone, a group's is its members', unread counts what others said after
// the reader's mark, and one organization's participants, groups and
// messages are none of another's. A post is between a person and a bot
// (ADR-0321).
func TestChatStore_ConversationsAndUnreadHoldAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatflow")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	ada, bob := w.owner.String(), w.sender.String()
	helper := grnOf("bot", "helper").String()
	stranger := grnOf("user", "stranger").String()
	group := grnOf("group", "release").String()
	bot := grnOf("bot", "reviewer").String()
	other := grnOf("org", "someone-else")

	_, err := w.pool.Exec(ctx, `INSERT INTO groups (grn, org_grn, name, created_at, updated_at) VALUES ($1, $2, 'release', now(), now())`, group, w.org.String())
	require.NoError(t, err)
	_, err = w.pool.Exec(ctx, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, group, ada)
	require.NoError(t, err)
	_, err = w.pool.Exec(ctx, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version) VALUES ($1, $2, $3, 'Reviewer', 'active', 'on_this_pc', 'Reads.', 1)`, bot, w.org.String(), ada)
	require.NoError(t, err)

	for who, want := range map[string]bool{ada: true, bob: true, bot: true, stranger: false, group: false} {
		ok, err := store.Participant(ctx, w.org, who)
		require.NoError(t, err)
		assert.Equal(t, want, ok, who)
	}
	ok, err := store.Participant(ctx, other, ada)
	require.NoError(t, err)
	assert.False(t, ok, "another organization holds none of this one's participants")
	ok, err = store.InGroup(ctx, w.org, group, ada)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = store.InGroup(ctx, w.org, group, bob)
	require.NoError(t, err)
	assert.False(t, ok, "not a member of the group")
	ok, err = store.InGroup(ctx, other, group, ada)
	require.NoError(t, err)
	assert.False(t, ok, "another organization holds none of this one's groups")

	first, err := store.Post(ctx, w.org, helper, false, chat.Draft{To: ada, Body: "ship it"})
	require.NoError(t, err)
	now, err := store.Post(ctx, w.org, helper, false, chat.Draft{To: ada, Body: "now"})
	require.NoError(t, err)
	reply, err := store.Post(ctx, w.org, ada, false, chat.Draft{To: helper, Body: "yes", RepliedTo: first.ID})
	require.NoError(t, err)
	assert.Equal(t, first.ID, reply.RepliedTo)
	groupPost(t, w, ada, group, "at five")
	_, err = store.Post(ctx, w.org, ada, false, chat.Draft{To: bot, Body: "review it"})
	require.NoError(t, err)

	_, err = store.Post(ctx, w.org, ada, true, chat.Draft{To: group, Body: "x"})
	assert.ErrorIs(t, err, chat.ErrEnds, "no post goes to a group")
	_, err = store.Post(ctx, w.org, ada, false, chat.Draft{To: bob, Body: "x"})
	assert.ErrorIs(t, err, chat.ErrEnds, "members reach each other by member mail")
	_, err = store.Post(ctx, w.org, helper, false, chat.Draft{To: bot, Body: "x"})
	assert.ErrorIs(t, err, chat.ErrEnds, "bots reach each other by messages")
	_, err = store.Post(ctx, w.org, ada, false, chat.Draft{To: bot, Body: "x", RepliedTo: "not-an-id"})
	assert.ErrorIs(t, err, chat.ErrRepliedTo)
	_, err = store.Post(ctx, other, ada, false, chat.Draft{To: bot, Body: "x", RepliedTo: first.ID})
	assert.Error(t, err, "another organization's post is none of this one's, and the organization must exist")

	page, err := store.Messages(ctx, w.org, ada, helper, false, firstChatPage)
	require.NoError(t, err)
	msgs := page.Messages
	require.Len(t, msgs, 3)
	assert.Equal(t, []string{"ship it", "now", "yes"}, []string{msgs[0].Body, msgs[1].Body, msgs[2].Body})
	page, err = store.Messages(ctx, w.org, helper, ada, false, firstChatPage)
	require.NoError(t, err)
	assert.Len(t, page.Messages, 3, "the same conversation from the other side")
	page, err = store.Messages(ctx, w.org, helper, bot, false, firstChatPage)
	require.NoError(t, err)
	assert.Empty(t, page.Messages, "another bot's chat is none of the helper's")
	page, err = store.Messages(ctx, other, ada, helper, false, firstChatPage)
	require.NoError(t, err)
	assert.Empty(t, page.Messages, "another organization reads none")

	lp, err := store.Conversations(ctx, w.org, ada, firstChatPage)
	require.NoError(t, err)
	list := lp.Conversations
	assert.Equal(t, 2, lp.Unread)
	require.Len(t, list, 3, "the helper, the bot and the group")
	assert.Equal(t, bot, list[0].With, "the latest first")
	byWith := map[string]chat.Conversation{}
	for _, c := range list {
		byWith[c.With] = c
	}
	assert.Equal(t, 2, byWith[helper].Unread, "the helper's two messages, not ada's own reply")
	assert.Equal(t, "yes", byWith[helper].Last.Body)
	assert.Equal(t, 0, byWith[group].Unread, "ada wrote the only group message")
	assert.True(t, byWith[group].IsGroup)

	bp, err := store.Conversations(ctx, w.org, helper, firstChatPage)
	require.NoError(t, err)
	bobs := bp.Conversations
	require.Len(t, bobs, 1, "the helper is in no group and wrote to nobody else")
	assert.Equal(t, 1, bobs[0].Unread)
	theirs, err := store.Conversations(ctx, other, ada, firstChatPage)
	require.NoError(t, err)
	assert.Empty(t, theirs.Conversations)

	require.NoError(t, store.Read(ctx, w.org, ada, helper, false, now.ID))
	lp, err = store.Conversations(ctx, w.org, ada, firstChatPage)
	require.NoError(t, err)
	for _, c := range lp.Conversations {
		assert.Zero(t, c.Unread, c.With)
	}
	again, err := store.Post(ctx, w.org, helper, false, chat.Draft{To: ada, Body: "again"})
	require.NoError(t, err)
	lp, err = store.Conversations(ctx, w.org, ada, firstChatPage)
	require.NoError(t, err)
	assert.Equal(t, 1, map[string]chat.Conversation{lp.Conversations[0].With: lp.Conversations[0]}[helper].Unread, "only what came after the mark")
	require.NoError(t, store.Read(ctx, w.org, ada, helper, false, again.ID))
	require.NoError(t, store.Read(ctx, w.org, ada, helper, false, now.ID), "reading an earlier message moves nothing back")
	lp, err = store.Conversations(ctx, w.org, ada, firstChatPage)
	require.NoError(t, err)
	assert.Zero(t, lp.Unread)

	// An empty group is listed for its members with no last message.
	_, err = w.pool.Exec(ctx, `INSERT INTO groups (grn, org_grn, name, created_at, updated_at) VALUES ($1, $2, 'ops', now(), now())`, grnOf("group", "ops").String(), w.org.String())
	require.NoError(t, err)
	_, err = w.pool.Exec(ctx, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, grnOf("group", "ops").String(), helper)
	require.NoError(t, err)
	bp, err = store.Conversations(ctx, w.org, helper, firstChatPage)
	require.NoError(t, err)
	bobs = bp.Conversations
	require.Len(t, bobs, 2)
	assert.Nil(t, bobs[1].Last)
	assert.Equal(t, grnOf("group", "ops").String(), bobs[1].With)
}

// TestChatStore_PartiesAreNamedAsTheOrganizationNamesThem holds that
// whom a conversation is with is named, with their teams, by the
// organization asked and no other.
func TestChatStore_PartiesAreNamedAsTheOrganizationNamesThem(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatparties")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	bot, group, stranger := grnOf("bot", "reviewer").String(), grnOf("group", "release").String(), grnOf("user", "stranger").String()

	_, err := w.pool.Exec(ctx, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version) VALUES ($1, $2, $3, 'Reviewer', 'active', 'on_this_pc', 'Reads.', 1)`, bot, w.org.String(), w.owner.String())
	require.NoError(t, err)
	_, err = w.pool.Exec(ctx, `INSERT INTO groups (grn, org_grn, name, created_at, updated_at) VALUES ($1, $2, 'release', now(), now()), ($3, $2, 'alpha', now(), now())`, group, w.org.String(), grnOf("group", "alpha").String())
	require.NoError(t, err)
	_, err = w.pool.Exec(ctx, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $3), ($2, $3)`, group, grnOf("group", "alpha").String(), bot)
	require.NoError(t, err)

	with := []string{bot, group, stranger}
	got, err := store.Parties(ctx, w.org, with)
	require.NoError(t, err)
	assert.Equal(t, chat.Party{Name: "Reviewer", Teams: []chat.Team{{GRN: grnOf("group", "alpha").String(), Name: "alpha"}, {GRN: group, Name: "release"}}}, got[bot], "teams by name")
	assert.Equal(t, chat.Party{Name: "release"}, got[group], "a group has no teams")
	assert.Empty(t, got[stranger].Name)

	elsewhere, err := store.Parties(ctx, grnOf("org", "someone-else"), with)
	require.NoError(t, err)
	for _, party := range elsewhere {
		assert.Equal(t, chat.Party{}, party)
	}
}

// TestChatStore_AConversationOutlivesTheParticipantWhoLeft holds that a
// bot or member who is no longer a participant leaves the conversation
// readable to the other, which is how the store tells the API to read
// but not to write.
func TestChatStore_AConversationOutlivesTheParticipantWhoLeft(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatleft")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	ada := w.owner.String()
	bot := grnOf("bot", "gone").String()
	_, err := w.pool.Exec(ctx, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version) VALUES ($1, $2, $3, 'Gone', 'active', 'on_this_pc', 'Reads.', 1)`, bot, w.org.String(), ada)
	require.NoError(t, err)
	said, err := store.Post(ctx, w.org, ada, false, chat.Draft{To: bot, Body: "run it"})
	require.NoError(t, err)

	_, err = w.pool.Exec(ctx, `DELETE FROM registered_bots WHERE grn = $1`, bot)
	require.NoError(t, err)

	ok, err := store.Participant(ctx, w.org, bot)
	require.NoError(t, err)
	assert.False(t, ok, "the bot is gone")
	had, err := store.HasDirectChat(ctx, w.org, ada, bot)
	require.NoError(t, err)
	assert.True(t, had, "but what they said to each other is still there")
	had, err = store.HasDirectChat(ctx, w.org, w.sender.String(), bot)
	require.NoError(t, err)
	assert.False(t, had, "and is no one else's")
	page, err := store.Messages(ctx, w.org, ada, bot, false, firstChatPage)
	require.NoError(t, err)
	require.Len(t, page.Messages, 1)
	require.NoError(t, store.Read(ctx, w.org, ada, bot, false, said.ID))
	lp, err := store.Conversations(ctx, w.org, ada, firstChatPage)
	require.NoError(t, err)
	require.Len(t, lp.Conversations, 1)
	assert.Equal(t, bot, lp.Conversations[0].With, "the chat is still listed")
}

// TestChatStore_AGroupsUnreadStartsWhenTheMemberJoined holds that what a
// group said before a member joined is readable but is not unread.
func TestChatStore_AGroupsUnreadStartsWhenTheMemberJoined(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatjoin")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	ada, bob := w.owner.String(), w.sender.String()
	group := grnOf("group", "late").String()
	_, err := w.pool.Exec(ctx, `INSERT INTO groups (grn, org_grn, name, created_at, updated_at) VALUES ($1, $2, 'late', now(), now())`, group, w.org.String())
	require.NoError(t, err)
	_, err = w.pool.Exec(ctx, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, group, ada)
	require.NoError(t, err)
	groupPost(t, w, ada, group, "before bob")

	time.Sleep(20 * time.Millisecond)
	_, err = w.pool.Exec(ctx, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, group, bob)
	require.NoError(t, err)
	time.Sleep(20 * time.Millisecond)

	lp, err := store.Conversations(ctx, w.org, bob, firstChatPage)
	require.NoError(t, err)
	require.Len(t, lp.Conversations, 1)
	assert.Zero(t, lp.Conversations[0].Unread, "the history is not news to a new member")
	assert.Zero(t, lp.Unread)
	assert.Equal(t, "before bob", lp.Conversations[0].Last.Body, "though it is there to read")
	page, err := store.Messages(ctx, w.org, bob, group, true, firstChatPage)
	require.NoError(t, err)
	assert.Len(t, page.Messages, 1)

	groupPost(t, w, ada, group, "after bob")
	lp, err = store.Conversations(ctx, w.org, bob, firstChatPage)
	require.NoError(t, err)
	assert.Equal(t, 1, lp.Conversations[0].Unread, "what is said after the join is")
	assert.Equal(t, 1, lp.Unread)
}

// TestChatStore_PagesFollowTheirCursorsWithoutGapOrRepeat holds that
// both lists are read a page at a time and that the pages together are
// everything once.
func TestChatStore_PagesFollowTheirCursorsWithoutGapOrRepeat(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatpage")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	ada, bob := w.owner.String(), grnOf("bot", "bob").String()
	total := chat.PageSize*2 + 7
	for i := 0; i < total; i++ {
		_, err := store.Post(ctx, w.org, bob, false, chat.Draft{To: ada, Body: fmt.Sprintf("m%03d", i)})
		require.NoError(t, err)
	}

	var bodies []string
	at, pages := firstChatPage, 0
	for {
		page, err := store.Messages(ctx, w.org, ada, bob, false, at)
		require.NoError(t, err)
		pages++
		var these []string
		for _, m := range page.Messages {
			these = append(these, m.Body)
		}
		bodies = append(these, bodies...)
		if page.Next == nil {
			break
		}
		assert.Len(t, page.Messages, chat.PageSize, "a page with an older one behind it is full")
		at = chatPageAt(t, page.Next)
	}
	assert.Equal(t, 3, pages)
	require.Len(t, bodies, total)
	for i, b := range bodies {
		require.Equal(t, fmt.Sprintf("m%03d", i), b, "oldest first, none twice, none missing")
	}
	_, err := store.Messages(ctx, w.org, ada, bob, false, listfilter.Page{Size: chat.PageSize, After: listfilter.Cursor{Key: "zero", ID: "x"}})
	assert.ErrorIs(t, err, listfilter.ErrToken)

	// More conversations than a page: each peer says one thing to ada.
	for i := 0; i < chat.PageSize+5; i++ {
		_, err := store.Post(ctx, w.org, grnOf("bot", fmt.Sprintf("peer%03d", i)).String(), false, chat.Draft{To: ada, Body: "hi"})
		require.NoError(t, err)
	}
	seen := map[string]bool{}
	at = firstChatPage
	var order []string
	for {
		lp, err := store.Conversations(ctx, w.org, ada, at)
		require.NoError(t, err)
		assert.Equal(t, total+chat.PageSize+5, lp.Unread, "unread counts every page")
		for _, c := range lp.Conversations {
			require.False(t, seen[c.With], "%s is on two pages", c.With)
			seen[c.With] = true
			order = append(order, c.With)
		}
		if lp.Next == nil {
			break
		}
		assert.Len(t, lp.Conversations, chat.PageSize)
		at = chatPageAt(t, lp.Next)
	}
	assert.Len(t, seen, chat.PageSize+6, "the peers and bob")
	assert.Equal(t, bob, order[len(order)-1], "bob wrote first, so its chat is the last")
	_, err = store.Conversations(ctx, w.org, ada, listfilter.Page{Size: chat.PageSize, After: listfilter.Cursor{Key: "nonsense", ID: bob}})
	assert.ErrorIs(t, err, listfilter.ErrToken)
}

// TestChatStore_APlaceWithoutWhomItIsWithFollowsTheSameOrder holds the
// place a list of every organization sends, which leaves out whom a
// conversation that was written in is with and keeps it for one that was
// not: those share a place, and one of them may be the last of a page.
func TestChatStore_APlaceWithoutWhomItIsWithFollowsTheSameOrder(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatplace")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	ada := w.owner.String()
	for _, name := range []string{"quiet-a", "quiet-b"} {
		group := grnOf("group", name).String()
		_, err := w.pool.Exec(ctx, `INSERT INTO groups (grn, org_grn, name, created_at, updated_at) VALUES ($1, $2, $3, now(), now())`, group, w.org.String(), name)
		require.NoError(t, err)
		_, err = w.pool.Exec(ctx, `INSERT INTO group_members (group_grn, member_grn, joined_at) VALUES ($1, $2, now())`, group, ada)
		require.NoError(t, err)
	}
	for i := range 3 {
		_, err := store.Post(ctx, w.org, grnOf("bot", fmt.Sprintf("peer%d", i)).String(), false, chat.Draft{To: ada, Body: "hi"})
		require.NoError(t, err)
	}

	// A page of each size ends at each of the five in turn.
	for size := 1; size <= 5; size++ {
		var seen []string
		at := listfilter.Page{Size: size}
		for {
			page, err := store.Conversations(ctx, w.org, ada, at)
			require.NoError(t, err)
			for _, c := range page.Conversations {
				require.NotContains(t, seen, c.With, "size %d", size)
				seen = append(seen, c.With)
			}
			if page.Next == nil {
				break
			}
			at.After = page.Conversations[len(page.Conversations)-1].Place
			if at.After.Key != "0" {
				at.After.ID = ""
			}
		}
		assert.Len(t, seen, 5, "size %d", size)
	}
}

// firstChatPage is the first page of either chat list at its bound.
var firstChatPage = listfilter.Page{Size: chat.PageSize}

// chatPageAt is the page a chat list's token names.
func chatPageAt(t *testing.T, token *string) listfilter.Page {
	t.Helper()
	p, err := listfilter.ParsePage(nil, token, chat.PageSize)
	require.NoError(t, err)
	return p
}

// TestChatStore_AReadMarkStopsAtTheMessageGiven holds that a mark covers
// what the reader was shown and not what arrived since, never moves
// back, and takes only a message of the conversation.
func TestChatStore_AReadMarkStopsAtTheMessageGiven(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatmark")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	ada, bob := w.owner.String(), grnOf("bot", "bob").String()
	one, err := store.Post(ctx, w.org, bob, false, chat.Draft{To: ada, Body: "one"})
	require.NoError(t, err)
	two, err := store.Post(ctx, w.org, bob, false, chat.Draft{To: ada, Body: "two"})
	require.NoError(t, err)
	elsewhere, err := store.Post(ctx, w.org, ada, false, chat.Draft{To: grnOf("bot", "third").String(), Body: "else"})
	require.NoError(t, err)

	unread := func() int {
		lp, err := store.Conversations(ctx, w.org, ada, firstChatPage)
		require.NoError(t, err)
		return lp.Unread
	}
	require.NoError(t, store.Read(ctx, w.org, ada, bob, false, one.ID))
	assert.Equal(t, 1, unread(), "the second was not shown")
	require.NoError(t, store.Read(ctx, w.org, ada, bob, false, two.ID))
	assert.Zero(t, unread())
	require.NoError(t, store.Read(ctx, w.org, ada, bob, false, one.ID))
	assert.Zero(t, unread(), "an earlier message moves the mark nowhere")

	assert.ErrorIs(t, store.Read(ctx, w.org, ada, bob, false, elsewhere.ID), chat.ErrReadUpTo, "a message of another conversation")
	assert.ErrorIs(t, store.Read(ctx, w.org, bob, ada, false, elsewhere.ID), chat.ErrReadUpTo, "even to one who could see it in theirs")
	assert.ErrorIs(t, store.Read(ctx, w.org, ada, bob, false, "no-id"), chat.ErrReadUpTo)
	assert.ErrorIs(t, store.Read(ctx, w.org, ada, bob, false, "00000000-0000-0000-0000-000000000000"), chat.ErrReadUpTo)
}

// TestChatStore_ASendMadeAgainUnderItsRequestIDIsKeptOnce holds the
// request id against the schema and the sealed body: it names one
// message of one sender to one recipient, for as long as that message
// is kept.
func TestChatStore_ASendMadeAgainUnderItsRequestIDIsKeptOnce(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatrequest")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	ada, bob := w.owner.String(), w.sender.String()
	ops, qa := grnOf("bot", "ops").String(), grnOf("bot", "qa").String()

	post := func(from string, d chat.Draft) (chat.Message, error) { return store.Post(ctx, w.org, from, false, d) }
	draft := chat.Draft{To: ops, Body: "hello", RequestID: "one"}
	first, err := post(ada, draft)
	require.NoError(t, err)
	again, err := post(ada, draft)
	require.NoError(t, err)
	assert.Equal(t, first.ID, again.ID)
	assert.True(t, first.SentAt.Equal(again.SentAt))

	_, err = post(ada, chat.Draft{To: ops, Body: "other words", RequestID: "one"})
	assert.ErrorIs(t, err, chat.ErrRequestReused, "another body")
	_, err = post(ada, chat.Draft{To: ops, Body: "hello", RepliedTo: first.ID, RequestID: "one"})
	assert.ErrorIs(t, err, chat.ErrRequestReused, "another message answered")

	answer, err := post(ada, chat.Draft{To: ops, Body: "and", RepliedTo: first.ID, RequestID: "two"})
	require.NoError(t, err)
	repeated, err := post(ada, chat.Draft{To: ops, Body: "and", RepliedTo: first.ID, RequestID: "two"})
	require.NoError(t, err)
	assert.Equal(t, answer.ID, repeated.ID, "a reply made again")

	// The name is the sender's for that recipient and no other's.
	for _, other := range []struct{ from, to string }{{ada, qa}, {bob, ops}} {
		m, err := post(other.from, chat.Draft{To: other.to, Body: "hello", RequestID: "one"})
		require.NoError(t, err)
		assert.NotEqual(t, first.ID, m.ID)
	}
	// Without a name every send is a message.
	a, err := post(ada, chat.Draft{To: ops, Body: "plain"})
	require.NoError(t, err)
	b, err := post(ada, chat.Draft{To: ops, Body: "plain"})
	require.NoError(t, err)
	assert.NotEqual(t, a.ID, b.ID)

	listed := func(reader, peer string) string {
		page, err := store.Conversations(ctx, w.org, reader, firstChatPage)
		require.NoError(t, err)
		for _, c := range page.Conversations {
			if c.With == peer {
				require.NotNil(t, c.Last)
				return c.Last.RequestID
			}
		}
		t.Fatalf("%s lists no chat with %s", reader, peer)
		return ""
	}
	named, err := post(ada, chat.Draft{To: qa, Body: "latest", RequestID: "three"})
	require.NoError(t, err)
	require.NotEmpty(t, named.ID)
	assert.Equal(t, "three", listed(ada, qa), "the list tells the name of its last message")
	assert.Empty(t, listed(qa, ada), "to its sender alone")

	seen := func(reader, peer string) map[string]string {
		page, err := store.Messages(ctx, w.org, reader, peer, false, firstChatPage)
		require.NoError(t, err)
		out := map[string]string{}
		for _, m := range page.Messages {
			out[m.ID] = m.RequestID
		}
		return out
	}
	assert.Len(t, seen(ada, ops), 4, "each kept once")
	assert.Equal(t, "one", seen(ada, ops)[first.ID])
	assert.Empty(t, seen(ops, ada)[first.ID], "the name is told to its sender alone")

	require.NoError(t, store.Delete(ctx, w.org, ada, ops))
	afresh, err := post(ada, draft)
	require.NoError(t, err)
	assert.NotEqual(t, first.ID, afresh.ID, "the name went with its message")
}

// TestChatStore_ASendMadeTwiceAtOnceIsKeptOnce holds that two sends
// under one name, neither having seen the other's row, keep one message.
func TestChatStore_ASendMadeTwiceAtOnceIsKeptOnce(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chattwice")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	ada, ops := w.owner.String(), grnOf("bot", "ops").String()

	for n := range 10 {
		draft := chat.Draft{To: ops, Body: "hello", RequestID: strconv.Itoa(n)}
		var ids [2]string
		var errs [2]error
		var wg sync.WaitGroup
		for i := range ids {
			wg.Go(func() {
				m, err := store.Post(ctx, w.org, ada, false, draft)
				ids[i], errs[i] = m.ID, err
			})
		}
		wg.Wait()
		require.NoError(t, errs[0])
		require.NoError(t, errs[1])
		require.Equal(t, ids[0], ids[1])
	}
	assert.Equal(t, 10, countRows(t, w.pool, `SELECT count(*) FROM org_messages WHERE org_grn = $1`, w.org.String()))
}

// TestChatStore_ASendMadeAgainWritesNothingBesideTheMessage holds that a
// repeat is no new chat turn and brings no chat back from the archive.
func TestChatStore_ASendMadeAgainWritesNothingBesideTheMessage(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatrepeat")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	bot := placeClusterBot(t, w, "decl-chatrepeat-pong").String()
	ada := w.owner.String()
	draft := chat.Draft{To: bot, Body: "ping", RequestID: "one"}

	_, err := store.Post(ctx, w.org, ada, false, draft)
	require.NoError(t, err)
	require.NoError(t, store.SetSettings(ctx, w.org, ada, bot, set("", true)))
	_, err = store.Post(ctx, w.org, ada, false, draft)
	require.NoError(t, err)

	assert.Equal(t, 1, turnCount(t, w), "the bot is asked once")
	page, err := store.Conversations(ctx, w.org, ada, firstChatPage)
	require.NoError(t, err)
	require.Len(t, page.Conversations, 1)
	assert.True(t, page.Conversations[0].Archived, "it stays archived")
}

// TestChatStore_ASendMadeAgainAfterAKeyRotationIsStillTheSame holds that
// the words are compared opened, whichever key version sealed each.
func TestChatStore_ASendMadeAgainAfterAKeyRotationIsStillTheSame(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatrekeyed")
	docs := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	store := chatpg.New(w.pool, docs)
	ada, ops := w.owner.String(), grnOf("bot", "ops").String()
	draft := chat.Draft{To: ops, Body: "hello", RequestID: "one"}

	first, err := store.Post(ctx, w.org, ada, false, draft)
	require.NoError(t, err)
	keys, err := docs.SpaceKeys(ctx)
	require.NoError(t, err)
	var rotated bool
	for _, k := range keys {
		if k.Owner == w.org.String() && k.Latest {
			_, err := docs.Rotate(ctx, k)
			require.NoError(t, err)
			rotated = true
		}
	}
	require.True(t, rotated)

	again, err := store.Post(ctx, w.org, ada, false, draft)
	require.NoError(t, err)
	assert.Equal(t, first.ID, again.ID)
}

// TestChatStore_APostWaitsForTheOrganizationsChatLock holds what keeps a
// read mark from passing a message that commits late: a post takes the
// organization's lock before it takes its sequence number, so numbers
// are issued in the order the posts commit.
func TestChatStore_APostWaitsForTheOrganizationsChatLock(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatlock")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	ada, bob := w.owner.String(), grnOf("bot", "bob").String()

	tx, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, w.org.String())
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		_, err := store.Post(ctx, w.org, bob, false, chat.Draft{To: ada, Body: "waits"})
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("a post went through while the organization's chat was locked: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	require.NoError(t, tx.Rollback(ctx))
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("the post did not go through once the lock was released")
	}
}

// TestChatStore_ClusterBotsAreTheLiveBotsOfTheOrganizationsInstances
// holds ADR-0303 against the schema: a live declaration of kind Bot on
// an instance of the organization is a cluster bot and a participant,
// listed with where it runs, while a tombstoned one, another kind and
// another organization's are none of them.
func TestChatStore_ClusterBotsAreTheLiveBotsOfTheOrganizationsInstances(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatbots")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	slug := w.org.Identifier

	// The cluster the organization registered, an instance of its
	// installation of the connector (ADR-0325).
	apps := apppg.New(w.pool)
	connector, err := apps.GetApp(ctx, grn.New(grn.RootOwner, app.AppType, connectorSlug))
	require.NoError(t, err)
	installation, err := app.NewInstallation(w.org, connector, scopedGRN(slug, "user", "ada"), app.Scope{})
	require.NoError(t, err)
	installed, err := apps.CreateInstallation(ctx, installation)
	require.NoError(t, err)
	registered := instancesOf(t, w.pool, installed, 1)[0]
	var instance, name string
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT grn, name FROM instances WHERE grn = $1`, registered.String()).
		Scan(&instance, &name))
	place := func(id, kind, ns string, tombstoned bool) {
		t.Helper()
		_, err := w.pool.Exec(ctx, `INSERT INTO bot_declaration_ids (id) VALUES ($1)`, id)
		require.NoError(t, err)
		object := `{}`
		if tombstoned {
			object = ""
		}
		_, err = w.pool.Exec(ctx, `INSERT INTO bot_declarations (id, instance_grn, generation, kind, namespace, name, object, last_seq, tombstoned, created_at, updated_at)
			VALUES ($1, $2, 1, $3, $4, $1, NULLIF($5, '')::jsonb, 1, $6, now(), now())`, id, instance, kind, ns, object, tombstoned)
		require.NoError(t, err)
	}
	place("decl-chatbots-helper", "Bot", "org-"+slug, false)
	place("decl-chatbots-gone", "Bot", "org-"+slug, true)
	place("decl-chatbots-secret", "Secret", "org-"+slug, false)

	helper := "grn:" + slug + "/iam/bot/decl-chatbots-helper"
	bots, err := store.Bots(ctx, w.org)
	require.NoError(t, err)
	assert.Equal(t, []chat.Bot{{
		GRN: helper, Name: "decl-chatbots-helper", Namespace: "org-" + slug,
		Instance: instance, InstanceName: name, Declared: json.RawMessage(`{}`),
	}}, bots)

	for who, want := range map[string]bool{
		helper: true,
		"grn:" + slug + "/iam/bot/decl-chatbots-gone":   false,
		"grn:" + slug + "/iam/bot/decl-chatbots-secret": false,
		"grn:someone-else/iam/bot/decl-chatbots-helper": false,
	} {
		ok, err := store.ClusterBot(ctx, w.org, who)
		require.NoError(t, err)
		assert.Equal(t, want, ok, who)
		ok, err = store.Participant(ctx, w.org, who)
		require.NoError(t, err)
		assert.Equal(t, want, ok, "a cluster bot is a participant: %s", who)
	}
	other, err := store.Bots(ctx, grnOf("org", "someone-else"))
	require.NoError(t, err)
	assert.Empty(t, other, "another organization holds none of this one's bots")

	// A cluster bot's own word of itself is kept for those its
	// organization places and for no other (ADR-0374 decision 1).
	execution := botpg.NewExecutionStore(w.pool)
	require.NoError(t, execution.ReportPlacedPresence(ctx, grn.New(slug, "bot", "decl-chatbots-helper"), presence.Doing{Status: presence.Online}))
	for _, id := range []string{"decl-chatbots-gone", "decl-chatbots-secret"} {
		assert.ErrorIs(t, execution.ReportPlacedPresence(ctx, grn.New(slug, "bot", id), presence.Doing{Status: presence.Online}), bot.ErrBotNotFound, id)
	}
	// Other tests of this database report presence of their own.
	rows, err := w.pool.Query(ctx, `SELECT runner FROM presence_runners WHERE starts_with(runner, $1)`, "bot/grn:"+slug+"/")
	require.NoError(t, err)
	runners, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	assert.Equal(t, []string{"bot/" + helper}, runners)
}
