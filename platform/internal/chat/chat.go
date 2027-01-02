// Package chat owns what the members and bots of an organization say to
// each other: a message, the conversations a participant takes part in,
// and how far each has read them (ADR-0274). A chat is between a person
// and a bot (ADR-0321): members reach each other by member mail and bots
// reach each other by messages, so no post goes from a member to a
// member, from a bot to a bot or to a group, and what was said to a
// group before stays to read.
//
// The model and its words are the desktop hub's chat (ADR-0219 decision
// 8, ADR-0264): a message has a sender, a recipient, a body, the
// message it answers and when it was sent, and a person and a bot are
// the same kind of participant, so garam.sh and the hub agree on what a
// chat is. What differs is who is asked: the organization's roles and
// groups decide who may read and write, where the hub asks its own
// participants.
package chat

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/naming"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Limits.
const (
	// MaxBodyBytes is the longest message.
	MaxBodyBytes = 32 << 10
	// PageSize bounds how many messages one page of a conversation
	// holds, and how many conversations one page of the list holds.
	PageSize = 50
	// MaxNameRunes is the longest name a person gives a chat.
	MaxNameRunes = 80
	// ForgetPageSize is how many names of deleted conversations one page
	// holds.
	ForgetPageSize = 100
)

// The columns a chat's sealed texts are bound to, which the store that
// writes them and the resealing name alike.
const (
	ColumnMessage  = "org_messages.body"
	ColumnChatName = "org_chat_settings.name"
)

// Sentinel errors. The codes are the desktop hub's where the hub has the
// same refusal.
var (
	ErrBody          = errorx.NewWithCode(errorx.KindInvalidArgument, "message.body_invalid", "a message is empty or longer than 32 KiB", nil)
	ErrEncoding      = errorx.NewWithCode(errorx.KindInvalidArgument, "message.encoding", "text is UTF-8 without control characters", nil)
	ErrRecipient     = errorx.NewWithCode(errorx.KindInvalidArgument, "message.recipient", "a message goes to a member, a bot or a group of the organization", nil)
	ErrSelf          = errorx.NewWithCode(errorx.KindInvalidArgument, "message.self", "a message goes to someone else", nil)
	ErrRepliedTo     = errorx.NewWithCode(errorx.KindInvalidArgument, "message.replied_to", "a reply answers a message of the same conversation", nil)
	ErrRequestReused = errorx.NewWithCode(errorx.KindAlreadyExists, "message.request_reused", "the request id names a message that says or answers something else", nil)
	ErrRequestID     = errorx.NewWithCode(errorx.KindInvalidArgument, "message.request_id", "a request id is 1 to 128 letters, digits and ._~-", nil)
	ErrNotInGroup    = errorx.NewWithCode(errorx.KindNotFound, "message.group_not_found", "group not found", nil)
	ErrNoPartner     = errorx.NewWithCode(errorx.KindNotFound, "message.participant_not_found", "member or bot not found", nil)
	ErrReadUpTo      = errorx.NewWithCode(errorx.KindInvalidArgument, "message.read_up_to", "a conversation is read up to one of its own messages", nil)
	ErrName          = errorx.NewWithCode(errorx.KindInvalidArgument, "message.chat_name", "a chat's name is at most 80 characters without control characters", nil)
	ErrNotBot        = errorx.NewWithCode(errorx.KindInvalidArgument, "message.chat_not_bot", "only a chat with a bot is deleted", nil)
	ErrNoChat        = errorx.NewWithCode(errorx.KindNotFound, "message.chat_not_found", "chat not found", nil)
	ErrEnds          = errorx.NewWithCode(errorx.KindInvalidArgument, "message.person_and_bot", "a chat is between a person and a bot: members reach each other by member mail and bots by messages", nil)
)

// Message is one thing a participant said to another or to a group.
// Sender and Recipient are the GRNs of a member, a bot, or, for a
// recipient, a group.
type Message struct {
	ID        string
	Sender    string
	Recipient string
	// ToGroup says Recipient is a group: everyone in it reads the
	// message.
	ToGroup bool
	Body    string
	// RepliedTo is the message this one answers, empty for none.
	RepliedTo string
	// Quoted is the message RepliedTo names, where it is read with
	// this one and still kept.
	Quoted *Quote
	SentAt time.Time
	// Card is the card this message answers, empty for none.
	Card string
	// Automation is the one garam wrote this message for as it came due,
	// empty for a message that was typed.
	Automation string
	// RequestID is the name its sender sent it with, set only where the
	// sender is the one reading it.
	RequestID string
	// Failure is what the task this answer of a bot's ended failed for,
	// nil where it did not or the bot did not say.
	Failure *Failure
}

