package orgexport

import (
	"bytes"
	"encoding/json"
	"io"

	"github.com/garamsh/garam/lib/errorx"
)

// List writes a JSON array to a file one value at a time, so that no
// more than one is in memory.
type List struct {
	to io.Writer
	// prefix is before each of its lines but the first.
	prefix string
	begun  bool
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
	before := ","
	if !l.begun {
		l.begun, before = true, "["
	}
	if _, err := io.WriteString(l.to, before+"\n"+l.prefix+"  "); err != nil {
		return err
	}
	return writeJSON(l.to, v, l.prefix+"  ")
}

// Close ends the list and its file.
func (l *List) Close() error {
	if err := l.end(); err != nil {
		return err
	}
	_, err := io.WriteString(l.to, "\n")
	return err
}

func (l *List) end() error {
	end := "\n" + l.prefix + "]"
	if !l.begun {
		end = "[]"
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
	line, err := encode(v, "", "")
	if err != nil {
		return err
	}
	_, err = to.Write(append(line, '\n'))
	return err
}

// writeJSON writes v indented, every line but the first behind prefix.
func writeJSON(to io.Writer, v any, prefix string) error {
	out, err := encode(v, prefix, "  ")
	if err != nil {
		return err
	}
	_, err = to.Write(out)
	return err
}

// encode is v as JSON with its text as it was written.
func encode(v any, prefix, indent string) ([]byte, error) {
	var out bytes.Buffer
	to := json.NewEncoder(&out)
	to.SetEscapeHTML(false)
	to.SetIndent(prefix, indent)
	if err := to.Encode(v); err != nil {
		return nil, errorx.Wrap(err, "write a value of an export", errorx.KindInternal)
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}
