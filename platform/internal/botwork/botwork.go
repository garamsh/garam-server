// Package botwork keeps the names the bots of a person's PC gave their
// works, for that person alone (ADR-0418 decision 11). No message,
// step or output of a work comes here.
package botwork

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	// Kept is how long a row is answered after its work ended, and after
	// its PC was last heard.
	Kept = time.Hour
	// Silence is how long a PC may be silent before the works it said
	// run are left out.
	Silence = 90 * time.Second
	// PerPC is the most rows a PC has: past it the oldest ended go.
	PerPC = 200
	// Sweep is how often what is past Kept is deleted.
	Sweep = time.Minute
)

// ColumnName is what a sealed name is bound to.
const ColumnName = "bot_work_names.name"

// ErrNoBot is a bot the caller does not own, which answers as one that
// does not exist.
var ErrNoBot = errorx.New(errorx.KindNotFound, "no such bot")

// State is how a work stands.
type State string

// The states of a work.
const (
	Running State = "running"
	Done    State = "done"
	Failed  State = "failed"
	Stopped State = "stopped"
)

// Named is one named work of a bot, as a PC sends it and as its owner
// reads it. ID is the PC's own.
type Named struct {
	Bot       grn.GRN
	ID        string
	Name      string
	State     State
	StartedAt time.Time
	// EndedAt is nil while the work runs.
	EndedAt *time.Time
}

// Report is what a PC says of its works.
type Report struct {
	// Session is the PC's.
	Session  string
	Owner    grn.GRN
	Revision int64
	// All says Changes replaces all that is held of the PC.
	All     bool
	Changes []Named
	Removed []string
}

// Keeps reports whether what r says is kept where the revision held is
// held.
func (r Report) Keeps(held int64) bool {
	return r.All || len(r.Changes)+len(r.Removed) > 0 && held == r.Revision-1
}

// SweepNames deletes what is past Kept, every until ctx is done. A
// failure is handed to warn and the sweep goes on.
func SweepNames(ctx context.Context, s Store, every time.Duration, warn func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := s.Forget(ctx, time.Now().UTC()); err != nil && ctx.Err() == nil {
			warn(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
