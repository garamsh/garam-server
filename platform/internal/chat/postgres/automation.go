package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/automation"
	automationpg "github.com/garamsh/garam-server/platform/internal/automation/postgres"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/botswitch"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/chat/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Switches answers what holds a bot from work that starts by itself, and
// whether it is on a subscription, in tx.
type Switches interface {
	Held(ctx context.Context, tx pgx.Tx, keys seal.Keys, org, bot grn.GRN) (botswitch.Hold, error)
	OnSubscription(ctx context.Context, tx pgx.Tx, keys seal.Keys, org, bot grn.GRN) (bool, error)
}

// Automations writes the automations that come due into the chats of
// those who made them, and hands their turns to the bots.
type Automations struct {
	*automationpg.Store
	chat     *Store
	switches Switches
}

var _ automation.Starts = (*Automations)(nil)

// NewAutomations constructs it over the chats and the automations.
func NewAutomations(chats *Store, automations *automationpg.Store, switches Switches) *Automations {
	return &Automations{Store: automations, chat: chats, switches: switches}
}

// Start implements automation.Starts.
func (a *Automations) Start(ctx context.Context, d automation.Due, may bool) error {
	return a.chat.sealingTx(ctx, "start an automation", func(tx pgx.Tx, q *db.Queries, keys seal.Keys) error {
		if err := q.HoldBriefly(ctx); err != nil {
			return pgxerr.Classify(err, "bound a wait for a lock", nil, nil)
		}
		// The switches are asked first: a stop, and a deletion of the
		// organization, take it before all else.
		off, held, err := a.stands(ctx, tx, keys, d, may)
		if err != nil || held {
			return err
		}
		h, ok, err := automationpg.Hold(ctx, tx, d)
		if err != nil || !ok {
			return err
		}
		if off != "" {
			return h.TurnOff(ctx, off)
		}
		placed, err := q.IsClusterBot(ctx, db.IsClusterBotParams{OrgGrn: d.Org.String(), Who: d.Bot.String()})
		if err != nil {
			return pgxerr.Classify(err, "resolve cluster bot", nil, nil)
		}
		if h.LastWaits || !placed || d.Instruction == "" {
			return h.Next(ctx, false)
		}
		if err := began(ctx, q, keys, d); err != nil {
			return err
		}
		return h.Next(ctx, true)
	})
}

// stands answers why d is turned off in place of started, and whether a
// switch holds it.
func (a *Automations) stands(ctx context.Context, tx pgx.Tx, keys seal.Keys, d automation.Due, may bool) (automation.Off, bool, error) {
	held, err := a.switches.Held(ctx, tx, keys, d.Org, d.Bot)
	if err != nil {
		return "", false, err
	}
	if held == botswitch.HeldByBot {
		// A bot on a subscription is held as one that is switched off.
		subscribed, err := a.switches.OnSubscription(ctx, tx, keys, d.Org, d.Bot)
		if err != nil {
			return "", false, err
		}
		if subscribed {
			return automation.OffSubscription, false, nil
		}
	}
	if held != botswitch.HeldNone {
		return "", true, nil
	}
	off, err := automationpg.MakerStands(ctx, tx, d)
	if off == "" && !may {
		off = automation.OffMakerMayNot
	}
	return off, false, err
}

// began writes d's instruction into its maker's chat with the bot, and
// the bot's turn of it.
func began(ctx context.Context, q *db.Queries, keys seal.Keys, d automation.Due) error {
	id, err := uuid.Parse(d.ID)
	if err != nil {
		return errorx.Wrap(err, "start an automation", errorx.KindInternal)
	}
	p, err := written(ctx, keys, d.Instruction, db.InsertMessageParams{
		OrgGrn: d.Org.String(), SenderGrn: d.Maker.String(), RecipientGrn: d.Bot.String(),
	})
	if err != nil {
		return err
	}
	if err := q.LockOrgChat(ctx, d.Org.String()); err != nil {
		return pgxerr.Classify(err, "lock the organization's chat", nil, nil)
	}
	row, err := q.InsertMessage(ctx, p)
	if err != nil {
		return pgxerr.Classify(err, "post the message of an automation", nil, nil)
	}
	if err := unarchive(ctx, q, d.Org.String(), d.Maker.String(), d.Bot.String()); err != nil {
		return err
	}
	if err := q.InsertAutomationTurn(ctx, db.InsertAutomationTurnParams{
		OrgGrn: d.Org.String(), BotGrn: d.Bot.String(), AutomationID: pgtype.UUID{Bytes: id, Valid: true},
		MessageID: p.ID, MessageSeq: row.Seq.Int64,
	}); err != nil {
		return pgxerr.Classify(err, "keep the turn of an automation", nil, nil)
	}
	return pgxerr.Classify(q.NotifyChatTurns(ctx, d.Bot.String()), "announce chat turn", nil, nil)
}

// ClaimAutomation hands holder the oldest turn of an automation of bot
// that waited at least waited and did not begin, or answers
// chat.ErrNoTurn, as it does while a switch holds it or past a limit of l.
func (a *Automations) ClaimAutomation(ctx context.Context, bot grn.GRN, holder string, waited time.Duration, l botrun.Limits) (chat.Turn, error) {
	// Most polls find none, and ask no switch.
	if waits, err := a.chat.q.AutomationTurnWaits(ctx, bot.String()); err != nil {
		return chat.Turn{}, pgxerr.Classify(err, "read whether a turn of an automation waits", nil, nil)
	} else if !waits {
		return chat.Turn{}, chat.ErrNoTurn
	}
	turn, err := a.chat.claimNext(ctx, bot, claiming{
		holder: holder, kind: botrun.KindAutomation, waited: waited,
		first: func(tx pgx.Tx, keys seal.Keys) error {
			held, err := a.switches.Held(ctx, tx, keys, grn.Org(bot.Organization), bot)
			if err == nil && held != botswitch.HeldNone {
				err = chat.ErrNoTurn
			}
			return err
		},
		begin: func(tx pgx.Tx, q *db.Queries, row db.ClaimChatTurnRow) (string, bool, error) {
			marked, err := q.ChatMarked(ctx, db.ChatMarkedParams{OrgGrn: row.OrgGrn, PersonGrn: row.SenderGrn, BotGrn: bot.String()})
			if err != nil {
				return "", false, pgxerr.Classify(err, "read the mark of a conversation", nil, nil)
			}
			run, err := botrunpg.BeginAutomation(ctx, tx, row.OrgGrn, bot, row.ID, row.SenderGrn, marked, l)
			return run, marked, err
		},
	})
	if errorx.IsKind(err, errorx.KindOf(botrun.ErrTooMany)) {
		return chat.Turn{}, chat.ErrNoTurn
	}
	return turn, err
}
