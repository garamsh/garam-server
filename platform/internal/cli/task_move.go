package cli

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// tasksMovedEvery is how often what is not moved yet is looked for, and
// heldAskedEvery how often who reads a held task is asked again
// (garam-server ADR-0467 decision 11).
const (
	tasksMovedEvery = time.Minute
	heldAskedEvery  = 24 * time.Hour
)

// orgReaders is whoever of an organization may read a page of it.
func orgReaders(documents *documentpg.Store) func(context.Context, grn.GRN) ([]document.ErrandReader, error) {
	return func(ctx context.Context, org grn.GRN) ([]document.ErrandReader, error) {
		return documents.OrgReaders(ctx, org, math.MaxInt32)
	}
}

// forbiddenGauge registers the count of the organizations the move leaves
// for their rules.
func forbiddenGauge(registry prometheus.Registerer) (prometheus.Gauge, error) {
	gauge := prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "garam_tasks_move_forbidden_organizations",
		Help: "Organizations whose tasks are not moved, for their rules that forbid documents.",
	})
	if err := registry.Register(gauge); err != nil {
		return nil, errorx.Wrap(err, "register the move's gauge", errorx.KindInternal)
	}
	return gauge, nil
}

// mover is what the move of tasks goes by. all is whether organizations
// that hold tasks of before are moved too.
type mover struct {
	documents *documentpg.Store
	tasks     *taskpg.Store
	seats     documentpg.SeatWork
	may       document.MayRead
	rules     documentpg.MoveRules
	all       bool
}

func (m mover) own(ctx context.Context) error {
	if m.all {
		return m.documents.MoveOwnNotices(ctx, m.tasks)
	}
	return m.documents.MoveOwnNoticesIfNone(ctx, m.tasks)
}

// org moves org, and reports whether it is left as it is.
func (m mover) org(ctx context.Context, org grn.GRN) (bool, error) {
	if m.all {
		return m.documents.MoveTasksUnlessForbidden(ctx, org, m.tasks, m.may, m.rules)
	}
	return m.documents.MoveTasksIfNothing(ctx, org, m.tasks, m.seats, m.may, m.rules)
}

// moveTasks moves the tasks of every organization not moved yet to the
// base, and the notices of no organization (garam-server ADR-0467
// decision 18), until ctx ends. Unless the server is set to move all, one
// that holds tasks of before is left as it is (ADR-0494). An organization
// that cannot be moved waits for the next turn and holds back no other.
func moveTasks(ctx context.Context, m mover, left prometheus.Gauge, logger *slog.Logger) {
	documents, tasks := m.documents, m.tasks
	turn := time.NewTicker(tasksMovedEvery)
	defer turn.Stop()
	var asked time.Time
	for {
		failed := func(what, org string, err error) {
			if !errors.Is(err, context.Canceled) {
				logger.ErrorContext(ctx, what, slog.String("org", org), slog.String("error", err.Error()))
			}
		}
		if err := m.own(ctx); err != nil {
			failed("the notices of no organization are not moved", "", err)
		}
		orgs, err := tasks.Unmoved(ctx)
		if err != nil {
			failed("the tasks to move are not read", "", err)
		}
		moved := 0
		for _, org := range orgs {
			held, err := m.org(ctx, org)
			if err != nil {
				failed("the tasks of an organization are not moved", org.String(), err)
				continue
			}
			if !held {
				moved++
			}
		}
		forbidden, err := tasks.Forbidden(ctx)
		if err != nil {
			failed("the organizations held for their rules are not read", "", err)
		} else {
			left.Set(float64(len(forbidden)))
			for _, f := range forbidden {
				logger.WarnContext(ctx, "tasks not moved for rules that forbid documents; see garam tasks status",
					slog.String("org", f.Org), slog.Any("rules", f.Rules))
			}
		}
		if moved > 0 {
			if err := tasks.Analyze(ctx); err != nil {
				failed("the task tables are not analyzed", "", err)
			}
		}
		if time.Since(asked) >= heldAskedEvery {
			asked = time.Now()
			held, err := tasks.HeldOrgs(ctx)
			if err != nil {
				failed("the held tasks are not read", "", err)
			}
			for _, org := range held {
				if err := documents.OpenHeld(ctx, org); err != nil {
					failed("the held tasks of an organization are not opened", org.String(), err)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-turn.C:
		}
	}
}
