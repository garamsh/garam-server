package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/automation"
	"github.com/garamsh/garam-server/platform/internal/automation/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Due implements automation.Starts.
func (s *Store) Due(ctx context.Context, after *automation.Due, most int) (out []automation.Due, err error) {
	const op = "read the automations that are due"
	p := db.DueParams{Most: int32(most)} //nolint:gosec // a page
	if after != nil {
		id, err := uuid.Parse(after.ID)
		if err != nil {
			return nil, errorx.Wrap(err, op, errorx.KindInternal)
		}
		p.AfterAt, p.AfterID = pgtype.Timestamptz{Time: after.At, Valid: true}, uid(id)
	}
	err = s.keys.SnapshotPages(ctx, op, func(tx pgx.Tx, keys seal.PageKeys) error {
		rows, err := db.New(tx).Due(ctx, p)
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		out = make([]automation.Due, len(rows))
		for i, row := range rows {
			out[i] = dueOf(ctx, keys, row)
		}
		return nil
	})
	return out, pgxerr.Classify(err, op, nil, nil)
}

func dueOf(ctx context.Context, keys seal.PageKeys, row db.BotAutomation) automation.Due {
	d := automation.Due{ID: uuid.UUID(row.ID.Bytes).String(), Version: int(row.Version), At: row.DueAt.Time}
	for _, one := range []struct {
		into *grn.GRN
		from string
	}{{&d.Org, row.OrgGrn}, {&d.Bot, row.BotGrn}, {&d.Maker, row.MakerGrn}} {
		if *one.into, d.Err = grn.Parse(one.from); d.Err != nil {
			d.Err = errorx.Wrap(d.Err, "read whose an automation is", errorx.KindInternal)
			return d
		}
	}
	words, err := wordsOf(ctx, keys, row)
	if !errors.Is(err, seal.ErrSealed) {
		d.Instruction, d.Err = words.Instruction, err
	}
	return d
}

// AllowOfRun answers what the automation that began the run of bot
// allows as it stands now: nothing where it is gone or off, as what a
// bot changed is until its maker saw it, and nil where none began the run.
func (s *Store) AllowOfRun(ctx context.Context, bot grn.GRN, run string) (out *automation.Allow, err error) {
	const op = "read what an automation allows"
	id, err := uuid.Parse(run)
	if err != nil {
		return nil, botrun.ErrNotFound
	}
	err = s.keys.SnapshotPages(ctx, op, func(tx pgx.Tx, keys seal.PageKeys) error {
		out = nil
		q := db.New(tx)
		of, err := q.AutomationOfRun(ctx, db.AutomationOfRunParams{ID: uid(id), BotGrn: bot.String()})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		out = &automation.Allow{}
		row, err := q.Find(ctx, db.FindParams{ID: of.AutomationID, OrgGrn: of.OrgGrn, BotGrn: bot.String()})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if !row.SwitchedOn {
			return nil
		}
		words, err := wordsOf(ctx, keys, row)
		if errors.Is(err, seal.ErrSealed) {
			return nil
		}
		out.Tools, out.Outputs = words.Allow.Tools, words.Allow.Outputs
		return err
	})
	if err != nil {
		return nil, pgxerr.Classify(err, op, nil, nil)
	}
	return out, nil
}

// MakerStands answers why what d's maker made may not run, in tx, which
// holds how they stand until it ends, and nothing where it may.
func MakerStands(ctx context.Context, tx pgx.Tx, d automation.Due) (automation.Off, error) {
	suspended, err := db.New(tx).HoldMaker(ctx, db.HoldMakerParams{OrgGrn: d.Org.String(), MakerGrn: d.Maker.String()})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return automation.OffMakerLeft, nil
	case err != nil:
		return "", pgxerr.Classify(err, "read how the maker of an automation stands", nil, nil)
	case suspended:
		return automation.OffMakerSuspended, nil
	}
	return "", nil
}

// Held is an automation that is due, held until the transaction ends.
type Held struct {
	q   *db.Queries
	row db.BotAutomation
	// LastWaits is that no process began its last turn.
	LastWaits bool
}

// Hold holds d in tx. It answers false where d was changed or started
// since it was read, or another process is at it.
func Hold(ctx context.Context, tx pgx.Tx, d automation.Due) (Held, bool, error) {
	h := Held{q: db.New(tx)}
	id, err := uuid.Parse(d.ID)
	if err != nil {
		return h, false, errorx.Wrap(err, "hold an automation that is due", errorx.KindInternal)
	}
	h.row, err = h.q.HoldDue(ctx, db.HoldDueParams{ID: uid(id), Version: int32(d.Version)}) //nolint:gosec // as it was read
	if errors.Is(err, pgx.ErrNoRows) {
		return h, false, nil
	}
	if err != nil {
		return h, false, pgxerr.Classify(err, "hold an automation that is due", nil, nil)
	}
	h.LastWaits, err = h.q.LastWaits(ctx, h.row.ID)
	return h, err == nil, pgxerr.Classify(err, "read the last turn of an automation", nil, nil)
}

// Next has it due at the first time of its schedule after now. ran is
// that it was started this time.
func (h Held) Next(ctx context.Context, ran bool) error {
	now, err := h.q.Now(ctx)
	if err != nil {
		return pgxerr.Classify(err, "read the time", nil, nil)
	}
	due, err := scheduleOf(h.row).Next(h.row.DueAt.Time, now.Time)
	if err != nil {
		return err
	}
	err = h.q.NextDue(ctx, db.NextDueParams{ID: h.row.ID, DueAt: pgtype.Timestamptz{Time: due, Valid: true}, Ran: ran})
	return pgxerr.Classify(err, "have an automation due again", nil, nil)
}

// TurnOff turns it off for why.
func (h Held) TurnOff(ctx context.Context, why automation.Off) error {
	return pgxerr.Classify(h.q.TurnOff(ctx, db.TurnOffParams{ID: h.row.ID, OffBecause: text(string(why))}),
		"turn an automation off", nil, nil)
}
