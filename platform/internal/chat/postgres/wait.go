package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/botswitch"
	botwaitpg "github.com/garamsh/garam-server/platform/internal/botwait/postgres"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/chat/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ClaimWait hands holder the oldest turn of a wait of bot that is due,
// waited at least waited since and did not begin, with who asked in the
// run that made it, or answers chat.ErrNoTurn, as it does while a switch
// holds it or past a limit of l.
func (a *Automations) ClaimWait(
	ctx context.Context, bot grn.GRN, holder string, waited time.Duration, l botrun.Limits,
) (chat.Turn, []string, error) {
	// Most polls find none, and ask no switch.
	if comes, err := botwaitpg.Comes(ctx, a.chat.pool, bot); err != nil {
		return chat.Turn{}, nil, err
	} else if !comes {
		return chat.Turn{}, nil, chat.ErrNoTurn
	}
	var turn chat.Turn
	var askers []string
	err := a.chat.sealingTx(ctx, "claim a turn of a wait", func(tx pgx.Tx, q *db.Queries, keys seal.Keys) error {
		// The switches are asked first: a deletion of the organization
		// takes it before all else.
		if held, err := a.switches.Held(ctx, tx, keys, grn.Org(bot.Organization), bot); err != nil {
			return err
		} else if held != botswitch.HeldNone {
			return chat.ErrNoTurn
		}
		if err := botwaitpg.StartDue(ctx, tx, bot); err != nil {
			return err
		}
		claim := uuid.New()
		row, err := q.ClaimWaitTurn(ctx, db.ClaimWaitTurnParams{
			ClaimID: pgtype.UUID{Bytes: claim, Valid: true}, Holder: pgtype.Text{String: holder, Valid: true},
			Lease: interval(chat.TurnLease), BotGrn: bot.String(), MaxAttempts: botrun.GivenAttempts, Waited: interval(waited),
		})
		if err != nil {
			return pgxerr.Classify(err, "claim a turn of a wait", chat.ErrNoTurn, nil)
		}
		turn = chat.Turn{
			ID: uuidString(row.ID), Cursor: claim.String(), Attempt: int(row.Attempts), Kind: chat.KindWait,
			Sender: row.SenderGrn, Message: uuidString(row.MessageID), SentAt: row.At.Time,
			Context: row.Conversation, Continued: true,
			Body: "[garam] The time you waited for has come. You set this wait at " +
				row.CreatedAt.Time.UTC().Format(time.RFC3339) + " for " + row.At.Time.UTC().Format(time.RFC3339) + ".",
		}
		marked := false
		if row.SenderGrn != "" {
			named, err := q.ChatContext(ctx, db.ChatContextParams{
				OrgGrn: row.OrgGrn, BotGrn: bot.String(), PersonGrn: row.SenderGrn, MessageSeq: row.MessageSeq,
			})
			if err != nil {
				return pgxerr.Classify(err, "name the turn's conversation", nil, nil)
			}
			turn.Context = uuidString(named.ID)
			if marked, err = q.ChatMarked(ctx, db.ChatMarkedParams{OrgGrn: row.OrgGrn, PersonGrn: row.SenderGrn, BotGrn: bot.String()}); err != nil {
				return pgxerr.Classify(err, "read the mark of a conversation", nil, nil)
			}
		}
		run, err := botrunpg.BeginWait(ctx, tx, row.OrgGrn, bot, row.ID, marked, l)
		if err != nil {
			return err
		}
		turn.Run, turn.Outside, askers = run.ID, run.Outside, run.Askers
		return nil
	})
	if errorx.IsKind(err, errorx.KindOf(botrun.ErrTooMany)) {
		err = chat.ErrNoTurn
	}
	if err != nil {
		return chat.Turn{}, nil, err
	}
	return turn, askers, nil
}