// Failure is what a bot's task failed for (garam ADR-0491).
type Failure struct {
	// Reason is the bot's name of it, from an open enumeration.
	Reason string
	// Alone says that the bot had said nothing before: the message's body
	// is a sentence of the reason alone.
	Alone bool
}

var failureReason = regexp.MustCompile(`^[a-z][A-Za-z0-9]{0,31}$`)

// FailureOf is the failure a bot named with its answer, nil where reason
// is no name of one: an answer stands without it.
func FailureOf(reason string, alone bool) *Failure {
	if !failureReason.MatchString(reason) {
		return nil
	}
	return &Failure{Reason: reason, Alone: alone}
}

// Quote is the message another replies to.
type Quote struct {
	Sender string
	Body   string
	// Again says the reply has its sender and its whole body: it says
	// the message again and quotes what it quoted (garam ADR-0418).
	Again bool
	// Quoted is what the message said again quotes, nil where it quotes
	// nothing.
	Quoted *Said
}

// Said is who wrote a quoted message and what it said.
type Said struct {
	Sender string
	Body   string
}

// Conversation is the chat a participant has with another, or with a
// group: who that is, the last message either sent (none for a group
// nobody has written in) and how many messages the participant has not
// read.
type Conversation struct {
	With    string
	IsGroup bool
	Last    *Message
	Unread  int
	// Name is the participant's own name for the chat, empty where they
	// gave none.
	Name string
	// Archived says the participant put the chat away.
	Archived bool
	// Place is where it stands in its organization's list.
	Place listfilter.Cursor
}

// MessagePage is one page of a conversation, oldest first. Next is the
// token of the page of older messages, nil when there is none.
type MessagePage struct {
	Messages []Message
	Next     *string
}

// ConversationPage is one page of a participant's conversations, the
// latest first. Next is the token of the next page, nil on the last.
// Unread counts every conversation, not only the page.
type ConversationPage struct {
	Conversations []Conversation
	Next          *string
	Unread        int
}

// Draft is a message to be sent. To is a participant or a group.
type Draft struct {
	To        string
	Body      string
	RepliedTo string
	// RequestID, where the sender gave one, is its name for this one
	// message: sending it again under the name keeps it once.
	RequestID string
}

// Bot is a bot the organization placed on a cluster (ADR-0303): a live
// declaration of kind Bot on an instance of the organization, and where
// it runs.
type Bot struct {
	// GRN is `grn:<org>/iam/bot/<declaration id>`.
	GRN       string
	Name      string
	Namespace string
	// Instance is the GRN of the instance it is placed on, and
	// InstanceName what the organization calls it.
	Instance     string
	InstanceName string
	// Declared is the object its declaration holds.
	Declared json.RawMessage
	// Look is how a person chose to draw it, none where nobody did.
	Look botlook.Look
}

// Settings is what a person changes of one of their chats; a nil field
// stays as it is, and an empty name takes the name away.
type Settings struct {
	Name     *string
	Archived *bool
	// Suggest is whether the bot's answers come with a suggestion,
	// which they do until it is set false (ADR-0423).
	Suggest *bool
}

// SuggestOnly reports whether set says nothing but whether the answers
// of the bot with come with a suggestion, which a person may say before
// their chat holds a message.
func SuggestOnly(with string, set Settings) bool {
	return set.Suggest != nil && set.Name == nil && set.Archived == nil && IsBot(with)
}

// Party is who a conversation is with, as the organization names them.
type Party struct {
	// Name is empty where they have none to show.
	Name string
	// Teams are the groups they are a member of, by name. A group has
	// none.
	Teams []Team
	// Gone is a bot the organization no longer has, whose Name is the
	// one it had.
	Gone bool
}

// Team is a group by the organization's name for it.
type Team struct {
	GRN  string
	Name string
}

