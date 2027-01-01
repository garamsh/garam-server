// Package postgres keeps the automations of clusters' bots in PostgreSQL.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/automation"
	"github.com/garamsh/garam-server/platform/internal/automation/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Keys runs a transaction with the keys the words are sealed under,
// SnapshotPages one that only reads.
type Keys interface {
	WithPages(ctx context.Context, what string, fn func(t pgx.Tx, keys seal.PageKeys) error) error
	SnapshotPages(ctx context.Context, what string, fn func(t pgx.Tx, keys seal.PageKeys) error) error
}

// Store implements automation.Store.
type Store struct{ keys Keys }

var _ automation.Store = (*Store)(nil)

// New constructs the store. keys derive as [seal.Words] does.
func New(keys Keys) *Store { return &Store{keys: keys} }

// Make implements automation.Store.
func (s *Store) Make(ctx context.Context, d automation.Draft) (out automation.Automation, err error) {
	const op = "make an automation"
	id, err := uuid.Parse(d.ID)
	if err != nil {
		return out, errorx.New(errorx.KindInvalidArgument, "id is a UUID")
	}
	if d.Schedule, err = d.Schedule.Check(); err != nil {
		return out, err
	}
	if d.Words, err = d.Words.Check(); err != nil {
		return out, err
	}
	err = s.keys.WithPages(ctx, op, func(tx pgx.Tx, keys seal.PageKeys) error {
		q := db.New(tx)
		if err := q.LockOfMaker(ctx, db.LockOfMakerParams{BotGrn: d.Bot.String(), MakerGrn: d.Maker.String()}); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if _, err := q.HoldBot(ctx, db.HoldBotParams{OrgGrn: d.Org.String(), BotID: d.Bot.Identifier, BotGrn: d.Bot.String()}); err != nil {
			return pgxerr.Classify(err, "hold a bot's declaration", automation.ErrNotFound, nil)
		}
		run, err := turnOf(ctx, q, d.Run, d.Bot, d.Maker)
		if err != nil {
			return err
		}
		switch there, err := q.FindAnywhere(ctx, uid(id)); {
		case err == nil && (there.OrgGrn != d.Org.String() || there.BotGrn != d.Bot.String() || there.MakerGrn != d.Maker.String()):
			return automation.ErrID
		case err == nil:
			out, err = opened(ctx, keys, there, automation.Viewer{Who: d.Maker, Own: true})
			return err
		case !errors.Is(err, pgx.ErrNoRows):
			return pgxerr.Classify(err, op, nil, nil)
		}
		n, err := q.OfMaker(ctx, db.OfMakerParams{BotGrn: d.Bot.String(), MakerGrn: d.Maker.String()})
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if n >= automation.MaxPerMaker {
			return automation.ErrTooMany
		}
		p := db.InsertParams{
			ID: uid(id), OrgGrn: d.Org.String(), BotGrn: d.Bot.String(), MakerGrn: d.Maker.String(),
			SwitchedOn: d.On && !run.Valid, DraftedIn: run,
		}
		p.Every, p.IntervalN, p.AtTime, p.Days, p.TimeZone = columnsOf(d.Schedule)
		if p.Words, p.KeyVersion, err = sealed(ctx, keys, d.Org, rowOf(d.Org, id.String(), d.Bot, d.Maker), id.String(), d.Words); err != nil {
			return err
		}
		if run.Valid {
			p.OffBecause = text(string(automation.OffNotShown))
		}
		if p.SwitchedOn {
			if p.DueAt, err = dueAfterNow(ctx, q, d.Schedule); err != nil {
				return err
			}
		}
		row, err := q.Insert(ctx, p)
		if err != nil {
			return pgxerr.Classify(err, op, nil, automation.ErrID)
		}
		out, err = opened(ctx, keys, row, automation.Viewer{Who: d.Maker, Own: true})
		return err
	})
	return out, pgxerr.Classify(err, op, nil, nil)
}

