package bot

import (
	"time"

	"github.com/garamsh/garam/lib/grn"
)

// Assignment binds one bot to what holds it: an operator (ADR-0012).
// A bot a standalone host's supervisor held keeps that supervisor's
// GRN, which nothing authenticates as since garam ADR-0337. The epoch rises with every
// assignment and fences the assignee it replaced: a state report is
// accepted only at the current epoch, so a pod left running by a
// previous assignee writes nothing.
//
// Every field is persisted on the row and exported: the type holds no
// invariant over them, so it is a data carrier (ADR-0069).
type Assignment struct {
	Bot       grn.GRN
	Assignee  grn.GRN
	Epoch     int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// NewAssignment binds the bot to the assignee at epoch, as of now.
// Which pairings are legal is the schema's decision and not this
// domain's (ADR-0015), so this constructs a value and validates none.
func NewAssignment(botGRN, assigneeGRN grn.GRN, epoch int) *Assignment {
	now := time.Now().UTC()
	return &Assignment{
		Bot:       botGRN,
		Assignee:  assigneeGRN,
		Epoch:     epoch,
		CreatedAt: now,
		UpdatedAt: now,
	}
}
