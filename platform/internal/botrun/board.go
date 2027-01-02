package botrun

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/grn"
)

// Running is the state of a run that did not end, beside the endings.
const Running = "running"

// Start is one way a bot's start on a task stands: a run on it, or what
// waits for one.
type Start struct {
	Task string
	// Bot is whose rows wait, empty for a run.
	Bot string
	// Running is a run its bot is at. Without it, Starting is a run
	// handed to a place that has not begun it, and Busy that the bot of
	// what waits is at other work.
	Running, Starting, Busy bool
	Since                   time.Time
	// Until is when a limit on starts lets it through, zero for none.
	Until time.Time
}

// Viewer is a person who reads or stops the runs of one bot.
type Viewer struct {
	Who grn.GRN
	// Configures is that the viewer may configure the bot.
	Configures bool
}

// Shown is a run as the store answers it to a viewer.
type Shown struct {
	ID   string
	Kind Kind
	// State is Running or how the run ended.
	State   string
	Outside bool
	BegunAt time.Time
	// EndedAt is zero while the run is open.
	EndedAt time.Time
	// Askers are who asked for it, and Asked that the viewer is one.
	Askers []string
	Asked  bool
	// Restartable is that the run was cut off or set aside, was not
	// started again, and has rows to start on.
	Restartable bool
	// Task is the task the run is on, empty where it is on none.
	Task string
}

// Whole reports whether v is told who asked and what the run holds
// beside that it runs (garam ADR-0481): who asked, and who may
// configure the bot of a run nobody's turn began. Of a call from Slack it
// is who called alone (garam ADR-0485 decision 13). A kind this package
// does not know is a turn's.
func (v Viewer) Whole(s Shown) bool {
	if s.Asked {
		return true
	}
	switch s.Kind {
	case KindGiven, KindAutomation, KindWait:
		return v.Configures
	case KindChat, KindOwner, KindSlack:
		return false
	}
	return false
}

// ShownQuery asks for a page of the runs of a bot as a viewer is listed
// them: the latest first.
type ShownQuery struct {
	Org, Bot grn.GRN
	Viewer   Viewer
	// State is the only state listed, empty for all.
	State string
	// BeforeAt and BeforeID are the last run of the page before, zero
	// at the start.
	BeforeAt time.Time
	BeforeID string
	Most     int
}

// ToStop is what a stop of a run is judged by.
type ToStop struct {
	Kind Kind
	// Over is that the run ended, and Asked that the viewer asked for
	// it.
	Over  bool
	Asked bool
}

// Board is the runs as people see and stop them.
type Board interface {
	// Starts answers how the starts of bots on the tasks of org stand.
	// It says nothing of who asked or of what a run does.
	Starts(ctx context.Context, org grn.GRN, tasks []string) ([]Start, error)
	// Shown answers the runs v may be listed, of the last 90 days: one
	// not ended to all, an ended one to who it is whole to, and none
	// that did not begin.
	Shown(ctx context.Context, q ShownQuery) ([]Shown, error)
	// One answers the run id as Shown would list it to v, and
	// ErrNotFound for any other.
	One(ctx context.Context, org, bot grn.GRN, id string, v Viewer) (Shown, error)
	// ForStop answers ErrNotFound for an id that is no run of the bot,
	// or one not listed to anybody for how or when it ended.
	ForStop(ctx context.Context, org, bot grn.GRN, id string, who grn.GRN) (ToStop, error)
	// Stop tells the run to stop. One that ended is left as it is.
	Stop(ctx context.Context, id string) error
	// Restart has what the run id was started for wait to start again.
	// It is ErrState for a run that was not cut off or set aside or was
	// started for nothing, and nil for one started again before.
	Restart(ctx context.Context, id string) error
}
