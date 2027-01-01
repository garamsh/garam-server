// Package automation is the work a person has a cluster's bot do at set
// times (garam ADR-0481 decision 13, ADR-0475 decision 13). One is its
// maker's: nobody else reads its words.
package automation

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ColumnWords is where the sealed words of an automation stand, as their
// binding names it.
const ColumnWords = "bot_automations.words"

const (
	// MaxPerMaker is how many one person has with one bot.
	MaxPerMaker = 20
	// MaxInstruction is how many characters an instruction has.
	MaxInstruction = 8000
	maxTools       = 100
	maxToolName    = 128
)

// The refusals. None holds a word of an automation.
var (
	ErrNotFound = errorx.New(errorx.KindNotFound, "there is no such automation")
	// ErrSchedule is a schedule that is not one or comes round too often.
	ErrSchedule = errorx.NewWithReason(errorx.KindInvalidArgument, errorx.Reason{Code: "automation.schedule"},
		"a schedule is every 5 minutes or more, or a time of day in a named time zone, daily or on days of the week")
	// ErrTrigger is one that says no schedule, or something beside it.
	ErrTrigger = errorx.NewWithReason(errorx.KindInvalidArgument, errorx.Reason{Code: "automation.trigger"},
		"an automation has a schedule and nothing else that starts it")
	// ErrMaker is a change that is its maker's alone, and a bot that
	// makes, reads or changes one while it is at no turn of one person's
	// own, or at one with outside words in it.
	ErrMaker = errorx.NewWithReason(errorx.KindPermissionDenied, errorx.Reason{Code: "automation.maker"},
		"only its maker may do this, or the bot in a turn they wrote with no words from outside in it")
	ErrChanged = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: "automation.changed"},
		"the automation was changed since: read it again")
	ErrTooMany = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: "automation.too_many"},
		"one person has at most 20 automations with one bot")
	// ErrID is an ID that another automation has.
	ErrID = errorx.New(errorx.KindAlreadyExists, "draw another ID for it")

	errInstruction = errorx.New(errorx.KindInvalidArgument, "instruction is 1 to 8000 characters of text")
	errAllow       = errorx.New(errorx.KindInvalidArgument, "allow names at most 100 tools, and of chat, mail, document and todo")
)

// Off is why garam has an automation off, empty where a person turned it
// off.
type Off string

// OffNotShown is that the bot made or changed it, and its maker has not
// pressed the card that shows it.
const OffNotShown Off = "not_shown"

// Words are what a bot is told in an automation and what it may use
// there (garam ADR-0320 decision 6), which its maker alone reads.
type Words struct {
	Instruction string `json:"instruction"`
	Allow       Allow  `json:"allow"`
}

// Allow is the tools a bot may use in an automation, and what it may make.
type Allow struct {
	Tools   []string `json:"tools"`
	Outputs []string `json:"outputs"`
}

// outputs are what an automation may make.
var outputs = []string{"chat", "mail", "document", "todo"}

// Check answers w with each output once and in order, or why it is
// refused.
func (w Words) Check() (Words, error) {
	if n := utf8.RuneCountInString(w.Instruction); n > MaxInstruction || !utf8.ValidString(w.Instruction) ||
		strings.TrimSpace(w.Instruction) == "" || strings.ContainsRune(w.Instruction, 0) {
		return Words{}, errInstruction
	}
	allow, err := w.Allow.check()
	if err != nil {
		return Words{}, err
	}
	return Words{Instruction: w.Instruction, Allow: allow}, nil
}

func (a Allow) check() (Allow, error) {
	if len(a.Tools) > maxTools || len(a.Outputs) > len(outputs) {
		return Allow{}, errAllow
	}
	for _, tool := range a.Tools {
		if tool == "" || !utf8.ValidString(tool) || utf8.RuneCountInString(tool) > maxToolName || strings.ContainsFunc(tool, unicode.IsControl) {
			return Allow{}, errAllow
		}
	}
	for _, o := range a.Outputs {
		if !slices.Contains(outputs, o) {
			return Allow{}, errAllow
		}
	}
	out := Allow{Tools: append([]string{}, a.Tools...), Outputs: append([]string{}, a.Outputs...)}
	slices.Sort(out.Outputs)
	out.Outputs = slices.Compact(out.Outputs)
	return out, nil
}

// Automation is one as its viewer reads it.
type Automation struct {
	ID       string
	Maker    grn.GRN
	Schedule Schedule
	On       bool
	OffFor   Off
	// Words is nil for anybody but its maker, and where they no longer
	// open.
	Words *Words
	// DueAt is zero while it is off, and RanAt where it has not run.
	DueAt, RanAt time.Time
	Version      int
	CreatedAt    time.Time
}

// Viewer is who reads the automations of a bot.
type Viewer struct {
	Who grn.GRN
	// Own is that they may chat with the bot, and so read their own.
	Own bool
	// Configures is that they may configure it, and so are told of each
	// that there is without its words.
	Configures bool
}

// Draft is an automation to make.
type Draft struct {
	ID       string
	Org, Bot grn.GRN
	Maker    grn.GRN
	Schedule Schedule
	Words    Words
	On       bool
	// Run is the run of the bot that makes it for Maker, empty where they
	// make it themselves. It is off then, whatever On says.
	Run string
}

// Change is what becomes of an automation, nil for what stays.
type Change struct {
	ID       string
	Org, Bot grn.GRN
	// By is who changes it, for whom a bot does where Run is set.
	By       Viewer
	Run      string
	Version  int
	Schedule *Schedule
	// Instruction and Allow are of its words.
	Instruction *string
	Allow       *Allow
	On          *bool
}

// turnsOff reports whether c turns it off and does nothing else, which
// is all that somebody who is not its maker may.
func (c Change) turnsOff() bool {
	return c.On != nil && !*c.On && c.Schedule == nil && c.Instruction == nil && c.Allow == nil
}

// Allowed answers ErrMaker where c is not of its maker and is none that
// another may make.
func (c Change) Allowed(maker grn.GRN) error {
	if c.By.Own && c.By.Who == maker || c.By.Configures && c.Run == "" && c.turnsOff() {
		return nil
	}
	return ErrMaker
}

// Sees reports whether v is told of an automation of maker's.
func (v Viewer) Sees(maker grn.GRN) bool { return v.Configures || v.Own && v.Who == maker }

// Store keeps the automations of an organization's clusters' bots, their
// words sealed under the organization's space key.
type Store interface {
	// Make keeps d, or answers the one that the same maker made with its
	// ID. ErrMaker is a Run that is not at a turn of the maker's own.
	Make(ctx context.Context, d Draft) (Automation, error)
	// List answers those of the bot that v sees, the latest made first.
	List(ctx context.Context, org, bot grn.GRN, v Viewer, f listfilter.Filter) ([]Automation, error)
	// Find answers one, or ErrNotFound where v does not see it.
	Find(ctx context.Context, org, bot grn.GRN, id string, v Viewer) (Automation, error)
	// Change makes c, and answers the automation after it.
	Change(ctx context.Context, c Change) (Automation, error)
	// Drafted answers the version of one that the bot made or changed for
	// maker in run, which they have not turned on, or ErrNotFound.
	Drafted(ctx context.Context, org, bot, maker grn.GRN, id, run string) (int, error)
	// Delete deletes one that v sees.
	Delete(ctx context.Context, org, bot grn.GRN, id string, v Viewer) error
}
