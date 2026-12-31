package orgexport

import (
	"context"
	"io"

	"github.com/garamsh/garam/lib/grn"
)

// Part writes what one package has of an organization. A package that
// has some of what a company takes along gives one.
type Part interface {
	// WriteExport writes it to w. It reads by [Writer.Read] alone, in
	// transactions of a hundred rows at most.
	WriteExport(ctx context.Context, org grn.GRN, w Writer) error
}

// Writer is where a Part writes.
type Writer interface {
	// Read runs read, one short transaction, where the export goes on,
	// and answers ErrEnded where it does not. What is out of reach is
	// waited for: read runs again from its start, so what it leaves is
	// what its last run set.
	Read(ctx context.Context, read func(ctx context.Context) error) error
	// Create begins the file at name, whose parts are joined by "/" and
	// each made by [Name], and ends the one begun before. The bytes of
	// one that is packed already are kept as they are.
	Create(name string, packed bool) (io.Writer, error)
	// Pass says that a thing is left out since it does not open under a
	// key that did.
	Pass(item Item)
}
