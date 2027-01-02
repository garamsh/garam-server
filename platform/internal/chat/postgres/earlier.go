package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/chat/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/grn"
)

var _ chat.History = (*Store)(nil)

// earlierRead bounds the bytes of bodies read for one answer, kept
// sealed. It holds more text than [chat.EarlierBytes] does, so an answer
// it cuts short is one the text cuts short too.
const earlierRead = 4 * chat.EarlierBytes

// Earlier implements chat.History. A message that does not open is left
// out and the answer says so.
func (s *Store) Earlier(ctx context.Context, bot grn.GRN, turn, claim string) (chat.Earlier, error) {
	id, err := uuid.Parse(turn)
	if err != nil {
		return chat.Earlier{}, chat.ErrNoTurn
	}
	var out chat.Earlier
	err = s.sealingTx(ctx, "read what was said before a turn", func(tx pgx.Tx, q *db.Queries, keys seal.Keys) error {
		turnID := pgtype.UUID{Bytes: id, Valid: true}
		held, err := q.TurnInHand(ctx, db.TurnInHandParams{ID: turnID, BotGrn: bot.String()})
		if err != nil {
			return pgxerr.Classify(err, "read a turn in hand", chat.ErrNoTurn, nil)
		}
		if uuidString(held.ClaimID) != claim {
			return chat.ErrStaleTurn
		}
		rows, err := q.EarlierMessages(ctx, db.EarlierMessagesParams{
			OrgGrn: held.OrgGrn, PersonGrn: held.SenderGrn, BotGrn: bot.String(),
			MessageSeq: held.MessageSeq, Max: chat.EarlierMessages + 1,
			Budget: earlierRead,
		})
		if err != nil {
			return pgxerr.Classify(err, "read what was said before a turn", nil, nil)
		}
		more := len(rows) > chat.EarlierMessages
		rows = rows[:min(len(rows), chat.EarlierMessages)]
		kept := make([]sealedtext.Kept, len(rows))
		for i, r := range rows {
			kept[i] = sealedtext.Kept{
				Place: messageAt(held.OrgGrn, r.ID, r.SenderGrn, r.RecipientGrn),
				Text:  sealedtext.Text{Plain: r.Body, Sealed: r.BodySealed, Version: r.KeyVersion},
			}
		}
		texts, err := sealedtext.Open(ctx, keys, kept...)
		if err != nil {
			return err
		}
		var said []chat.Uttered
		marked := false
		for i, r := range rows {
			if texts[i].Unreadable {
				more = true
				continue
			}
			said = append(said, chat.Uttered{Who: r.SenderGrn, At: r.SentAt.Time, Body: texts[i].Text})
			marked = marked || r.Outside
		}
		out = chat.SaidBefore(said, more)
		if !marked {
			return nil
		}
		// Marked words go to no run that cannot take their mark.
		took, err := botrunpg.MarkChat(ctx, tx, turnID)
		if err == nil && !took {
			err = chat.ErrNoTurn
		}
		return err
	})
	if err != nil {
		return chat.Earlier{}, err
	}
	return out, nil
}
