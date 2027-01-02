// Package policyrelay relays an organization's role links, guardrails
// and permits to the policy service, which stores them (ADR-0146
// item 3). The platform keeps none of a body: it names the caller as
// the writer and the service decides, read current, whether the writer
// may (ADR-0169).
package policyrelay

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Kind is what a policy says, fixed by its first version.
type Kind string

const (
	KindRoleLink  Kind = "role-link"
	KindGuardrail Kind = "guardrail"
	KindPermit    Kind = "permit"
)

// Scope is the template set a role link is drawn from.
type Scope string

const (
	// ScopeOrganization links a principal to the organization.
	ScopeOrganization Scope = "organization"
	// ScopeTeamOrProject links a principal to a team or project.
	ScopeTeamOrProject Scope = "team-or-project"
	// ScopeBot links a principal to one bot. Only the platform writes
	// such a link, so it is read and never accepted (Body.Validate).
	ScopeBot Scope = "bot"
)

// Role is the role a role link gives.
type Role string

const (
	RoleOwner  Role = "owner"
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
	// RoleWorker is a bot's own role. It is no member's role (org.Role
	// does not hold it) and only the platform writes a link of it, so it
	// is read and never accepted (Body.Validate).
	RoleWorker Role = "worker"
)

// Status says whether a policy decides anything.
type Status string

const (
	StatusDraft  Status = "draft"
	StatusActive Status = "active"
)

// RoleLink assigns a role to a principal on a resource.
type RoleLink struct {
	Role      Role
	Scope     Scope
	Principal grn.GRN
	Resource  grn.GRN
}

// Body is what one version of a policy says. Text is the Cedar text of
// a guardrail or a permit, and Link is a role link's: the one the kind
// names is set.
type Body struct {
	Kind Kind
	Text string
	Link *RoleLink
}

// Validate refuses a body the platform never relays: one that is
// malformed, or a role link the platform derives from a membership
// (#1796 decision 5), whose writer is the membership and no one else.
// The service validates what it is sent again; this keeps a user's
// organization role, and a team's or project's own scoped link, the
// membership's alone, which no stored body can tell the service apart.
func (b Body) Validate() error {
	switch b.Kind {
	case KindGuardrail, KindPermit:
		if b.Link != nil {
			return errorx.New(errorx.KindInvalidArgument, string(b.Kind)+" carries no role link")
		}
		return nil
	case KindRoleLink:
	default:
		return errorx.New(errorx.KindInvalidArgument, "policy kind is not role-link, guardrail or permit")
	}
	l := b.Link
	if l == nil || b.Text != "" {
		return errorx.New(errorx.KindInvalidArgument, "a role link carries a role link and no text")
	}
	if _, err := org.ParseRole(string(l.Role)); err != nil {
		return err
	}
	if contact.IsSeat(l.Principal) || contact.IsSeat(l.Resource) {
		return contact.ErrSeat
	}
	switch l.Scope {
	case ScopeOrganization:
		if l.Principal.ServiceType == "user" {
			return errorx.New(errorx.KindInvalidArgument,
				"a user's organization role is its membership's and is not written here")
		}
	case ScopeTeamOrProject:
		if l.Principal == l.Resource {
			return errorx.New(errorx.KindInvalidArgument,
				"a team's or project's own scoped link is derived from it and is not written here")
		}
	default:
		return errorx.New(errorx.KindInvalidArgument, "role link scope is not organization or team-or-project")
	}
	return nil
}

// ManagedBy is what the platform wrote a policy for, empty for one a
// person wrote.
type ManagedBy string

const (
	// ManagedByDocuments is a policy the sharing of a document or a
	// folder wrote.
	ManagedByDocuments ManagedBy = "documents"
	// ManagedByMembers is the role of a member, a group, a project or a
	// team grant.
	ManagedByMembers ManagedBy = "members"
	// ManagedByBots is a bot's worker role or the owner role on a bot.
	ManagedByBots ManagedBy = "bots"
	// ManagedByClusters is a `permit` an installed connector was given,
	// hosting bots on its cluster among them.
	ManagedByClusters ManagedBy = "clusters"
)

