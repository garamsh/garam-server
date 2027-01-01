package postgres

import (
	"context"
	"errors"

	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Confirm implements task.Repository.
func (s *Store) Confirm(ctx context.Context, org grn.GRN, by task.Actor, id string, version int64,
	may func(ctx context.Context, bot string) (bool, error),
) (task.State, error) {
	var out task.State
	err := s.on(ctx, org, id, "confirm a task", func(t onTask) error {
		cur, err := t.in(ctx, by.ID, true)
		if err != nil {
			return err
		}
		out = cur
		before, err := t.q.TaskConfirmed(ctx, db.TaskConfirmedParams{OrgGrn: t.org(), ID: t.id(), ByGrn: by.ID, Version: version})
		if err != nil || before {
			return pgxerr.Classify(err, "read who confirmed a task", nil, nil)
		}
		if err := cur.CheckConfirm(by, version); err != nil {
			return err
		}
		bot, err := t.botOf(ctx, cur.Head.Assignee)
		if err != nil {
			return err
		}
		if bot != "" {
			allowed, err := may(ctx, bot)
			if err != nil {
				return err
			}
			if !allowed {
				return task.ErrNoAsker
			}
		}
		return pgxerr.Classify(t.q.ConfirmTask(ctx, db.ConfirmTaskParams{OrgGrn: t.org(), ID: t.id(), ByGrn: by.ID}),
			"confirm a task", nil, nil)
	})
	if err != nil {
		return task.State{}, err
	}
	return out, nil
}

// botOf is the bot that has a task given to assignee: itself, or the one
// in the seat, and empty for a person, an empty seat and somebody who is
// not active.
func (t onTask) botOf(ctx context.Context, assignee string) (string, error) {
	p, err := t.party(ctx, assignee)
	if errors.Is(err, task.ErrOrg) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	who, err := grn.Parse(p.ID)
	if err != nil {
		return "", errorx.Wrap(err, "stored assignee", errorx.KindInternal)
	}
	if !p.Bot || contact.IsSeat(who) {
		return "", nil
	}
	return p.ID, nil
}
