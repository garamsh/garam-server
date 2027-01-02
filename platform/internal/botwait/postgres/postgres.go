// Package postgres keeps the waits of clusters' bots in PostgreSQL.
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

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/botwait"
	"github.com/garamsh/garam-server/platform/internal/botwait/postgres/db"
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

// Store implements botwait.Store.
type Store struct{ keys Keys }

var _ botwait.Store = (*Store)(nil)

// New constructs the store. keys derive as [seal.Words] does.
func New(keys Keys) *Store { return &Store{keys: keys} }

// sealedWords are what the sealed column holds.
type sealedWords struct {
	Note string `json:"note"`
}

// Make implements botwait.Store.
func (s *Store) Make(ctx context.Context, d botwait.Draft) (out botwait.Wait, err error) {
	const op = "make a wait"
	id, err := uuid.Parse(d.ID)
	if err != nil {
		return out, errorx.New(errorx.KindInvalidArgument, "id is a UUID")
	}
	run, err := uuid.Parse(d.Run)
	if err != nil {
		return out, botrun.ErrOver
	}
	if err := botwait.CheckNote(d.Note); err != nil {
		return out, err
	}
	err = s.keys.WithPages(ctx, op, func(tx pgx.Tx, keys seal.PageKeys) error {
		q := db.New(tx)
		if err := q.LockOfBot(ctx, d.Bot.String()); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if _, err := q.HoldBot(ctx, db.HoldBotParams{OrgGrn: d.Org.String(), BotID: d.Bot.Identifier, BotGrn: d.Bot.String()}); err != nil {
			return pgxerr.Classify(err, "hold a bot's declaration", botwait.ErrNotFound, nil)
		}
		if err := q.HoldPlace(ctx, uid(run)); err != nil {
			return pgxerr.Classify(err, "hold where a run is at", nil, nil)
		}
		made, err := q.HoldRun(ctx, db.HoldRunParams{ID: uid(run), OrgGrn: d.Org.String(), BotGrn: d.Bot.String()})
		if err != nil {
			return pgxerr.Classify(err, "hold the run a bot is at", botrun.ErrOver, nil)
		}
		if !made.Stands || !made.MessageID.Valid && !made.Conversation.Valid {
			return botrun.ErrOver
		}
		// The same request again is answered what it made.
		there, err := s.of(ctx, q, keys, db.OfConversationParams{OrgGrn: d.Org.String(), BotGrn: d.Bot.String(), RunID: uid(run), ID: uid(id)})
		if err != nil {
			return err
		}
		if len(there) == 1 {
			out = there[0]
			return nil
		}
		if taken, err := q.Exists(ctx, uid(id)); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		} else if taken {
			return botwait.ErrID
		}
		if made.Depth+1 > botrun.MaxDepth {
			return botwait.ErrTooDeep
		}
		now, err := q.Now(ctx)
		if err != nil {
			return pgxerr.Classify(err, "read the time", nil, nil)
		}
		if ahead := d.At.Sub(now.Time); ahead < botwait.Soonest || ahead > botwait.Latest {
			return botwait.ErrTime
		}
		n, err := q.OfBot(ctx, d.Bot.String())
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if n >= botwait.MaxPerBot {
			return botwait.ErrTooMany
		}
		p := db.InsertParams{
			ID: uid(id), OrgGrn: d.Org.String(), BotGrn: d.Bot.String(), RunID: uid(run), MessageID: made.MessageID,
			At: pgtype.Timestamptz{Time: d.At, Valid: true},
		}
		if p.Words, p.KeyVersion, err = sealed(ctx, keys, p, d.Note); err != nil {
			return err
		}
		if err := q.Insert(ctx, p); err != nil {
			return pgxerr.Classify(err, op, nil, botwait.ErrID)
		}
		there, err = s.of(ctx, q, keys, db.OfConversationParams{OrgGrn: d.Org.String(), BotGrn: d.Bot.String(), RunID: uid(run), ID: uid(id)})
		if err == nil && len(there) != 1 {
			err = errorx.New(errorx.KindInternal, "a wait is not there as it is made")
		}
		if err == nil {
			out = there[0]
		}
		return err
	})
	return out, pgxerr.Classify(err, op, nil, nil)
}

// List implements botwait.Store.
func (s *Store) List(ctx context.Context, org, bot grn.GRN, run string, f listfilter.Filter) (out []botwait.Wait, err error) {
	const op = "list a bot's waits"
	p, err := asked(org, bot, run)
	if err != nil {
		return nil, err
	}
	p.Most = pgtype.Int4{Int32: int32(f.Limit), Valid: f.Limit > 0} //nolint:gosec // a page
	if !f.After.IsZero() {
		at, err := f.After.Time()
		if err != nil {
			return nil, err
		}
		id, err := uuid.Parse(f.After.ID)
		if err != nil {
			return nil, listfilter.ErrToken
		}
		p.AfterAt, p.AfterID = pgtype.Timestamptz{Time: at, Valid: true}, uid(id)
	}
	err = s.keys.SnapshotPages(ctx, op, func(tx pgx.Tx, keys seal.PageKeys) error {
		out, err = s.of(ctx, db.New(tx), keys, p)
		return err
	})
	return out, pgxerr.Classify(err, op, nil, nil)
}

