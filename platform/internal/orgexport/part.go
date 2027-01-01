package orgexport

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"

	"github.com/garamsh/garam/lib/errorx"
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
	// Pass says that a thing, or what it says, is left out since it does
	// not open under a key that did.
	Pass(item Item)
	// LeaveOutOlder says that n older emails are left out for the file
	// holds no more.
	LeaveOutOlder(n int)
}

// PageSize is how many rows one [Writer.Read] reads at most.
const PageSize = 100

// Page answers at most PageSize rows after the one whose key is after,
// in the order of their keys, and from the first where after is empty.
type Page[T any] func(ctx context.Context, after string) ([]T, error)

// EachRow reads the rows of page through w and gives each to do. key is
// a row's.
func EachRow[T any](ctx context.Context, w Writer, page Page[T], key func(T) string, do func(T) error) error {
	for after := ""; ; {
		var rows []T
		err := w.Read(ctx, func(ctx context.Context) (err error) {
			rows, err = page(ctx, after)
			return err
		})
		if err != nil {
			return err
		}
		for _, row := range rows {
			if err := do(row); err != nil {
				return err
			}
		}
		if len(rows) < PageSize {
			return nil
		}
		after = key(rows[len(rows)-1])
	}
}

// Row is a row of a table as the JSON it is in the file.
type Row struct {
	Key   string
	Value []byte
}

// AsRows are the rows a query answered under the names of a [Row].
func AsRows[T ~struct {
	Key   string
	Value []byte
}](rows []T) []Row {
	out := make([]Row, len(rows))
	for i, r := range rows {
		out[i] = Row(r)
	}
	return out
}

func (r Row) key() string { return r.Key }

// With is r, whose value is an object with a member at least, with the
// member name beside the others, for what the database cannot read.
func (r Row) With(name string, value any) (Row, error) {
	member, err := json.Marshal(map[string]any{name: value})
	if err != nil {
		return Row{}, errorx.Wrap(err, "write "+name, errorx.KindInternal)
	}
	object := bytes.TrimRight(r.Value, " \n")
	r.Value = slices.Concat(object[:len(object)-1], []byte{','}, member[1:])
	return r, nil
}

// ListRows writes the rows of page as a list, the file name of w.
func ListRows(ctx context.Context, w Writer, name string, page Page[Row]) error {
	list, err := NewList(w, name)
	if err != nil {
		return err
	}
	if err := EachRow(ctx, w, page, Row.key, func(r Row) error { return list.Add(json.RawMessage(r.Value)) }); err != nil {
		return err
	}
	return list.Close()
}

// LineRows writes the rows of page a line each, the file name of w.
func LineRows(ctx context.Context, w Writer, name string, page Page[Row]) error {
	to, err := w.Create(name, false)
	if err != nil {
		return err
	}
	return EachRow(ctx, w, page, Row.key, func(r Row) error { return WriteLine(to, json.RawMessage(r.Value)) })
}
