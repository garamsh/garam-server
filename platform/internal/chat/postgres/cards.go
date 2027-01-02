package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/automation"
	automationpg "github.com/garamsh/garam-server/platform/internal/automation/postgres"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/chat/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/card"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Cards keeps the cards of bots' chats, their words sealed under the
// organization's space key: a card under its conversation's key, and the
// message an answer adds as every message is.
type Cards struct{ keys sealedtext.KeySpace }

var _ chat.Cards = (*Cards)(nil)

// NewCards constructs the store of the cards.
func NewCards(keys sealedtext.KeySpace) *Cards { return &Cards{keys: keys} }

// sealedCard is what of a card is sealed, as one value.
type sealedCard struct {
	Message  string        `json:"message"`
	Choices  []card.Choice `json:"choices"`
	Context  string        `json:"context,omitempty"`
	Multiple bool          `json:"multiple,omitempty"`
	Facts    []card.Fact   `json:"facts,omitempty"`
	Answer   *card.Answer  `json:"answer,omitempty"`
	Targets  []string      `json:"targets,omitempty"`
	Owner    string        `json:"owner,omitempty"`
	Task     string        `json:"task,omitempty"`
	Question string        `json:"question,omitempty"`

	Automation        string `json:"automation,omitempty"`
	AutomationVersion int    `json:"automationVersion,omitempty"`
}

func (w *Cards) run(ctx context.Context, what string, fn func(q *db.Queries, keys seal.Keys) error) error {
	return w.keys.WithSpaceKeys(ctx, what, func(t pgx.Tx, keys seal.Keys) error {
		return fn(db.New(t), keys)
	})
}

// draftOf names the automation that c shows.
func draftOf(c chat.Card) automationpg.Draft {
	return automationpg.Draft{ID: c.Automation, Org: c.Org.String(), Bot: c.Bot, Maker: c.Person}
}

// asItStands makes an open card of an automation that of the one there
// is now, and reports whether it was of another. A card of one that is
// gone, or that its maker turned on, is taken back.
func asItStands(ctx context.Context, t pgx.Tx, c *chat.Card) (bool, error) {
	if c.Kind != chat.KindAutomation || c.State != card.StateOpen {
		return false, nil
	}
	version, waits, err := automationpg.DraftVersion(ctx, t, draftOf(*c))
	if err != nil {
		return false, err
	}
	if !waits {
		c.State = card.StateWithdrawn
		return false, nil
	}
	was := c.Revision
	c.AutomationVersion = version
	c.Revision = card.Revision(c.Card, c.Effect())
	return c.Revision != was, nil
}

// Turn implements chat.Cards.
func (w *Cards) Turn(ctx context.Context, bot grn.GRN) (chat.CardTurn, error) {
	var out chat.CardTurn
	err := w.run(ctx, "find the turn of a card", func(q *db.Queries, _ seal.Keys) error {
		rows, err := q.CardTurns(ctx, bot.String())
		if err != nil {
			return pgxerr.Classify(err, "read a bot's turns", nil, nil)
		}
		if len(rows) != 1 {
			return chat.ErrNoCardTurn
		}
		org, err := grn.Parse(rows[0].OrgGrn)
		if err != nil {
			return errorx.Wrap(err, "read a turn's organization", errorx.KindInternal)
		}
		out = chat.CardTurn{ID: uuidString(rows[0].ID), Org: org, Person: rows[0].SenderGrn, Message: uuidString(rows[0].MessageID)}
		return nil
	})
	return out, err
}

// Askers implements chat.Cards.
func (w *Cards) Askers(ctx context.Context, org, bot grn.GRN) ([]string, error) {
	var out []string
	err := w.run(ctx, "find who a bot's turns are of", func(q *db.Queries, _ seal.Keys) error {
		var err error
		out, err = q.TurnAskers(ctx, db.TurnAskersParams{BotGrn: bot.String(), OrgGrn: org.String()})
		return pgxerr.Classify(err, "read who a bot's turns are of", nil, nil)
	})
	return out, err
}

