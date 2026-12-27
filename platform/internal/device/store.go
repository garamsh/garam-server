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
}
