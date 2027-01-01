package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

func errandFrom(r db.TaskErrand) (*task.Errand, error) {
	look, err := botlook.FromColumn(r.BotLook)
	if err != nil {
		return nil, err
	}
	e := task.Errand{
		ID: uuid.UUID(r.ID.Bytes).String(), Owner: r.OwnerGrn, Bot: r.BotGrn, BotName: r.BotName, BotLook: look,
		State: rules.ErrandState(r.State), Since: r.Since.Time, Runs: int(r.Runs), Heard: r.HeardAt.Time,
	}
	e = e.At(time.Now())
	return &e, nil
}

// errands answers the live errand of each of the tasks of ids that has
// one.
func (o ofOrg) errands(ctx context.Context, ids []pgtype.UUID) (map[uuid.UUID]*task.Errand, error) {
	rows, err := o.q.LiveTaskErrands(ctx, db.LiveTaskErrandsParams{OrgGrn: o.org.String(), Ids: ids})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the tasks' errands", nil, nil)
	}
	out := make(map[uuid.UUID]*task.Errand, len(rows))
	for _, r := range rows {
		if out[r.TaskID.Bytes], err = errandFrom(r); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (t onTask) endErrand(ctx context.Context, why task.ErrandEnd) error {
	return pgxerr.Classify(t.q.EndTaskErrand(ctx, db.EndTaskErrandParams{
		OrgGrn: t.org(), TaskID: t.id(), Why: string(why),
	}), "end the errand", nil, nil)
}

// errandEnd is why the move that takes cur's task to c ends its errand,
// empty where it does not. A task given back to whoever asked for it
// leaves the bot no more to do and its owner no turn.
func errandEnd(cur task.State, c task.Change) task.ErrandEnd {
	switch {
	case cur.Errand == nil:
		return ""
	case cur.Head.EndsErrand(c.Head.Task) && c.Head.Status == rules.StatusDone:
		return task.ErrandDone
	case cur.Head.EndsErrand(c.Head.Task):
		return task.ErrandReassigned
	case c.Move.Kind == task.MoveKind(rules.MoveReturn):
		return task.ErrandReturned
	}
	return ""
}

// GiveErrand implements task.ErrandStore.
func (s *Store) GiveErrand(ctx context.Context, org grn.GRN, owner, id string, d task.ErrandDraft) (task.State, error) {
	const what = "give a task to a bot"
	press, err := uuid.Parse(d.ID)
	if err != nil {
		return task.State{}, errorx.New(errorx.KindInvalidArgument, "an errand's ID is a UUID")
	}
	var out task.State
	err = s.on(ctx, org, id, what, func(t onTask) error {
		// The organization's lock comes before the person's, as where a
		// person is deleted, and both before the task.
		if err := t.hold(ctx, true); err != nil {
			return err
		}
		if _, err := t.q.HoldErrandOwner(ctx, owner); err != nil {
			return pgxerr.Classify(err, "read the owner", rules.ErrParty, nil)
		}
		cur, err := t.in(ctx, owner, true)
		if err != nil {
			return err
		}
		out = cur
		pressed, err := t.q.TaskErrandPressed(ctx, db.TaskErrandPressedParams{OwnerGrn: owner, ID: uid(press)})
		if err != nil || pressed {
			return pgxerr.Classify(err, "read the errand", nil, nil)
		}
		// Who may give it no bot is told so before anything of the bot.
		if cur.Head.Assignee != owner {
			return rules.ErrParty
		}
		bot, err := t.errandParty(ctx, owner, d.Bot)
		if err != nil {
			return err
		}
		switch has := cur.Errand; {
		case has != nil && has.Bot == d.Bot:
			return nil
		case has != nil && has.ID != d.Replaces:
			return task.ErrErrandLive
		case bot.SwitchedOffAt.Valid:
			return task.ErrErrandBotOff
		case cur.Head.Status == rules.StatusDone:
			return rules.ErrMove
		case cur.Last.ID != d.Over:
			return task.ErrMoved
		}
		if cur.Errand != nil {
			if err := t.endErrand(ctx, task.ErrandReplaced); err != nil {
				return err
			}
		}
		held, err := t.q.CountLiveTaskErrands(ctx, owner)
		if err != nil {
			return pgxerr.Classify(err, "count the errands", nil, nil)
		}
		if held >= task.MaxErrands {
			return task.ErrErrands
		}
		if err := t.q.InsertTaskErrand(ctx, db.InsertTaskErrandParams{
			OwnerGrn: owner, ID: uid(press), OrgGrn: t.org(), TaskID: t.id(),
			BotGrn: d.Bot, BotName: bot.Name, BotLook: bot.Look,
		}); err != nil {
			return pgxerr.Classify(err, "keep the errand", nil, task.ErrErrandLive)
		}
		if cur.Head.Status == rules.StatusPlanned {
			by := task.Actor{ID: owner}
			c, err := cur.Move(by, task.Step{Move: rules.MoveTake, Over: d.Over}, nil)
			if err != nil {
				return err
			}
			if err := t.apply(ctx, by, cur, c, what); err != nil {
				return err
			}
		}
		out, err = t.load(ctx, true, "")
		return err
	})
	if err != nil {
		return task.State{}, err
	}
	return out, nil
}

// errandParty refuses an errand of an organization that lets nobody give
// one, and holds the owner's membership and their bot, answering the
// bot: whatever ends one of them comes before the errand or after it,
// and then ends it.
func (t onTask) errandParty(ctx context.Context, owner, bot string) (db.HoldErrandBotRow, error) {
	var none db.HoldErrandBotRow
	on, err := t.q.OrgHasErrands(ctx, t.org())
	if err != nil {
		return none, pgxerr.Classify(err, "read the organization", nil, nil)
	}
	if !on {
		return none, task.ErrErrandOff
	}
	if _, err := t.q.HoldErrandMember(ctx, db.HoldErrandMemberParams{OrgGrn: t.org(), OwnerGrn: owner}); err != nil {
		return none, pgxerr.Classify(err, "read the membership", rules.ErrParty, nil)
	}
	held, err := t.q.HoldErrandBot(ctx, db.HoldErrandBotParams{BotGrn: bot, OwnerGrn: owner})
	return held, pgxerr.Classify(err, "read the bot", task.ErrErrandBot, nil)
}

// TakeBackErrand implements task.ErrandStore.
func (s *Store) TakeBackErrand(ctx context.Context, org grn.GRN, owner, id string) error {
	return s.on(ctx, org, id, "take a task back from a bot", func(t onTask) error {
		if err := t.hold(ctx, false); err != nil {
			return err
		}
		cur, err := t.in(ctx, owner, true)
		if err != nil {
			return err
		}
		if cur.Head.Assignee != owner {
			return rules.ErrParty
		}
		return t.endErrand(ctx, task.ErrandReleased)
	})
}
