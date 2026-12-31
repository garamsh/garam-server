package api_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam/lib/grn"
)

// memoryMailbox keeps the messages to bots in memory, the oldest first.
type memoryMailbox struct {
	messages []*message.Message
	taken    map[message.ID]bool
}

func (m *memoryMailbox) Waiting(_ context.Context, to grn.GRN, f listfilter.Filter) ([]*message.Message, error) {
	var out []*message.Message
	for _, x := range m.messages {
		if x.Recipient == to && !m.taken[x.ID] && len(out) < f.Limit && follows(x.CreatedAt, string(x.ID), f.After) {
			out = append(out, x)
		}
	}
	return out, nil
}

func (m *memoryMailbox) Received(_ context.Context, to grn.GRN, id message.ID) (*message.Message, error) {
	for _, x := range m.messages {
		if x.Recipient == to && x.ID == id {
			return x, nil
		}
	}
	return nil, message.ErrNoSuchMessage
}

func (m *memoryMailbox) Take(ctx context.Context, to grn.GRN, id message.ID) error {
	if _, err := m.Received(ctx, to, id); err != nil {
		return err
	}
	m.taken[id] = true
	return nil
}

// withMailbox gives b's server a mailbox that holds messages to the
// declared bot: of the registered one, of a bot of another organization,
// of one garam cannot vouch for and of a member that is no bot.
func withMailbox(b *mailingBots) *memoryMailbox {
	box := &memoryMailbox{taken: map[message.ID]bool{}}
	for i, m := range []message.Message{
		{ID: "in", Sender: b.bot, Author: message.AuthorSender, Body: "Ship it?"},
		{ID: "out", Sender: grn.New("another", "bot", "ada"), Author: message.AuthorSender, Body: "Hello."},
		{ID: "refusal", Sender: b.bot, Author: message.AuthorGaram, Body: "Not delivered."},
		{ID: "instance", Sender: grn.New(b.f.slug, "instance", "ada"), Author: message.AuthorSender, Body: "Up."},
	} {
		m.Recipient, m.CreatedAt = b.declaredBot, time.Unix(int64(10+i), 0).UTC()
		box.messages = append(box.messages, &m)
	}
	b.f.server.WithMailbox(box)
	return box
}

func TestBotMailbox_ABotReadsAndTakesItsMessagesWithItsMail(t *testing.T) {
	b := newMailingBots(t)
	box := withMailbox(b)
	rec := b.as(t, b.bot, "POST", "decl-1/mail", `{"body":"A mail."}`, message.ActionSend)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	list := func(rest string) apigen.BotMailList {
		rec := b.as(t, b.declaredBot, "GET", "decl-1/mail"+rest, "", message.ActionSend)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeBody[apigen.BotMailList](t, rec)
	}

	all := list("").Mail
	require.Len(t, all, 5)
	assert.Equal(t, "A mail.", all[0].Body, "the oldest first, whichever it came by")
	for i, want := range []apigen.BotMailStanding{apigen.BotMailStandingInOrg, apigen.BotMailStandingOutOfOrg, apigen.BotMailStandingUnknown, apigen.BotMailStandingInOrg} {
		got, m := all[i+1], box.messages[i]
		assert.Equal(t, string(m.ID), got.Id)
		assert.Equal(t, m.Sender.String(), got.Person)
		assert.Equal(t, m.Body, got.Body)
		assert.Equal(t, want, got.Standing, got.Id)
	}

	first := list("?pageSize=2")
	require.NotNil(t, first.NextPageToken)
	assert.Equal(t, all[:2], first.Mail)
	assert.Equal(t, all[2:4], list("?pageSize=2&pageToken="+*first.NextPageToken).Mail)

	rec = b.as(t, b.bot, "GET", b.slug+"/mail", "", message.ActionSend)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, decodeBody[apigen.BotMailList](t, rec).Mail, "another bot's messages are not its own")
	rec = b.as(t, b.bot, "POST", b.slug+"/mail/in/taking", "", message.ActionSend)
	assert.Equal(t, http.StatusNotFound, rec.Code)

	rec = b.as(t, b.declaredBot, "POST", "decl-1/mail/in/taking", "", message.ActionSend)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	left := list("").Mail
	require.Len(t, left, 4)
	assert.Equal(t, []string{all[0].Id, "out", "refusal", "instance"}, []string{left[0].Id, left[1].Id, left[2].Id, left[3].Id})
}

func TestBotMailbox_AnAnswerGoesAsMailToABotOfTheOrganizationAlone(t *testing.T) {
	b := newMailingBots(t)
	withMailbox(b)
	answer := func(id string) int {
		return b.as(t, b.declaredBot, "POST", "decl-1/mail/"+id+"/reply", `{"body":"Yes."}`, message.ActionSend).Code
	}

	assert.Equal(t, http.StatusConflict, answer("out"), "a bot of another organization")
	assert.Equal(t, http.StatusConflict, answer("refusal"), "a message garam wrote")
	assert.Equal(t, http.StatusConflict, answer("instance"), "one of the organization that is no bot")
	assert.Equal(t, http.StatusNotFound, answer("nothing"))
	b.refused = message.ActionSend
	assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, answer("in"), "it is asked as mail to that bot")
	assert.Empty(t, b.f.store.mail, "nothing was stored")

	b.refused = ""
	require.Equal(t, http.StatusCreated, answer("in"))
	require.Len(t, b.f.store.mail, 1)
	assert.Equal(t, b.bot, b.f.store.mail[0].Bot)
	assert.Equal(t, b.declaredBot, b.f.store.mail[0].Person)
	assert.Equal(t, "Yes.", b.f.store.mail[0].Body)
	assert.Equal(t, []grn.GRN{orgGRNOf(b.f.slug)}, b.f.store.owners, "recorded for the owner it answered for")
}
