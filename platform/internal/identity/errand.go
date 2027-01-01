package identity

import (
	"context"
	"errors"
	"slices"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/errorx"
)

// Errands is what the issuer reads the run of an errand at work
// through (ADR-0395 decision 12). The Cowork store is one.
type Errands interface {
	// RunOf answers the number of the errand's run at work for the bot,
	// the session and the key, or a refusal.
	RunOf(ctx context.Context, w document.ErrandWord) (int, error)
}

// WithErrands has the issuer exchange a token for an errand. An issuer
// given none refuses each.
func WithErrands(errands Errands) Option {
	return func(i *Issuer) { i.errands = errands }
}

// TaskErrands is what the issuer reads the run of a task's errand
// through. The task store is one.
type TaskErrands interface {
	// RunOf is as [Errands.RunOf], and answers [task.ErrUnknownErrand]
	// for an errand that is no task's.
	RunOf(ctx context.Context, w task.ErrandWord) (int, error)
}

// WithTaskErrands has the issuer exchange a token for a task's errand.
func WithTaskErrands(errands TaskErrands) Option {
	return func(i *Issuer) { i.taskErrands = errands }
}

// errandScope reports whether scope asks for nothing but reading and
// writing pages and tasks, which is all an errand's token is for. Which
// of them a run reaches, its routes say.
func errandScope(scope []string) bool {
	return !slices.ContainsFunc(scope, func(action string) bool {
		return action != org.ActionDocumentRead && action != org.ActionDocumentWrite &&
			action != org.ActionTaskRead && action != org.ActionTaskWrite
	})
}

// runAtWork is the run a token is asked for. Whatever the errand is
// not, its refusal is [ErrInvalidGrant] and says no more.
func (i *Issuer) runAtWork(ctx context.Context, w document.ErrandWord) (int, error) {
	// A task's errand is asked first: the move gave the errands of pages
	// their tasks' IDs, and the rows of before it say nothing since.
	run, err := 0, error(task.ErrUnknownErrand)
	if i.taskErrands != nil {
		run, err = i.taskErrands.RunOf(ctx, task.ErrandWord{
			Owner: w.Owner, Bot: w.Bot, ID: w.ID, Session: w.Session, Key: w.Key,
		})
	}
	if errors.Is(err, task.ErrUnknownErrand) {
		if i.errands == nil {
			return 0, ErrInvalidGrant
		}
		run, err = i.errands.RunOf(ctx, w)
	}
	if errorx.IsKind(err, errorx.KindNotFound) || errorx.IsKind(err, errorx.KindFailedPrecondition) {
		return 0, ErrInvalidGrant
	}
	return run, err
}
