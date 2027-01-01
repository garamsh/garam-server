package org

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/grn"
)

// Patch holds Organization partial-update fields. Nil entries are
// unchanged.
type Patch struct {
	Name *string
	// CoworkDefaultRole is the role every member holds on a Cowork page
	// where no page says otherwise (ADR-0373).
	CoworkDefaultRole *string
	// Errands says whether members may have bots of their own do the
	// tasks assigned to them.
	Errands *bool
	// BotInternet and BotHosts set how far the organization's bots on
	// its clusters reach, and By is who sets it. A change of either is
	// recorded as theirs and reaches every Bot declaration it changes,
	// in the one transaction.
	BotInternet *string
	BotHosts    *[]string
	By          grn.GRN
}

// GroupPatch holds Group partial-update fields. Nil entries are
// unchanged.
type GroupPatch struct {
	Name *string
	// Parent moves the Group under the one it names, or to the top where
	// it is zero.
	Parent *grn.GRN
	// Contact names who receives the Group's mail by their address, or
	// nobody where it is empty.
	Contact *string
	// About is what the Group does, or nothing where it is empty, and By
	// is who writes it.
	About    *string
	By       grn.GRN
	Roles    []string
	Policies []string
	// Readers is why the caller may not change who reads what others
	// wrote to the Group, nil where they may. It is answered to a change
	// of Parent and to one of Contact.
	Readers error
}

// ProjectPatch holds Project partial-update fields. Nil entries are
// unchanged.
type ProjectPatch struct {
	Name     *string
	Roles    []string
	Policies []string
}

