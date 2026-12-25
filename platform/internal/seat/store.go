package seat

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/grn"
)

// Store keeps seats. Each step is one transaction that holds the
// organization's lock, and names what its caller read, so that one on
// what changed since is ErrChanged. A step the state does not allow is
// ErrState. `by` and `member` are who takes the step. The store asks
// that a member is one, is not suspended, and is whom the request names
// or whose bot is in the seat; whether an administrator may take theirs
// is asked of the policy service before it is called.
type Store interface {
	RightStore
	MailStore
	TaskStore

	// Create makes an open seat, or returns ErrTooMany.
	Create(ctx context.Context, org, by grn.GRN, d Draft) (Seat, error)
	// Get answers a seat with its instructions, or ErrNotFound.
	Get(ctx context.Context, org, seat grn.GRN) (Seat, error)
	// SeatOf answers the seat a request or an application is for, over or
	// not, or ErrRequestNotFound.
	SeatOf(ctx context.Context, org grn.GRN, request string) (grn.GRN, error)
	// List answers the organization's seats by name, without their
	// instructions, a page of f's limit after its cursor, whose key is
	// Seat.Last.Name.
	List(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]Seat, error)
	// Change changes a seat beside its terms. The teams of a filled seat
	// are the seat's alone, and its bot stays in the ones it is in.
	Change(ctx context.Context, org, seat, by grn.GRN, p Patch) (Seat, error)
	// ChangeTerms writes the next version of a seat's terms. A live
	// request goes on with it, and the owner of a bot in the seat is
	// asked for it.
	ChangeTerms(ctx context.Context, org, seat, by grn.GRN, version int, t Terms) (Seat, error)
	// Delete deletes a seat whose bot is the one named, the zero GRN for
	// none, and ends that bot's registration.
	Delete(ctx context.Context, org, seat, by grn.GRN, version int, bot grn.GRN) error

	// Ask opens a request to a member for an open seat, and confirms the
	// entries of its list that rights names, each of which `by` may give
	// themself. One that is not on the list any more is ErrChanged.
	Ask(ctx context.Context, org, seat, by, member grn.GRN, version int, rights []string) (Seat, error)
	// TakeBack ends a request that waits for its member.
	TakeBack(ctx context.Context, org, by grn.GRN, request string, version int) error
	// Accept fills the seat with a bot of the member's, and is the only
	// thing that does. Sent again by the PC it was accepted on, it is
	// answered with the seat as it is now.
	Accept(ctx context.Context, org, member grn.GRN, request string, a Acceptance) (Mine, error)
	// Decline ends a request by the member it names, and tells who
	// answers for the seat.
	Decline(ctx context.Context, org, member grn.GRN, request string, version int) error

	// Apply opens an application for an open seat.
	Apply(ctx context.Context, org, seat, member grn.GRN, version int) (Mine, error)
	// ApplyNew makes a seat with the member's terms, applied for. It goes
	// with the application where that is not approved.
	ApplyNew(ctx context.Context, org, member grn.GRN, t Terms) (Mine, error)
	// Withdraw ends an application by who applied.
	Withdraw(ctx context.Context, org, member grn.GRN, request string, version int) error
	// Approve ends an application and opens a request to its member in
	// its place, with rights as Ask has them.
	Approve(ctx context.Context, org, by grn.GRN, request string, version int, rights []string) (Seat, error)
	// DeclineApplication ends an application by the organization.
	DeclineApplication(ctx context.Context, org, by grn.GRN, request string, version int) error

	// AnswerTerms is the answer of the owner of the bot in a seat to the
	// seat's last version.
	AnswerTerms(ctx context.Context, org, seat, member grn.GRN, version int, accepts bool) (Mine, error)
	// MoveTo records the PC the bot in a seat runs on, where it was from
	// until then, which is empty for none.
	MoveTo(ctx context.Context, org, seat, member, bot grn.GRN, from string, pc PC) (Mine, error)
	// Remove takes bot out of a seat and ends its registration. One that
	// left the seat already changes nothing.
	Remove(ctx context.Context, org, seat, by, bot grn.GRN) error

	// Kept answers what is kept beside each of seats for those who may
	// fill them.
	Kept(ctx context.Context, org grn.GRN, seats []grn.GRN) (map[grn.GRN]Kept, error)

	// Mine answers what waits on a person, their bots in seats, and those
	// that were removed, in every organization, the latest first, a page
	// of f's limit after its cursor.
	Mine(ctx context.Context, member grn.GRN, f listfilter.Filter) ([]Mine, error)
}
