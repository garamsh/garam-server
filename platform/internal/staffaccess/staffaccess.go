// Package staffaccess is what an owner allows garam's staff to read of
// an organization (ADR-0479 decisions 9 to 13). A grant has its end from
// the start, and nothing but a grant opens anything to them.
package staffaccess

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ColumnReason is where the sealed reason of a grant stands, as its
// binding names it.
const ColumnReason = "staff_grants.reason"

// ReasonOver is the code of the refusal to change a grant that ended.
const ReasonOver = "staff_grant_over"

// MaxReason is how many characters a reason has.
const MaxReason = 500

// Sentinel errors.
var (
	// ErrNotFound is a grant that is not there, or anything of them where
	// this garam offers none or the organization is being deleted.
	ErrNotFound = errorx.New(errorx.KindNotFound, "there is no such access")
	// ErrNoThing is a team, a project or a task the organization has not.
	ErrNoThing = errorx.New(errorx.KindNotFound, "the organization has no such team, project or task")
	// ErrNotOwner is somebody who is no active owner of the organization.
	ErrNotOwner = errorx.New(errorx.KindPermissionDenied, "only an owner allows garam's staff to read")
	// ErrOver is a change of a grant that has ended.
	ErrOver = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonOver}, "the access has ended already")

	errDays    = errorx.New(errorx.KindInvalidArgument, "days is 1, 3 or 7")
	errReason  = errorx.New(errorx.KindInvalidArgument, "reason is 1 to 500 characters of text")
	errNothing = errorx.New(errorx.KindInvalidArgument, "at least one team, project or task is named")
	errTwice   = errorx.New(errorx.KindInvalidArgument, "the same thing is named twice")
)

// Opens is what of a thing a grant opens.
type Opens string

// A team or a project opens its documents, its bots or both, and a task
// is opened by itself.
const (
	Documents Opens = "documents"
	Bots      Opens = "bots"
	Task      Opens = "task"
)

// Scope is one thing a grant opens: a team, a project or a task.
type Scope struct {
	Thing grn.GRN
	Opens Opens
}

// Request is what an owner allows, why and for how long.
type Request struct {
	Reason string
	Days   int
	Scopes []Scope
}

// Check answers what is wrong with r, nil where nothing is.
func (r Request) Check() error {
	switch n := utf8.RuneCountInString(r.Reason); {
	case r.Days != 1 && r.Days != 3 && r.Days != 7:
		return errDays
	case n > MaxReason || strings.TrimSpace(r.Reason) == "" || !utf8.ValidString(r.Reason) || strings.ContainsRune(r.Reason, 0):
		return errReason
	case len(r.Scopes) == 0:
		return errNothing
	}
	seen := make(map[Scope]bool, len(r.Scopes))
	for _, s := range r.Scopes {
		if seen[s] {
			return errTwice
		}
		seen[s] = true
	}
	return nil
}

// Grant is one time an owner allowed it.
type Grant struct {
	ID        string
	AllowedBy grn.GRN
	// Reason is empty where what is kept of it does not open.
	Reason    string
	StartedAt time.Time
	// EndsAt is when it ends by itself. EndedAt is when it ended before
	// that, nil where it did not, and EndedBy who ended it, zero where
	// garam did.
	EndsAt  time.Time
	EndedAt *time.Time
	EndedBy grn.GRN
	// Active is whether it opens anything now.
	Active bool
	Scopes []Scope
}

// The acts everybody who runs an organization is told, as garam's Inbox
// names them.
const (
	ActAllowed = "staff_allowed"
	ActChanged = "staff_changed"
	ActEnded   = "staff_ended"
)

// Grants keeps what owners allow. Every operation is ErrNotFound in an
// organization that is being deleted, and every one but List
// ErrNotOwner where by is no active owner. What is written tells
// everybody who runs the organization in the same transaction.
type Grants interface {
	// Allow makes a grant, or answers ErrNoThing.
	Allow(ctx context.Context, org, by grn.GRN, r Request) (Grant, error)
	// Change ends the grant id and makes another of r, or answers ErrOver
	// where it has ended.
	Change(ctx context.Context, org, by grn.GRN, id string, r Request) (Grant, error)
	// End ends the grant id at once. One that has ended stays as it is.
	End(ctx context.Context, org, by grn.GRN, id string) error
	// List answers the grants of org, the latest first.
	List(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]Grant, error)
}

// Link answers what opens the grant id of org. Its type names no
// resource that a rule can, so its service is said.
func Link(org grn.GRN, id string) string {
	return grn.NewIn(org.Identifier, "iam", "staff-grant", id).String()
}
