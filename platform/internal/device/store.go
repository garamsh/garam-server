package device

import (
	"context"

	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// Store keeps people's lists of devices. It judges no document: what
// writes one is given to it as a function, which it runs with the list
// held, so that no other write of it happens meanwhile.
type Store interface {
	// Begin keeps first as a new list of owner's. replaces names the last
	// entry of the list it takes the place of, and is nil where owner has
	// none. Anything else is ErrListMoved.
	Begin(ctx context.Context, owner grn.GRN, first Entry, replaces *remote.Hash) error
	// Append adds to owner's list the entry judge makes of the entries
	// the list has, the first one first.
	Append(ctx context.Context, owner grn.GRN, list remote.Hash,
		judge func(entries []remote.Signed) (Entry, error)) error
	// PutKeyDocument keeps what judge makes of the list's entries and the
	// key document held of the listed device id.
	PutKeyDocument(ctx context.Context, owner grn.GRN, id remote.Hash,
		judge func(entries []remote.Signed, held KeyDocument) (KeyDocument, error)) error
	// BeginApproval opens owner's approval under id, which ends 2 minutes
	// from now, in the place of the one before.
	BeginApproval(ctx context.Context, owner grn.GRN, id remote.RandomID, way remote.Way) (Approval, error)
	// OpenApproval answers owner's approval that has not ended, or
	// ErrNoApproval.
	OpenApproval(ctx context.Context, owner grn.GRN) (Approval, error)
	EndApproval(ctx context.Context, owner grn.GRN, id remote.RandomID) error
	// GivePart keeps what judge makes of owner's open approval id, with
	// the approval held. One that is not open is ErrApprovalOver.
	GivePart(ctx context.Context, owner grn.GRN, id remote.RandomID,
		judge func(held Approval) (Approval, error)) (Approval, error)
	// PutLeaving keeps the leaving judge makes of the list's entries as
	// that of the listed device id. A released one is handed to the other
	// devices and ends what waits for the browser, and stays released.
	PutLeaving(ctx context.Context, owner grn.GRN, id remote.Hash, released bool,
		judge func(entries []remote.Signed) (remote.Signed, error)) error
	// ClaimDevice makes session that of the device judge answers, of the
	// list's entries and released leavings. A session that is not
	// owner's is remote.ErrClaim.
	ClaimDevice(ctx context.Context, owner grn.GRN, session string,
		judge func(entries, leavings []remote.Signed) (remote.Hash, error)) (remote.Hash, error)
	// Leavings answers the released leavings of owner's listed devices.
	Leavings(ctx context.Context, owner grn.GRN) ([]remote.Signed, error)
}
