package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// memoryChat holds what the Postgres store holds, in the same terms: a
// participant and a group belong to one organization, a message is read
// in its conversation only, and a read mark moves forward. The store's
// own contract against Postgres is held by the integration suite.
type memoryChat struct {
	participants map[grn.GRN]map[string]bool
	// bots are the bots placed on each organization's clusters, each
	// also a participant.
	bots     map[grn.GRN][]chat.Bot
	groups   map[grn.GRN]map[string]map[string]bool
	messages []chatRow
	reads    map[string]int
	// parties is who a conversation is with, by GRN, in each
	// organization.
	parties map[grn.GRN]map[string]chat.Party
	// fail is what reading an organization's conversations answers,
	// after waiting for stall's end of its time.
	fail  map[grn.GRN]error
	stall map[grn.GRN]bool
	// reading, where set, is called while a list of conversations is
	// read.
	reading func(grn.GRN)
	// settings is what each participant keeps of their chats.
	settings map[string]chatSettings
}

type chatSettings struct {
	name       string
	archived   bool
	suggestOff bool
}

func (m *memoryChat) SetSettings(ctx context.Context, o grn.GRN, me, with string, s chat.Settings) error {
	had, err := m.HasDirectChat(ctx, o, me, with)
	if err != nil {
		return err
	}
	if !had && !m.groups[o][with][me] && !chat.SuggestOnly(with, s) {
		return chat.ErrNoChat
	}
	kept := m.settings[m.key(o, me, with)]
	if s.Name != nil {
		kept.name = *s.Name
	}
	if s.Archived != nil {
		kept.archived = *s.Archived
	}
	if s.Suggest != nil {
		kept.suggestOff = !*s.Suggest
	}
	m.settings[m.key(o, me, with)] = kept
	return nil
}

func (m *memoryChat) Suggests(_ context.Context, o grn.GRN, me, bot string) (bool, error) {
	return !m.settings[m.key(o, me, bot)].suggestOff, nil
}

func (m *memoryChat) Delete(_ context.Context, o grn.GRN, me, bot string) error {
	before := len(m.messages)
	m.messages = slices.DeleteFunc(m.messages, func(r chatRow) bool { return inConversation(r, o, me, bot, false) })
	if len(m.messages) == before {
		return chat.ErrNoChat
	}
	if off := m.settings[m.key(o, me, bot)].suggestOff; off {
		m.settings[m.key(o, me, bot)] = chatSettings{suggestOff: true}
	} else {
		delete(m.settings, m.key(o, me, bot))
	}
	return nil
}

func (m *memoryChat) Parties(_ context.Context, o grn.GRN, _ []string) (map[string]chat.Party, error) {
	return m.parties[o], nil
}

type chatRow struct {
	org grn.GRN
	seq int
	chat.Message
}

func (m *memoryChat) Participant(_ context.Context, o grn.GRN, who string) (bool, error) {
	return m.participants[o][who], nil
}

func (m *memoryChat) ClusterBot(_ context.Context, o grn.GRN, who string) (bool, error) {
	for _, b := range m.bots[o] {
		if b.GRN == who {
			return true, nil
		}
	}
	return false, nil
}

func (m *memoryChat) Bots(_ context.Context, o grn.GRN) ([]chat.Bot, error) {
	return m.bots[o], nil
}

func (m *memoryChat) InGroup(_ context.Context, o grn.GRN, group, member string) (bool, error) {
	return m.groups[o][group][member], nil
}

// inConversation says whether r is in the conversation of me with peer.
func inConversation(r chatRow, o grn.GRN, me, peer string, isGroup bool) bool {
	if r.org != o {
		return false
	}
	if isGroup {
		return r.ToGroup && r.Recipient == peer
	}
	return !r.ToGroup && (r.Sender == me && r.Recipient == peer || r.Sender == peer && r.Recipient == me)
}

func (m *memoryChat) Post(_ context.Context, o grn.GRN, sender string, toGroup bool, d chat.Draft) (chat.Message, error) {
	if d.RepliedTo != "" {
		found := false
		for _, r := range m.messages {
			found = found || r.ID == d.RepliedTo && inConversation(r, o, sender, d.To, toGroup)
		}
		if !found {
			return chat.Message{}, chat.ErrRepliedTo
		}
	}
	for _, r := range m.messages {
		if d.RequestID != "" && r.RequestID == d.RequestID && r.Sender == sender && inConversation(r, o, sender, d.To, toGroup) {
			if r.Body != d.Body || r.RepliedTo != d.RepliedTo {
				return chat.Message{}, chat.ErrRequestReused
			}
			return r.Message, nil
		}
	}
	n := len(m.messages) + 1
	msg := chat.Message{
		ID: "m-" + strconv.Itoa(n), Sender: sender, Recipient: d.To, ToGroup: toGroup, Body: d.Body,
		RepliedTo: d.RepliedTo, RequestID: d.RequestID, SentAt: time.Unix(int64(n), 0).UTC(),
	}
	m.messages = append(m.messages, chatRow{org: o, seq: n, Message: msg})
	return msg, nil
}

func (m *memoryChat) key(o grn.GRN, me, peer string) string {
	return o.String() + "|" + me + "|" + peer
}

func (m *memoryChat) HasDirectChat(_ context.Context, o grn.GRN, me, peer string) (bool, error) {
	for _, r := range m.messages {
		if inConversation(r, o, me, peer, false) {
			return true, nil
		}
	}
	return false, nil
}

func (m *memoryChat) Conversations(ctx context.Context, o grn.GRN, me string, p listfilter.Page) (chat.ConversationPage, error) {
	if m.reading != nil {
		m.reading(o)
	}
	if m.stall[o] {
		<-ctx.Done()
		return chat.ConversationPage{}, ctx.Err()
	}
	if err := m.fail[o]; err != nil {
		return chat.ConversationPage{}, err
	}
	var out []chat.Conversation
	seen := map[string]bool{}
	unread := 0
	add := func(peer string, isGroup bool) {
		if seen[peer] {
			return
		}
		seen[peer] = true
		kept := m.settings[m.key(o, me, peer)]
		c := chat.Conversation{With: peer, IsGroup: isGroup, Name: kept.name, Archived: kept.archived}
		for _, r := range m.messages {
			if !inConversation(r, o, me, peer, isGroup) {
				continue
			}
			msg := r.Message
			c.Last, c.Place = &msg, listfilter.Cursor{Key: strconv.Itoa(r.seq), ID: peer}
			if r.Sender != me && r.seq > m.reads[m.key(o, me, peer)] {
				c.Unread++
			}
		}
		unread += c.Unread
		if c.Place.IsZero() {
			c.Place = listfilter.Cursor{Key: "0", ID: peer}
		}
		out = append(out, c)
	}
	for g, members := range m.groups[o] {
		if members[me] {
			add(g, true)
		}
	}
	for _, r := range m.messages {
		if r.org != o || r.ToGroup {
			continue
		}
		if r.Sender == me {
			add(r.Recipient, false)
		} else if r.Recipient == me {
			add(r.Sender, false)
		}
	}
	// A page starts after the conversation its cursor names, so the
	// handler's pass-through of the page and its token is held.
	if !p.After.IsZero() {
		// A place of a list of every organization names no one.
		at := slices.IndexFunc(out, func(c chat.Conversation) bool {
			return c.With == p.After.ID || p.After.ID == "" && c.Place.Key == p.After.Key
		})
		if at < 0 {
			return chat.ConversationPage{}, listfilter.ErrToken
		}
		out = out[at+1:]
	}
	page := chat.ConversationPage{Unread: unread}
	page.Conversations, page.Next = listfilter.Cut(out, p, func(c chat.Conversation) listfilter.Cursor { return c.Place })
	return page, nil
}

