package bot

import (
	"context"
	"encoding/json"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam/lib/grn"
)

// DeclarationStore keeps the declarations placed on each record and the
// log of their changes (ADR-0187). Each write holds the record's row,
// appends one change at the record's next position, purges the changes
// older than ChangeRetention and wakes the record's held polls when it
// commits. app.ErrInstanceNotFound where the organization holds no
// record under g.
type DeclarationStore interface {
	// Declare places object on g under id: a new declaration at
	// generation 1, or the next generation of the live one id names on
	// g, answering whether it was new. An id placed on another record
	// is ErrDeclarationTaken, a tombstoned one ErrDeclarationTombstoned,
	// an object another live declaration of g names
	// ErrDeclaredObjectTaken, and one g's latest report shows held by a
	// cluster-owned object ErrDeclaredObjectHeld. Each of admits is asked,
	// in the write's own transaction, of the object id holds, nil for a
	// new one, and the first that refuses refuses the write.
	Declare(ctx context.Context, g grn.GRN, id string, object DeclaredObject,
		admits ...func(held json.RawMessage) error) (Declaration, bool, error)
	// Tombstone deletes g's live declaration id by a change at its next
	// generation, or answers ErrDeclarationNotFound.
	Tombstone(ctx context.Context, g grn.GRN, id string) (Declaration, error)
	// TombstoneAll deletes every live declaration of g as Tombstone does,
	// in one transaction. An instance that is gone has none.
	TombstoneAll(ctx context.Context, g grn.GRN) error
	// PlacesRunning answers the instances of orgGRN that still run
	// something garam declared on them, by name.
	PlacesRunning(ctx context.Context, orgGRN grn.GRN) ([]RunningPlace, error)
	// GetDeclaration answers g's live declaration id, or
	// ErrDeclarationNotFound.
	GetDeclaration(ctx context.Context, g grn.GRN, id string) (Declaration, error)
	// ListDeclarations answers g's live declarations, in the order each
	// was last written.
	ListDeclarations(ctx context.Context, g grn.GRN) ([]Declaration, error)
	// PlaceOfDeclaredBot answers the instance orgGRN's declared bot is
	// on, or ErrDeclarationNotFound where orgGRN declares no such bot.
	PlaceOfDeclaredBot(ctx context.Context, orgGRN, bot grn.GRN) (grn.GRN, error)
	// SetDeclaredBotLook keeps how a declared bot is drawn, in place of
	// any kept before (ADR-0438). It writes nothing of the declaration.
	SetDeclaredBotLook(ctx context.Context, orgGRN, bot grn.GRN, look botlook.Look) error
	// DeclarationPage answers the page after after, read in one
	// snapshot of g's position, log and declarations, of at most size
	// changes.
	DeclarationPage(ctx context.Context, g grn.GRN, after *string, size int) (Page, error)
}
