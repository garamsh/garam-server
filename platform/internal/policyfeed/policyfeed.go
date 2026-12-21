// Package policyfeed feeds the policy service from the platform's
// dirty set of entities (ADR-0140): it switches the feed on and off,
// and delivers what the owners' tables say each marked entity is. What
// the feed holds, and the triggers that fill it, are migrations 000067
// and 000068's.
package policyfeed

import "context"

// Switch turns the feed on and off.
type Switch interface {
	// Start enables the feed and marks every live entity, in one
	// transaction that waits out the writers of the source tables. It
	// returns how many entities the outbox then holds.
	Start(ctx context.Context) (marked int64, err error)
	// Stop disables the feed and empties the outbox. It returns how
	// many marks it removed.
	Stop(ctx context.Context) (removed int64, err error)
	// Enabled reports whether the feed is on.
	Enabled(ctx context.Context) (bool, error)
	// Outbox counts the marks the outbox holds, by whether a pass reads
	// them or the service refused them (Standing).
	Outbox(ctx context.Context) (Standing, error)
}

// Entity names an entity of the policy service's schema.
type Entity struct {
	Type string
	ID   string
}

// State is what the owners' tables say an entity is: where it sits and
// what it belongs to, and nothing else (ADR-0138 item 6).
type State struct {
	// Org is the organization an entity of a resource type sits in.
	Org *Entity
	// Members is the OrgMembers an Org names as its own.
	Members *Entity
	Parents []Entity
	// Operations are the action names, in their wire form, that an
	// Operator's current delegation holds (ADR-0146 §A).
	Operations []string
	// Owner is the person a bot a member registered acts for, nil for
	// a bot of the organization's own, which acts for its Org. The
	// policy service refuses a question whose actor is not the
	// subject's bot by it (ADR-0367 decision 3).
	Owner *Entity
}

// The mark kinds of the entities themselves, as policy_outbox_track
// writes them. The marks of the links follow.
const (
	OrgType        = "Iam::Org"
	OrgMembersType = "Iam::OrgMembers"
	TeamType       = "Iam::Team"
	ProjectType    = "Iam::Project"
	UserType       = "Iam::User"
	OperatorType   = "Iam::Operator"
	// An app's installation and an instance of it (ADR-0192).
	InstallationType = "Iam::Installation"
	InstanceType     = "Iam::Instance"
	// A bot garam declares (ADR-0189).
	BotType = "Iam::Bot"
)

// RoleLinkType is the mark kind of a member's role link (ADR-0146
// item 4). Its id is the organization's GRN and the member's, with a
// space between them, so a link's mark is told from an entity's by its
// type alone.
const RoleLinkType = "Iam::RoleLink"

// Link is the role link the platform writes for one membership. It is
// written with no writer, as the caller `platform` (ADR-0146
// §Security), and is named by the pair, so a role that changes is the
// replacement of the link that held the old one.
type Link struct {
	// Org and User are the GRNs of the organization and the member.
	Org, User string
	// Role is the role the membership holds, and empty where it holds
	// none, which is the link's removal.
	Role string
}

// ScopedRoleLinkType is the mark kind of the scoped role links of a
// group or a project (ADR-0162). Its id is the GRN of the group or the
// project, which is both principal and resource of each link. With
// RoleLinkType, and the entities' own types, it makes the outbox a
// family of mark kinds (ADR-0159 item 4).
const ScopedRoleLinkType = "Iam::ScopedRoleLink"

// ScopedLink is the scoped role links the platform writes for one
// group or project, one for each role it holds. Like a member's link
// it is written with no writer, and is named by what it says, so a
// role added is the write of its link and a role removed is the removal
// of its link.
type ScopedLink struct {
	// Owner is the GRN of the group or the project.
	Owner string
	// Roles are the roles it holds, each once, and none where the
	// owner holds none or no longer exists.
	Roles []string
}

// BotLinkType is the mark kind of a bot's two links (ADR-0351): the
// worker role it holds in its organization while it is live, and the
// owner role on it that the member who registered it holds. Its id is
// the bot's GRN.
const BotLinkType = "Iam::BotLink"

// BotLink is the links the platform writes for one bot. Like a
// member's link they are written with no writer and named by the bot,
// so a link written again is found again, and one removed again is
// already gone.
type BotLink struct {
	// Bot is the bot's GRN, which names its organization.
	Bot string
	// Worker is whether the bot is live: a bot of the organization, a
	// declaration placed and not tombstoned, or an active
	// registration. A bot that is not live holds no worker link.
	Worker bool
	// Owner is the GRN of the member who registered the bot, while its
	// registration is kept, and empty for a bot no member registered,
	// which holds no owner link.
	Owner string
}

// TeamLinkType is the mark kind of a team's grant on a resource
// (ADR-0363). Its id is the team's GRN and the resource's, with a
// space between them, as a member's link names the organization and
// the member.
const TeamLinkType = "Iam::TeamLink"

// TeamLink is the grant the platform writes for one team on one
// resource, the organization or a project of it. Like a member's link
// it is written with no writer and named by what it says, so a role
// changed is the write of the new one's link and the removal of the
// others.
type TeamLink struct {
	// Team and Resource are the GRNs of the team and the resource.
	Team, Resource string
	// Role is the role the team holds there, and empty where it holds
	// none, which is the grant's removal.
	Role string
}

// Entry is one entity a pass delivers.
type Entry struct {
	Entity Entity
	// State is nil where the owners hold no such entity, which is a
	// delete.
	State *State
}

// Refusal is an entry the policy service refused for its own fault.
type Refusal struct {
	Entity Entity
	Reason string
}

// LinkRefusal is a link the policy service refused with a code that
// retrying cannot clear. The link is set aside: its mark stays in the
// outbox, recorded with the code and the reason, and no pass reads it
// again until a write of the membership marks it anew.
type LinkRefusal struct {
	Link Link
	// Code is the gRPC code the service answered, as its name.
	Code string
	// Reason is the call that was refused and the service's message.
	Reason string
}

// BotLinkRefusal is a bot's links the policy service refused with a
// code that retrying cannot clear. It is set aside as a LinkRefusal is,
// on the bot's link mark.
type BotLinkRefusal struct {
	Link BotLink
	// Code is the gRPC code the service answered, as its name.
	Code string
	// Reason is the call that was refused and the service's message.
	Reason string
}

// TeamLinkRefusal is a team's grant the policy service refused with a
// code that retrying cannot clear. It is set aside as a LinkRefusal is,
// on the grant's mark.
type TeamLinkRefusal struct {
	Link TeamLink
	// Code is the gRPC code the service answered, as its name.
	Code string
	// Reason is the call that was refused and the service's message.
	Reason string
}

// ScopedLinkRefusal is a scoped link the policy service refused with a
// code that retrying cannot clear. It is set aside as a LinkRefusal is,
// on the mark of the group or the project.
type ScopedLinkRefusal struct {
	Link ScopedLink
	// Code is the gRPC code the service answered, as its name.
	Code string
	// Reason is the call that was refused and the service's message.
	Reason string
}