// Admit implements chat.Cards. Ask counts again under the lock.
func (w *Cards) Admit(ctx context.Context, bot grn.GRN) error {
	return w.run(ctx, "count a bot's cards", func(q *db.Queries, _ seal.Keys) error {
		return admitCard(ctx, q, bot.String())
	})
}

func admitCard(ctx context.Context, q *db.Queries, bot string) error {
	span := pgtype.Interval{Microseconds: time.Minute.Microseconds(), Valid: true}
	made, err := q.CardsSince(ctx, db.CardsSinceParams{BotGrn: bot, Span: span})
	if err != nil {
		return pgxerr.Classify(err, "count a bot's cards", nil, nil)
	}
	if made >= chat.CardsPerMinute {
		return chat.ErrCardRate
	}
	return nil
}

// Drawing implements chat.Cards.
func (w *Cards) Drawing(ctx context.Context, org grn.GRN, person, question string) (string, error) {
	var bot string
	err := w.run(ctx, "read the card of a question", func(q *db.Queries, _ seal.Keys) error {
		row, err := q.OpenCardOfQuestion(ctx, db.OpenCardOfQuestionParams{
			OrgGrn: org.String(), QuestionID: pgtype.Text{String: question, Valid: true}, PersonGrn: person,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		bot = row.BotGrn
		return pgxerr.Classify(err, "read the card of a question", nil, nil)
	})
	return bot, err
}

// Asked implements chat.Cards.
func (w *Cards) Asked(ctx context.Context, turn string) (bool, error) {
	id, err := uuid.Parse(turn)
	if err != nil {
		return false, chat.ErrNoCardTurn
	}
	var asked bool
	err = w.run(ctx, "read a turn's card", func(q *db.Queries, _ seal.Keys) error {
		asked, err = q.TurnHasCard(ctx, pgtype.UUID{Bytes: id, Valid: true})
		return pgxerr.Classify(err, "read a turn's card", nil, nil)
	})
	return asked, err
}

// Ask implements chat.Cards.
func (w *Cards) Ask(ctx context.Context, turn chat.CardTurn, c chat.Card) error {
	turnID, err := uuid.Parse(turn.ID)
	if err != nil {
		return chat.ErrNoCardTurn
	}
	id, err := uuid.Parse(c.ID)
	if err != nil {
		return errorx.Wrap(err, "read a card's ID", errorx.KindInternal)
	}
	org, bot := turn.Org.String(), c.Bot
	c.Org, c.Person = turn.Org, turn.Person
	return w.keys.WithSpaceKeys(ctx, "ask with a card", func(t pgx.Tx, keys seal.Keys) error {
		q := db.New(t)
		tid := pgtype.UUID{Bytes: turnID, Valid: true}
		if _, err := q.LockCardTurn(ctx, db.LockCardTurnParams{BotGrn: bot, ID: tid}); err != nil {
			return pgxerr.Classify(err, "lock the turn of a card", chat.ErrNoCardTurn, nil)
		}
		if err := q.LockOrgChat(ctx, org); err != nil {
			return pgxerr.Classify(err, "lock the organization's chat", nil, nil)
		}
		asked, err := q.TurnHasCard(ctx, tid)
		if err != nil {
			return pgxerr.Classify(err, "read a turn's card", nil, nil)
		}
		if asked {
			return chat.ErrCardAsked
		}
		if err := admitCard(ctx, q, bot); err != nil {
			return err
		}
		shows, err := holdShown(ctx, t, c)
		if err != nil {
			return err
		}
		if err := q.WithdrawOpenCards(ctx, db.WithdrawOpenCardsParams{OrgGrn: org, BotGrn: bot, PersonGrn: turn.Person}); err != nil {
			return pgxerr.Classify(err, "take back the open card", nil, nil)
		}
		conversation, err := q.ConversationID(ctx, db.ConversationIDParams{OrgGrn: org, BotGrn: bot, PersonGrn: turn.Person})
		if err != nil {
			return pgxerr.Classify(err, "read a conversation", chat.ErrNoCardTurn, nil)
		}
		sealed, version, err := sealCard(ctx, keys, org, uuidString(conversation), c)
		if err != nil {
			return err
		}
		err = q.InsertCard(ctx, db.InsertCardParams{
			ID: pgtype.UUID{Bytes: id, Valid: true}, OrgGrn: org, BotGrn: bot, PersonGrn: turn.Person, TurnID: tid,
			Kind: string(c.Kind), Revision: c.Revision, Sealed: sealed, KeyVersion: version,
			QuestionID: pgtype.Text{String: c.Question, Valid: c.Question != ""}, AutomationID: shows,
		})
		return pgxerr.Classify(err, "keep a card", nil, chat.ErrCardAsked)
	})
}

// holdShown holds the automation that c shows until the transaction
// ends, and answers it. One that its maker turned on or deleted since it
// was named is automation.ErrNotFound.
func holdShown(ctx context.Context, t pgx.Tx, c chat.Card) (pgtype.UUID, error) {
	if c.Kind != chat.KindAutomation {
		return pgtype.UUID{}, nil
	}
	id, err := uuid.Parse(c.Automation)
	if err != nil {
		return pgtype.UUID{}, automation.ErrNotFound
	}
	waits, err := automationpg.HoldDraft(ctx, t, draftOf(c))
	if err == nil && !waits {
		err = automation.ErrNotFound
	}
	return pgtype.UUID{Bytes: id, Valid: err == nil}, err
}

func sealCard(ctx context.Context, keys seal.Keys, org, conversation string, c chat.Card) ([]byte, int32, error) {
	plain, err := json.Marshal(sealedCard{
		Message: c.Message, Context: c.Context, Choices: c.Choices, Multiple: c.Multiple, Facts: c.Facts, Answer: c.Answer,
		Targets: c.Targets, Owner: c.Owner, Task: c.Task, Question: c.Question,
		Automation: c.Automation, AutomationVersion: c.AutomationVersion,
	})
	if err != nil {
		return nil, 0, errorx.Wrap(err, "write a card", errorx.KindInternal)
	}
	key, err := keys.Write(ctx, seal.Owner{GRN: org})
	if err != nil {
		return nil, 0, err
	}
	page, err := key.Derive(seal.Conversations, conversation)
	if err != nil {
		return nil, 0, err
	}
	sealed, err := page.Seal(seal.Place{Column: chat.ColumnCard, Row: c.ID}, plain)
	if err != nil {
		return nil, 0, err
	}
	return sealed, page.Version(), nil
}

// cardRow is a card's row with its turn's message and its
// conversation, as every read of one answers it.
type cardRow = db.ReadCardRow

func openCard(ctx context.Context, keys seal.Keys, r cardRow) (chat.Card, error) {
	id := uuidString(r.ID)
	key, err := keys.Version(ctx, seal.Owner{GRN: r.OrgGrn}, r.KeyVersion)
	if err != nil {
		return chat.Card{}, err
	}
	page, err := key.Derive(seal.Conversations, uuidString(r.Conversation))
	if err != nil {
		return chat.Card{}, err
	}
	plain, err := page.Open(seal.Place{Column: chat.ColumnCard, Row: id}, r.Sealed)
	if err != nil {
		return chat.Card{}, err
	}
	var s sealedCard
	if err := json.Unmarshal(plain, &s); err != nil {
		// The decoder's error may quote what was sealed.
		return chat.Card{}, errorx.New(errorx.KindInternal, "a card does not read")
	}
	return cardOf(r, s)
}

// cardOf is the card a row and what was sealed in it make.
func cardOf(r cardRow, s sealedCard) (chat.Card, error) {
	org, err := grn.Parse(r.OrgGrn)
	if err != nil {
		return chat.Card{}, errorx.Wrap(err, "read a card's organization", errorx.KindInternal)
	}
	return chat.Card{
		Card: card.Card{
			ID: uuidString(r.ID), Kind: card.Kind(r.Kind), Message: s.Message, Context: s.Context, Choices: s.Choices, Multiple: s.Multiple, Facts: s.Facts,
			Revision: r.Revision, State: card.State(r.State), Answer: s.Answer, AskedAt: r.AskedAt.Time,
		},
		Org: org, Bot: r.BotGrn, Person: r.PersonGrn, Turn: uuidString(r.TurnMessageID),
		CardKept: chat.CardKept{
			Targets: s.Targets, Owner: s.Owner, Task: s.Task, Question: s.Question,
			Automation: s.Automation, AutomationVersion: s.AutomationVersion,
		},
	}, nil
}

// unreadable logs, by its ID alone, a card that does not open where it
// stands, and answers whether err is that. Reading many cards goes on
// past one; reading or answering it alone stays refused, so that nothing
// is saved over what is sealed.
func unreadable(ctx context.Context, err error, r cardRow) bool {
	if !errors.Is(err, seal.ErrSealed) {
		return false
	}
	slog.ErrorContext(ctx, "a sealed text does not open",
		slog.String("column", chat.ColumnCard), slog.String("id", uuidString(r.ID)))
	return true
}

// Card implements chat.Cards.
func (w *Cards) Card(ctx context.Context, org grn.GRN, person, id string) (chat.Card, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return chat.Card{}, chat.ErrNoCard
	}
	var out chat.Card
	err = w.keys.WithSpaceKeys(ctx, "read a card", func(t pgx.Tx, keys seal.Keys) error {
		row, err := db.New(t).ReadCard(ctx, db.ReadCardParams{OrgGrn: org.String(), PersonGrn: person, ID: pgtype.UUID{Bytes: u, Valid: true}})
		if err != nil {
			return pgxerr.Classify(err, "read a card", chat.ErrNoCard, nil)
		}
		if out, err = openCard(ctx, keys, row); err != nil {
			return err
		}
		_, err = asItStands(ctx, t, &out)
		return err
	})
	return out, err
}

// Answer implements chat.Cards.
func (w *Cards) Answer(ctx context.Context, a chat.CardAnswer) (chat.Card, *chat.Message, error) {
	u, err := uuid.Parse(a.ID)
	if err != nil {
		return chat.Card{}, nil, chat.ErrNoCard
	}
	id := pgtype.UUID{Bytes: u, Valid: true}
	org := a.Org.String()
	var out chat.Card
	var said *chat.Message
	var refused error
	err = w.keys.WithSpaceKeys(ctx, "answer a card", func(t pgx.Tx, keys seal.Keys) error {
		q := db.New(t)
		out, said, refused = chat.Card{}, nil, nil
		// The key may have to be waited for, so it is taken before the
		// lock, as a post takes it.
		if _, err := keys.Write(ctx, seal.Owner{GRN: org}); err != nil {
			return err
		}
		// The organization's chat is locked before the card, as the
		// deletion of a chat takes them, and between the two the
		// automation the card shows, so that what is pressed is the one
		// that was seen.
		if err := q.LockOrgChat(ctx, org); err != nil {
			return pgxerr.Classify(err, "lock the organization's chat", nil, nil)
		}
		shows, err := q.CardShows(ctx, db.CardShowsParams{OrgGrn: org, PersonGrn: a.Person, ID: id})
		if err != nil {
			return pgxerr.Classify(err, "read what a card shows", chat.ErrNoCard, nil)
		}
		if shows.AutomationID.Valid {
			if _, err := automationpg.HoldDraft(ctx, t, automationpg.Draft{
				ID: uuidString(shows.AutomationID), Org: org, Bot: shows.BotGrn, Maker: a.Person,
			}); err != nil {
				return err
			}
		}
		if _, err := q.LockCard(ctx, db.LockCardParams{OrgGrn: org, PersonGrn: a.Person, ID: id}); err != nil {
			return pgxerr.Classify(err, "lock a card", chat.ErrNoCard, nil)
		}
		row, err := q.ReadCard(ctx, db.ReadCardParams{OrgGrn: org, PersonGrn: a.Person, ID: id})
		if err != nil {
			return pgxerr.Classify(err, "read a card", chat.ErrNoCard, nil)
		}
		cur, err := openCard(ctx, keys, row)
		if err != nil {
			return err
		}
		if cur.Task != "" {
			return chat.ErrCardTask
		}
		changed, err := asItStands(ctx, t, &cur)
		if err != nil {
			return err
		}
		if a.Facts != nil && cur.State == card.StateOpen {
			cur.Facts = a.Facts
			cur.Revision = card.Revision(cur.Card, cur.Effect())
			changed = cur.Revision != row.Revision
		}
		answered, err := cur.Answered(a.Revision, a.Answer)
		if err == nil && cur.Kind == card.KindContact && a.Answer.Pick != "" && cur.Fact(card.FactName, a.Answer.Pick) == "" {
			// The bot may no longer name whom the button is of.
			err = card.ErrChanged
		}
		if err != nil {
			out, refused = cur, cardRefusal(err)
			if !changed {
				return nil
			}
			// The card is drawn anew from what garam now says.
			return saveCard(ctx, q, keys, uuidString(row.Conversation), cur)
		}
		cur.Card = answered
		if cur.Kind == chat.KindAutomation && a.Answer.Action != card.Cancel {
			if err := automationpg.Shown(ctx, t, draftOf(cur), a.Answer.Action == card.Accept); err != nil {
				return err
			}
		}
		var message pgtype.UUID
		if a.GoesOn {
			if said, message, err = say(ctx, q, keys, a.Org, a.Person, cur.Bot, cur.Said(*cur.Answer)); err != nil {
				return err
			}
			said.Card = cur.ID
		}
		if err := saveCard(ctx, q, keys, uuidString(row.Conversation), cur); err != nil {
			return err
		}
		out = cur
		err = q.SetCardAnswered(ctx, db.SetCardAnsweredParams{AnswerMessageID: message, ID: id})
		return pgxerr.Classify(err, "keep a card's answer", nil, nil)
	})
	if err != nil {
		return chat.Card{}, nil, err
	}
	return out, said, refused
}

// cardRefusal is the chat's refusal of what lib/card refuses.
func cardRefusal(err error) error {
	switch {
	case errors.Is(err, card.ErrAnswered):
		return chat.ErrCardAnswered
	case errors.Is(err, card.ErrWithdrawn):
		return chat.ErrCardWithdrawn
	case errors.Is(err, card.ErrChanged):
		return chat.ErrCardChanged
	case errors.Is(err, card.ErrAnswer):
		return chat.ErrCardAnswer
	}
	return err
}

func saveCard(ctx context.Context, q *db.Queries, keys seal.Keys, conversation string, c chat.Card) error {
	sealed, version, err := sealCard(ctx, keys, c.Org.String(), conversation, c)
	if err != nil {
		return err
	}
	u, err := uuid.Parse(c.ID)
	if err != nil {
		return errorx.Wrap(err, "read a card's ID", errorx.KindInternal)
	}
	err = q.SaveCard(ctx, db.SaveCardParams{Sealed: sealed, KeyVersion: version, Revision: c.Revision, ID: pgtype.UUID{Bytes: u, Valid: true}})
	return pgxerr.Classify(err, "keep a card", nil, nil)
}

// say adds the person's message to their chat with bot, sealed, and the
// bot's turn of it, as a post does.
func say(ctx context.Context, q *db.Queries, keys seal.Keys, org grn.GRN, person, bot, body string) (*chat.Message, pgtype.UUID, error) {
	p, err := written(ctx, keys, body, db.InsertMessageParams{OrgGrn: org.String(), SenderGrn: person, RecipientGrn: bot})
	if err != nil {
		return nil, pgtype.UUID{}, err
	}
	row, err := q.InsertMessage(ctx, p)
	if err != nil {
		return nil, pgtype.UUID{}, pgxerr.Classify(err, "post message", nil, nil)
	}
	if err := unarchive(ctx, q, org.String(), person, bot); err != nil {
		return nil, pgtype.UUID{}, err
	}
	if err := addTurn(ctx, q, org, person, bot, p.ID, row.Seq.Int64); err != nil {
		return nil, pgtype.UUID{}, err
	}
	return &chat.Message{ID: uuidString(p.ID), Sender: person, Recipient: bot, Body: body, SentAt: row.SentAt.Time}, p.ID, nil
}

// TaskAnswered goes on in the chat where person answered the question
// of a task that a card draws: their message and the bot's turn, in the
// transaction t that keeps the answer. Only an answer of a person who
// may still chat with the bot goes on ([chat.WithGoingOn]).
func TaskAnswered(ctx context.Context, t pgx.Tx, keys seal.Keys, org grn.GRN, person, question, said string) error {
	if !chat.GoesOn(ctx) {
		return nil
	}
	q := db.New(t)
	if _, err := keys.Write(ctx, seal.Owner{GRN: org.String()}); err != nil {
		return err
	}
	if err := q.LockOrgChat(ctx, org.String()); err != nil {
		return pgxerr.Classify(err, "lock the organization's chat", nil, nil)
	}
	row, err := q.OpenCardOfQuestion(ctx, db.OpenCardOfQuestionParams{
		OrgGrn: org.String(), QuestionID: pgtype.Text{String: question, Valid: true}, PersonGrn: person,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return pgxerr.Classify(err, "read the card of a question", nil, nil)
	}
	_, message, err := say(ctx, q, keys, org, person, row.BotGrn, said)
	if err != nil {
		return err
	}
	err = q.SetCardAnswered(ctx, db.SetCardAnsweredParams{AnswerMessageID: message, ID: row.ID})
	return pgxerr.Classify(err, "keep a card's answer", nil, nil)
}

// Of implements chat.Cards.
func (w *Cards) Of(ctx context.Context, org grn.GRN, person, bot string, open bool, after listfilter.Cursor, limit int) ([]chat.Card, error) {
	params := db.ListCardsParams{
		OrgGrn: org.String(), PersonGrn: person, BotGrn: bot, OpenOnly: open, Max: int32(limit), //nolint:gosec // bounded by the route
	}
	if !after.IsZero() {
		at, err := time.Parse(time.RFC3339Nano, after.Key)
		if err != nil {
			return nil, listfilter.ErrToken
		}
		params.BeforeAt, params.BeforeID = pgtype.Timestamptz{Time: at, Valid: true}, after.ID
	}
	var out []chat.Card
	err := w.keys.WithSpaceKeys(ctx, "list cards", func(t pgx.Tx, keys seal.Keys) error {
		out = nil
		rows, err := db.New(t).ListCards(ctx, params)
		if err != nil {
			return pgxerr.Classify(err, "list cards", nil, nil)
		}
		for _, r := range rows {
			c, err := openCard(ctx, keys, cardRow(r))
			if unreadable(ctx, err, cardRow(r)) {
				// It is listed with none of its words.
				c, err = cardOf(cardRow(r), sealedCard{})
			}
			if err == nil {
				_, err = asItStands(ctx, t, &c)
			}
			if err != nil {
				return err
			}
			out = append(out, c)
		}
		return nil
	})
	return out, err
}

// Note implements chat.Cards.
func (w *Cards) Note(ctx context.Context, org grn.GRN, message string) (string, error) {
	u, err := uuid.Parse(message)
	if err != nil {
		return "", nil
	}
	id := pgtype.UUID{Bytes: u, Valid: true}
	var note string
	err = w.run(ctx, "read the card of a turn", func(q *db.Queries, keys seal.Keys) error {
		note = ""
		row, err := q.CardAnsweredBy(ctx, db.CardAnsweredByParams{OrgGrn: org.String(), MessageID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			waits, err := q.CardWaitsBeside(ctx, db.CardWaitsBesideParams{OrgGrn: org.String(), MessageID: id})
			if waits {
				note = chat.NoteWaits
			}
			return pgxerr.Classify(err, "read an open card", nil, nil)
		}
		if err != nil {
			return pgxerr.Classify(err, "read the card of an answer", nil, nil)
		}
		c, err := openCard(ctx, keys, cardRow(row))
		if unreadable(ctx, err, cardRow(row)) {
			return nil
		}
		if err != nil {
			return err
		}
		note = c.Note()
		return nil
	})
	return note, err
}