func (m *memoryChat) Messages(_ context.Context, o grn.GRN, me, peer string, isGroup bool, p listfilter.Page) (chat.MessagePage, error) {
	cut := len(m.messages) + 1
	if !p.After.IsZero() {
		n, err := strconv.Atoi(p.After.Key)
		if err != nil || n <= 0 {
			return chat.MessagePage{}, listfilter.ErrToken
		}
		cut = n
	}
	var newest []chatRow
	for i := len(m.messages) - 1; i >= 0; i-- {
		if r := m.messages[i]; inConversation(r, o, me, peer, isGroup) && r.seq < cut {
			newest = append(newest, r)
		}
	}
	var page chat.MessagePage
	newest, page.Next = listfilter.Cut(newest, p, func(r chatRow) listfilter.Cursor {
		return listfilter.Cursor{Key: strconv.Itoa(r.seq), ID: r.ID}
	})
	for i := len(newest) - 1; i >= 0; i-- {
		page.Messages = append(page.Messages, newest[i].Message)
	}
	return page, nil
}

func (m *memoryChat) Read(_ context.Context, o grn.GRN, me, peer string, isGroup bool, upTo string) error {
	for _, r := range m.messages {
		if r.ID == upTo && inConversation(r, o, me, peer, isGroup) {
			m.reads[m.key(o, me, peer)] = max(m.reads[m.key(o, me, peer)], r.seq)
			return nil
		}
	}
	return chat.ErrReadUpTo
}

type chatFixture struct {
	*registrationFixture
	store *memoryChat
	group string
}

func newChatFixture(t *testing.T) *chatFixture {
	t.Helper()
	f := newRegistrationFixture(t)
	o := orgGRNOf(f.slug)
	group := "grn:" + f.slug + "/iam/group/release"
	store := &memoryChat{
		reads:    map[string]int{},
		settings: map[string]chatSettings{},
		participants: map[grn.GRN]map[string]bool{o: {
			userGRNOf("admin-sub").String(): true, userGRNOf("member-sub").String(): true,
			userGRNOf("reader-sub").String(): true, "grn:" + f.slug + "/iam/bot/ops": true,
			"grn:" + f.slug + "/iam/bot/qa": true,
		}},
		groups: map[grn.GRN]map[string]map[string]bool{o: {group: {
			userGRNOf("admin-sub").String(): true, userGRNOf("member-sub").String(): true,
		}}},
		bots: map[grn.GRN][]chat.Bot{o: {{GRN: "grn:" + f.slug + "/iam/bot/ops"}, {GRN: "grn:" + f.slug + "/iam/bot/qa"}}},
	}
	f.server.WithChat(store)
	for _, sub := range []string{"admin-sub", "member-sub", "reader-sub"} {
		f.allowed[permission{userGRNOf(sub), org.ActionChatRead}] = true
		f.allowed[permission{userGRNOf(sub), org.ActionChatPost}] = true
		f.allowed[permission{userGRNOf(sub), org.ActionBotChat}] = true
	}
	f.answers(func(q policydecision.Question) (bool, error) { return f.allowed[permission{q.Subject, q.Action}], nil })
	return &chatFixture{registrationFixture: f, store: store, group: group}
}

func (f *chatFixture) say(t *testing.T, who *http.Cookie, to, body string) apigen.ChatMessage {
	t.Helper()
	rec := f.do(t, "POST", f.path("/chat/messages"), `{"to":"`+to+`","body":"`+body+`"}`, who)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	return decodeBody[apigen.ChatMessage](t, rec)
}

// botSays keeps a message a bot sent, the way the bot's own post keeps
// it, for a bot the fixture holds no credential of.
func (f *chatFixture) botSays(bot, to string, toGroup bool, body, repliedTo string) chat.Message {
	m, err := f.store.Post(context.Background(), orgGRNOf(f.slug), bot, toGroup, chat.Draft{To: to, Body: body, RepliedTo: repliedTo})
	if err != nil {
		panic(err)
	}
	return m
}

func (f *chatFixture) list(t *testing.T, who *http.Cookie) apigen.ChatList {
	t.Helper()
	rec := f.do(t, "GET", f.path("/chat"), "", who)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return decodeBody[apigen.ChatList](t, rec)
}

func TestChat_AMemberTalksToABotAndReadsItBack(t *testing.T) {
	f := newChatFixture(t)
	member, bot, qa := userGRNOf("member-sub").String(), "grn:"+f.slug+"/iam/bot/ops", "grn:"+f.slug+"/iam/bot/qa"

	first := f.say(t, f.member, bot, "ship it")
	assert.Equal(t, apigen.ChatMessageKindChat, first.Kind)
	assert.Equal(t, member, first.Sender, "the sender is the caller, whoever the body says")
	assert.False(t, first.ToGroup)
	f.say(t, f.member, qa, "run the tests")
	f.botSays(bot, member, false, "yes", first.Id)
	f.store.messages[len(f.store.messages)-1].Failure = &chat.Failure{Reason: "usageLimit", Alone: true}

	rec := f.do(t, "GET", f.path("/chat/messages?with="+bot), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.ChatMessageList](t, rec).Messages
	require.Len(t, got, 2)
	assert.Equal(t, []string{"ship it", "yes"}, []string{got[0].Body, got[1].Body}, "in the order they were said")
	assert.Equal(t, first.Id, *got[1].RepliedTo)
	assert.Nil(t, got[0].Failure)
	assert.Equal(t, &apigen.ChatFailure{Reason: "usageLimit", Alone: true}, got[1].Failure)

	mine := f.list(t, f.member)
	assert.Len(t, mine.Conversations, 3, "the two bots and the group")
}

// TestChat_AChatIsBetweenAPersonAndABot holds ADR-0321: a member's post
// to a member or to a group is refused and kept nowhere, since members
// reach each other by member mail.
func TestChat_AChatIsBetweenAPersonAndABot(t *testing.T) {
	f := newChatFixture(t)
	admin := userGRNOf("admin-sub").String()
	for name, to := range map[string]string{"a member": admin, "a group": f.group} {
		rec := f.do(t, "POST", f.path("/chat/messages"), `{"to":"`+to+`","body":"hi"}`, f.member)
		assert.Equal(t, http.StatusBadRequest, rec.Code, name)
		assert.Contains(t, rec.Body.String(), "between a person and a bot", name)
	}
	assert.Empty(t, f.store.messages)
}

