package postgres

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/asking"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
)

// held is what a request of a bot's run is held to (ADR-0475 decision 6):
// a task's party rule asks no policy service, so it is asked of who asked
// here. The zero value holds nothing, for a request of no such run.
type held struct {
	on bool
	// among are the tasks each who asked is in. The rows of the Inbox are
	// of these alone.
	among []pgtype.UUID
	// tasks are among and the one the run is on, which the bot reads
	// without asking who asked.
	tasks []pgtype.UUID
	// links is that the rows of no task are shown, which are the bot's own.
	links bool
}

// holding reads what the request is held to.
func (o ofOrg) holding(ctx context.Context) (held, error) {
	bound, ok := asking.Bounded(ctx)
	if !ok {
		return held{}, nil
	}
	among, err := o.q.TasksAllAreIn(ctx, db.TasksAllAreInParams{OrgGrn: o.org.String(), Whom: bound.Askers})
	if err != nil {
		return held{}, pgxerr.Classify(err, "read the tasks of who asked", nil, nil)
	}
	h := held{on: true, among: among, tasks: among, links: !bound.Outsider}
	if own, err := uuid.Parse(bound.Task); err == nil {
		h.tasks = append(slices.Clone(among), uid(own))
	}
	return h, nil
}

// gives reports whether the task of id is read.
func (h held) gives(id uuid.UUID) bool { return !h.on || slices.Contains(h.tasks, uid(id)) }

// bars reports whether a request of a run is held off the task of id,
// which people are in.
func bars(ctx context.Context, id uuid.UUID, people []string) bool {
	bound, ok := asking.Bounded(ctx)
	return ok && bound.Task != id.String() && !bound.Among(people)
}

// others reports whether the request is of a run somebody beside the bot
// and its owner asked in, which is given nothing of the bot's own.
func others(ctx context.Context) bool {
	bound, ok := asking.Bounded(ctx)
	return ok && bound.Outsider
}
