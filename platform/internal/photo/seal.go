package photo

import (
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// ColumnKey is what a photo's sealed key is bound to beside its row.
const ColumnKey = "user_photos.photo_key"

// piece is the place a picture is sealed to, as a piece of a file is
// (ADR-0385): its one piece, bound to whose it is and to the object at
// its address, so that one put under another's row or name does not
// open.
func piece(owner grn.GRN, id string, size int) cowork.Piece {
	return cowork.Piece{File: owner.String(), Size: int64(size), Object: ObjectPrefix + id}
}
