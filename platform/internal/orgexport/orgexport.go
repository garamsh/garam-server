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

// Sentinel errors.
var (
	// ErrNotFound is an export that is not there or has ended.
	ErrNotFound = errorx.NewWithCode(errorx.KindNotFound, "org_export_unknown", "there is no such file", nil)
	// ErrNotOwner is somebody who is no active owner of the organization.
	ErrNotOwner = errorx.New(errorx.KindPermissionDenied, "only an owner prepares the company's data")
	// ErrPreparing is a second file while one is being prepared.
	ErrPreparing = errorx.NewWithCode(errorx.KindAlreadyExists, "org_export_preparing",
		"a file is being prepared already", nil)
	// ErrUnconfigured is a garam with no store for files.
	ErrUnconfigured = errorx.NewWithCode(errorx.KindFailedPrecondition, "org_export_unconfigured",
		"this garam has no store for files", nil)
	// ErrEnded is what a try is told once its export is no longer its
	// own: canceled, deleted, or taken by another process.
	ErrEnded = errorx.New(errorx.KindAborted, "the file is no longer being prepared here")
	// errTooLarge is a file past the most one holds, in bytes or in how
	// many files are in it.
	errTooLarge = errorx.New(errorx.KindResourceExhausted, "the company's data is larger than one file holds")
)

// Export is one file of a company's data, as its row says.
type Export struct {
	ID      string
	AskedBy grn.GRN
	State   State
	AskedAt time.Time
	// ReadyAt and EndedAt are nil for a file that never was.
	ReadyAt, EndedAt *time.Time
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
// (garam's OrgExportPassed) and one of a skill, which it has none for.
const (
	KindDocument = "document"
	KindComment  = "comment"
	KindFile     = "file"
	KindTask     = "task"
	KindSkill    = "skill"
	KindEmail    = "email"
	KindAddress  = "email_address"
)

// Item names a thing that could not be put in, or not whole: a move or a
// question of a task that does not open names the task, a version of a
// skill the skill's page, and a file the page it is of, since those are
// what a person can open. It has no title.
type Item struct {
	Kind string
	ID   string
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
