package postgres

import (
	"context"
	"errors"
	"math"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/chat/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/grn"
)

var _ chat.WorkViews = (*Works)(nil)

// currentWorks bounds what a list of conversations reads of their works.
const currentWorks = 500

// Works implements chat.WorkViews.
func (w *Works) Works(ctx context.Context, org, person grn.GRN, bot string, p listfilter.Page) ([]chat.ViewedWork, *string, error) {
	before := int64(math.MaxInt64)
	if !p.After.IsZero() {
		n, err := strconv.ParseInt(p.After.Key, 10, 64)
		if err != nil {
			return nil, nil, listfilter.ErrToken
		}
		before = n
	}
	var out []chat.ViewedWork
	var next *string
	err := w.view(ctx, "list chat works", org, func(q *db.Queries, open openerOf) error {
		out, next = nil, nil
		had, err := q.HasDirectChat(ctx, db.HasDirectChatParams{OrgGrn: org.String(), Me: person.String(), Peer: bot})
		if err != nil {
			return pgxerr.Classify(err, "read the chat of works", nil, nil)
		}
		if !had {
			return chat.ErrNoChat
		}
		rows, err := q.ViewWorks(ctx, db.ViewWorksParams{
			OrgGrn: org.String(), PersonGrn: person.String(), BotGrns: []string{bot},
			RecentFor: interval(chat.WorkRecent), Before: before, Max: int32(p.Size) + 1,
		})
		if err != nil {
			return pgxerr.Classify(err, "list chat works", nil, nil)
		}
		if len(rows) > p.Size {
			rows = rows[:p.Size]
			last := rows[len(rows)-1]
			token := listfilter.Cursor{Key: strconv.FormatInt(last.MessageSeq, 10), ID: uuid.UUID(last.MessageID.Bytes).String()}.Token()
			next = &token
		}
		for _, r := range rows {
			out = append(out, viewed(r, open))
		}
		return nil
	})
	return out, next, err
}

// CurrentWorks implements chat.WorkViews.
func (w *Works) CurrentWorks(ctx context.Context, org, person grn.GRN, bots []string) (map[string][]chat.ViewedWork, error) {
	if len(bots) == 0 {
		return nil, nil
	}
	var out map[string][]chat.ViewedWork
	err := w.view(ctx, "list current chat works", org, func(q *db.Queries, open openerOf) error {
		out = map[string][]chat.ViewedWork{}
		rows, err := q.ViewWorks(ctx, db.ViewWorksParams{
			OrgGrn: org.String(), PersonGrn: person.String(), BotGrns: bots,
			Recent: true, RecentFor: interval(chat.WorkRecent), Before: math.MaxInt64, Max: currentWorks,
		})
		if err != nil {
			return pgxerr.Classify(err, "list current chat works", nil, nil)
		}
		for _, r := range rows {
			out[r.BotGrn] = append(out[r.BotGrn], viewed(r, open))
		}
		return nil
	})
	return out, err
}

// WorkOf implements chat.WorkViews.
func (w *Works) WorkOf(ctx context.Context, org, person grn.GRN, message string, only map[string]bool) (chat.ViewedWork, error) {
	id, err := uuid.Parse(message)
	if err != nil {
		return chat.ViewedWork{}, chat.ErrNoTurn
	}
	messageID := pgtype.UUID{Bytes: id, Valid: true}
	var out chat.ViewedWork
	err = w.view(ctx, "read a chat work", org, func(q *db.Queries, open openerOf) error {
		turn, err := q.ViewedTurn(ctx, db.ViewedTurnParams{MessageID: messageID, OrgGrn: org.String(), PersonGrn: person.String()})
		if err != nil {
			return pgxerr.Classify(err, "read the turn of a work", chat.ErrNoTurn, nil)
		}
		rows, err := q.ViewWorks(ctx, db.ViewWorksParams{
			OrgGrn: org.String(), PersonGrn: person.String(), BotGrns: []string{turn.BotGrn},
			RecentFor: interval(chat.WorkRecent), Before: math.MaxInt64, Max: 1, MessageID: messageID,
		})
		if err != nil {
			return pgxerr.Classify(err, "read a chat work", nil, nil)
		}
		if len(rows) == 0 {
			return chat.ErrNoTurn
		}
		out = viewed(rows[0], open)
		if only != nil && len(only) == 0 {
			return nil
		}
		// A work of an earlier hand-out is not this turn's.
		if !rows[0].StartedAt.Valid {
			return nil
		}
		steps, err := q.ReadSteps(ctx, turn.ID)
		if err != nil {
			return pgxerr.Classify(err, "read a work's steps", nil, nil)
		}
		out.Work.Steps, err = readSteps(turn.ID, steps, only, open(rows[0].Conversation))
		return err
	})
	return out, err
}

// StepStamps implements chat.WorkViews.
func (w *Works) StepStamps(ctx context.Context, org, person grn.GRN, message string) ([]chat.StepStamp, error) {
	var out []chat.StepStamp
	err := w.onTurn(ctx, "stamp a work's steps", org, person, message, func(q *db.Queries, turn db.ViewedTurnRow) error {
		out = nil
		rows, err := q.StampSteps(ctx, turn.ID)
		if err != nil {
			return pgxerr.Classify(err, "stamp a work's steps", nil, nil)
		}
		for _, r := range rows {
			out = append(out, chat.StepStamp{ID: r.StepID, Stamp: r.Stamp})
		}
		return nil
	})
	return out, err
}