// Store keeps the organizations' chats. Every read and write is of one
// organization, and one organization's participant never reaches
// another's.
type Store interface {
	// Suggests answers whether me has the answers of bot come with a
	// suggestion.
	Suggests(ctx context.Context, org grn.GRN, me, bot string) (bool, error)
	// Participant answers whether who is a member, a bot, an active
	// registered bot or a bot placed on a cluster of the organization.
	Participant(ctx context.Context, org grn.GRN, who string) (bool, error)
	// ClusterBot answers whether who is a bot placed on a cluster of the
	// organization, which a member writes to only where `iam:bot.chat`
	// on it allows them.
	ClusterBot(ctx context.Context, org grn.GRN, who string) (bool, error)
	// Bots answers the bots placed on the organization's clusters,
	// sorted by the instance's name, then namespace and name.
	Bots(ctx context.Context, org grn.GRN) ([]Bot, error)
	// InGroup answers whether group is a group of the organization with
	// member in it.
	InGroup(ctx context.Context, org grn.GRN, group, member string) (bool, error)
	// HasDirectChat answers whether me and peer have written to each
	// other: a conversation with a peer who has since left stays theirs
	// to read.
	HasDirectChat(ctx context.Context, org grn.GRN, me, peer string) (bool, error)
	// Post keeps d from sender, which the caller has checked, and answers
	// ErrEnds for one that is not between a person and a bot. Within one
	// organization the messages are kept in the order they commit.
	Post(ctx context.Context, org grn.GRN, sender string, toGroup bool, d Draft) (Message, error)
	// Conversations answers a page of the chats me takes part in, the
	// latest first: each with a participant who wrote to or was written
	// to by me, and each group me is in. p's cursor is one a page of
	// this list answered; another is listfilter.ErrToken.
	Conversations(ctx context.Context, org grn.GRN, me string, p listfilter.Page) (ConversationPage, error)
	// Parties answers who each of with is in the organization, by its
	// GRN.
	Parties(ctx context.Context, org grn.GRN, with []string) (map[string]Party, error)
	// Messages answers a page of the conversation of me with peer, the
	// latest, or the one older than the page p's cursor names.
	Messages(ctx context.Context, org grn.GRN, me, peer string, isGroup bool, p listfilter.Page) (MessagePage, error)
	// Read marks the conversation read up to the message upTo, never
	// back; a message that is not of the conversation is ErrReadUpTo.
	Read(ctx context.Context, org grn.GRN, me, peer string, isGroup bool, upTo string) error
	// SetSettings keeps what me calls the chat with with and whether it
	// is archived; a with me has no chat with is ErrNoChat.
	SetSettings(ctx context.Context, org grn.GRN, me, with string, s Settings) error
	// Delete removes for good what me and bot said to each other, me's
	// settings of the chat and the read marks, and keeps the name of
	// their conversation as one the bot's process has to forget, all or
	// none of it (ADR-0413). Without a message between them it is
	// ErrNoChat.
	Delete(ctx context.Context, org grn.GRN, me, bot string) error
}

// Name answers s as the name of a chat, without the space around it,
// or why it cannot be kept.
func Name(s string) (string, error) {
	s = strings.TrimSpace(s)
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > MaxNameRunes {
		return "", ErrName
	}
	if err := naming.Check(s); err != nil {
		return "", err
	}
	return s, nil
}

// IsBot says who names a bot.
func IsBot(who string) bool {
	g, err := grn.Parse(who)
	return err == nil && g.Service == "iam" && g.ServiceType == "bot"
}

// Ends checks that a message from sender to to has a person on exactly
// one of its two ends and goes to no group (ADR-0321), and answers
// ErrEnds otherwise.
func Ends(sender, to string, toGroup bool) error {
	if toGroup || Person(sender) == Person(to) {
		return ErrEnds
	}
	return nil
}

// Person says who names a member, a user of garam.
func Person(who string) bool {
	g, err := grn.Parse(who)
	return err == nil && g.Service == "iam" && g.ServiceType == "user"
}

var requestIDs = regexp.MustCompile(`^[A-Za-z0-9._~-]{1,128}$`)

// RequestID answers s as the name a sender gave a message, or why it
// cannot be one.
func RequestID(s string) (string, error) {
	if !requestIDs.MatchString(s) {
		return "", ErrRequestID
	}
	return s, nil
}

// Body answers s as a message's body, or why it cannot be kept.
func Body(s string) (string, error) {
	if !utf8.ValidString(s) || strings.ContainsFunc(s, func(r rune) bool {
		return r < 0x20 && r != '\n' && r != '\t' && r != '\r' || r == 0x7f
	}) {
		return "", ErrEncoding
	}
	if strings.TrimSpace(s) == "" || len(s) > MaxBodyBytes {
		return "", ErrBody
	}
	return s, nil
}