// Policy is a stored policy without its versions.
type Policy struct {
	ID             string
	Name           string
	Kind           Kind
	Status         Status
	DefaultVersion int32
	// ManagedBy changes nothing about what the policy decides. A
	// policy that carries it is refused a rename and a deactivation.
	ManagedBy ManagedBy
	// Choices are the default version of a guardrail or a permit as
	// choices, nil where it is written as code or the answer has none.
	// Get sets them, and ListWithBodies, also for a document's access
	// policy, which it lists without a body.
	Choices *Choices
	// Resource is the one resource the default version's head names,
	// empty where it names none or the whole organization. Get and
	// ListWithBodies set it.
	Resource string
	// DocumentRule is what a sharing setting's policy says, set by
	// Get and ListWithBodies for one that Choices cannot say.
	DocumentRule *DocumentRule
	// Body is what the default version says, UpdatedAt when the policy
	// last changed and UpdatedBy the GRN of who wrote that version,
	// empty for a write with no writer. ListWithBodies alone sets them,
	// and leaves them unset where the answer has none for the policy.
	Body      *Body
	UpdatedAt time.Time
	UpdatedBy string
}

// NameMax is the most characters a policy's name may hold.
const NameMax = 100

// CleanName is the name a person gives a policy as it is stored,
// without the space around it, or a refusal of one that may not be.
func CleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > NameMax || strings.ContainsFunc(name, unicode.IsControl) {
		return "", errorx.New(errorx.KindInvalidArgument,
			"a policy's name is 1 to "+strconv.Itoa(NameMax)+" characters and holds no control character")
	}
	return name, nil
}

// DocumentRule is what one sharing setting's policy says, for reading.
type DocumentRule struct {
	// Kind is `page-share`, `listed-only` or `bot-home`.
	Kind string
	// Principals are those a page share permits and those a bot's home
	// does not forbid.
	Principals []string
	// Actions are the actions permitted or forbidden.
	Actions []string
}

// Version is one stored version.
type Version struct {
	Number    int32
	Body      Body
	CreatedBy string
	// CreatedAt is when it was stored, zero where the service says not.
	CreatedAt time.Time
}

// Named is a policy and what decides of it, its default version.
type Named struct {
	Policy Policy
	Body   Body
	// Gives is what a permit gives, empty where the policy service
	// cannot tell.
	Gives []Given
	// ResourceOnly says a permit gives nothing by being a member of the
	// entity it was read for.
	ResourceOnly bool
}

// Given is one action a permit gives on one entity.
type Given struct {
	Action   string
	Resource grn.GRN
	// Within says the action is given on everything inside the
	// resource too.
	Within bool
}

// Detail is a policy with its versions, oldest first.
type Detail struct {
	Policy   Policy
	Versions []Version
}

// ErrBehind answers a write that rests on a change the policy service was
// not told of yet. Nothing was decided and nothing was written.
var ErrBehind = errorx.New(errorx.KindFailedPrecondition, "the policy service has yet to be told of a change this write rests on")

// Write names a change to one policy of an organization and who asks
// for it. Writer is the signed-in user's GRN.
type Write struct {
	Writer grn.GRN
	Org    grn.GRN
	ID     string
	// Change is the number of the change the platform records itself,
	// where a creation, activation or removal is part of one, and empty
	// otherwise. The access log shows such a write once, as that change.
	Change string
	// NeedsCarried is the number of the last change of the writer's rights
	// that is on its way to the policy service, and 0 for none. What
	// counts the writes sets it (orgfence.Counted).
	NeedsCarried int64
}

// Undone is what an undoing of a rule's line came to.
type Undone struct {
	Result UndoResult
	// By, Actor and At are of the write that stands in the way: the last
	// one of a rule changed since, or the one that undid the line. Each
	// is empty where none is recorded.
	By, Actor string
	At        time.Time
}

// UndoResult says whether a line was undone, and why not.
type UndoResult int

const (
	// UndoDone is a line that was undone.
	UndoDone UndoResult = iota + 1
	// UndoNever is a line of no write that is undone, of an undoing or
	// of a write already undone.
	UndoNever
	// UndoChanged is a line of a rule changed since.
	UndoChanged
)

// Purge names what a purge takes away.
type Purge struct {
	// Actor is who took the entities away, each removal's subject.
	Actor grn.GRN
	Org   grn.GRN
	// Entities are those whose policies go, each of Org.
	Entities []grn.GRN
	// Within, where set, limits the purge to the policies whose
	// identifier opens with it.
	Within string
	// Change is as [Write.Change]. The policy service keeps it on the
	// removals of what the platform wrote under a reserved identifier.
	Change string
	// KeepsNaming says a guardrail that names an entity and is not on
	// it stays. Otherwise the purge removes it only where the actor may
	// delete it, and else removes nothing (ADR-0473 decision 5).
	KeepsNaming bool
	// NeedsCarried is as Write's, of the actor. What counts the writes
	// sets it where a guardrail may be judged.
	NeedsCarried int64
}

