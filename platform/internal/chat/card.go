package chat

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/card"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// KindAutomation is a card that shows an automation the bot made or
// changed for who is asked (garam ADR-0481 decision 13).
const KindAutomation card.Kind = "automation"

// ColumnCard is what a card's sealed value is bound to (ADR-0418
// decision 2), which the store and the resealing name alike.
const ColumnCard = "bot_chat_cards.sealed"

// The bounds of cards.
const (
	// CardsPerMinute is how many cards one bot makes in a minute.
	CardsPerMinute = 10
	// CardsPage is how many cards one page holds.
	CardsPage = 50
)

// Facts garam says of a contact, beside [card.FactName].
const FactAffiliation = "affiliation"

// The refusals of a card. No message holds a word of one.
var (
	ErrNoCardTurn = errorx.NewWithCode(errorx.KindFailedPrecondition, "chat.no_turn",
		"the bot is not working on a chat turn", nil)
	ErrCardAsked = errorx.NewWithCode(errorx.KindFailedPrecondition, "chat.asked",
		"this turn already asked with a card", nil)
	ErrCardRate = errorx.NewWithCode(errorx.KindResourceExhausted, "chat.card_rate",
		"a bot asks at most 10 cards a minute", nil)
	ErrNoCard   = errorx.NewWithCode(errorx.KindNotFound, "chat.card_not_found", "card not found", nil)
	ErrCardTask = errorx.NewWithCode(errorx.KindInvalidArgument, "chat.card_task",
		"this asks about a task and is answered on the task", nil)
	ErrCardAnswered = errorx.NewWithCode(errorx.KindFailedPrecondition, "chat.answered",
		"this was already answered", nil)
	ErrCardWithdrawn = errorx.NewWithCode(errorx.KindFailedPrecondition, "chat.card_withdrawn",
		"the bot asked again and took this one back", nil)
	ErrCardChanged = errorx.NewWithCode(errorx.KindAborted, "chat.card_changed",
		"what this asks has changed: look at it again", nil)
	ErrCardDraft = errorx.NewWithCode(errorx.KindInvalidArgument, "chat.card_draft",
		"a card asks with a choose card's 1 to 6 labels, a contact card's 1 to 6 contacts or an automation, within their limits", nil)
	ErrCardAnswer = errorx.NewWithCode(errorx.KindInvalidArgument, "chat.card_answer",
		"an answer accepts with one of the card's buttons or 1 to 2000 characters, or declines or closes it", nil)
)

// CardTurn is the chat turn a bot is working on, which a card is asked
// under.
type CardTurn struct {
	ID      string
	Org     grn.GRN
	Person  string
	Message string
}

// Card is a card garam keeps (ADR-0432), with whose it is and what
// garam reads a press by.
type Card struct {
	card.Card
	Org    grn.GRN
	Bot    string
	Person string
	// Turn is the identifier of the message whose turn asked.
	Turn string
	CardKept
}

// CardKept is what a card keeps beside what is shown, sealed with it.
type CardKept struct {
	// Targets are the IDs of a contact card's choices, by place, and
	// Owner is whom the bot acted for when it asked, as whom the
	// targets are looked up again.
	Targets []string
	Owner   string
	// Task and Question name the task's question a card draws, empty
	// for a card that draws none. That question is the record.
	Task     string
	Question string
	// Automation is the one a card of KindAutomation shows, as it was at
	// AutomationVersion.
	Automation        string
	AutomationVersion int
}

// Effect is what a press does, which the revision covers.
func (c Card) Effect() []byte {
	does := append([]string{c.Task, c.Question}, c.Targets...)
	if c.Automation != "" {
		does = append(does, c.Automation, strconv.Itoa(c.AutomationVersion))
	}
	return []byte(strings.Join(does, "\n"))
}

// Answered is the card as a answers it, or lib/card's refusal. Accepting
// an automation is a press alone, of no button and with no words.
func (c Card) Answered(revision string, a card.Answer) (card.Card, error) {
	if c.Kind != KindAutomation {
		return card.Answered(c.Card, revision, a)
	}
	bare := a
	if a.Action == card.Accept {
		// lib/card knows no kind that is accepted so.
		bare.Action = card.Decline
	}
	out, err := card.Answered(c.Card, revision, bare)
	if err == nil {
		out.Answer = &a
	}
	return out, err
}

// Fact is what garam says of the choice in place of, empty where it
// says nothing.
func (c Card) Fact(name, of string) string {
	for _, f := range c.Facts {
		if f.Name == name && f.Of == of {
			return f.Value
		}
	}
	return ""
}

// Said is the message a person's answer adds to the chat, in words, so
// that an app that draws no card still reads right.
func (c Card) Said(a card.Answer) string {
	switch {
	case a.Action == card.Decline:
		return "I declined."
	case a.Action == card.Cancel:
		return "I closed the card."
	case c.Kind == KindAutomation:
		return "I turned it on."
	case len(a.Picks) > 1:
		var titles []string
		for _, one := range c.Choices {
			if slices.Contains(a.Picks, one.Const) {
				titles = append(titles, one.Title)
			}
		}
		return strings.Join(titles, ", ")
	case a.Pick == "":
		return a.Words
	}
	if c.Kind == card.KindContact {
		return c.Fact(card.FactName, a.Pick)
	}
	for _, one := range c.Choices {
		if one.Const == a.Pick {
			return one.Title
		}
	}
	return "I answered."
}