// Delete implements botwait.Store.
func (s *Store) Delete(ctx context.Context, org, bot grn.GRN, run, id string) error {
	const op = "take a wait back"
	p, err := asked(org, bot, run)
	if err != nil {
		return err
	}
	at, err := uuid.Parse(id)
	if err != nil {
		return botwait.ErrNotFound
	}
	p.ID = uid(at)
	err = s.keys.WithPages(ctx, op, func(tx pgx.Tx, _ seal.PageKeys) error {
		q := db.New(tx)
		there, err := q.OfConversation(ctx, p)
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if len(there) == 0 {
			return botwait.ErrNotFound
		}
		gone, err := q.Delete(ctx, p.ID)
		if err == nil && gone == 0 {
			return botwait.ErrNotFound
		}
		return pgxerr.Classify(err, op, nil, nil)
	})
	return pgxerr.Classify(err, op, nil, nil)
}

func asked(org, bot grn.GRN, run string) (db.OfConversationParams, error) {
	id, err := uuid.Parse(run)
	if err != nil {
		return db.OfConversationParams{}, botrun.ErrOver
	}
	return db.OfConversationParams{OrgGrn: org.String(), BotGrn: bot.String(), RunID: uid(id)}, nil
}

// of answers the waits p asks for, their words open.
func (s *Store) of(ctx context.Context, q *db.Queries, keys seal.PageKeys, p db.OfConversationParams) ([]botwait.Wait, error) {
	rows, err := q.OfConversation(ctx, p)
	if err != nil {
		return nil, pgxerr.Classify(err, "read a bot's waits", nil, nil)
	}
	out := make([]botwait.Wait, len(rows))
	for i, row := range rows {
		out[i] = botwait.Wait{
			ID: uuid.UUID(row.ID.Bytes).String(), At: row.At.Time, Outside: row.Outside, CreatedAt: row.CreatedAt.Time,
		}
		words, err := opened(ctx, keys, row)
		if errors.Is(err, seal.ErrSealed) {
			// It is listed and taken back without them.
			continue
		}
		if err != nil {
			return nil, err
		}
		out[i].Note = words.Note
	}
	return out, nil
}

func opened(ctx context.Context, keys seal.PageKeys, row db.OfConversationRow) (words sealedWords, err error) {
	id := uuid.UUID(row.ID.Bytes).String()
	page, err := keys.Version(ctx, seal.Owner{GRN: row.OrgGrn}, row.KeyVersion, id)
	if err != nil {
		return words, err
	}
	held, err := page.Open(seal.Place{Column: botwait.ColumnWords, Row: rowText(row.OrgGrn, id, row.BotGrn)}, row.Words)
	if err != nil {
		slog.ErrorContext(ctx, "the words of a wait do not open", slog.String("org", row.OrgGrn), slog.String("wait", id))
		return words, err
	}
	return words, errorx.Wrap(json.Unmarshal(held, &words), "read the words of a wait", errorx.KindInternal)
}

// sealed is note as the row p keeps it, under the newest version of its
// organization's key, which it answers.
func sealed(ctx context.Context, keys seal.PageKeys, p db.InsertParams, note string) ([]byte, int32, error) {
	raw, err := json.Marshal(sealedWords{Note: note})
	if err != nil {
		return nil, 0, errorx.Wrap(err, "write the words of a wait", errorx.KindInternal)
	}
	id := uuid.UUID(p.ID.Bytes).String()
	page, err := keys.Write(ctx, seal.Owner{GRN: p.OrgGrn}, id)
	if err != nil {
		return nil, 0, err
	}
	out, err := page.SealText(seal.Place{Column: botwait.ColumnWords, Row: rowText(p.OrgGrn, id, p.BotGrn)}, string(raw))
	return out, page.Version(), err
}

func rowText(org, id, bot string) string { return strings.Join([]string{org, id, bot}, " ") }

// Comes reports whether a wait of bot is due, or has a turn that no
// process began.
func Comes(ctx context.Context, q db.DBTX, bot grn.GRN) (bool, error) {
	comes, err := db.New(q).Comes(ctx, bot.String())
	return comes, pgxerr.Classify(err, "read whether a wait of a bot is due", nil, nil)
}

// StartDue makes, in tx, the turn of each wait of bot that is due.
func StartDue(ctx context.Context, tx pgx.Tx, bot grn.GRN) error {
	const op = "start what a bot waited for"
	q := db.New(tx)
	held, err := q.HoldMessagesDue(ctx, bot.String())
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	return pgxerr.Classify(q.StartDue(ctx, db.StartDueParams{BotGrn: bot.String(), Messages: held}), op, nil, nil)
}

func uid(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }
