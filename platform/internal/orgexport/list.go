package orgexport

import (
	"encoding/json"
	"io"

	"github.com/garamsh/garam/lib/errorx"
)

// List writes a JSON array to a file one value at a time, so that no
// more than one is in memory.
type List struct {
	to    io.Writer
	begun bool
}

// NewList begins the file name of w as a list.
func NewList(w Writer, name string) (*List, error) {
	to, err := w.Create(name, false)
	if err != nil {
		return nil, err
	}
	return &List{to: to}, nil
}

// Add writes v as the next value.
func (l *List) Add(v any) error {
	before := ",\n  "
	if !l.begun {
		l.begun, before = true, "[\n  "
	}
	if _, err := io.WriteString(l.to, before); err != nil {
		return err
	}
	return writeJSON(l.to, v, "  ")
}

// Close ends the list.
func (l *List) Close() error {
	end := "\n]\n"
	if !l.begun {
		end = "[]\n"
	}
	_, err := io.WriteString(l.to, end)
	return err
}

// WriteObject writes v as the whole of the file name of w.
func WriteObject(w Writer, name string, v any) error {
	to, err := w.Create(name, false)
	if err != nil {
		return err
	}
	if err := writeJSON(to, v, ""); err != nil {
		return err
	}
	_, err = io.WriteString(to, "\n")
	return err
}

// WriteLine writes v as one line to to.
func WriteLine(to io.Writer, v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return errorx.Wrap(err, "write a value of an export", errorx.KindInternal)
	}
	_, err = to.Write(append(line, '\n'))
	return err
}

// writeJSON writes v indented, every line but the first behind prefix.
func writeJSON(to io.Writer, v any, prefix string) error {
	out, err := json.MarshalIndent(v, prefix, "  ")
	if err != nil {
		return errorx.Wrap(err, "write a value of an export", errorx.KindInternal)
	}
	_, err = to.Write(out)
	return err
}
