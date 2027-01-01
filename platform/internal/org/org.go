// Package org owns the Organization, Group, and Project aggregates.
//
// All three live in a single package because they share a lifecycle:
// Groups and Projects are children of an Organization, and the Store
// cascade-deletes them when the parent Organization is removed.
package org

import (
	"regexp"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The reasons an invitation refusal carries (api/openapi.yaml
// `Error.reason`): both are failed_precondition, and only the reason
// tells a used invitation from one that lapsed.
const (
	ReasonInvitationAccepted = "invitation_accepted"
	ReasonInvitationExpired  = "invitation_expired"
	// ReasonInvitationOtherAccount is the 403 reason of an invitation
	// mailed to an address another account is bound to (ADR-0359).
	ReasonInvitationOtherAccount = "invitation_other_account"
	// ReasonLastOwner is the 409 reason of a change that would leave an
	// organization with no owner (ADR-0241).
	ReasonLastOwner = "last_owner"
	// ReasonSuspendSelf is the 409 reason of a suspension of the caller
	// (ADR-0366).
	ReasonSuspendSelf = "suspend_self"
)

// Domain sentinel errors.
var (
	ErrOrgNotFound = errorx.New(errorx.KindNotFound, "org not found")
	// ErrGroupManagesPage is a team that is the one to manage a page
	// shared only to those listed (ADR-0373): it is refused as the page
	// is when the list is written without one, cowork.no_manager.
	// ErrGroupParentNotFound, ErrGroupParentBeneath and ErrGroupTooDeep
	// refuse a place under another team (ADR-0394 decision 15).
	ErrGroupParentNotFound = errorx.NewWithCode(errorx.KindInvalidArgument, "group.parent_not_found",
		"the organization has no such team to put it under", nil)
	ErrGroupParentBeneath = errorx.NewWithCode(errorx.KindInvalidArgument, "group.parent_beneath",
		"a team goes neither under itself nor under a team beneath it", nil)
	ErrGroupTooDeep = errorx.NewWithCode(errorx.KindInvalidArgument, "group.too_deep",
		"teams stand under one another five levels deep at most", nil)
	// ErrGroupContact refuses a contact who could not receive the team's
	// mail now, and one the caller may not see alike.
	ErrGroupContact = errorx.NewWithCode(errorx.KindInvalidArgument, "group.contact_cannot_receive",
		"a team's contact is a member of it who can receive its mail now", nil)
	ErrGroupManagesPage = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.no_manager",
		"a team that is the one to manage a page shared only to those listed is deleted after another person or team is made to manage it", nil)
	ErrGroupNotFound         = errorx.New(errorx.KindNotFound, "group not found")
	ErrProjectNotFound       = errorx.New(errorx.KindNotFound, "project not found")
	ErrMemberNotFound        = errorx.New(errorx.KindNotFound, "org member not found")
	ErrGroupMemberNotFound   = errorx.New(errorx.KindNotFound, "group member not found")
	ErrProjectMemberNotFound = errorx.New(errorx.KindNotFound, "project member not found")
	ErrGroupGrantNotFound    = errorx.New(errorx.KindNotFound, "the team holds no grant on that resource")
	ErrGrantResource         = errorx.New(errorx.KindInvalidArgument, "a team is given a role on its organization or a project of it")
	ErrGrantRole             = errorx.New(errorx.KindInvalidArgument, "a team is given admin or member")
	ErrInvitationNotFound    = errorx.New(errorx.KindNotFound, "invitation not found")
	ErrInvitationAccepted    = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonInvitationAccepted}, "invitation already accepted")
	ErrInvitationExpired     = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonInvitationExpired}, "invitation expired")
	// ErrInvitationOtherAccount refuses an invitation mailed to an
	// address bound to an account other than the one accepting it
	// (ADR-0359): that account signs in and accepts it.
	ErrInvitationOtherAccount = errorx.NewWithReason(errorx.KindPermissionDenied, errorx.Reason{Code: ReasonInvitationOtherAccount}, "this invitation was mailed to an address another account joined by; sign in as that account to accept it")
	ErrLastOwner              = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonLastOwner}, "an organization keeps at least one owner")
	// ErrSuspendSelf refuses a member suspending themselves: another
	// owner or administrator does, so one is always left to resume them.
	ErrSuspendSelf = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonSuspendSelf}, "a member cannot suspend themselves")
	// ErrMemberStaysSuspended refuses giving access back to a member who
	// asked for their account to be deleted: they alone keep it. It does not
	// say why, since to an administrator they are a suspended member as any
	// other (garam ADR-0420).
	ErrMemberStaysSuspended = errorx.NewWithCode(errorx.KindFailedPrecondition, "org.member_stays_suspended",
		"this member cannot be given access back now", nil)
	ErrRoleChanged         = errorx.New(errorx.KindFailedPrecondition, "the member's role changed since it was read; read it again")
	ErrAlreadyOwner        = errorx.New(errorx.KindFailedPrecondition, "the member already owns the organization")
	ErrNotOwner            = errorx.New(errorx.KindPermissionDenied, "only an owner hands over ownership")
	ErrMemberAlreadyExists = errorx.New(errorx.KindAlreadyExists, "org member already exists")
	ErrMemberOfAnotherOrg  = errorx.New(errorx.KindFailedPrecondition, "member is owned by another org")
	// ErrRegistrationNotActive refuses a registered bot as a group or
	// project member unless its registration with that organization is
	// active (ADR-0309).
	ErrRegistrationNotActive = errorx.New(errorx.KindFailedPrecondition, "a registered bot joins only while its registration with this organization is active")
)

