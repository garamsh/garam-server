package task

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// Repository keeps the tasks of organizations. Each call is one
// transaction that answers [ErrNotFound] to whoever is not in the task,
// or is no longer a member or an active bot of the organization.
//
// What a caller of it checks first, which it cannot: that the request is
// signed in, that a token's scope and the policy service let the caller
// act on the organization's tasks, and that a new task's ID is not a
// page's.
type Repository interface {
	ErrandStore
	SeatStore

	// Open refuses an organization whose tasks are not here: [ErrNotFound]
	// where they are not.
	Open(ctx context.Context, org grn.GRN) error
	// Make makes the task d says. The same draft sent again by its maker
	// answers the task there is, and its first version alone where the
	// maker is no longer in it. Any other draft under its ID is [ErrID].
	Make(ctx context.Context, org grn.GRN, by Actor, d Draft) (State, error)
	// Read answers the task as viewer reads it.
	Read(ctx context.Context, org grn.GRN, viewer, id string) (State, error)
	Move(ctx context.Context, org grn.GRN, by Actor, id string, step Step) (State, error)
	// Confirm keeps that by confirmed the task at version, who is then
	// who asked for it (garam ADR-0481 decision 8). It takes a party of
	// the task and the version the task has, and answers the task as it is
	// to who confirmed that version before. Where a bot has the task, may
	// says whether by may chat with it, and one who may not is
	// [ErrNoAsker].
	Confirm(ctx context.Context, org grn.GRN, by Actor, id string, version int64,
		may func(ctx context.Context, bot string) (bool, error)) (State, error)
	Answer(ctx context.Context, org grn.GRN, by Actor, id, question string, button *int, words string) (State, error)
	Withdraw(ctx context.Context, org grn.GRN, by Actor, id, question string) (State, error)
	// Moves answers at most max moves of the task, the latest first, from
	// the one before the move after names, or from the latest where after
	// is empty.
	Moves(ctx context.Context, org grn.GRN, viewer, id, after string, max int) ([]Moved, error)
	// List answers a page of the organization's tasks that name l.Who,
	// which is nothing for whoever is no longer a member or an active
	// bot of it.
	List(ctx context.Context, org grn.GRN, l Listing) (Listed, error)
	// Those answers the tasks of ids that viewer is in, in the order
	// asked. It says nothing of the others.
	Those(ctx context.Context, org grn.GRN, viewer string, ids []string) ([]State, error)
	// MadeIn answers at most max tasks made in page, the oldest first,
	// from after the place given, whoever is in them: the caller asks
	// whether viewer reads the page, and answers no more than their lines.
	MadeIn(ctx context.Context, org grn.GRN, viewer, page string, after *Place, max int) ([]State, error)
	// Linking answers at most max tasks viewer is in that link target,
	// the latest move first, from after the place given.
	Linking(ctx context.Context, org grn.GRN, viewer, target string, after *Place, max int) ([]State, error)
	// Work answers a page of what the bots of l have in hand or finished.
	// A token that is of no such page is listfilter.ErrToken.
	Work(ctx context.Context, org grn.GRN, l WorkListing) (WorkListed, error)
	// Finished counts for who the tasks each of bots was the assignee of
	// as they were done, since a time.
	Finished(ctx context.Context, org grn.GRN, who string, bots []string, since time.Time) (map[string]int, error)
	// Inbox answers l.Who's rows of the organization's tasks, which are
	// none for whoever is no longer a member or an active bot of it.
	Inbox(ctx context.Context, org grn.GRN, l InboxListing) (InboxPage, error)
	// ActiveOf answers those of whom that are active members or bots of
	// the organization.
	ActiveOf(ctx context.Context, org grn.GRN, whom []string) ([]string, error)
	// InboxOrgs answers the organizations of who's rows among ids.
	InboxOrgs(ctx context.Context, who string, ids []string) ([]grn.GRN, error)
	// Mark sets m on the rows of who among ids, of the organization or,
	// with the zero one, of any, and passes over every other ID. Putting
	// away a row whose question is open for who is [ErrYourTurn], and
	// marks nothing.
	Mark(ctx context.Context, org grn.GRN, who string, ids []string, m InboxMarks) error
	Edit(ctx context.Context, org grn.GRN, by Actor, id string, e Edit) (State, error)
	Delete(ctx context.Context, org grn.GRN, by Actor, id string) error
	Link(ctx context.Context, org grn.GRN, by Actor, id string, link Link, version int64) (State, error)
	// HoldsOrigin reports whether origin is a message or a mail of org
	// that who wrote or was sent. It answers for no other kind.
	HoldsOrigin(ctx context.Context, org grn.GRN, who string, origin rules.Origin) (bool, error)
	Unlink(ctx context.Context, org grn.GRN, by Actor, id string, link Link, version int64) (State, error)
	SetReaders(ctx context.Context, org grn.GRN, by Actor, id string, readers []string, version int64) (State, error)
	// SetHelpers makes helpers the task's helpers (garam ADR-0521).
	SetHelpers(ctx context.Context, org grn.GRN, by Actor, id string, helpers []string, version int64) (State, error)
	// Comment adds a comment under an ID its writer draws. The same one
	// sent again by its writer answers the comment there is.
	Comment(ctx context.Context, org grn.GRN, by Actor, id, comment, body string) (Comment, error)
	// Comments answers at most max comments of the task, the first first:
	// where after is a comment's token, those after it.
	Comments(ctx context.Context, org grn.GRN, viewer, id, after string, max int) ([]Comment, error)
	ChangeComment(ctx context.Context, org grn.GRN, by Actor, id, comment, body string) (Comment, error)
	DeleteComment(ctx context.Context, org grn.GRN, by Actor, id, comment string) error
}
