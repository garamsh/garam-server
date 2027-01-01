package orgexport

import (
	"bytes"
	"context"
	"io"

	"github.com/garamsh/garam/lib/errorx"
)

// Collected is a [Writer] that keeps in memory what one thing is in the
// file, for an answer that has that thing alone. It waits for nothing.
type Collected struct {
	// Files are what was written, in its order.
	Files []*bytes.Buffer
	// Passed is what was left out.
	Passed []Item
}

var _ Writer = (*Collected)(nil)

// Read implements [Writer].
func (c *Collected) Read(ctx context.Context, read func(ctx context.Context) error) error {
	return read(ctx)
}

// Create implements [Writer].
func (c *Collected) Create(string, bool) (io.Writer, error) {
	c.Files = append(c.Files, &bytes.Buffer{})
	return c.Files[len(c.Files)-1], nil
}

// Pass implements [Writer].
func (c *Collected) Pass(item Item) { c.Passed = append(c.Passed, item) }

// Only answers the one file that was written, and false where the thing
// did not open and none was.
func (c *Collected) Only() ([]byte, bool, error) {
	switch len(c.Files) {
	case 0:
		return nil, false, nil
	case 1:
		return c.Files[0].Bytes(), true, nil
	}
	return nil, false, errorx.New(errorx.KindInternal, "more than one file was written of one thing")
}