// turnOf answers run as the row names it, held at a turn of the maker's
// own, and nothing where there is no run.
func turnOf(ctx context.Context, q *db.Queries, run string, bot, maker grn.GRN) (pgtype.UUID, error) {
	if run == "" {
		return pgtype.UUID{}, nil
	}
	id, err := uuid.Parse(run)
	if err != nil {
		return pgtype.UUID{}, automation.ErrMaker
	}
	own, err := q.HoldMakersTurn(ctx, db.HoldMakersTurnParams{MakerGrn: maker.String(), ID: uid(id), BotGrn: bot.String()})
	if err != nil {
		return pgtype.UUID{}, pgxerr.Classify(err, "hold the run a bot is at", automation.ErrMaker, nil)
	}
	if !own {
		return pgtype.UUID{}, automation.ErrMaker
	}
	return uid(id), nil
}

func dueAfterNow(ctx context.Context, q *db.Queries, s automation.Schedule) (pgtype.Timestamptz, error) {
	now, err := q.Now(ctx)
	if err != nil {
		return pgtype.Timestamptz{}, pgxerr.Classify(err, "read the time", nil, nil)
	}
	due, err := s.Next(now.Time, now.Time)
	return pgtype.Timestamptz{Time: due, Valid: err == nil}, err
}

// List implements automation.Store.
func (s *Store) List(ctx context.Context, org, bot grn.GRN, v automation.Viewer, f listfilter.Filter) (out []automation.Automation, err error) {
	const op = "list a bot's automations"
	p := db.ListParams{
		OrgGrn: org.String(), BotGrn: bot.String(), Configures: v.Configures,
		Most: pgtype.Int4{Int32: int32(f.Limit), Valid: f.Limit > 0},
	}
	if v.Own {
		p.Own = v.Who.String()
	}
	if !f.After.IsZero() {
		at, err := f.After.Time()
		if err != nil {
			return nil, err
		}
		id, err := uuid.Parse(f.After.ID)
		if err != nil {
			return nil, listfilter.ErrToken
		}
		p.BeforeAt, p.BeforeID = pgtype.Timestamptz{Time: at, Valid: true}, uid(id)
	}
	err = s.keys.SnapshotPages(ctx, op, func(tx pgx.Tx, keys seal.PageKeys) error {
		rows, err := db.New(tx).List(ctx, p)
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		out = make([]automation.Automation, len(rows))
		for i, row := range rows {
			if out[i], err = opened(ctx, keys, row, v); err != nil {
				return err
			}
		}
		return nil
	})
	return out, pgxerr.Classify(err, op, nil, nil)
}

// Find implements automation.Store.
func (s *Store) Find(ctx context.Context, org, bot grn.GRN, id string, v automation.Viewer) (out automation.Automation, err error) {
	const op = "read an automation"
	at, err := uuid.Parse(id)
	if err != nil {
		return out, automation.ErrNotFound
	}
	err = s.keys.SnapshotPages(ctx, op, func(tx pgx.Tx, keys seal.PageKeys) error {
		row, err := db.New(tx).Find(ctx, db.FindParams{ID: uid(at), OrgGrn: org.String(), BotGrn: bot.String()})
		if err != nil {
			return pgxerr.Classify(err, op, automation.ErrNotFound, nil)
		}
		out, err = opened(ctx, keys, row, v)
		return err
	})
	return out, pgxerr.Classify(err, op, nil, nil)
}

// lock holds one that v sees, or answers ErrNotFound.
func lock(ctx context.Context, q *db.Queries, org, bot grn.GRN, id string, v automation.Viewer) (db.BotAutomation, grn.GRN, error) {
	at, err := uuid.Parse(id)
	if err != nil {
		return db.BotAutomation{}, grn.GRN{}, automation.ErrNotFound
	}
	row, err := q.Lock(ctx, db.LockParams{ID: uid(at), OrgGrn: org.String(), BotGrn: bot.String()})
	if err != nil {
		return row, grn.GRN{}, pgxerr.Classify(err, "hold an automation", automation.ErrNotFound, nil)
	}
	maker, err := grn.Parse(row.MakerGrn)
	if err != nil {
		return row, maker, errorx.Wrap(err, "read whose an automation is", errorx.KindInternal)
	}
	if !v.Sees(maker) {
		return row, maker, automation.ErrNotFound
	}
	return row, maker, nil
}

