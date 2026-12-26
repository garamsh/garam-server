package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/botwork"
	"github.com/garamsh/garam-server/platform/internal/botwork/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/document/seal"
	"github.com/garamsh/garam/lib/grn"
)

// ownedBots splits the bots r names into those its owner owns and the
// rest.
func ownedBots(ctx context.Context, q *db.Queries, r botwork.Report) (map[grn.GRN]bool, []grn.GRN, error) {
	var personal, registered []string
	for _, n := range r.Changes {
		if botrecord.IsPersonal(n.Bot) {
			personal = append(personal, n.Bot.String())
		} else {
			registered = append(registered, n.Bot.String())
		}
	}
	mine := map[string]bool{}
	if len(personal) > 0 {
		got, err := q.OwnedPersonalBots(ctx, db.OwnedPersonalBotsParams{OwnerGrn: r.Owner.String(), Bots: personal})
		if err != nil {
			return nil, nil, classify(err, "read a person's bots")
		}
		for _, g := range got {
			mine[g] = true
		}
	}
	if len(registered) > 0 {
		got, err := q.OwnedRegisteredBots(ctx, db.OwnedRegisteredBotsParams{OwnerGrn: r.Owner.String(), Bots: registered})
		if err != nil {
			return nil, nil, classify(err, "read a person's registered bots")
		}
		for _, g := range got {
			mine[g] = true
		}
	}
	owned, seen := map[grn.GRN]bool{}, map[grn.GRN]bool{}
	var refused []grn.GRN
	for _, n := range r.Changes {
		switch {
		case mine[n.Bot.String()]:
			owned[n.Bot] = true
		case !seen[n.Bot]:
			refused = append(refused, n.Bot)
		}
		seen[n.Bot] = true
	}
	return owned, refused, nil
}

// keep seals one name and writes its row. The end of a work no row is
// held of is not kept, and the hour of an end counts from when it was
// first taken.
func keep(ctx context.Context, q *db.Queries, keys seal.PageKeys, pc pgtype.UUID, owner grn.GRN,
	n botwork.Named, now time.Time) error {
	held, err := q.HeldName(ctx, db.HeldNameParams{SessionID: pc, EntryID: n.ID})
	fresh := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !fresh {
		return classify(err, "read a work name")
	}
	row := db.KeepNameParams{
		RowID: held.RowID, SessionID: pc, EntryID: n.ID, OwnerGrn: owner.String(), BotGrn: n.Bot.String(),
		State: string(n.State), StartedAt: held.StartedAt,
	}
	if fresh {
		if n.State != botwork.Running {
			return nil
		}
		row.RowID = pgtype.UUID{Bytes: uuid.New(), Valid: true}
		row.StartedAt = stamp(n.StartedAt)
	}
	if n.State != botwork.Running {
		row.EndedAt, row.EndedTakenAt = held.EndedAt, held.EndedTakenAt
		if !row.EndedTakenAt.Valid {
			row.EndedAt, row.EndedTakenAt = stamp(*n.EndedAt), stamp(now)
		}
	}
	id := uuid.UUID(row.RowID.Bytes).String()
	page, err := keys.Write(ctx, seal.Owner{GRN: owner.String(), Person: true}, id)
	if err != nil {
		return err
	}
	row.KeyVersion = page.Version()
	if row.NameSealed, err = page.Seal(place(owner.String(), row.BotGrn, id), []byte(n.Name)); err != nil {
		return err
	}
	return classify(q.KeepName(ctx, row), "keep a work name")
}

// place binds a name to its owner, its bot and its row.
func place(owner, bot, row string) seal.Place {
	return seal.Place{Column: botwork.ColumnName, Row: owner + " " + bot + " " + row}
}