func TestChat_UnreadCountsWhatOthersSaidUntilTheConversationIsRead(t *testing.T) {
	f := newChatFixture(t)
	member, bot := userGRNOf("member-sub").String(), "grn:"+f.slug+"/iam/bot/ops"
	f.botSays(bot, member, false, "one", "")
	f.botSays(bot, member, false, "two", "")
	f.say(t, f.member, bot, "mine does not count")

	l := f.list(t, f.member)
	assert.Equal(t, 2, l.Unread)
	var with apigen.Conversation
	for _, c := range l.Conversations {
		if c.With == bot {
			with = c
		}
	}
	assert.Equal(t, 2, with.Unread)
	assert.Equal(t, "mine does not count", with.Last.Body)

	assert.Equal(t, http.StatusNoContent, f.do(t, "POST", f.path("/chat/read?with="+with.With+"&upTo="+with.Last.Id), "", f.member).Code)
	assert.Equal(t, 0, f.list(t, f.member).Unread)
	assert.Equal(t, 0, f.list(t, f.member).Conversations[0].Unread)

	f.botSays(bot, member, false, "three", "")
	assert.Equal(t, 1, f.list(t, f.member).Unread, "only what came after the mark")
}

// TestChat_AGroupIsReadByItsMembersOnly holds that what a group was
// told before ADR-0321 stays its members' to read.
func TestChat_AGroupIsReadByItsMembersOnly(t *testing.T) {
	f := newChatFixture(t)
	f.botSays("grn:"+f.slug+"/iam/bot/ops", f.group, true, "release at five", "")

	l := f.list(t, f.member)
	var group apigen.Conversation
	for _, c := range l.Conversations {
		if c.Group {
			group = c
		}
	}
	assert.Equal(t, f.group, group.With)
	assert.Equal(t, 1, group.Unread)
	assert.True(t, group.Last.ToGroup)

	assert.Equal(t, http.StatusOK, f.do(t, "GET", f.path("/chat/messages?with="+f.group), "", f.member).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", f.path("/chat/messages?with="+f.group), "", f.reader).Code, "a member outside the group reads none of it")
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", f.path("/chat/messages"), `{"to":"`+f.group+`","body":"hi"}`, f.reader).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", f.path("/chat/read?with="+f.group+"&upTo=x"), "", f.reader).Code)
	for _, c := range f.list(t, f.reader).Conversations {
		assert.False(t, c.Group, "a group the caller is not in is not listed")
	}
}

func TestChat_ARefusedMessageIsKeptNowhereAndSaysWhy(t *testing.T) {
	f := newChatFixture(t)
	bot := "grn:" + f.slug + "/iam/bot/ops"
	post := func(body string, who *http.Cookie) int {
		return f.do(t, "POST", f.path("/chat/messages"), body, who).Code
	}
	assert.Equal(t, http.StatusBadRequest, post(`{"to":"`+bot+`","body":""}`, f.member), "an empty body")
	assert.Equal(t, http.StatusBadRequest, post(`{"to":"`+bot+`","body":"  "}`, f.member), "a blank body")
	assert.Equal(t, http.StatusBadRequest, post(`{"to":"`+bot+`","body":"a\u0000b"}`, f.member), "a control character")
	assert.Equal(t, http.StatusBadRequest, post(`{"to":"`+userGRNOf("member-sub").String()+`","body":"me"}`, f.member), "to oneself")
	assert.Equal(t, http.StatusBadRequest, post(`{"to":"`+bot+`","body":"x","repliedTo":"m-99"}`, f.member), "an answer to no message")
	assert.Equal(t, http.StatusNotFound, post(`{"to":"grn:`+f.slug+`/iam/bot/ghost","body":"x"}`, f.member), "someone who is not here")
	assert.Equal(t, http.StatusNotFound, post(`{"to":"not a grn","body":"x"}`, f.member))
	assert.Empty(t, f.store.messages)

	long := make([]byte, chat.MaxBodyBytes+1)
	for i := range long {
		long[i] = 'a'
	}
	assert.Equal(t, http.StatusBadRequest, post(`{"to":"`+bot+`","body":"`+string(long)+`"}`, f.member), "over 32 KiB")
}

func TestChat_ARequestIDIsReadBackByItsSenderAndAMalformedOneIsRefused(t *testing.T) {
	f := newChatFixture(t)
	bot := "grn:" + f.slug + "/iam/bot/ops"
	post := func(id string) *httptest.ResponseRecorder {
		return f.do(t, "POST", f.path("/chat/messages"), `{"to":"`+bot+`","body":"hi","requestId":"`+id+`"}`, f.member)
	}
	for name, id := range map[string]string{"empty": "", "a space": "a b", "too long": strings.Repeat("a", 129)} {
		assert.Equal(t, http.StatusBadRequest, post(id).Code, name)
	}
	assert.Empty(t, f.store.messages)

	rec := post("3f0c-one_2.~")
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	sent := decodeBody[apigen.ChatMessage](t, rec)
	require.NotNil(t, sent.RequestId)
	assert.Equal(t, "3f0c-one_2.~", *sent.RequestId)
}

func TestChat_ASendMadeAgainIsAnsweredOnlyWhileItSaysTheSameAndMayBeMade(t *testing.T) {
	f := newChatFixture(t)
	bot := "grn:" + f.slug + "/iam/bot/ops"
	post := func(body string) *httptest.ResponseRecorder {
		return f.do(t, "POST", f.path("/chat/messages"), `{"to":"`+bot+`","body":"`+body+`","requestId":"one"}`, f.member)
	}
	first := post("hi")
	require.Equal(t, http.StatusCreated, first.Code, first.Body.String())
	again := post("hi")
	require.Equal(t, http.StatusCreated, again.Code, again.Body.String())
	assert.Equal(t, decodeBody[apigen.ChatMessage](t, first).Id, decodeBody[apigen.ChatMessage](t, again).Id)

	other := post("other words")
	assert.Equal(t, http.StatusConflict, other.Code)
	assert.Contains(t, other.Body.String(), "message.request_reused")

	// Having sent it once grants no sending of it again.
	delete(f.allowed, permission{userGRNOf("member-sub"), org.ActionBotChat})
	assert.Equal(t, http.StatusForbidden, post("hi").Code, "the bot may no longer be chatted with")
	delete(f.allowed, permission{userGRNOf("member-sub"), org.ActionChatPost})
	assert.Equal(t, http.StatusForbidden, post("hi").Code, "nothing may be posted any more")
}

func TestChat_AnAnswerNamesAMessageOfTheSameConversationOnly(t *testing.T) {
	f := newChatFixture(t)
	other := f.botSays("grn:"+f.slug+"/iam/bot/qa", f.group, true, "to the group", "")
	rec := f.do(t, "POST", f.path("/chat/messages"), `{"to":"grn:`+f.slug+`/iam/bot/ops","body":"x","repliedTo":"`+other.ID+`"}`, f.member)
	assert.Equal(t, http.StatusBadRequest, rec.Code, "a direct message does not answer a group's")
}

func TestChat_OnlyAMemberWithTheActionReadsAndWrites(t *testing.T) {
	f := newChatFixture(t)
	delete(f.allowed, permission{userGRNOf("reader-sub"), org.ActionChatPost})
	bot := "grn:" + f.slug + "/iam/bot/ops"
	assert.Equal(t, http.StatusOK, f.do(t, "GET", f.path("/chat"), "", f.reader).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/chat/messages"), `{"to":"`+bot+`","body":"x"}`, f.reader).Code, "reading is not writing")
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/chat"), "", f.nobody).Code, "a stranger reads none")
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/chat/messages"), `{"to":"`+bot+`","body":"x"}`, f.nobody).Code)
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "GET", f.path("/chat"), "").Code)
}

