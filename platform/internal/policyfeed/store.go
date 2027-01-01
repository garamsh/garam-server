package policyfeed

import "context"

// BatchLimit is how many marks one pass reads (ADR-0140 item 7).
const BatchLimit = 500

// OrgsLimit is how many organizations one call says were carried, the most
// the policy service takes.
const OrgsLimit = 1000

// Result is what one pass did.
type Result struct {
	// Marks is how many marks the pass read.
	Marks int
	// Refused holds the entries the service refused, whose marks the
	// pass deleted after sending each entity's delete (ADR-0140
	// item 11).
	Refused []Refusal
	// SetAside holds the links the service refused for good, whose
	// marks the pass kept and recorded as set aside.
	SetAside []LinkRefusal
	// ScopedSetAside holds the scoped links the service refused for
	// good, whose marks the pass kept as it kept SetAside's.
	ScopedSetAside []ScopedLinkRefusal
	// BotSetAside holds the bots' links the service refused for good,
	// whose marks the pass kept as it kept SetAside's.
	BotSetAside []BotLinkRefusal
	// TeamSetAside holds the teams' grants the service refused for
	// good, whose marks the pass kept as it kept SetAside's.
	TeamSetAside []TeamLinkRefusal
	// DocumentSetAside holds the accesses of pages the service refused
	// for good, whose marks the pass kept as it kept SetAside's, and
	// the marks of the page's entity and shares it withheld for them.
	DocumentSetAside []DocumentAccessRefusal
}

// OrgCarried is how far an organization was carried: every change of who
// is in what up to Number was, or was refused for good.
type OrgCarried struct {
	Org    string
	Number int64
}

// LinkState is where the marks of a role link stand in the outbox.
type LinkState int

const (
	// LinkApplied is no mark: the service applied every link asked of
	// it.
	LinkApplied LinkState = iota
	// LinkPending is a mark waiting for a pass, and none set aside.
	LinkPending
	// LinkSetAside is a mark the service refused for good, which no
	// pass delivers.
	LinkSetAside
)

// Standing is what the outbox holds, as an operator reads it.
type Standing struct {
	// Pending is the marks a pass will read.
	Pending int64
	// SetAside is the marks the service refused for good.
	SetAside int64
}

// Store runs a delivery pass over the outbox.
type Store interface {
	// Deliver runs one pass in one transaction (ADR-0140 item 7): it
	// does nothing unless the feed is on and no other replica holds it,
	// reads up to limit marks that are not set aside, and hands their
	// state to sender under a sequence taken for the pass. It deletes
	// each mark still at the generation it read, except a link the
	// sender set aside, which it records on the mark, and commits. An
	// error from sender, or any other, rolls the pass back and leaves
	// every mark. After the pass it tells sender how far each organization
	// was carried. What fails there is told by a later pass.
	Deliver(ctx context.Context, limit int, sender Sender) (Result, error)
	// LinkState reports where the outbox's marks of the role link of
	// user in org stand, or of any member of org where user is empty.
	// A mark is deleted only after the service applied it, so no mark
	// is a link applied (ADR-0146 §Reading one's own write); one set
	// aside outranks one pending, because it will not clear.
	LinkState(ctx context.Context, org, user string) (LinkState, error)
	// ScopedLinkState reports where the outbox's mark of the scoped
	// links of the group or the project owner stands, as LinkState
	// does for a member's.
	ScopedLinkState(ctx context.Context, owner string) (LinkState, error)
	// BotLinkState reports where the outbox's mark of the links of the
	// bot stands, as LinkState does for a member's.
	BotLinkState(ctx context.Context, bot string) (LinkState, error)
	// TeamLinkState reports where the outbox's mark of a team's grant,
	// named as TeamLinkType names it, stands, as LinkState does for a
	// member's.
	TeamLinkState(ctx context.Context, id string) (LinkState, error)
	// DocumentAccessState reports where the outbox's mark of a page's
	// access, named as DocumentAccessType names it, stands, as LinkState
	// does for a member's.
	DocumentAccessState(ctx context.Context, id string) (LinkState, error)
	// EntityPending reports whether the outbox holds a mark of the
	// entity. A mark is deleted only after the service applied the
	// entity or refused it for good (ADR-0140 item 11), so none is a
	// change applied.
	EntityPending(ctx context.Context, entity Entity) (bool, error)
	// Standing counts the outbox's marks by whether a pass will read
	// them.
	Standing(ctx context.Context) (Standing, error)
}
