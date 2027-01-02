package document

import "github.com/garamsh/garam/lib/errorx"

// ErrMoveChanged is a confirmed move that would no longer change access
// as its preview said (ADR-0429 decision 5).
var ErrMoveChanged = errorx.NewWithCode(errorx.KindAlreadyExists, "cowork.move_changed",
	"what the move would change is no longer what was confirmed", nil)

// MoveEffect is what a move changes of who may reach the page.
type MoveEffect struct {
	ChangesAccess bool
	// Opening is whom it opens which pages to.
	Opening Opening
	// Stamp names the change: two moves that change the same have the
	// same stamp.
	Stamp string
}

// StayStamp is the stamp of a move among a page's siblings, which
// changes nothing of who may reach it.
const StayStamp = "stays"