func TestChat_AnAdministratorReadsNoConversationOfAnotherMember(t *testing.T) {
	f := newChatFixture(t)
	bot := "grn:" + f.slug + "/iam/bot/ops"
	f.say(t, f.member, bot, "private")
	f.say(t, f.admin, bot, "the administrator's own")
	rec := f.do(t, "GET", f.path("/chat/messages?with="+bot), "", f.admin)
	require.Equal(t, http.StatusOK, rec.Code)
	got := decodeBody[apigen.ChatMessageList](t, rec).Messages
	require.Len(t, got, 1, "the administrator's chat with the bot is theirs, not the member's")
	assert.Equal(t, "the administrator's own", got[0].Body)
}

// TestChat_AnotherOrganizationReadsAndWritesNothingOfThisOne holds the
// refusals between two organizations: a member of another organization
// holds every chat action there and still reads, writes and lists
// nothing of this one, and cannot name this organization's members, bots
// or groups from its own.
func TestChat_AnotherOrganizationReadsAndWritesNothingOfThisOne(t *testing.T) {
	f := newChatFixture(t)
	admin := userGRNOf("admin-sub").String()
	f.say(t, f.admin, "grn:"+f.slug+"/iam/bot/ops", "ours")

	other := f.sessionCookieFor(t, "other-sub", "Other")
	theirs := createOrg(t, f.fixture, other, "globex")
	for _, action := range []string{org.ActionChatRead, org.ActionChatPost} {
		f.allowed[permission{userGRNOf("other-sub"), action}] = true
	}
	f.store.participants[orgGRNOf(theirs)] = map[string]bool{userGRNOf("other-sub").String(): true}
	own := "/orgs/" + theirs

	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/chat"), "", other).Code, "a non-member lists nothing here")
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/chat/messages?with="+admin), "", other).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/chat/messages"), `{"to":"`+admin+`","body":"x"}`, other).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/chat/read?with="+admin+"&upTo=x"), "", other).Code)

	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", own+"/chat/messages", `{"to":"`+admin+`","body":"x"}`, other).Code, "this organization's member is not theirs to write to")
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", own+"/chat/messages", `{"to":"`+f.group+`","body":"x"}`, other).Code, "nor its group")
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", own+"/chat/messages?with="+admin, "", other).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", own+"/chat/read?with="+f.group+"&upTo=x", "", other).Code)
	rec := f.do(t, "GET", own+"/chat", "", other)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, decodeBody[apigen.ChatList](t, rec).Conversations, "their own list holds none of ours")
	assert.Len(t, f.store.messages, 1, "nothing was written through the other organization")
}

func TestChat_AConversationWithSomeoneWhoLeftStaysReadableButClosed(t *testing.T) {
	f := newChatFixture(t)
	bot := "grn:" + f.slug + "/iam/bot/ops"
	said := f.say(t, f.member, bot, "run it")
	delete(f.store.participants[orgGRNOf(f.slug)], bot)

	rec := f.do(t, "GET", f.path("/chat/messages?with="+bot), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, "what they said to each other is still the caller's: %s", rec.Body.String())
	got := decodeBody[apigen.ChatMessageList](t, rec)
	require.Len(t, got.Messages, 1)
	assert.False(t, got.CanPost, "but nothing more can be said to one who is gone")
	assert.Equal(t, http.StatusNoContent, f.do(t, "POST", f.path("/chat/read?with="+bot+"&upTo="+said.Id), "", f.member).Code, "and it can be read")
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", f.path("/chat/messages"), `{"to":"`+bot+`","body":"hello?"}`, f.member).Code)

	// The control: a participant who never talked to the caller is as
	// unknown as one who does not exist, whether they are here or gone.
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", f.path("/chat/messages?with="+bot), "", f.reader).Code)
	delete(f.store.participants[orgGRNOf(f.slug)], userGRNOf("reader-sub").String())
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", f.path("/chat/messages?with="+userGRNOf("reader-sub").String()), "", f.admin).Code, "one who left and never talked to the caller is not found by asking")
}

func TestChat_APresentParticipantIsOpenToPost(t *testing.T) {
	f := newChatFixture(t)
	bot := "grn:" + f.slug + "/iam/bot/ops"
	f.say(t, f.member, bot, "hi")
	rec := f.do(t, "GET", f.path("/chat/messages?with="+bot), "", f.member)
	assert.True(t, decodeBody[apigen.ChatMessageList](t, rec).CanPost)
}

