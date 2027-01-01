// Package botwait is what a cluster's bot waits for: a time at which it
// goes on once with the work it is at (garam ADR-0481 decision 14).
package botwait

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ColumnWords is where the sealed words of a wait stand, as their
// binding names it.
const ColumnWords = "bot_waits.words"

const (
	// MaxPerBot is how many one bot has at once.
	MaxPerBot = 30
	// Soonest and Latest bound how far ahead one is for.
	Soonest = time.Minute
	Latest  = 30 * 24 * time.Hour
	maxNote = 200
)

// The refusals.
var (
	ErrNotFound = errorx.New(errorx.KindNotFound, "there is no such wait in this conversation")
	ErrTime     = errorx.NewWithReason(errorx.KindInvalidArgument, errorx.Reason{Code: "wait.time"},
		"a wait is for a time from a minute to 30 days ahead")
	ErrTooMany = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: "wait.too_many"},
		"a bot has at most 30 waits at once")
	// ErrTooDeep is one of a run at the end of its chain.
	ErrTooDeep = errorx.NewWithReason(errorx.KindPermissionDenied, errorx.Reason{Code: "bot.too_deep"},
		"this chain of work that started work is as long as it may be: a person starts the next")
	// ErrID is an ID that another wait has.
	ErrID = errorx.New(errorx.KindAlreadyExists, "draw another ID for it")

	errNote = errorx.New(errorx.KindInvalidArgument, "note is at most 200 characters on one line")
)

// Wait is one that is not over.
type Wait struct {
	ID string
	At time.Time
	// Note is the bot's own words of what it waits for, empty for none
	// and where they no longer open.
	Note string
	// Outside is that the run that made it bears the mark of outside
	// words.
	Outside   bool
	CreatedAt time.Time
}

// Draft is a wait to make.
type Draft struct {
	ID       string
	Org, Bot grn.GRN
	// Run is the one that makes it.
	Run  string
	At   time.Time
	Note string
}

// CheckNote refuses a note that is too long or on more than one line.
func CheckNote(note string) error {
	if !utf8.ValidString(note) || utf8.RuneCountInString(note) > maxNote || strings.ContainsFunc(note, unicode.IsControl) ||
		strings.ContainsAny(note, "\u2028\u2029") {
		return errNote
	}
	return nil
}

// Store keeps the waits of clusters' bots. Each question is a run's of
// the bot, and is of the waits of that run's conversation alone.
type Store interface {
	// Make keeps d, or answers the one that the same conversation made
	// with its ID. It is botrun.ErrOver of a run that is over.
	Make(ctx context.Context, d Draft) (Wait, error)
	// List answers those not yet due, the soonest first.
	List(ctx context.Context, org, bot grn.GRN, run string, f listfilter.Filter) ([]Wait, error)
	// Delete takes back one that is not yet due.
	Delete(ctx context.Context, org, bot grn.GRN, run, id string) error
}