// Change implements automation.Store.
func (s *Store) Change(ctx context.Context, c automation.Change) (out automation.Automation, err error) {
	const op = "change an automation"
	if c.Schedule != nil {
		checked, err := c.Schedule.Check()
		if err != nil {
			return out, err
		}
		c.Schedule = &checked
	}
	err = s.keys.WithPages(ctx, op, func(tx pgx.Tx, keys seal.PageKeys) error {
		q := db.New(tx)
		// The run is held before the automation, as Make holds them.
		run, err := turnOf(ctx, q, c.Run, c.Bot, c.By.Who)
		if err != nil {
			return err
		}
		row, maker, err := lock(ctx, q, c.Org, c.Bot, c.ID, c.By)
		if err != nil {
			return err
		}
		if err := c.Allowed(maker); err != nil {
			return err
		}
		if int(row.Version) != c.Version {
			return automation.ErrChanged
		}
		p, changed, err := after(ctx, q, keys, row, maker, c, run)
		if err != nil {
			return err
		}
		if changed {
			if row, err = q.Update(ctx, p); err != nil {
				return pgxerr.Classify(err, op, nil, nil)
			}
			if err := recordByAnother(ctx, q, c.Org, c.Bot, maker, c.By); err != nil {
				return err
			}
		}
		out, err = opened(ctx, keys, row, c.By)
		return err
	})
	return out, pgxerr.Classify(err, op, nil, nil)
}

// after is row as c leaves it, and whether that is another.
func after(ctx context.Context, q *db.Queries, keys seal.PageKeys, row db.BotAutomation, maker grn.GRN, c automation.Change, run pgtype.UUID) (db.UpdateParams, bool, error) {
	p := db.UpdateParams{
		ID: row.ID, Every: row.Every, IntervalN: row.IntervalN, AtTime: row.AtTime, Days: row.Days, TimeZone: row.TimeZone,
		SwitchedOn: row.SwitchedOn, OffBecause: row.OffBecause, DueAt: row.DueAt, Words: row.Words, KeyVersion: row.KeyVersion,
		DraftedIn: row.DraftedIn, DraftedNew: row.DraftedNew,
	}
	changed := false
	schedule := scheduleOf(row)
	if c.Schedule != nil {
		changed, schedule = true, *c.Schedule
		p.Every, p.IntervalN, p.AtTime, p.Days, p.TimeZone = columnsOf(schedule)
	}
	if c.Instruction != nil || c.Allow != nil {
		words, err := wordsOf(ctx, keys, row)
		if err != nil {
			return p, false, err
		}
		if c.Instruction != nil {
			words.Instruction = *c.Instruction
		}
		if c.Allow != nil {
			words.Allow = *c.Allow
		}
		if words, err = words.Check(); err != nil {
			return p, false, err
		}
		id := uuid.UUID(row.ID.Bytes).String()
		if p.Words, p.KeyVersion, err = sealed(ctx, keys, c.Org, rowOf(c.Org, id, c.Bot, maker), id, words); err != nil {
			return p, false, err
		}
		changed = true
	}
	on := row.SwitchedOn
	switch {
	case run.Valid && changed:
		on = false
		p.OffBecause, p.DraftedIn = text(string(automation.OffNotShown)), run
		p.DraftedNew = row.DraftedNew && row.DraftedIn == run
	case !run.Valid && c.On != nil && *c.On != on:
		on, changed = *c.On, true
		p.OffBecause = pgtype.Text{}
		if on {
			p.DraftedIn, p.DraftedNew = pgtype.UUID{}, false
		}
	}
	p.SwitchedOn = on
	switch {
	case !on:
		p.DueAt = pgtype.Timestamptz{}
	case !row.SwitchedOn || c.Schedule != nil:
		var err error
		if p.DueAt, err = dueAfterNow(ctx, q, schedule); err != nil {
			return p, false, err
		}
	}
	return p, changed, nil
}

// Delete implements automation.Store.
func (s *Store) Delete(ctx context.Context, org, bot grn.GRN, id string, v automation.Viewer) error {
	const op = "delete an automation"
	err := s.keys.WithPages(ctx, op, func(tx pgx.Tx, _ seal.PageKeys) error {
		q := db.New(tx)
		row, maker, err := lock(ctx, q, org, bot, id, v)
		if err != nil {
			return err
		}
		if err := q.Delete(ctx, row.ID); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		return recordByAnother(ctx, q, org, bot, maker, v)
	})
	return pgxerr.Classify(err, op, nil, nil)
}