// Note is garam's line to the bot on the answer a turn carries. What
// the bot wrote is quoted as its own words.
func (c Card) Note() string {
	asked := "\nYour question, in your own words:\n> " + strings.ReplaceAll(c.Message, "\n", "\n> ")
	if c.Task != "" {
		return "This is their answer to what you asked on your task " + c.Task +
			". The task keeps it: read the task." + asked
	}
	const head = "This is their answer to the card you asked with. "
	a := c.Answer
	switch {
	case a == nil:
		return head + asked
	case c.Kind == KindAutomation && a.Action == card.Accept:
		return head + "They turned the automation on." + asked
	case c.Kind == KindAutomation && a.Action == card.Decline:
		return head + "They declined it. The automation is deleted where you had just made it, and off where you had changed it." + asked
	case a.Action == card.Decline:
		return head + "They declined it." + asked
	case a.Action == card.Cancel:
		return head + "They closed it without answering." + asked
	case len(a.Picks) > 1:
		return head + "They pressed the buttons in places " + strings.Join(a.Picks, ", ") + "." + asked
	case a.Pick == "":
		return head + "They answered in their own words, which follow." + asked
	}
	i, err := strconv.Atoi(a.Pick)
	if err == nil && c.Kind == card.KindContact && i >= 0 && i < len(c.Targets) {
		return head + "They picked: " + a.Pick + " " + c.Targets[i] +
			"\nPicking a recipient approves no send." + asked
	}
	return head + "They pressed the button in place " + a.Pick + "." + asked
}

// NoteWaits is garam's line to the bot where a message was written
// beside a card that is still open (ADR-0432 decision 7).
const NoteWaits = "The card you asked earlier still waits for their answer."

// CardAnswer is a person's answer to a card.
type CardAnswer struct {
	Org    grn.GRN
	Person string
	ID     string
	// Revision is the one the person was shown.
	Revision string
	Answer   card.Answer
	// Facts are the card's facts as they are now, nil where garam says
	// nothing of its choices.
	Facts []card.Fact
	// GoesOn says the person may still chat with the bot: the answer
	// adds their message and begins a turn.
	GoesOn bool
}

// Cards keeps the cards of a bot's chats, their words sealed under the
// organization's space key. Every one of its methods answers an error
// of errorx.KindUnavailable where that key cannot be had, and then
// keeps nothing.
type Cards interface {
	// Turn answers the one chat turn bot is working on, or
	// ErrNoCardTurn where there is none, or more than one.
	Turn(ctx context.Context, bot grn.GRN) (CardTurn, error)
	// Askers answers who wrote the chat turns bot holds in org and has
	// not answered, each once and two at most (ADR-0434).
	Askers(ctx context.Context, org, bot grn.GRN) ([]string, error)
	// Admit refuses the card past what bot makes in a minute.
	Admit(ctx context.Context, bot grn.GRN) error
	// Asked says whether the turn made its card.
	Asked(ctx context.Context, turn string) (bool, error)
	// Ask keeps c under the turn, taking back the conversation's open
	// card. ErrNoCardTurn where the turn is no longer the one in hand,
	// ErrCardAsked where it has its card, and ErrCardRate past what the
	// bot makes in a minute.
	Ask(ctx context.Context, turn CardTurn, c Card) error
	// Card answers the card id of person in org, or ErrNoCard.
	Card(ctx context.Context, org grn.GRN, person, id string) (Card, error)
	// Answer keeps the answer and, where it goes on, adds the person's
	// message and the bot's turn, all or none. Beside a refusal that is
	// of the card's own state it answers the card as it stands.
	Answer(ctx context.Context, a CardAnswer) (Card, *Message, error)
	// Of answers the cards of person's chat with bot, the latest first,
	// after the cursor and up to limit, open ones alone where open says
	// so. An empty bot is every chat of theirs.
	Of(ctx context.Context, org grn.GRN, person, bot string, open bool, after listfilter.Cursor, limit int) ([]Card, error)
	// Drawing answers the bot of person's open card that draws the
	// task's question, empty where none does.
	Drawing(ctx context.Context, org grn.GRN, person, question string) (string, error)
	// Note answers garam's line for the turn of the message, empty for
	// none.
	Note(ctx context.Context, org grn.GRN, message string) (string, error)
}

// CardCursor is the cursor after c in the order Of answers.
func CardCursor(c Card) listfilter.Cursor {
	return listfilter.At(c.AskedAt, c.ID)
}

type goesOnKey struct{}

// WithGoingOn marks ctx as one of a person who may still chat with the
// bot that asked: answering a task's question a card draws then goes on
// in the chat (ADR-0432 decision 8).
func WithGoingOn(ctx context.Context) context.Context {
	return context.WithValue(ctx, goesOnKey{}, true)
}

// GoesOn says whether ctx is one [WithGoingOn] marked.
func GoesOn(ctx context.Context) bool {
	ok, _ := ctx.Value(goesOnKey{}).(bool)
	return ok
}
