package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ document.ErrandStore = (*Store)(nil)

func errandFrom(r db.CoworkErrand) (document.Errand, error) {
	org, err := grn.Parse(r.OrgGrn)
	if err != nil {
		return document.Errand{}, errorx.Wrap(err, "stored errand", errorx.KindInternal)
	}
	e := document.Errand{
		ID: uuidString(r.ID), Org: org, Page: uuidString(r.NodeID), Owner: r.OwnerGrn, Bot: r.BotGrn, BotName: r.BotName,
		State: cowork.ErrandState(r.State), Since: r.Since.Time, Runs: int(r.Runs),
	}
	return e.At(time.Now()), nil
}

// liveErrands answers the live errand of each of the pages ids.
func (q *queries) liveErrands(ctx context.Context, ids []pgtype.UUID) (map[string]*document.Errand, error) {
	rows, err := q.LiveErrands(ctx, ids)
	if err != nil {
		return nil, pgxerr.Classify(err, "read the tasks' errands", nil, nil)
	}
	out := map[string]*document.Errand{}
	for _, r := range rows {
		e, err := errandFrom(r)
		if err != nil {
			return nil, err
		}
		out[e.Page] = &e
	}
	return out, nil
}

// holdParty holds the owner's membership and their bot, and answers the
// bot: whatever ends one of them comes before the errand or after it,
// and then ends it. The organization's lock comes first, as in every
// change of its members, which take a member before the pages.
func holdParty(ctx context.Context, q *queries, org grn.GRN, owner, bot string) (db.HoldErrandBotRow, error) {
	var none db.HoldErrandBotRow
	if err := q.LockMoves(ctx, org.String()); err != nil {
		return none, pgxerr.Classify(err, "lock moves", nil, nil)
	}
	if _, err := q.HoldErrandMember(ctx, db.HoldErrandMemberParams{OrgGrn: org.String(), OwnerGrn: owner}); err != nil {
		return none, pgxerr.Classify(err, "read the membership", cowork.ErrTaskParty, nil)
	}
	held, err := q.HoldErrandBot(ctx, db.HoldErrandBotParams{BotGrn: bot, OwnerGrn: owner})
	return held, pgxerr.Classify(err, "read the bot", document.ErrErrandBot, nil)
}

func errandsOn(ctx context.Context, q *queries, org grn.GRN) error {
	on, err := q.OrgHasErrands(ctx, org.String())
	if err != nil {
		return pgxerr.Classify(err, "read the organization", nil, nil)
	}
	if !on {
		return document.ErrErrandOff
	}
	return nil
}

// AssignErrand implements document.ErrandStore.
func (s *Store) AssignErrand(ctx context.Context, org grn.GRN, owner, page string, d document.ErrandDraft) error {
	id, err := nodeID(d.ID)
	if err != nil {
		return errorx.New(errorx.KindInvalidArgument, "an errand's ID is a UUID")
	}
	return s.tx(ctx, org, "assign a task to a bot", func(q *queries) error {
		// The organization's lock comes before the person's, as where a
		// person is deleted.
		if err := q.LockMoves(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "lock moves", nil, nil)
		}
		if _, err := q.HoldErrandOwner(ctx, owner); err != nil {
			return pgxerr.Classify(err, "read the owner", cowork.ErrTaskParty, nil)
		}
		_, err := q.GetErrand(ctx, db.GetErrandParams{OwnerGrn: owner, ID: id})
		if err == nil {
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return pgxerr.Classify(err, "read the errand", nil, nil)
		}
		if err := errandsOn(ctx, q, org); err != nil {
			return err
		}
		bot, err := holdParty(ctx, q, org, owner, d.Bot)
		if err != nil {
			return err
		}
		cur, err := lockTask(ctx, q, org, page)
		if err != nil {
			return err
		}
		t, pid := document.TaskOf(cur), mustID(cur.ID)
		switch {
		case !t.Is():
			return cowork.ErrTask
		case t.Assignee != owner:
			return cowork.ErrTaskParty
		}
		live, err := q.liveErrands(ctx, []pgtype.UUID{pid})
		if err != nil {
			return err
		}
		has := live[cur.ID]
		switch {
		case has != nil && has.Bot == d.Bot:
			return nil
		case has != nil && has.ID != d.Replaces:
			return document.ErrErrandLive
		case bot.SwitchedOffAt.Valid:
			return document.ErrErrandBotOff
		case t.Status == cowork.StatusDone:
			return cowork.ErrTaskMove
		}
		last, err := q.lastMoves(ctx, org, cur)
		if err != nil {
			return err
		}
		if last[cur.ID].ID != d.Over {
			return document.ErrTaskMoved
		}
		if has != nil {
			if err := endErrand(ctx, q, pid, document.ErrandReplaced); err != nil {
				return err
			}
		}
		held, err := q.CountLiveErrands(ctx, owner)
		if err != nil {
			return pgxerr.Classify(err, "count the errands", nil, nil)
		}
		if held >= document.MaxErrands {
			return document.ErrErrands
		}
		if err := q.InsertErrand(ctx, db.InsertErrandParams{
			OwnerGrn: owner, ID: id, OrgGrn: org.String(), NodeID: pid, BotGrn: d.Bot, BotName: bot.Name,
		}); err != nil {
			return pgxerr.Classify(err, "keep the errand", nil, document.ErrErrandLive)
		}
		if document.StatusOf(t) != cowork.StatusPlanned {
			return errandChanged(ctx, q, cur)
		}
		next, w, err := cur.Step(owner, d.Over, document.TaskStep{Move: cowork.MoveTake, Over: d.Over})
		if err != nil {
			return err
		}
		return s.keepTask(ctx, q, org, cur, next, w)
	})
}