// Store persists Organizations, Groups, and Projects. Cascade-delete
// semantics live here: removing an Organization removes its Groups
// and Projects in the same call.
type Store interface {
	// Organization
	// CreateOrg stores o with the members it begins with, all or nothing.
	// It answers user.ErrAccountClosing where the account of one is being
	// deleted, as AddMember, CreateInvitation and AcceptInvitation do.
	CreateOrg(ctx context.Context, o *Organization, members ...*Membership) error
	GetOrg(ctx context.Context, g grn.GRN) (*Organization, error)
	ListOrgs(ctx context.Context, f listfilter.Filter) ([]*Organization, error)
	UpdateOrg(ctx context.Context, g grn.GRN, p Patch) (*Organization, error)
	// DeleteOrg removes the Organization with what it holds. Where its
	// deletion began, a member who joined since is ErrOrgChanged.
	DeleteOrg(ctx context.Context, g grn.GRN) error
	// BeginErasing closes g, whose deletion began, for good: it is not
	// taken back, lapses no more, and is finished as by where no request
	// finishes it. A second time does nothing.
	BeginErasing(ctx context.Context, g, by grn.GRN) error
	// Erasing reports whether g is being erased, and so closed.
	Erasing(ctx context.Context, g grn.GRN) (bool, error)
	// ErasingOrgs are the organizations being erased, the longest first.
	ErasingOrgs(ctx context.Context) ([]Erasing, error)
	// CountOrgContents counts what the Organization holds of what
	// DeleteOrg removes with it. An Organization that does not exist
	// holds nothing, so the zero Contents is its answer and not an
	// error: the caller asking what a delete would take is told it
	// would take nothing.
	CountOrgContents(ctx context.Context, g grn.GRN) (Contents, error)
	// DeletionReach answers whom deleting the Organization concerns.
	DeletionReach(ctx context.Context, g grn.GRN) (Reach, error)
	// BeginDeletion holds back whoever joins the Organization, installs an
	// app of it or in it, or declares a bot on its instances, for
	// DeletionLasts, where confirmed is of its Reach as it stands; it is
	// ErrOrgChanged otherwise. Begun again with what a live one was
	// confirmed with, it goes on whatever that one removed since.
	BeginDeletion(ctx context.Context, g grn.GRN, confirmed Confirmation) error

	// Group

	// CreateGroup stores g, under its Parent where it has one, which
	// GroupPlace.Check may refuse.
	CreateGroup(ctx context.Context, g *Group) error
	GetGroup(ctx context.Context, g grn.GRN) (*Group, error)
	ListGroups(ctx context.Context, orgGRN grn.GRN, f listfilter.Filter) ([]*Group, error)
	// SearchGroups answers every group of the org whose name or
	// identifier holds n, case aside, ordered by GRN.
	SearchGroups(ctx context.Context, orgGRN grn.GRN, n listfilter.Needle) ([]*Group, error)
	// UpdateGroup applies p in one transaction. A move takes what stands
	// under the Group along and is refused as GroupPlace.Check says, and
	// a Contact who cannot receive now is ErrGroupContact.
	UpdateGroup(ctx context.Context, g grn.GRN, p GroupPatch) (*Group, error)
	// DeleteGroup removes the Group and puts those directly under it
	// where it stood.
	DeleteGroup(ctx context.Context, g grn.GRN) error
	// GroupsAbove answers the Groups each of those named stands under,
	// the nearest first. One at the top has no entry.
	GroupsAbove(ctx context.Context, groups ...grn.GRN) (map[grn.GRN][]GroupRef, error)
	// GroupFaces answers what is said of those of the Groups that have an
	// introduction or name a contact.
	GroupFaces(ctx context.Context, groups ...grn.GRN) (map[grn.GRN]GroupFace, error)
	// GroupsNear answers the Groups around each of those named, each kind
	// by name. A Group that does not exist has no entry.
	GroupsNear(ctx context.Context, groups ...grn.GRN) (map[grn.GRN]NearGroups, error)
	AddGroupMember(ctx context.Context, groupGRN, memberGRN grn.GRN) error
	// RemoveGroupMember returns ErrGroupMemberNotFound when the pair
	// names no membership, which a Group that does not exist does too.
	RemoveGroupMember(ctx context.Context, groupGRN, memberGRN grn.GRN) error
	ListGroupMembers(ctx context.Context, groupGRN grn.GRN) ([]grn.GRN, error)
	// ListMemberGroups pages the org's Groups the member belongs to,
	// ordered by GRN as ListGroups orders them.
	ListMemberGroups(ctx context.Context, orgGRN, memberGRN grn.GRN, f listfilter.Filter) ([]*Group, error)
	// PutGroupGrant gives the Group its role on the resource, or
	// replaces the one it holds there. It returns ErrGrantResource
	// when the resource is neither the Group's Organization nor a
	// Project of it, which a Group that does not exist answers too.
	PutGroupGrant(ctx context.Context, g *GroupGrant) error
	// DeleteGroupGrant returns ErrGroupGrantNotFound when the Group
	// holds no grant on the resource.
	DeleteGroupGrant(ctx context.Context, groupGRN, resource grn.GRN) error
	// ListGroupGrants answers the grants of the Groups named, ordered
	// by Group and then by resource.
	ListGroupGrants(ctx context.Context, groups ...grn.GRN) ([]*GroupGrant, error)
	// ListMemberAccess answers every role the member, a user or a bot,
	// holds in the Organization or is held back from, with its source,
	// ordered by resource and then by source (ADR-0363).
	ListMemberAccess(ctx context.Context, orgGRN, member grn.GRN) ([]AccessEntry, error)

	// Project
	CreateProject(ctx context.Context, p *Project) error
	GetProject(ctx context.Context, g grn.GRN) (*Project, error)
	ListProjects(ctx context.Context, orgGRN grn.GRN, f listfilter.Filter) ([]*Project, error)
	// SearchProjects answers the org's projects as SearchGroups answers
	// its groups.
	SearchProjects(ctx context.Context, orgGRN grn.GRN, n listfilter.Needle) ([]*Project, error)
	UpdateProject(ctx context.Context, g grn.GRN, p ProjectPatch) (*Project, error)
	DeleteProject(ctx context.Context, g grn.GRN) error
	AddProjectMember(ctx context.Context, projectGRN, memberGRN grn.GRN) error
	// RemoveProjectMember returns ErrProjectMemberNotFound when the
	// pair names no membership, which a Project that does not exist
	// does too.
	RemoveProjectMember(ctx context.Context, projectGRN, memberGRN grn.GRN) error
	ListProjectMembers(ctx context.Context, projectGRN grn.GRN) ([]grn.GRN, error)

	// Membership — org-scoped, carries a Role.
	AddMember(ctx context.Context, m *Membership) error
	GetMember(ctx context.Context, orgGRN, userGRN grn.GRN) (*Membership, error)
	ListMembers(ctx context.Context, orgGRN grn.GRN) ([]*Membership, error)
	// RemoveMember ends a user's membership: the org_members row and the
	// user's group and project memberships in that org go in one
	// transaction. It returns ErrMemberNotFound when the pair names no
	// Membership, which an Organization that does not exist does too,
	// and ErrLastOwner when the user is the org's only owner (ADR-0241).
	// A non-empty authorizedAs is the role the caller's authorization
	// was decided against: where the locked row holds another, nothing
	// changes and the answer is ErrRoleChanged. Leaving passes "".
	RemoveMember(ctx context.Context, orgGRN, userGRN grn.GRN, authorizedAs Role) error
	// SetMemberRole changes a user's role and returns the Membership as
	// it now stands. It returns ErrMemberNotFound for a pair that names
	// no Membership and ErrLastOwner when it would demote the org's only
	// owner. authorizedAs is as for RemoveMember.
	SetMemberRole(ctx context.Context, orgGRN, userGRN grn.GRN, role, authorizedAs Role) (*Membership, error)
	// SuspendMember sets a member's access aside while they keep their
	// role, teams and projects (ADR-0366), and returns the Membership as
	// it now stands. Suspending one already suspended changes nothing,
	// but for one the deletion of their account suspended: they stay
	// suspended should they keep the account. It
	// returns ErrMemberNotFound for a pair that names no Membership and
	// ErrLastOwner when it would leave the org no owner who is not
	// suspended. authorizedAs is as for RemoveMember.
	SuspendMember(ctx context.Context, orgGRN, userGRN grn.GRN, authorizedAs Role) (*Membership, error)
	// ResumeMember ends a suspension and returns the Membership as it now
	// stands; resuming one who is not suspended changes nothing, and one
	// whose account is being deleted is ErrMemberStaysSuspended.
	// authorizedAs is as for RemoveMember.
	ResumeMember(ctx context.Context, orgGRN, userGRN grn.GRN, authorizedAs Role) (*Membership, error)
	// TransferOwnership swaps the roles of from, an owner, and to, in one
	// transaction: to becomes an owner and from takes the role to held.
	// It returns ErrMemberNotFound when either is not a member,
	// ErrNotOwner when from is no owner and ErrAlreadyOwner when to is
	// one.
	TransferOwnership(ctx context.Context, orgGRN, from, to grn.GRN) error
	ListOrgsByMember(ctx context.Context, userGRN grn.GRN, f listfilter.Filter) ([]*Organization, error)
	// RolesByMember answers the user's role in each of the named
	// Organizations they are a member of, by the Organization's GRN.
	RolesByMember(ctx context.Context, userGRN grn.GRN, orgGRNs []grn.GRN) (map[grn.GRN]Role, error)
	// ListActiveOrgsByMember answers every Organization the user is a
	// member of and not suspended in, in one read, by GRN.
	ListActiveOrgsByMember(ctx context.Context, userGRN grn.GRN) ([]*Organization, error)

	// Invitation — pending until accepted, single-use.
	CreateInvitation(ctx context.Context, inv *Invitation) error
	GetInvitation(ctx context.Context, token string) (*Invitation, error)
	// ListPendingInvitations pages the Organization's Invitations that
	// can still be accepted, newest first.
	ListPendingInvitations(ctx context.Context, orgGRN grn.GRN, f listfilter.Filter) ([]*Invitation, error)
	// RevokeInvitation deletes an unspent Invitation of the
	// Organization, so its token answers as one that never existed. A
	// spent one yields ErrInvitationAccepted, and an id the Organization
	// does not hold ErrInvitationNotFound.
	RevokeInvitation(ctx context.Context, orgGRN grn.GRN, id InvitationID) error
	// AcceptInvitation spends the invitation and adds the user as a
	// member with its role, both or neither.
	AcceptInvitation(ctx context.Context, token string, userGRN grn.GRN) (*Membership, error)
	// ClaimInvitation spends the invitation for an account not yet
	// created; the claim is completed once it exists, or released.
	ClaimInvitation(ctx context.Context, token string) (*Invitation, error)
	CompleteInvitationClaim(ctx context.Context, inv *Invitation, userGRN grn.GRN) error
	ReleaseInvitationClaim(ctx context.Context, inv *Invitation) error
}