func TestChat_AConversationIsReadAPageAtATimeByItsCursor(t *testing.T) {
	f := newChatFixture(t)
	bot := "grn:" + f.slug + "/iam/bot/ops"
	for i := 0; i < chat.PageSize+5; i++ {
		f.say(t, f.member, bot, "m"+strconv.Itoa(i))
	}

	rec := f.do(t, "GET", f.path("/chat/messages?with="+bot), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	latest := decodeBody[apigen.ChatMessageList](t, rec)
	require.Len(t, latest.Messages, chat.PageSize)
	require.NotNil(t, latest.NextPageToken, "older messages are reachable")
	assert.Equal(t, "m"+strconv.Itoa(chat.PageSize+4), latest.Messages[chat.PageSize-1].Body, "the latest page ends at the latest message")

	rec = f.do(t, "GET", f.path("/chat/messages?with="+bot+"&pageToken="+*latest.NextPageToken), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	older := decodeBody[apigen.ChatMessageList](t, rec)
	require.Len(t, older.Messages, 5)
	assert.Nil(t, older.NextPageToken, "the oldest page has none older")
	assert.Equal(t, "m0", older.Messages[0].Body)

	assert.Equal(t, http.StatusBadRequest, f.do(t, "GET", f.path("/chat/messages?with="+bot+"&pageToken=zero"), "", f.member).Code, "a cursor nobody gave is refused")
}

func TestChat_TheConversationsAreListedAPageAtATimeWithTheWholeUnreadCount(t *testing.T) {
	f := newChatFixture(t)
	o := orgGRNOf(f.slug)
	me := userGRNOf("member-sub").String()
	for i := 0; i < chat.PageSize+3; i++ {
		peer := "grn:" + f.slug + "/iam/bot/b" + strconv.Itoa(i)
		f.store.participants[o][peer] = true
		f.store.messages = append(f.store.messages, chatRow{org: o, seq: i + 1, Message: chat.Message{
			ID: "x-" + strconv.Itoa(i), Sender: peer, Recipient: me, Body: "hello",
		}})
	}

	first := f.list(t, f.member)
	assert.Len(t, first.Conversations, chat.PageSize)
	require.NotNil(t, first.NextPageToken)
	assert.Equal(t, chat.PageSize+3, first.Unread, "unread covers the conversations of every page")

	rec := f.do(t, "GET", f.path("/chat?pageToken="+*first.NextPageToken), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	second := decodeBody[apigen.ChatList](t, rec)
	assert.Len(t, second.Conversations, 4, "the group and the three that did not fit")
	assert.Nil(t, second.NextPageToken)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "GET", f.path("/chat?pageToken=nonsense"), "", f.member).Code)
}

func TestChat_AReadMarkStopsAtTheMessageTheReaderWasShown(t *testing.T) {
	f := newChatFixture(t)
	member, bot := userGRNOf("member-sub").String(), "grn:"+f.slug+"/iam/bot/ops"
	first := f.botSays(bot, member, false, "one", "")
	f.botSays(bot, member, false, "two, which arrived after the page was drawn", "")

	read := func(with, upTo string) int {
		return f.do(t, "POST", f.path("/chat/read?with="+with+"&upTo="+upTo), "", f.member).Code
	}
	assert.Equal(t, http.StatusNoContent, read(bot, first.ID))
	assert.Equal(t, 1, f.list(t, f.member).Unread, "the second message stays unread")

	other := f.say(t, f.member, "grn:"+f.slug+"/iam/bot/qa", "elsewhere")
	assert.Equal(t, http.StatusBadRequest, read(bot, other.Id), "a message of another conversation marks nothing")
	assert.Equal(t, http.StatusBadRequest, read(bot, "no-such-message"))
	assert.Equal(t, 1, f.list(t, f.member).Unread, "and the refusals moved nothing")

	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", f.path("/chat/read?with="+bot), "", f.member).Code, "upTo is required")
}

// onCluster places a bot whose credential the case holds on a cluster of
// the organization, as a bot that chats is.
func (f *chatFixture) onCluster(o grn.GRN, bot string) {
	if f.store.participants[o] == nil {
		f.store.participants[o] = map[string]bool{}
	}
	f.store.participants[o][bot] = true
	f.store.bots[o] = append(f.store.bots[o], chat.Bot{GRN: bot})
}

// chatBot answers a bot on a cluster with its credential.
func (f *chatFixture) chatBot(t *testing.T) (apigen.RegisteredBot, string) {
	t.Helper()
	bot, token := f.activeBot(t)
	f.onCluster(orgGRNOf(f.slug), bot.Grn)
	return bot, token
}

// TestChat_AMembersBotTakesMessagesAndDoesNotChat holds ADR-0393 decision
// 13: a member writes to a bot in a seat at that seat, and it writes to a
// member by a message.
func TestChat_AMembersBotTakesMessagesAndDoesNotChat(t *testing.T) {
	f := newChatFixture(t)
	bot, token := f.activeBot(t)
	f.store.participants[orgGRNOf(f.slug)][bot.Grn] = true
	member := userGRNOf("member-sub").String()

	for says, rec := range map[string]*httptest.ResponseRecorder{
		"at its seat": f.do(t, "POST", f.path("/chat/messages"), `{"to":"`+bot.Grn+`","body":"review #12"}`, f.member),
		"send_mail":   f.bearerDo(t, "POST", f.botPath(bot, "/chat/messages"), `{"to":"`+member+`","body":"done"}`, token),
	} {
		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		refused := decodeBody[apigen.Error](t, rec)
		assert.Equal(t, "chat.bot_takes_messages", *refused.Reason)
		assert.Contains(t, *refused.Detail, says)
	}
	assert.Empty(t, f.store.messages)
	assert.Equal(t, http.StatusOK, f.bearerDo(t, "GET", f.botPath(bot, "/chat"), "", token).Code, "what was said stays readable")
}

// TestChat_ARegisteredBotReadsAndAnswersItsChatWithItsOwnCredential holds
// #2846: a member writes to the bot, the bot lists, reads, answers and marks
// read with its credential, and the member reads the answer from the bot.
func TestChat_ARegisteredBotReadsAndAnswersItsChatWithItsOwnCredential(t *testing.T) {
	f := newChatFixture(t)
	bot, token := f.chatBot(t)
	member := userGRNOf("member-sub").String()
	asked := f.say(t, f.member, bot.Grn, "review #12")
	chatPath := f.botPath(bot, "/chat")

	rec := f.bearerDo(t, "GET", chatPath, "", token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	list := decodeBody[apigen.ChatList](t, rec)
	require.Len(t, list.Conversations, 1)
	assert.Equal(t, member, list.Conversations[0].With)
	assert.Equal(t, 1, list.Unread)

	rec = f.bearerDo(t, "GET", chatPath+"/messages?with="+member, "", token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	read := decodeBody[apigen.ChatMessageList](t, rec)
	require.Len(t, read.Messages, 1)
	assert.Equal(t, "review #12", read.Messages[0].Body)
	assert.True(t, read.CanPost)

	rec = f.bearerDo(t, "POST", chatPath+"/messages", `{"to":"`+member+`","body":"looks fine","repliedTo":"`+asked.Id+`","sender":"`+member+`"}`, token)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	answer := decodeBody[apigen.ChatMessage](t, rec)
	assert.Equal(t, bot.Grn, answer.Sender, "the sender is the bot, whatever the body says")
	assert.Equal(t, asked.Id, *answer.RepliedTo)

	assert.Equal(t, http.StatusNoContent, f.bearerDo(t, "POST", chatPath+"/read?with="+member+"&upTo="+asked.Id, "", token).Code)
	assert.Equal(t, 0, decodeBody[apigen.ChatList](t, f.bearerDo(t, "GET", chatPath, "", token)).Unread)

	seen := decodeBody[apigen.ChatMessageList](t, f.do(t, "GET", f.path("/chat/messages?with="+bot.Grn), "", f.member)).Messages
	require.Len(t, seen, 2)
	assert.Equal(t, "looks fine", seen[1].Body)
	assert.Equal(t, 1, f.list(t, f.member).Unread, "the member has the bot's answer to read")
}

// TestChat_OnlyTheBotsCredentialOpensTheBotsChat holds that a session, the
// credential of another bot and one of another organization read and write
// none of it, and that a bot sees none of what others say to each other.
func TestChat_OnlyTheBotsCredentialOpensTheBotsChat(t *testing.T) {
	f := newChatFixture(t)
	bot, token := f.chatBot(t)
	other, otherToken := f.activeBot(t)
	member, ops := userGRNOf("member-sub").String(), "grn:"+f.slug+"/iam/bot/ops"
	f.say(t, f.member, bot.Grn, "for the bot")
	f.say(t, f.member, ops, "between the two of us")
	chatPath := f.botPath(bot, "/chat")
	routes := []struct{ method, path, body string }{
		{"GET", chatPath, ""},
		{"GET", chatPath + "/messages?with=" + member, ""},
		{"POST", chatPath + "/messages", `{"to":"` + member + `","body":"x"}`},
		{"POST", chatPath + "/read?with=" + member + "&upTo=x", ""},
	}
	for name, cookie := range map[string]*http.Cookie{"the owner": f.member, "an administrator": f.admin, "a member": f.reader} {
		for _, r := range routes {
			assert.Equal(t, http.StatusUnauthorized, f.do(t, r.method, r.path, r.body, cookie).Code, "%s on %s %s", name, r.method, r.path)
		}
	}
	for _, r := range routes {
		assert.Equal(t, http.StatusNotFound, f.bearerDo(t, r.method, r.path, r.body, otherToken).Code,
			"the credential of %s is not found at %s %s", other.Grn, r.method, r.path)
		assert.Equal(t, http.StatusUnauthorized, f.bearerDo(t, r.method, r.path, r.body, "garam_rbt_unknown").Code)
	}
	assert.Len(t, f.store.messages, 2, "nothing was written by a refused call")

	rec := f.bearerDo(t, "GET", chatPath+"/messages?with="+ops, "", token)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, decodeBody[apigen.ChatMessageList](t, rec).Messages, "the member's talk with another bot is not the bot's to read")
	assert.Equal(t, http.StatusBadRequest,
		f.bearerDo(t, "POST", chatPath+"/messages", `{"to":"`+ops+`","body":"x"}`, token).Code, "nor its to chat with: bots send each other messages")
	assert.Equal(t, http.StatusNotFound,
		f.bearerDo(t, "POST", chatPath+"/messages", `{"to":"`+f.group+`","body":"x"}`, token).Code, "nor a group it is not in")
	assert.Equal(t, http.StatusBadRequest,
		f.bearerDo(t, "POST", chatPath+"/messages", `{"to":"`+bot.Grn+`","body":"x"}`, token).Code, "nor itself")
	assert.Equal(t, http.StatusBadRequest,
		f.bearerDo(t, "POST", chatPath+"/messages", `{"to":"`+member+`","body":" "}`, token).Code, "an empty body")
	assert.Len(t, decodeBody[apigen.ChatList](t, f.bearerDo(t, "GET", chatPath, "", token)).Conversations, 1)

	assert.Equal(t, http.StatusOK, f.bearerDo(t, "GET", chatPath, "", token).Code)
	require.Equal(t, http.StatusNoContent, f.do(t, "DELETE", f.botPath(bot, ""), "", f.member).Code)
	assert.Equal(t, http.StatusUnauthorized, f.bearerDo(t, "GET", chatPath, "", token).Code, "ending the registration revokes the credential")
}

// TestChat_AMemberCannotWriteToABotWhoseRegistrationEnded holds the other
// half: what the bot said stays readable and the chat is closed.
func TestChat_AMemberCannotWriteToABotWhoseRegistrationEnded(t *testing.T) {
	f := newChatFixture(t)
	bot, token := f.chatBot(t)
	member := userGRNOf("member-sub").String()
	f.say(t, f.member, bot.Grn, "hello")
	require.Equal(t, http.StatusCreated, f.bearerDo(t, "POST", f.botPath(bot, "/chat/messages"), `{"to":"`+member+`","body":"hi"}`, token).Code)

	f.store.participants[orgGRNOf(f.slug)][bot.Grn] = false
	rec := f.do(t, "GET", f.path("/chat/messages?with="+bot.Grn), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code)
	got := decodeBody[apigen.ChatMessageList](t, rec)
	assert.Len(t, got.Messages, 2)
	assert.False(t, got.CanPost)
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", f.path("/chat/messages"), `{"to":"`+bot.Grn+`","body":"again"}`, f.member).Code)
}

// TestChat_ACredentialOfAnotherOrganizationOpensNothingHere holds that a
// bot's credential is bound to its organization as well as to the bot: one
// of another organization, even of a bot of the same name, is found
// nothing, and ours reaches nothing there. The controls are each bot at its
// own organization, which answer.
func TestChat_ACredentialOfAnotherOrganizationOpensNothingHere(t *testing.T) {
	f := newChatFixture(t)
	bot, token := f.chatBot(t)
	member := userGRNOf("member-sub").String()
	f.say(t, f.member, bot.Grn, "for the bot")

	elsewhere := createOrg(t, f.fixture, f.admin, "elsewhere")
	rec := f.do(t, "POST", "/orgs/"+elsewhere+"/registered-bots", offerBody, f.admin)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	foreign := decodeBody[apigen.RegisteredBot](t, rec)
	require.NotEqual(t, bot.Grn, foreign.Grn, "the setup produced a bot of another organization")
	slug := foreign.Grn[strings.LastIndex(foreign.Grn, "/")+1:]
	foreignPath := "/orgs/" + elsewhere + "/registered-bots/" + slug
	require.Equal(t, http.StatusOK, f.do(t, "POST", foreignPath+"/approval", `{"soulVersion":1}`, f.admin).Code)
	rec = f.do(t, "POST", foreignPath+"/credential", "", f.admin)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	foreignToken := decodeBody[apigen.RegisteredBotCredential](t, rec).Token
	require.NotEqual(t, token, foreignToken)

	f.onCluster(orgGRNOf(elsewhere), foreign.Grn)
	ours := f.botPath(bot, "/chat")
	routes := []struct{ method, tail, body string }{
		{"GET", "/chat", ""},
		{"GET", "/chat/messages?with=" + member, ""},
		{"POST", "/chat/messages", `{"to":"` + member + `","body":"x"}`},
		{"POST", "/chat/read?with=" + member + "&upTo=x", ""},
	}
	assert.Equal(t, http.StatusOK, f.bearerDo(t, "GET", ours, "", token).Code, "control: the bot at its own organization")
	assert.Equal(t, http.StatusOK, f.bearerDo(t, "GET", foreignPath+"/chat", "", foreignToken).Code, "control: the other bot at its own")
	before := len(f.store.messages)
	for _, r := range routes {
		assert.Equal(t, http.StatusNotFound, f.bearerDo(t, r.method, f.botPath(bot, r.tail), r.body, foreignToken).Code,
			"the credential of another organization at %s %s", r.method, r.tail)
		assert.Equal(t, http.StatusNotFound, f.bearerDo(t, r.method, foreignPath+r.tail, r.body, token).Code,
			"ours in the other organization at %s %s", r.method, r.tail)
	}
	assert.Len(t, f.store.messages, before, "nothing was written by a refused call")
}

// TestChat_ARegistrationNotYetAcceptedHasNoChat holds that a bot whose
// registration is requested and not accepted has no credential to chat
// with, and that the chat does not take a message for it.
func TestChat_ARegistrationNotYetAcceptedHasNoChat(t *testing.T) {
	f := newChatFixture(t)
	bot := f.request(t, offerBody)
	member := userGRNOf("member-sub").String()
	require.Equal(t, apigen.RegisteredBotStateRequested, bot.State)
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.botPath(bot, "/credential"), "", f.member).Code, "none is given before the acceptance")

	assert.Equal(t, http.StatusUnauthorized, f.bearerDo(t, "GET", f.botPath(bot, "/chat"), "", "garam_rbt_unissued").Code)
	assert.Equal(t, http.StatusNotFound,
		f.do(t, "POST", f.path("/chat/messages"), `{"to":"`+bot.Grn+`","body":"hello"}`, f.member).Code,
		"a member's message to a bot that is not a participant yet is not taken")
	assert.Empty(t, f.store.messages)

	// Control: the same bot accepted and joined is written to and writes.
	require.Equal(t, http.StatusOK, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code)
	rec := f.do(t, "POST", f.botPath(bot, "/credential"), "", f.member)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	token := decodeBody[apigen.RegisteredBotCredential](t, rec).Token
	f.onCluster(orgGRNOf(f.slug), bot.Grn)
	f.say(t, f.member, bot.Grn, "hello")
	assert.Equal(t, http.StatusCreated,
		f.bearerDo(t, "POST", f.botPath(bot, "/chat/messages"), `{"to":"`+member+`","body":"hi"}`, token).Code)
}

