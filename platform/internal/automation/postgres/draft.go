package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/automation"
	"github.com/garamsh/garam-server/platform/internal/automation/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/grn"
)

// Draft names an automation that a bot made or changed for its maker.
type Draft struct {
	ID       string
	Org, Bot string
	Maker    string
}

// Drafted implements automation.Store.
func (s *Store) Drafted(ctx context.Context, org, bot, maker grn.GRN, id, run string) (version int, err error) {
	err = s.keys.SnapshotPages(ctx, "read a bot's draft", func(tx pgx.Tx, _ seal.PageKeys) error {
		at, err := uuid.Parse(id)
		if err != nil {
			return automation.ErrNotFound
		}
		row, err := db.New(tx).DraftVersion(ctx, db.DraftVersionParams{
			ID: uid(at), OrgGrn: org.String(), BotGrn: bot.String(), MakerGrn: maker.String(),
		})
		if err != nil {
			return pgxerr.Classify(err, "read a bot's draft", automation.ErrNotFound, nil)
		}
		if uuid.UUID(row.DraftedIn.Bytes).String() != run {
			return automation.ErrNotFound
		}
		version = int(row.Version)
		return nil
	})
	return version, err
}

// DraftVersion answers the version of d in the transaction tx, and no
// one where d is gone or its maker turned it on.
func DraftVersion(ctx context.Context, tx pgx.Tx, d Draft) (version int, waits bool, err error) {
	id, err := uuid.Parse(d.ID)
	if err != nil {
		return 0, false, nil
	}
	row, err := db.New(tx).DraftVersion(ctx, db.DraftVersionParams{ID: uid(id), OrgGrn: d.Org, BotGrn: d.Bot, MakerGrn: d.Maker})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return int(row.Version), err == nil, pgxerr.Classify(err, "read a bot's draft", nil, nil)
}

// HoldDraft is [DraftVersion] of a draft that stays as it is until tx
// ends. It is held before the card that shows it is, as what changes one
// takes its card back.
func HoldDraft(ctx context.Context, tx pgx.Tx, d Draft) (waits bool, err error) {
	id, err := uuid.Parse(d.ID)
	if err != nil {
		return false, nil
	}
	_, err = db.New(tx).HoldDraft(ctx, db.HoldDraftParams{ID: uid(id), OrgGrn: d.Org, BotGrn: d.Bot, MakerGrn: d.Maker})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, pgxerr.Classify(err, "hold a bot's draft", nil, nil)
}

// Shown does in the transaction tx what its maker pressed on the card
// of d: turned on it runs, and declined it is deleted where the bot made
// it in the run that drafted it, and stays off otherwise.
func Shown(ctx context.Context, tx pgx.Tx, d Draft, on bool) error {
	const op = "answer a bot's draft"
	id, err := uuid.Parse(d.ID)
	if err != nil {
		return automation.ErrNotFound
	}
	q := db.New(tx)
	// The caller holds it, as the version the maker saw.
	row, err := q.HoldDraft(ctx, db.HoldDraftParams{ID: uid(id), OrgGrn: d.Org, BotGrn: d.Bot, MakerGrn: d.Maker})
	if err != nil {
		return pgxerr.Classify(err, op, automation.ErrNotFound, nil)
	}
	switch {
	case on:
		due, err := dueAfterNow(ctx, q, scheduleOf(row))
		if err != nil {
			return err
		}
		return pgxerr.Classify(q.TurnOnDraft(ctx, db.TurnOnDraftParams{ID: row.ID, DueAt: due}), op, nil, nil)
	case row.DraftedNew:
		return pgxerr.Classify(q.Delete(ctx, row.ID), op, nil, nil)
	}
	return nil
}
