package postgres

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

// lockBlocks locks a page read and changed by its blocks, with its Yjs
// state.
func (s *Store) lockBlocks(ctx context.Context, q *db.Queries, org grn.GRN, id, reach string) (document.Node, document.LiveState, error) {
	n, err := lockLive(ctx, q, org, id, reach)
	if errors.Is(err, document.ErrNotLive) || (err == nil && n.Kind != document.NodePage) {
		err = document.ErrNoBlocks
	}
	if err != nil {
		return document.Node{}, document.LiveState{}, err
	}
	st, err := s.live(ctx, q, n)
	return n, st, err
}

// Blocks implements document.EditStore. A page nobody has edited live
// gets its Yjs state here, since that is what names its blocks.
func (s *Store) Blocks(ctx context.Context, org grn.GRN, id, reach string) (int, []document.Block, error) {
	var version int
	var blocks []document.Block
	err := s.tx(ctx, org, "read blocks", func(q *db.Queries) error {
		n, st, err := s.lockBlocks(ctx, q, org, id, reach)
		if err != nil {
			return err
		}
		version = n.Version
		blocks, err = document.Blocks(s.engine, st)
		return err
	})
	return version, blocks, err
}

// EditBlocks implements document.EditStore.
func (s *Store) EditBlocks(ctx context.Context, org grn.GRN, editor, id, reach string, bot bool, edits []document.PageEdit) ([]document.EditAnswer, time.Duration, error) {
	var answers []document.EditAnswer
	var wait time.Duration
	err := s.tx(ctx, org, "edit page", func(q *db.Queries) error {
		cur, st, err := s.lockBlocks(ctx, q, org, id, reach)
		if err != nil {
			return err
		}
		pid := mustID(cur.ID)
		var others []document.WritingMark
		if bot {
			if wait, err = botWait(ctx, q, pid, editor); err != nil || wait > 0 {
				return err
			}
			if err := admitBotWrite(ctx, q, org, editor); err != nil {
				return err
			}
			if others, err = marksOf(ctx, q, pid); err != nil {
				return err
			}
			others = slices.DeleteFunc(others, func(m document.WritingMark) bool { return m.By == editor })
		}
		done, err := document.ApplyEdits(s.engine, st, others, edits)
		if err != nil {
			return err
		}
		answers = done.Answers
		version := cur.Version
		if done.Update != nil && done.Body != cur.Body {
			next := cur
			next.Body, next.Editor, next.Version = done.Body, editor, cur.Version+1
			w := write{kind: kindEdit, live: &st, update: done.Update}
			w.why, w.more = causes(edits, answers)
			if err := s.keep(ctx, q, org, cur, &next, w); err != nil {
				return err
			}
			version = next.Version
		} else if done.Update != nil {
			// Lines that changed places with their like: the text is the
			// same and its blocks are not.
			if err := fits(ctx, q, org, int64(len(done.Update))); err != nil {
				return err
			}
			if _, err := s.keepLive(ctx, q, pid, st, editor, done.Update); err != nil {
				return err
			}
		}
		for i := range answers {
			if answers[i].Applied() {
				answers[i].Version = version
			}
		}
		if !bot || len(done.Blocks) == 0 {
			return nil
		}
		return mark(ctx, q, pid, editor, done.Blocks)
	})
	return answers, wait, err
}

// botWait is how long bot waits before it writes the page again.
func botWait(ctx context.Context, q *db.Queries, pid pgtype.UUID, bot string) (time.Duration, error) {
	ago, err := q.SinceEditorWrote(ctx, db.SinceEditorWroteParams{NodeID: pid, EditorGrn: bot})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, pgxerr.Classify(err, "read when the bot wrote", nil, nil)
	}
	return max(document.BotWriteEvery-time.Duration(ago*float64(time.Second)), 0), nil
}

// causes are what the applied edits were for, each once: the first, and
// the rest.
func causes(edits []document.PageEdit, answers []document.EditAnswer) (document.Cause, []document.Cause) {
	var all []document.Cause
	for i, e := range edits {
		if answers[i].Applied() && !slices.Contains(all, e.Why) {
			all = append(all, e.Why)
		}
	}
	if len(all) == 0 {
		return document.Cause{}, nil
	}
	return all[0], all[1:]
}

// mark marks blocks as being written by bot, and tells the page's
// streams.
func mark(ctx context.Context, q *db.Queries, pid pgtype.UUID, bot string, blocks []string) error {
	if err := q.DeletePastBlockMarks(ctx, pid); err != nil {
		return pgxerr.Classify(err, "forget past marks", nil, nil)
	}
	if err := q.PutBlockMarks(ctx, db.PutBlockMarksParams{
		NodeID: pid, BotGrn: bot, Blocks: blocks, Seconds: document.WritingFor.Seconds(),
	}); err != nil {
		return pgxerr.Classify(err, "mark the blocks", nil, nil)
	}
	return announce(ctx, q, liveAnnouncement{Node: uuidString(pid), Writing: bot})
}

// marksOf answers the blocks of a page bots are writing now, one mark
// for the blocks of a bot that end together.
func marksOf(ctx context.Context, q *db.Queries, pid pgtype.UUID) ([]document.WritingMark, error) {
	rows, err := q.BlockMarks(ctx, pid)
	if err != nil {
		return nil, pgxerr.Classify(err, "read the marks", nil, nil)
	}
	out := []document.WritingMark{}
	for _, r := range rows {
		if n := len(out); n == 0 || out[n-1].By != r.BotGrn || !out[n-1].Until.Equal(r.Until.Time) {
			out = append(out, document.WritingMark{By: r.BotGrn, Until: r.Until.Time})
		}
		m := &out[len(out)-1]
		m.Blocks = append(m.Blocks, r.Block)
	}
	return out, nil
}

// AdmitBotWrite implements document.EditStore.
func (s *Store) AdmitBotWrite(ctx context.Context, org grn.GRN, bot string) error {
	return admitBotWrite(ctx, s.q, org, bot)
}

func admitBotWrite(ctx context.Context, q *db.Queries, org grn.GRN, bot string) error {
	n, err := q.AdmitBotWrite(ctx, db.AdmitBotWriteParams{OrgGrn: org.String(), BotGrn: bot, Max: document.BotWritesPerMinute})
	if err != nil {
		return pgxerr.Classify(err, "count the bot's writes", nil, nil)
	}
	if n == 0 {
		return document.ErrBotWrites
	}
	return nil
}