// clusterBots places two bots on the fixture's clusters, one on the
// default cluster and one on a cluster the organization connected, and
// answers the chat questions so that the member may chat with the first
// alone: a forbid naming the second.
func (f *chatFixture) clusterBots(t *testing.T) (allowed, forbidden chat.Bot) {
	t.Helper()
	o := orgGRNOf(f.slug)
	allowed = chat.Bot{
		GRN: "grn:" + f.slug + "/iam/bot/decl-helper", Name: "helper", Namespace: "org-" + f.slug,
		Instance: "grn:" + f.slug + "/iam/installation/garam-bot-connector/instance/default", InstanceName: "default",
	}
	forbidden = chat.Bot{
		GRN: "grn:" + f.slug + "/iam/bot/decl-payroll", Name: "payroll", Namespace: "finance",
		Instance: "grn:" + f.slug + "/iam/installation/garam-bot-connector/instance/rack", InstanceName: "rack",
	}
	f.store.bots = map[grn.GRN][]chat.Bot{o: {allowed, forbidden}}
	f.store.participants[o][allowed.GRN] = true
	f.store.participants[o][forbidden.GRN] = true
	// The decisions so far answer by caller and action alone; these
	// answer by the bot as well.
	f.decisions.ExpectedCalls = nil
	f.answers(func(q policydecision.Question) (bool, error) {
		if q.Action == org.ActionBotChat {
			return q.Subject == userGRNOf("member-sub") && q.Resource.String() == allowed.GRN, nil
		}
		return f.allowed[permission{q.Subject, q.Action}], nil
	})
	return allowed, forbidden
}