// Watch implements chat.WorkViews.
func (w *Works) Watch(ctx context.Context, org, person grn.GRN, message string) error {
	id, err := uuid.Parse(message)
	if err != nil {
		return chat.ErrNoTurn
	}
	return w.view(ctx, "watch a chat turn", org, func(q *db.Queries, _ openerOf) error {
		err := q.WatchChatTurn(ctx, db.WatchChatTurnParams{
			Watched: interval(chat.WorkWatched), MessageID: pgtype.UUID{Bytes: id, Valid: true},
			OrgGrn: org.String(), PersonGrn: person.String(),
		})
		if err != nil {
			return pgxerr.Classify(err, "watch a chat turn", nil, nil)
		}
		return nil
	})
}

// Stop implements chat.WorkViews.
func (w *Works) Stop(ctx context.Context, org, person grn.GRN, message string) error {
	id, err := uuid.Parse(message)
	if err != nil {
		return chat.ErrNoTurn
	}
	return w.keys.WithPages(ctx, "stop a chat turn", func(tx pgx.Tx, _ seal.PageKeys) error {
		q := db.New(tx)
		turn, err := q.LockStopTurn(ctx, db.LockStopTurnParams{
			MessageID: pgtype.UUID{Bytes: id, Valid: true}, OrgGrn: org.String(), PersonGrn: person.String(),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return chat.ErrNoTurn
		}
		if err != nil {
			return pgxerr.Classify(err, "read the turn to stop", nil, nil)
		}
		if turn.Completed {
			return nil
		}
		if err := q.StopChatTurn(ctx, db.StopChatTurnParams{ID: turn.ID, Waiting: turn.Waiting}); err != nil {
			return pgxerr.Classify(err, "stop a chat turn", nil, nil)
		}
		return botrunpg.DropWaits(ctx, tx, turn.ID)
	})
}

// openerOf is the opener of a conversation's values.
type openerOf func(conversation pgtype.UUID) opener

// view runs fn in one transaction with the keys of org's conversations.
// A word that does not open is left out, and said once in the log.
func (w *Works) view(ctx context.Context, what string, org grn.GRN, fn func(q *db.Queries, open openerOf) error) error {
	var unread error
	var missing int
	err := w.keys.WithPages(ctx, what, func(t pgx.Tx, keys seal.PageKeys) error {
		unread, missing = nil, 0
		q := db.New(t)
		open := func(conversation pgtype.UUID) opener {
			s := sealing{q: q, keys: keys, owner: seal.Owner{GRN: org.String()}, conversation: uuidString(conversation)}
			return s.opening(ctx, &unread, &missing)
		}
		return fn(q, open)
	})
	if err == nil && unread != nil {
		w.warnUnopened(ctx, org, "values", missing, "error", unread)
	}
	return err
}

// onTurn runs fn on the turn of the person's message.
func (w *Works) onTurn(ctx context.Context, what string, org, person grn.GRN, message string, fn func(*db.Queries, db.ViewedTurnRow) error) error {
	id, err := uuid.Parse(message)
	if err != nil {
		return chat.ErrNoTurn
	}
	return w.view(ctx, what, org, func(q *db.Queries, _ openerOf) error {
		turn, err := q.ViewedTurn(ctx, db.ViewedTurnParams{
			MessageID: pgtype.UUID{Bytes: id, Valid: true}, OrgGrn: org.String(), PersonGrn: person.String(),
		})
		if err != nil {
			return pgxerr.Classify(err, "read the turn of a work", chat.ErrNoTurn, nil)
		}
		return fn(q, turn)
	})
}

// viewed is a row as its person sees it. One that waits has no name, and
// its times are its message's.
func viewed(r db.ViewWorksRow, open openerOf) chat.ViewedWork {
	out := chat.ViewedWork{
		Message: uuidString(r.MessageID), Answer: uuidString(r.AnswerID), Bot: r.BotGrn,
		State: chat.WorkState(r.State), Stamp: r.Stamp,
		Work: chat.Work{
			StartedAt: r.SentAt.Time, EndedAt: timeOf(r.EndedAt), Failed: r.Failed, StepCount: int(r.StepCount),
		},
	}
	if !r.StartedAt.Valid || out.State == chat.WorkWaiting {
		return out
	}
	out.Work.StartedAt, out.Work.NewsAt = r.StartedAt.Time, timeOf(r.NewsAt)
	if r.Name != nil {
		name := open(r.Conversation)(r.KeyVersion, seal.Place{Column: chat.ColumnWorkName, Row: uuidString(r.TurnID)}, r.Name)
		out.Work.Name = string(name)
		// The stamp of a work whose name did not open differs, so that a
		// stream sends it again once it does.
		if name == nil {
			out.Stamp += "/unopened"
		}
	}
	if r.Done.Valid && r.Total.Valid {
		out.Work.Progress = &chat.Progress{Done: int(r.Done.Int32), Count: int(r.Total.Int32)}
	}
	return out
}