// errandChanged tells who has the page open that its errand changed.
func errandChanged(ctx context.Context, q *queries, n document.Node) error {
	return announce(ctx, q, liveAnnouncement{Node: n.ID, Page: n.ID, Version: n.Version})
}

func endErrand(ctx context.Context, q *queries, page pgtype.UUID, why document.ErrandEnd) error {
	_, err := q.EndErrand(ctx, db.EndErrandParams{NodeID: page, Why: string(why)})
	return pgxerr.Classify(err, "end the errand", nil, nil)
}

// ReleaseErrand implements document.ErrandStore.
func (s *Store) ReleaseErrand(ctx context.Context, org grn.GRN, owner, page string) error {
	return s.tx(ctx, org, "take a task back from a bot", func(q *queries) error {
		cur, err := lockTask(ctx, q, org, page)
		if err != nil {
			return err
		}
		if document.TaskOf(cur).Assignee != owner {
			return cowork.ErrTaskParty
		}
		if err := endErrand(ctx, q, mustID(cur.ID), document.ErrandReleased); err != nil {
			return err
		}
		return errandChanged(ctx, q, cur)
	})
}

// Errand implements document.ErrandStore.
func (s *Store) Errand(ctx context.Context, owner, id string) (document.Errand, error) {
	uid, err := nodeID(id)
	if err != nil {
		return document.Errand{}, document.ErrUnknownErrand
	}
	row, err := s.reads().GetErrand(ctx, db.GetErrandParams{OwnerGrn: owner, ID: uid})
	if err != nil {
		return document.Errand{}, pgxerr.Classify(err, "read the errand", document.ErrUnknownErrand, nil)
	}
	return errandFrom(row)
}

// RestartErrand implements document.ErrandStore.
func (s *Store) RestartErrand(ctx context.Context, owner string, e document.Errand, run int) error {
	return s.tx(ctx, e.Org, "start a bot again", func(q *queries) error {
		if err := errandsOn(ctx, q, e.Org); err != nil {
			return err
		}
		bot, botErr := holdParty(ctx, q, e.Org, owner, e.Bot)
		if botErr != nil && !errors.Is(botErr, document.ErrErrandBot) {
			return botErr
		}
		cur, err := lockTask(ctx, q, e.Org, e.Page)
		if err != nil {
			return err
		}
		id := mustID(e.ID)
		row, err := q.HoldErrand(ctx, db.HoldErrandParams{OwnerGrn: owner, ID: id})
		if err != nil {
			return pgxerr.Classify(err, "read the errand", document.ErrUnknownErrand, nil)
		}
		now, err := errandFrom(row)
		if err != nil || now.State != cowork.ErrandStopped || now.Runs != run {
			return err
		}
		if botErr != nil {
			return botErr
		}
		if bot.SwitchedOffAt.Valid {
			return document.ErrErrandBotOff
		}
		if row.State != string(now.State) {
			// The clock stopped it, which is written before it waits
			// again, so that its audit says so.
			if err := q.StopWaitingErrand(ctx, db.StopWaitingErrandParams{
				OwnerGrn: owner, ID: id, Since: pgtype.Timestamptz{Time: now.Since, Valid: true},
			}); err != nil {
				return pgxerr.Classify(err, "stop the errand", nil, nil)
			}
		}
		if err := q.AwaitErrand(ctx, db.AwaitErrandParams{OwnerGrn: owner, ID: id}); err != nil {
			return pgxerr.Classify(err, "start the errand again", nil, nil)
		}
		return errandChanged(ctx, q, cur)
	})
}