func TestChat_AMemberListsOnlyTheClusterBotsTheyMayChatWith(t *testing.T) {
	f := newChatFixture(t)
	allowed, _ := f.clusterBots(t)

	rec := f.do(t, "GET", f.path("/chat/bots"), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.ChatBotList](t, rec).Bots
	require.Len(t, got, 1, "the bot a forbid names is left out")
	assert.Equal(t, apigen.ChatBot{
		Grn: allowed.GRN, Name: "helper", Namespace: allowed.Namespace,
		Instance: allowed.Instance, InstanceName: "default",
	}, got[0], "each bot names where it runs")

	rec = f.do(t, "GET", f.path("/chat/bots"), "", f.reader)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, decodeBody[apigen.ChatBotList](t, rec).Bots, "a member no decision allows chats with none")

	f.allowed[permission{userGRNOf("member-sub"), org.ActionChatRead}] = false
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/chat/bots"), "", f.member).Code, "listing is reading the chat")
}

// A screen marks each listed bot from the one read, so the list carries
// garam's judgement of it; a bot with none is listed all the same.
func TestChat_AClusterBotIsListedWithWhetherItCanTakeAMessage(t *testing.T) {
	f := newChatFixture(t)
	allowed, _ := f.clusterBots(t)

	list := func() *apigen.ChatBotAvailability {
		rec := f.do(t, "GET", f.path("/chat/bots"), "", f.member)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		got := decodeBody[apigen.ChatBotList](t, rec).Bots
		require.Len(t, got, 1)
		return got[0].Availability
	}
	assert.Nil(t, list(), "nothing judged is nothing said")

	id, err := grn.Parse(allowed.GRN)
	require.NoError(t, err)
	place, err := grn.Parse(allowed.Instance)
	require.NoError(t, err)
	f.availability.set(bot.Availability{
		Bot: id, Place: place, Since: time.Now(), Version: 1,
		Verdict: bot.Verdict{Status: bot.AvailabilityFalse, Reason: "Stopped"},
	})
	assert.Equal(t, &apigen.ChatBotAvailability{
		Status: apigen.ChatBotAvailabilityStatusFalse, Reason: "Stopped",
	}, list())
}

// placedBots sets n cluster bots the member may chat with, each on a
// place of its own and judged True.
func (f *chatFixture) placedBots(t *testing.T, n int) []chat.Bot {
	t.Helper()
	f.clusterBots(t)
	f.decisions.ExpectedCalls = nil
	f.answers(func(q policydecision.Question) (bool, error) {
		if q.Action == org.ActionBotChat {
			return true, nil
		}
		return f.allowed[permission{q.Subject, q.Action}], nil
	})
	bots := make([]chat.Bot, n)
	for i := range bots {
		id := fmt.Sprintf("decl-%d", i)
		place := grn.New(f.slug, "instance", fmt.Sprintf("place-%d", i))
		bots[i] = chat.Bot{GRN: bot.BotGRN(f.slug, id).String(), Name: id, Instance: place.String()}
		f.availability.set(bot.Availability{
			Bot: bot.BotGRN(f.slug, id), Place: place, Version: 1,
			Verdict: bot.Verdict{Status: bot.AvailabilityTrue, Reason: "Available"},
		})
	}
	f.store.bots[orgGRNOf(f.slug)] = bots
	return bots
}

