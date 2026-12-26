package document

import "context"

// Caret is where a person's screen is in a node, passed to the node's
// readers and kept nowhere (ADR-0428).
type Caret struct {
	// Connection tells one screen from another. It is made from the
	// person and the ID their editor sent.
	Connection string `json:"connection"`
	Person     string `json:"person"`
	Name       string `json:"name"`
	Color      int    `json:"color"`
	// At is a Yjs relative position, as sent and never read; empty
	// takes the cursor away.
	At []byte `json:"at,omitempty"`
}

// CaretAnnouncer tells every process's followers of a node where a
// person is in it.
type CaretAnnouncer interface {
	AnnounceCaret(ctx context.Context, node string, p Caret) error
}
