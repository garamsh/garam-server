package postgres

import (
	"context"
	"errors"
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

// ClaimWait hands holder the turn of the wait of bot that came due first,
// at least waited since, and did not begin, or answers chat.ErrNoTurn, as
// it does while a switch holds it or past a limit of l. One past the
// limit of who asked is passed over for the next.
func (a *Automations) ClaimWait(
	ctx context.Context, bot grn.GRN, holder string, waited time.Duration, l botrun.Limits,
) (chat.Waited, error) {
	// Most polls find none, and ask no switch.
	if comes, err := botwaitpg.Comes(ctx, a.chat.pool, bot); err != nil {
		return chat.Waited{}, err
	} else if !comes {
		return chat.Waited{}, chat.ErrNoTurn
	}
	var out chat.Waited
	err := a.chat.sealingTx(ctx, "claim a turn of a wait", func(tx pgx.Tx, _ *db.Queries, keys seal.Keys) error {
		// The switches are asked first: a deletion of the organization
		// takes it before all else.
		if held, err := a.switches.Held(ctx, tx, keys, grn.Org(bot.Organization), bot); err != nil {
			return err
		} else if held != botswitch.HeldNone {
			return chat.ErrNoTurn
		}
		if err := botrunpg.HoldTasksOfWaits(ctx, tx, bot); err != nil {
			return err
		}
		if err := botwaitpg.StartDue(ctx, tx, bot); err != nil {
			return err
		}
		passed := []pgtype.UUID{}
		for {
			var turn pgtype.UUID
			err := pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) (err error) {
				out, turn, err = claimWait(ctx, tx, bot, holder, waited, passed, l)
				return err
			})
			var limited *botrun.Limited
			if !errors.As(err, &limited) || limited.Err != botrun.ErrTooManyAsked {
				return err
			}
			passed = append(passed, turn)
		}
	})
	if errorx.IsKind(err, errorx.KindOf(botrun.ErrTooMany)) {
		err = chat.ErrNoTurn
	}
	if err != nil {
		return chat.Waited{}, err
	}
	return out, nil
}

// claimWait hands holder one turn but none of passed, and answers which
// it tried.
func claimWait(
	ctx context.Context, tx pgx.Tx, bot grn.GRN, holder string, waited time.Duration, passed []pgtype.UUID, l botrun.Limits,
) (chat.Waited, pgtype.UUID, error) {
	q, claim := db.New(tx), uuid.New()
	row, err := q.ClaimWaitTurn(ctx, db.ClaimWaitTurnParams{
		ClaimID: pgtype.UUID{Bytes: claim, Valid: true}, Holder: pgtype.Text{String: holder, Valid: true},
		Lease: interval(chat.TurnLease), BotGrn: bot.String(), MaxAttempts: botrun.GivenAttempts, Waited: interval(waited),
		Passed: passed,
	})
	if err != nil {
		return chat.Waited{}, row.ID, pgxerr.Classify(err, "claim a turn of a wait", chat.ErrNoTurn, nil)
	}
	turn := chat.Turn{
		ID: uuidString(row.ID), Cursor: claim.String(), Attempt: int(row.Attempts), Kind: chat.KindWait,
		Sender: row.SenderGrn, Message: uuidString(row.MessageID), SentAt: row.At.Time,
		Body: "[garam] The time you waited for has come. You set this wait at " +
			row.CreatedAt.Time.UTC().Format(time.RFC3339) + " for " + row.At.Time.UTC().Format(time.RFC3339) + ".",
	}
	marked := false
	if row.SenderGrn != "" {
		named, err := q.ChatContext(ctx, db.ChatContextParams{
			OrgGrn: row.OrgGrn, BotGrn: bot.String(), PersonGrn: row.SenderGrn, MessageSeq: row.MessageSeq,
		})
		if err != nil {
			return chat.Waited{}, row.ID, pgxerr.Classify(err, "name the turn's conversation", nil, nil)
		}
		turn.Context, turn.Continued = uuidString(named.ID), true
		if marked, err = q.ChatMarked(ctx, db.ChatMarkedParams{OrgGrn: row.OrgGrn, PersonGrn: row.SenderGrn, BotGrn: bot.String()}); err != nil {
			return chat.Waited{}, row.ID, pgxerr.Classify(err, "read the mark of a conversation", nil, nil)
		}
	}
	run, err := botrunpg.BeginWait(ctx, tx, row.OrgGrn, bot, row.ID, marked, l)
	if err != nil {
		return chat.Waited{}, row.ID, err
	}
	turn.Run, turn.Outside = run.ID, run.Outside
	if row.SenderGrn == "" {
		turn.Context, turn.Continued = run.Conversation, run.Continued
	}
	return chat.Waited{Turn: turn, Askers: run.Askers, Task: run.Task, Since: run.Since}, row.ID, nil
}
