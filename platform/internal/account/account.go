// Package account deletes a person's account (garam ADR-0420). An account
// is more than its user row: its sign-ins, its places in organizations
// and what acts in its name are of other domains, and one transaction
// changes them together.
package account

import (
	"context"
	"time"

	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ErrBusy refuses a request that waited too long for another change to
// the person's organizations. Nothing has changed.
var ErrBusy = errorx.New(errorx.KindUnavailable, "the account's organizations are being changed, try again")

// Owned is an organization that has no active owner but one person.
type Owned struct {
	GRN  grn.GRN
	Name string
}

// LastOwnerError is org.ErrLastOwner with the organizations that hold the
// deletion of an account back.
type LastOwnerError struct{ Organizations []Owned }

func (e *LastOwnerError) Error() string { return org.ErrLastOwner.Error() }

// GRNs are the GRNs of the organizations.
func (e *LastOwnerError) GRNs() []string {
	grns := make([]string, len(e.Organizations))
	for i, o := range e.Organizations {
		grns[i] = o.GRN.String()
	}
	return grns
}

// Unwrap makes e what org.ErrLastOwner is.
func (e *LastOwnerError) Unwrap() error { return org.ErrLastOwner }

// Standing is what a deletion of an account does and where it stands.
type Standing struct {
	Deletion user.Deletion
	// HandOver are the organizations the person hands over or deletes
	// first.
	HandOver []Owned
	// Connections is how many apps the person connected for an
	// organization.
	Connections int
}

// Store asks for the deletion of accounts and takes it back.
type Store interface {
	// Standing answers how the deletion of who's account stands.
	Standing(ctx context.Context, who grn.GRN) (Standing, error)
	// Request cuts who's account off, all or nothing: every sign-in, and
	// what was approved or begun on one, ends; who is suspended in every
	// organization; the credentials of the bots they registered end; and
	// the apps they connected are taken, for their providers to be asked
	// to revoke them. It answers a *LastOwnerError where who is the one
	// active owner of an organization, user.ErrAccountErasing where erasing
	// has begun, and ErrBusy. Asked again it answers the date it was first
	// asked for on.
	Request(ctx context.Context, who grn.GRN) (user.Deletion, []connection.Taken, error)
	// Cancel ends the suspensions Request made and those alone, and what a
	// sign-in under way at the request left behind it: the sessions and
	// approvals of devices and the credentials of the person's bots. It does
	// nothing where no deletion was asked for. The session whose id is
	// kept is the one it is taken back with, and stays; "" keeps none. It
	// answers user.ErrAccountErasing where erasing has begun, and ErrBusy.
	Cancel(ctx context.Context, who grn.GRN, kept string) error
}

// Eraser erases the accounts whose deletion is due.
type Eraser interface {
	// Due lists the accounts past the date they are erased on, the longest
	// past first.
	Due(ctx context.Context) ([]grn.GRN, error)
	// Overdue counts the accounts more than past beyond that date.
	Overdue(ctx context.Context, past time.Duration) (int, error)
	// Erase takes who out of every organization and erases what is theirs,
	// or goes on with what an earlier call left. It does nothing where the
	// deletion was taken back or another process is at it. Where who is the
	// one owner of an organization it answers a *LastOwnerError, and nothing
	// anywhere has changed.
	Erase(ctx context.Context, who grn.GRN) error
}