// CheckMemberOrg refuses a Group or Project member that another org
// owns. An org-owned GRN names its org in the organization segment
// (ADR-0001), so the two segments must agree; a root-owned GRN, such as
// a user's, exists above every org and is admitted.
func CheckMemberOrg(container, member grn.GRN) error {
	if member.Organization != grn.RootOwner && member.Organization != container.Organization {
		return ErrMemberOfAnotherOrg
	}
	return nil
}

// ServiceType* are the canonical GRN service-type prefixes used by
// this package.
const (
	ServiceTypeGroup   = "group"
	ServiceTypeProject = "project"
)

// Organization is the top-level tenancy boundary. Every field is one
// the store writes and reads back, and the aggregate holds no invariant
// over any of them, so they are exported and whatever restores a row
// does it from outside this package (ADR-0069).
type Organization struct {
	GRN       grn.GRN
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
	// CoworkDefaultRole is the role every member holds on a Cowork page
	// where no page says otherwise: view, comment or edit (ADR-0373).
	CoworkDefaultRole string
	// Errands says whether members may have bots of their own do the
	// tasks assigned to them (ADR-0395 decision 11).
	Errands bool
	// BotInternet is how far the organization's bots on its clusters
	// reach, BotInternetOpen or BotInternetListed, and BotHosts the
	// hosts they reach while it is the latter (ADR-0431 decision 3).
	BotInternet string
	BotHosts    []string
}

// The two settings of Organization.BotInternet.
const (
	BotInternetOpen   = "open"
	BotInternetListed = "listed"
)

// MaxBotHosts bounds Organization.BotHosts, as interface 1 bounds a
// Bot's permissions.egress.
const MaxBotHosts = 64

// botHost is a host as interface 1's permissions.egress spells one.
var botHost = regexp.MustCompile(`^([a-z0-9]([-a-z0-9]*[a-z0-9])?\.)*[a-z]([-a-z0-9]*[a-z0-9])?$`)

// ErrBotReach refuses a setting of how far bots reach that names no
// setting, or hosts interface 1 would not.
var ErrBotReach = errorx.New(errorx.KindInvalidArgument,
	"botInternet is open or listed, and botHosts at most 64 DNS names, each once")

// CheckBotReach is ErrBotReach unless internet and hosts, each where it
// is set, are what an Organization may hold.
func CheckBotReach(internet *string, hosts *[]string) error {
	if internet != nil && *internet != BotInternetOpen && *internet != BotInternetListed {
		return ErrBotReach
	}
	if hosts == nil {
		return nil
	}
	if len(*hosts) > MaxBotHosts {
		return ErrBotReach
	}
	seen := make(map[string]bool, len(*hosts))
	for _, h := range *hosts {
		if len(h) > 253 || !botHost.MatchString(h) || seen[h] {
			return ErrBotReach
		}
		seen[h] = true
	}
	return nil
}

// NewOrganization constructs an Organization with the given GRN and
// name, stamping CreatedAt and UpdatedAt from one instant.
func NewOrganization(g grn.GRN, name string) *Organization {
	now := time.Now().UTC()
	return &Organization{GRN: g, Name: name, CreatedAt: now, UpdatedAt: now, CoworkDefaultRole: "edit", Errands: true,
		BotInternet: BotInternetOpen}
}

// Contents counts what the base holds for one Organization that deleting
// that Organization removes. It is a count and not a listing
// because the caller is stating a consequence rather than reading the
// rows: a number is what survives a page that a listing does not.
//
// The cascade reaches further, into rows the bots and operators domains
// own, and each of those answers for its own.
type Contents struct {
	Groups      int
	Projects    int
	Members     int
	Invitations int
	// Documents are its Cowork pages and canvases and Files its files,
	// those in the trash as well.
	Documents int
	Files     int
	// Installations are the apps it installed and Instances their
	// instances, its clusters among them.
	Installations int
	Instances     int
}