// recordByAnother writes the organization's line that by, who is not the
// maker, turned an automation off or deleted it. What a person does of
// their own writes none.
func recordByAnother(ctx context.Context, q *db.Queries, org, bot, maker grn.GRN, by automation.Viewer) error {
	if by.Who == maker {
		return nil
	}
	return pgxerr.Classify(q.RecordByAnother(ctx, db.RecordByAnotherParams{OrgGrn: org.String(), BotGrn: bot.String()}),
		"record that another changed an automation", nil, nil)
}

// opened is the automation of a row as v reads it, its words open for
// its maker.
func opened(ctx context.Context, keys seal.PageKeys, row db.BotAutomation, v automation.Viewer) (automation.Automation, error) {
	maker, err := grn.Parse(row.MakerGrn)
	if err != nil {
		return automation.Automation{}, errorx.Wrap(err, "read whose an automation is", errorx.KindInternal)
	}
	if !v.Sees(maker) {
		return automation.Automation{}, automation.ErrNotFound
	}
	out := automation.Automation{
		ID: uuid.UUID(row.ID.Bytes).String(), Maker: maker, Schedule: scheduleOf(row), On: row.SwitchedOn,
		OffFor: automation.Off(row.OffBecause.String), DueAt: row.DueAt.Time, RanAt: row.RanAt.Time,
		Version: int(row.Version), CreatedAt: row.CreatedAt.Time,
	}
	if !v.Own || v.Who != maker {
		return out, nil
	}
	words, err := wordsOf(ctx, keys, row)
	if errors.Is(err, seal.ErrSealed) {
		// It is seen and deleted without them.
		return out, nil
	}
	out.Words = &words
	return out, err
}

// wordsOf opens the words of row. Ones that do not open are logged.
func wordsOf(ctx context.Context, keys seal.PageKeys, row db.BotAutomation) (automation.Words, error) {
	var words automation.Words
	id := uuid.UUID(row.ID.Bytes).String()
	page, err := keys.Version(ctx, seal.Owner{GRN: row.OrgGrn}, row.KeyVersion, id)
	if err != nil {
		return words, err
	}
	held, err := page.Open(seal.Place{Column: automation.ColumnWords, Row: rowText(row.OrgGrn, id, row.BotGrn, row.MakerGrn)}, row.Words)
	if err != nil {
		slog.ErrorContext(ctx, "the words of an automation do not open", slog.String("org", row.OrgGrn), slog.String("automation", id))
		return words, err
	}
	return words, errorx.Wrap(json.Unmarshal(held, &words), "read the words of an automation", errorx.KindInternal)
}

// sealed is words under the newest version of org's key, which it answers.
func sealed(ctx context.Context, keys seal.PageKeys, org grn.GRN, row, id string, words automation.Words) ([]byte, int32, error) {
	raw, err := json.Marshal(words)
	if err != nil {
		return nil, 0, errorx.Wrap(err, "write the words of an automation", errorx.KindInternal)
	}
	page, err := keys.Write(ctx, seal.Owner{GRN: org.String()}, id)
	if err != nil {
		return nil, 0, err
	}
	out, err := page.SealText(seal.Place{Column: automation.ColumnWords, Row: row}, string(raw))
	return out, page.Version(), err
}

// rowOf names the row whose words are sealed, with whose it is, so that
// words moved to another maker or bot do not open.
func rowOf(org grn.GRN, id string, bot, maker grn.GRN) string {
	return rowText(org.String(), id, bot.String(), maker.String())
}

func rowText(org, id, bot, maker string) string {
	return strings.Join([]string{org, id, bot, maker}, " ")
}

func columnsOf(s automation.Schedule) (every string, interval pgtype.Int4, at pgtype.Text, days []int16, zone pgtype.Text) {
	for _, d := range s.Days {
		days = append(days, int16(d))
	}
	return string(s.Every), pgtype.Int4{Int32: int32(s.Interval), Valid: s.Interval > 0}, text(s.At), days, text(s.TimeZone)
}

func scheduleOf(row db.BotAutomation) automation.Schedule {
	out := automation.Schedule{
		Every: automation.Every(row.Every), Interval: int(row.IntervalN.Int32), At: row.AtTime.String, TimeZone: row.TimeZone.String,
	}
	for _, d := range row.Days {
		out.Days = append(out.Days, int(d))
	}
	return out
}

func uid(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }
