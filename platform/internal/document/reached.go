package document

import "time"

// ReachedPage is a page a team or a project is shared with, as a list
// names it.
type ReachedPage struct {
	ID    string
	Kind  NodeKind
	Title string
}

// KeptComment is a comment on a page as it is kept: in a company's file
// and in what garam's staff are answered. Programs read these names
// (orgexport.FormatVersion).
type KeptComment struct {
	ID string `json:"id"`
	// Thread is the first comment of its conversation.
	Thread     string     `json:"thread"`
	By         string     `json:"by"`
	At         time.Time  `json:"at"`
	EditedAt   *time.Time `json:"editedAt,omitempty"`
	Body       string     `json:"body"`
	On         *Place     `json:"on,omitempty"`
	Deleted    bool       `json:"deleted,omitempty"`
	ResolvedBy string     `json:"resolvedBy,omitempty"`
	ResolvedAt *time.Time `json:"resolvedAt,omitempty"`
}
