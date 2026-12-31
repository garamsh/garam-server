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

// PageSize is how many rows one [Writer.Read] reads at most.
const PageSize = 100

// EachRow reads rows a page of PageSize at a time through w and gives
// each to do. read answers those after the row whose key is after, in
// the order of their keys, and from the first where after is empty.
func EachRow[T any](ctx context.Context, w Writer, read func(ctx context.Context, after string) ([]T, error),
	key func(T) string, do func(T) error,
) error {
	for after := ""; ; {
		var page []T
		err := w.Read(ctx, func(ctx context.Context) (err error) {
			page, err = read(ctx, after)
			return err
		})
		if err != nil {
			return err
		}
		for _, row := range page {
			if err := do(row); err != nil {
				return err
			}
		}
		if len(page) < PageSize {
			return nil
		}
		after = key(page[len(page)-1])
	}
}

// ListRows writes the file name of w as the list of what as makes of
// each row, read as [EachRow] reads them.
func ListRows[T any](ctx context.Context, w Writer, name string, read func(ctx context.Context, after string) ([]T, error),
	key func(T) string, as func(T) any,
) error {
	list, err := NewList(w, name)
	if err != nil {
		return err
	}
	if err := EachRow(ctx, w, read, key, func(row T) error { return list.Add(as(row)) }); err != nil {
		return err
	}
	return list.Close()
}
