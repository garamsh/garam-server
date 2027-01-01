package orgexport

import (
	"context"
	"time"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/grn"
)

// Repository keeps the rows of the exports and of the objects their
// files are in.
type Repository interface {
	// Prepare makes a row for a new export that by asks for, an owner
	// who is not suspended or ErrNotOwner, and tells everybody who runs
	// org in its transaction. weight is the bytes the organization
	// keeps, and room those that all exports may hold together. It
	// answers ErrPreparing where there is one, a [LimitError] past
	// MaxBegun, and ErrBusy where there is no room.
	Prepare(ctx context.Context, org, by grn.GRN, weight, room int64) (Export, error)
	// List answers the exports of org, the latest first, and Get one of
	// them or ErrNotFound.
	List(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]Export, error)
	Get(ctx context.Context, org grn.GRN, id string) (Export, error)
	// Passed answers what the file id has not, by kind and ID.
	Passed(ctx context.Context, org grn.GRN, id string, f listfilter.Filter) ([]Item, error)
	// Cancel ends an export that is being prepared, and Delete one that
	// is ready. Each does nothing where it was done before, and is
	// ErrState in any other state.
	Cancel(ctx context.Context, org grn.GRN, id string) error
	Delete(ctx context.Context, org grn.GRN, id string) error
	// File answers how to read the file id, or ErrState where it is not
	// ready.
	File(ctx context.Context, org grn.GRN, id string) (File, error)
	// Downloaded writes that by begins to download the file id, and
	// tells everybody who runs org, in one transaction. It is ErrState
	// where the file is not ready or is not by's, and ErrNotOwner where
	// by is no active owner.
	Downloaded(ctx context.Context, org, by grn.GRN, id string) error
	// Readable is ErrEnded where f is no longer ready or who asked for it
	// is no active owner.
	Readable(ctx context.Context, org grn.GRN, f File) error

	// Take holds the next export for a lease under a new key, with what
	// a try before left deleted, or answers false where none waits. One
	// that a process stopped at counts as failed once more, and has
	// failed for good at MaxFailures.
	Take(ctx context.Context, lease time.Duration) (Try, bool, error)
	// Renew holds t for another lease, or answers ErrEnded.
	Renew(ctx context.Context, t Try, lease time.Duration) error
	// Held answers ErrEnded where t is no longer the caller's.
	Held(ctx context.Context, t Try) error
	// NamePiece names the object the next piece of t goes to, which may
	// be on its way for as long as hold, or answers ErrEnded.
	NamePiece(ctx context.Context, t Try, number int, hold time.Duration) (object string, err error)
	// Finish makes the file of t ready, of pieces pieces, and deletes the
	// one the organization had. passed is how many things it has not, of
	// which named are named.
	Finish(ctx context.Context, t Try, size int64, pieces, passed int, named []Item) error
	// GiveBack ends the hold of t, and counts it as failed where failed
	// is set.
	GiveBack(ctx context.Context, t Try, failed bool) error
	// Abandon ends the export of t as one that failed for good.
	Abandon(ctx context.Context, t Try) error

	// Lapse deletes the files that were kept for keep, and fails what
	// was not made within giveUp.
	Lapse(ctx context.Context, keep, giveUp time.Duration) error
	// DueObjects answers at most most objects to delete, in the order of
	// their IDs after after, and Deleted forgets those that are gone.
	DueObjects(ctx context.Context, after string, most int) ([]string, error)
	Deleted(ctx context.Context, objects []string) error
}
