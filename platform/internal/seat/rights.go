package seat

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Bounds on what a seat's next bot may be given.
const (
	// MaxConfirmed is how many entries one request confirms.
	MaxConfirmed = 500
	maxResource  = 512
)

// RightKind is what an entry of a seat's list is of.
type RightKind string

const (
	RightTeam    RightKind = "team"
	RightProject RightKind = "project"
	// RightRole is a role somebody linked by hand.
	RightRole          RightKind = "role"
	RightPage          RightKind = "page"
	RightAppConnection RightKind = "app_connection"
	// RightPolicy is a policy somebody wrote that named the last bot. It
	// is listed to be written again by hand and is never given.
	RightPolicy RightKind = "policy"
)

// Sentinel errors.
var (
	// ErrPolicyRight refuses to confirm a policy.
	ErrPolicyRight = errorx.New(errorx.KindInvalidArgument, "a policy is written again by hand and is not confirmed")
	// ErrRightUnknown refuses an entry for what is not in the
	// organization.
	ErrRightUnknown = errorx.New(errorx.KindNotFound, "what the entry names is not found")
	errRight        = errorx.New(errorx.KindInvalidArgument, "the entry is not one a seat's list holds")
)

// ErrRightsRefused refuses to confirm the entries named, which the
// caller may not give themself.
func ErrRightsRefused(ids []string) error {
	return errorx.NewWithCode(errorx.KindPermissionDenied, "bot_seat.right_refused",
		"you may not give this yourself", map[string]string{"rights": strings.Join(ids, ",")})
}

// Right is an entry of what the next bot of a seat may be given. The
// list gives nothing: an entry is confirmed with a request, and given
// where the member accepts.
type Right struct {
	ID   string
	Kind RightKind
	// Resource is the GRN of the team, the project or what the role is
	// on, the identifier of the page, or the name of the app connection
	// or the policy.
	Resource string
	// Role is that of a role and of a page.
	Role string
	// Name is what the resource is called, and empty for a page, whose
	// title is sealed.
	Name string
	// Gone says that the resource is no more, so nobody can give it.
	Gone bool
}

// Check refuses an entry no list holds, and one somebody would add of a
// policy.
func (r Right) Check(organization grn.GRN) error {
	if n := utf8.RuneCountInString(r.Resource); n == 0 || n > maxResource {
		return errRight
	}
	switch r.Kind {
	case RightTeam, RightProject:
		if r.Role != "" {
			return errRight
		}
		return named(r.Resource, organization, map[RightKind]string{RightTeam: org.ServiceTypeGroup, RightProject: org.ServiceTypeProject}[r.Kind])
	case RightRole:
		if _, err := org.ParseRole(r.Role); err != nil {
			return errRight
		}
		if r.Resource == organization.String() {
			return nil
		}
		return named(r.Resource, organization, org.ServiceTypeGroup, org.ServiceTypeProject)
	case RightPage:
		if role, err := document.ShareRole(r.Role).ValidOnPage(true); err != nil || string(role) != r.Role {
			return errRight
		}
		return nil
	case RightAppConnection:
		if r.Role != "" {
			return errRight
		}
		return nil
	case RightPolicy:
	}
	return errRight
}

// named holds that resource is one of types of the organization's.
func named(resource string, organization grn.GRN, types ...string) error {
	g, err := grn.Parse(resource)
	if err != nil {
		return errRight
	}
	for _, t := range types {
		if g == grn.New(organization.Identifier, t, g.Identifier) {
			return nil
		}
	}
	return errRight
}

// Role is a role confirmed for a bot that is in its seat, which the
// policy service is still to be told, as a policy of By's.
type Role struct {
	Policy       string
	Organization grn.GRN
	Bot          grn.GRN
	Resource     grn.GRN
	Role         org.Role
	By           grn.GRN
}

// RightStore keeps what the next bot of each seat may be given.
type RightStore interface {
	// Rights answers a seat's list, and the bot that left it last where
	// the policy service was not asked yet what names it, or the zero
	// GRN.
	Rights(ctx context.Context, org, seat grn.GRN) ([]Right, grn.GRN, error)
	// ReadLeft puts the roles and the policies that name the bot that
	// left on the list, once.
	ReadLeft(ctx context.Context, org, seat, bot grn.GRN, had []Right) error
	// AddRight puts an entry on the list, or answers the one that is
	// there. One for what is not in the organization is ErrRightUnknown.
	AddRight(ctx context.Context, org, seat grn.GRN, r Right) (Right, error)
	// RemoveRight takes an entry off the list, and from the request that
	// waits. One that is off it already changes nothing.
	RemoveRight(ctx context.Context, org, seat grn.GRN, id string) error
	// Confirmed answers what was confirmed with a request to member that
	// waits, and who confirmed it.
	Confirmed(ctx context.Context, org, member grn.GRN, request string) ([]Right, grn.GRN, error)
	// RolesDue answers the roles of a bot the policy service is still to
	// be told, or, for the zero GRN, those of every bot that wait longer
	// than a request does.
	RolesDue(ctx context.Context, bot grn.GRN) ([]Role, error)
	// RoleTold ends the wait of a role: the policy service has it, or
	// refused it to who confirmed it, and it is left out. take takes it
	// from the bot again. It is called where this call is what leaves
	// the role out, which waits on where take fails, and where the bot
	// left meanwhile. A role another replica told stays.
	RoleTold(ctx context.Context, role Role, given bool, take func(context.Context) error) error
}