func (f *chatFixture) listBots(t *testing.T) []apigen.ChatBot {
	t.Helper()
	rec := f.do(t, "GET", f.path("/chat/bots"), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return decodeBody[apigen.ChatBotList](t, rec).Bots
}

// The screen reads the list often and an organization holds up to a
// thousand bots, so the list reads availability no more for many.
func TestChat_TheBotListReadsAvailabilityAsOftenForManyBotsAsForOne(t *testing.T) {
	reads := func(n int) (int, int) {
		f := newChatFixture(t)
		f.placedBots(t, n)
		f.availability.reads, f.apps.contactReads = 0, 0
		got := f.listBots(t)
		require.Len(t, got, n)
		for _, b := range got {
			require.NotNil(t, b.Availability, b.Name)
		}
		return f.availability.reads, f.apps.contactReads
	}
	store, contacts := reads(1)
	manyStore, manyContacts := reads(50)
	assert.Equal(t, store, manyStore)
	assert.Equal(t, contacts, manyContacts)
}

func TestChat_ListingTheBotsSpendsNoneOfABotsAvailabilityReads(t *testing.T) {
	f := newChatFixture(t)
	f.placedBots(t, 1)
	f.allowed[permission{userGRNOf("member-sub"), org.ActionBotRead}] = true
	var got []apigen.ChatBot
	for range bot.AvailabilityReadsPerBot + 1 {
		got = f.listBots(t)
	}
	assert.NotNil(t, got[0].Availability)
	rec := f.do(t, "GET", f.path("/bots/decl-0/availability"), "", f.member)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}

func TestChat_ABotThatCannotBeJudgedIsListedWithoutItAlone(t *testing.T) {
	f := newChatFixture(t)
	bots := f.placedBots(t, 2)
	place, err := grn.Parse(bots[0].Instance)
	require.NoError(t, err)
	f.availability.unread = map[grn.GRN]bool{place: true}

	got := f.listBots(t)
	require.Len(t, got, 2)
	assert.Nil(t, got[0].Availability)
	assert.NotNil(t, got[1].Availability)
}

func TestChat_AClusterBotSaysTheAIItsDeclarationReadsAs(t *testing.T) {
	f := newChatFixture(t)
	allowed, forbidden := f.clusterBots(t)
	allowed.Declared = json.RawMessage(`{"spec":{"agent":{"harness":"claude-code","model":"claude-opus-5-5"}}}`)
	f.store.bots[orgGRNOf(f.slug)] = []chat.Bot{allowed, forbidden}

	rec := f.do(t, "GET", f.path("/chat/bots"), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.ChatBotList](t, rec).Bots
	require.Len(t, got, 1)
	company, model := "Anthropic", "claude-opus-5-5"
	assert.Equal(t, &apigen.BotAI{
		Engine: "claude-code", Company: &company, Model: &model, ReportedBy: apigen.BotAIReportedByDeclaration,
	}, got[0].Ai, "a declaration carries no time of being told")
}

func TestChat_AClusterBotWhoseReportIsNotReadIsListedWithNoAI(t *testing.T) {
	f := newChatFixture(t)
	allowed, forbidden := f.clusterBots(t)
	allowed.Declared = json.RawMessage(`{"spec":{"agent":{"harness":"claude-code"}}}`)
	allowed.Instance = "not-a-grn"
	f.store.bots[orgGRNOf(f.slug)] = []chat.Bot{allowed, forbidden}

	rec := f.do(t, "GET", f.path("/chat/bots"), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.ChatBotList](t, rec).Bots
	require.Len(t, got, 1)
	assert.Nil(t, got[0].Ai)
}

func TestChat_AMemberWritesToAClusterBotOnlyWhereTheyMayChatWithIt(t *testing.T) {
	f := newChatFixture(t)
	allowed, forbidden := f.clusterBots(t)

	m := f.say(t, f.member, allowed.GRN, "summarize the release")
	assert.Equal(t, allowed.GRN, m.Recipient)
	rec := f.do(t, "GET", f.path("/chat/messages?with="+allowed.GRN), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, decodeBody[apigen.ChatMessageList](t, rec).Messages, 1)

	before := len(f.store.messages)
	assert.Equal(t, http.StatusForbidden,
		f.do(t, "POST", f.path("/chat/messages"), `{"to":"`+forbidden.GRN+`","body":"pay them"}`, f.member).Code)
	assert.Equal(t, http.StatusForbidden,
		f.do(t, "POST", f.path("/chat/messages"), `{"to":"`+allowed.GRN+`","body":"hi"}`, f.reader).Code,
		"the decision is the caller's")
	assert.Len(t, f.store.messages, before, "a refused message is kept nowhere")
}

// TestChat_AMemberNamesArchivesAndDeletesTheirOwnChat holds the routes
// of ADR-0413: what is kept is listed back, a chat that is not the
// caller's is one that is not there, and only a chat with a bot is
// deleted.
func TestChat_AMemberNamesArchivesAndDeletesTheirOwnChat(t *testing.T) {
	f := newChatFixture(t)
	bot := "grn:" + f.slug + "/iam/bot/ops"
	f.say(t, f.member, bot, "hi")
	settings := func(who *http.Cookie, with, body string) int {
		return f.do(t, "PATCH", f.path("/chat/settings?with="+with), body, who).Code
	}
	named := func() apigen.Conversation {
		for _, c := range f.list(t, f.member).Conversations {
			if c.With == bot {
				return c
			}
		}
		return apigen.Conversation{}
	}

	require.Equal(t, http.StatusNoContent, settings(f.member, bot, `{"name":"  Release  ","archived":true}`))
	got := named()
	assert.Equal(t, "Release", *got.Name)
	assert.True(t, *got.Archived)
	assert.Nil(t, got.Gone)

	assert.Equal(t, http.StatusBadRequest, settings(f.member, bot, `{"name":"`+strings.Repeat("a", 81)+`"}`))
	assert.Equal(t, http.StatusBadRequest, settings(f.member, bot, `{"name":"a\nb"}`))
	assert.Equal(t, http.StatusNotFound, settings(f.admin, bot, `{"archived":true}`), "no chat of theirs")

	f.store.parties = map[grn.GRN]map[string]chat.Party{orgGRNOf(f.slug): {bot: {Name: "Ops", Gone: true}}}
	got = named()
	assert.True(t, *got.Gone)
	assert.Equal(t, "Ops", *got.WithName)

	remove := func(who *http.Cookie, with string) int {
		return f.do(t, "DELETE", f.path("/chat?with="+with), "", who).Code
	}
	assert.Equal(t, http.StatusBadRequest, remove(f.member, userGRNOf("admin-sub").String()))
	assert.Equal(t, http.StatusNotFound, remove(f.admin, bot), "another's chat")
	assert.Equal(t, http.StatusNoContent, remove(f.member, bot))
	assert.Equal(t, http.StatusNotFound, remove(f.member, bot))
}

func TestChat_ASuggestionIsOnTheLatestPageOfItsPersonsOwnChatAndNoOther(t *testing.T) {
	f := newChatFixture(t)
	held := &chat.Suggestions{}
	f.server.WithSuggestions(held, nil)
	bot := "grn:" + f.slug + "/iam/bot/ops"
	me := userGRNOf("member-sub").String()
	f.say(t, f.member, bot, "hi")
	f.say(t, f.admin, bot, "hello")
	answer := f.botSays(bot, me, false, "pong", "")
	held.Hold(chat.Suggestion{
		Dialogue: chat.Dialogue{Org: orgGRNOf(f.slug).String(), Person: me, Bot: bot}, After: answer.ID, Text: "and the logs?",
	})
	page := func(who *http.Cookie, query string) apigen.ChatMessageList {
		rec := f.do(t, "GET", f.path("/chat/messages?with="+bot+query), "", who)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeBody[apigen.ChatMessageList](t, rec)
	}
	set := func(on string) {
		rec := f.do(t, "PATCH", f.path("/chat/settings?with="+bot), `{"suggest":`+on+`}`, f.member)
		require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	}

	mine := page(f.member, "")
	require.NotNil(t, mine.Suggestion)
	assert.Equal(t, "and the logs?", *mine.Suggestion)
	assert.True(t, *mine.Suggest, "on until turned off")
	assert.Nil(t, page(f.admin, "").Suggestion, "another member's chat with the same bot")
	older := page(f.member, "&pageSize=1")
	require.NotNil(t, older.NextPageToken)
	assert.Nil(t, page(f.member, "&pageSize=1&pageToken="+*older.NextPageToken).Suggestion, "an older page")

	set("false")
	off := page(f.member, "")
	assert.Nil(t, off.Suggestion)
	assert.False(t, *off.Suggest)
	set("true")
	assert.NotNil(t, page(f.member, "").Suggestion)

	f.say(t, f.member, bot, "one more thing")
	assert.Nil(t, page(f.member, "").Suggestion, "something was said since")
}

// toOther hands what one process announces to another's memory.
type toOther struct{ to *chat.Suggestions }

func (r toOther) Announce(_ context.Context, s chat.Suggestion) error {
	r.to.Hold(s)
	return nil
}

func TestChat_ADeletedChatsSuggestionIsForgottenByEveryProcessAndItsStopStays(t *testing.T) {
	f := newChatFixture(t)
	here, there := &chat.Suggestions{}, &chat.Suggestions{}
	f.server.WithSuggestions(here, toOther{to: there})
	bot := "grn:" + f.slug + "/iam/bot/ops"
	me := userGRNOf("member-sub").String()
	c := chat.Dialogue{Org: orgGRNOf(f.slug).String(), Person: me, Bot: bot}
	stop := func() int {
		return f.do(t, "PATCH", f.path("/chat/settings?with="+bot), `{"suggest":false}`, f.member).Code
	}
	suggest := func() bool {
		rec := f.do(t, "GET", f.path("/chat/messages?with="+bot), "", f.member)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return *decodeBody[apigen.ChatMessageList](t, rec).Suggest
	}

	require.Equal(t, http.StatusNoContent, stop(), "before the first message")
	assert.False(t, suggest())
	f.say(t, f.member, bot, "hi")
	there.Hold(chat.Suggestion{Dialogue: c, After: "answer", Text: "and the logs?"})

	require.Equal(t, http.StatusNoContent, f.do(t, "DELETE", f.path("/chat?with="+bot), "", f.member).Code)

	assert.Empty(t, there.After(c, "answer"), "the other process still holds it")
	f.say(t, f.member, bot, "again")
	assert.False(t, suggest(), "the deletion turned suggestions on again")
}