// Service relays writes and reads of an organization's policies. Every
// refusal is the service's, carried as its kind: permission denied for
// a writer who may not, invalid argument for a body it rejects,
// unavailable when it cannot be reached.
type Service interface {
	// CheckMembership refuses, with permission denied, a change of who is
	// in what that would take the writer out from under a guardrail where
	// they do not hold what lifting it asks (ADR-0473 decision 5). moved
	// is what each entity the change moves would be. It stores nothing.
	CheckMembership(ctx context.Context, w Write, moved []policyfeed.Entry) error
	// PersonWrote refuses the identifier of a policy the platform wrote,
	// which a person's change does not take.
	PersonWrote(id string) error
	// Create stores a policy's first version, as a draft.
	Create(ctx context.Context, w Write, name string, body Body) error
	// AppendVersion stores a further version and returns its number.
	AppendVersion(ctx context.Context, w Write, body Body) (int32, error)
	// Check says what a save of the draft would refuse and reads its
	// choices, storing nothing. The service decides whether the writer
	// may write the kind.
	Check(ctx context.Context, writer, org grn.GRN, kind Kind, draft Draft) (Report, error)
	// Try says what a draft that is not stored would decide for one
	// subject, now and with it in force. The service decides what the
	// writer may ask about, and records the trial.
	Try(ctx context.Context, writer, org grn.GRN, trial Trial) (TrialResult, error)
	// Activate makes the default version the policy's decision.
	Activate(ctx context.Context, w Write) error
	// RollBack makes an earlier version the default.
	RollBack(ctx context.Context, w Write, version int32) error
	// Delete removes the policy.
	Delete(ctx context.Context, w Write) error
	// Rename gives the policy another name. One the platform wrote is
	// refused as a failed precondition.
	Rename(ctx context.Context, w Write, name string) error
	// Deactivate takes the policy out of what decides, and keeps its
	// versions. One the platform wrote is refused as a failed
	// precondition.
	Deactivate(ctx context.Context, w Write) error
	// Test says what one subject is allowed on one resource, action by
	// action. The service decides what the writer may ask about and
	// whether it may be told the policies an answer rests on.
	Test(ctx context.Context, writer, org grn.GRN, test PermissionTest) (PermissionResult, error)
	// Purge removes, as the platform, every policy of the purge's
	// organization naming one of its entities, whoever wrote it, and
	// returns the identifiers removed (ADR-0192 decision 4). It
	// evaluates nothing: the caller has decided the act it follows.
	Purge(ctx context.Context, p Purge) ([]string, error)
	// Undo does the reverse of the rule's write the record `line` of the
	// access log is of, asking all that the reverse asks (ADR-0473
	// decision 10). w names no policy.
	Undo(ctx context.Context, w Write, line int64) (Undone, error)
	// Get reads a policy and its versions.
	Get(ctx context.Context, w Write) (Detail, error)
	// List reads the organization's policies.
	List(ctx context.Context, reader grn.GRN, org grn.GRN) ([]Policy, error)
	// ListWithBodies is List with each policy's Body, UpdatedAt and
	// UpdatedBy.
	ListWithBodies(ctx context.Context, reader grn.GRN, org grn.GRN) ([]Policy, error)
	// WroteAny reports whether a permit or a guardrail that is not a
	// page's share decides in the organization. It is garam's own
	// question and tells its answer to no caller.
	WroteAny(ctx context.Context, org grn.GRN) (bool, error)
	// Naming reads the active policies of the organization that name
	// one entity of it, but for those the platform wrote for itself. It
	// is garam's own question too: what of it a caller is told, its
	// caller decides. It answers too whether an active guardrail that
	// is not on everybody may be on one of parties, false where none
	// are named.
	Naming(ctx context.Context, org, entity grn.GRN, parties ...grn.GRN) ([]Named, bool, error)
	// ListAudit reads a page of the organization's audit records,
	// newest first, for a reader the service lets read them
	// (`iam:audit.read`). An empty token reads the first page and a
	// size of 0 the service's bound. A policy, a GRN, keeps the page to
	// the records of that one.
	ListAudit(
		ctx context.Context, reader, org grn.GRN, policy string, pageSize int32, pageToken string,
	) (AuditPage, error)
}

// NewID names a policy the platform creates. It is 32 hex digits under
// a prefix no reserved identifier begins with (ADR-0161), so a
// writer's policy never lands among the platform's own links.
func NewID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", errorx.Wrap(err, "generate policy id", errorx.KindInternal)
	}
	return "p-" + hex.EncodeToString(b[:]), nil
}
