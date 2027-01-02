// Package orgexport makes what an organization has into one sealed file
// that an owner downloads (ADR-0479). Each package that keeps some of it
// writes its own part, and this one reads no table of another.
package orgexport

import (
	"time"

	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ColumnKey is where the sealed key of a file stands, as its binding
// names it.
const ColumnKey = "org_exports.file_key"

const (
	// Keep is how long a file that is ready is kept.
	Keep = 3 * 24 * time.Hour
	// MaxPassed is how many of the things left out are named.
	MaxPassed = 1000
	// MaxFailures is how many beginnings may fail before the file does.
	MaxFailures = 3
	// MaxBegun is how many an organization asks for in BegunWhile.
	MaxBegun   = 3
	BegunWhile = 24 * time.Hour
)

// State is what an export is in.
type State string

// The states of an export. The last three are its ends.
const (
	Preparing State = "preparing"
	Ready     State = "ready"
	Failed    State = "failed"
	Canceled  State = "canceled"
	Deleted   State = "deleted"
)

// The codes an API answers a refusal with.
const (
	ReasonPreparing    = "org_export_preparing"
	ReasonLimit        = "org_export_limit"
	ReasonBusy         = "org_export_busy"
	ReasonState        = "org_export_state"
	ReasonUnconfigured = "org_export_unconfigured"
)

// Sentinel errors.
var (
	// ErrNotFound is an export that is not there.
	ErrNotFound = errorx.New(errorx.KindNotFound, "there is no such download")
	// ErrState is an operation that the state of an export does not
	// allow.
	ErrState = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonState},
		"the download is in no state that allows this")
	// ErrNotOwner is somebody who is no active owner of the organization.
	ErrNotOwner = errorx.New(errorx.KindPermissionDenied, "only an owner prepares the company's data")
	// ErrPreparing is a second file while one is being prepared.
	ErrPreparing = errorx.NewWithReason(errorx.KindAlreadyExists, errorx.Reason{Code: ReasonPreparing},
		"a file is being prepared already")
	// ErrNotAsker is an owner who did not ask for the file.
	ErrNotAsker = errorx.New(errorx.KindPermissionDenied, "only the owner who prepared a download downloads it")
	// ErrBusy is a deployment whose files hold as much as they may
	// together.
	ErrBusy = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonBusy},
		"there is no room for another download now; ask again later")
	// ErrUnconfigured is a garam with no store for files.
	ErrUnconfigured = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonUnconfigured},
		"this garam has no store for files")
	// ErrEnded is what a try is told once its export is no longer its
	// own: canceled, deleted, or taken by another process.
	ErrEnded = errorx.New(errorx.KindAborted, "the file is no longer being prepared here")
	// errTooLarge is a file past the most one holds, in bytes or in how
	// many files are in it.
	errTooLarge = errorx.New(errorx.KindResourceExhausted, "the company's data is larger than one file holds")
	errLimit    = errorx.NewWithReason(errorx.KindResourceExhausted, errorx.Reason{Code: ReasonLimit},
		"three downloads were begun in the last 24 hours")
)

// LimitError refuses an export past [MaxBegun], with when another may be
// asked for.
type LimitError struct{ After time.Duration }

// Error implements error.
func (e *LimitError) Error() string { return errLimit.Error() }

// Unwrap answers the refusal.
func (e *LimitError) Unwrap() error { return errLimit }

// Export is one file of a company's data, as its row says.
type Export struct {
	ID      string
	AskedBy grn.GRN
	State   State
	AskedAt time.Time
	// StartedAt is when its making began, and nil while it waits.
	// ReadyAt and EndedAt are nil for a file that never was.
	StartedAt, ReadyAt, EndedAt *time.Time
	// Size is the bytes of a file that is or was ready.
	Size int64
	// Passed is how many things could not be put in.
	Passed int
}

// GoesAt is when a file that is ready is deleted, and false for any
// other.
func (e Export) GoesAt() (time.Time, bool) {
	if e.State != Ready || e.ReadyAt == nil {
		return time.Time{}, false
	}
	return e.ReadyAt.Add(Keep), true
}

// The kinds of the things that could not be put in, as the API names them
// (garam's OrgExportPassed), and those of a skill, a bot, a seat, what is
// declared on a cluster and a grant to garam's staff, which it has none
// for.
const (
	KindDocument    = "document"
	KindComment     = "comment"
	KindFile        = "file"
	KindTask        = "task"
	KindSkill       = "skill"
	KindBot         = "bot"
	KindSeat        = "seat"
	KindDeclaration = "declaration"
	KindEmail       = "email"
	KindStaffGrant  = "staff-grant"
)

// Act is what everybody who runs an organization is told was done with
// its data, or who asked for it alone, as garam's Inbox names it.
type Act string

// The acts. ActFailed is told to who asked.
const (
	ActAsked      Act = "export_asked"
	ActDownloaded Act = "export_downloaded"
	ActFailed     Act = "export_failed"
)

// Link answers what opens the export id of org. Its type names no
// resource that a rule can, so its service is said.
func Link(org grn.GRN, id string) string {
	return grn.NewIn(org.Identifier, "iam", "org-export", id).String()
}

// Item names a thing that could not be put in, or not whole: a move or a
// question of a task that does not open names the task, a version of a
// skill the skill's page, and a file the page it is of, since those are
// what a person can open. A bot and a seat are named by their GRNs. It
// has no title.
type Item struct {
	Kind string
	ID   string
	// On is the page or the task a comment is on, and zero for another
	// kind.
	On grn.GRN
}

// Link answers what opens the item of org, as garam's ResourceLink has
// it, or empty where nothing does.
func (i Item) Link(org grn.GRN) string {
	switch i.Kind {
	case KindDocument, KindFile, KindSkill:
		return grn.New(org.Identifier, "document", i.ID).String()
	case KindTask:
		return grn.New(org.Identifier, "task", i.ID).String()
	case KindBot, KindSeat:
		return i.ID
	case KindComment:
		if !i.On.IsZero() {
			return i.On.String() + "#comment=" + i.ID
		}
	}
	return ""
}

// Try is one beginning of an export, which the process that holds it
// makes from the start.
type Try struct {
	ID  string
	Org grn.GRN
	// Holder tells this process's hold from any other's.
	Holder string
	// Number tells it from the tries before, and Key is its own.
	Number int
	Key    blob.UnsizedKey
}

// File is what a file that is ready is read by.
type File struct {
	ID      string
	AskedBy grn.GRN
	Try     int
	Size    int64
	Key     blob.UnsizedKey
	// Objects are where its pieces are, in order.
	Objects []string
}

// Piece answers the place of the file's piece number.
func (f File) Piece(number int) blob.UnsizedPiece {
	return blob.UnsizedPiece{
		File: f.ID, Try: f.Try, Number: number, Object: f.Objects[number], Last: number == len(f.Objects)-1,
	}
}
