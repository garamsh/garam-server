package policyfeed

import "context"

// Sender writes entries to the policy service.
type Sender interface {
	// Send applies entries at sequence, which is above every sequence
	// the platform has sent for any entity in them. It returns the
	// entries the service refused for their own fault; a fault of the
	// call itself is the error.
	Send(ctx context.Context, sequence int64, entries []Entry) ([]Refusal, error)
	// SendLinks makes the policy service hold each link as it says: the
	// role is written where one is named, and the links of the other
	// roles are removed, so a member holds one link or none. A link
	// already written, or already gone, is not a fault, so a pass that
	// sent a link and was then rolled back sends it again unharmed.
	//
	// A link the service refuses with a code that cannot clear by retry
	// is returned in the refusals, after the member's links the platform
	// may remove are removed, and the links after it are still sent. Any
	// other failure is the error and fails the call.
	SendLinks(ctx context.Context, links []Link) ([]LinkRefusal, error)
	// SendScopedLinks makes the policy service hold the scoped links of
	// each group or project as it says: the link of each role named is
	// written and the link of each of the other roles is removed, so a
	// role taken away, and a group or a project deleted, leave no link
	// behind. Writes, removals and refusals are as SendLinks's, and a
	// refused owner has the links of all its roles removed.
	SendScopedLinks(ctx context.Context, links []ScopedLink) ([]ScopedLinkRefusal, error)
	// SendBotLinks makes the policy service hold each bot's worker and
	// owner links as it says: a link named is written and one not named
	// is removed, so a bot that stops being live, and a registration
	// that goes, leave no link behind. Writes, removals and refusals are
	// as SendLinks's, and a refused bot has both its links removed.
	SendBotLinks(ctx context.Context, links []BotLink) ([]BotLinkRefusal, error)
	// SendTeamLinks makes the policy service hold each team's grant on
	// a resource as it says: the role named is written and the other
	// roles' grants are removed, so a grant taken away, and a team or a
	// project deleted, leave none behind. Writes, removals and refusals
	// are as SendLinks's, and a refused grant has every role's removed.
	SendTeamLinks(ctx context.Context, links []TeamLink) ([]TeamLinkRefusal, error)
	// SendDocumentAccess makes the policy service hold the permits and
	// forbids of each page's access as it says: what is named is written
	// and what is not is removed, so a share taken away, a page made
	// open again and a page deleted leave no policy behind. A write or
	// removal made again is no fault. A refusal is the error and the
	// pass is sent again, as no policy the platform writes here is one
	// the service may refuse for its own fault. A write the service
	// refuses with a code that no retry clears is returned in the
	// refusals and the rest are still sent: one page's refusal stops
	// no other page's, and no suspension or removal.
	SendDocumentAccess(ctx context.Context, access []DocumentAccess) ([]DocumentAccessRefusal, error)
	// SendCarried says up to which of its numbers the policy service was
	// told of each organization's changes of who is in what (ADR-0473
	// decision 7). A number said again, or a lower one, changes nothing.
	// It answers each of them that the service was told a higher number of
	// before, with that one. A policy service of before answers
	// KindUnimplemented.
	SendCarried(ctx context.Context, orgs []OrgCarried) (ahead []OrgCarried, err error)
}
