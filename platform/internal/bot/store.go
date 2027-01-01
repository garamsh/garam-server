package bot

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam/lib/grn"
)

// Own is a bot of an organization's own. One declared on a cluster has
// neither state: its place reports its availability.
type Own struct {
	GRN               grn.GRN
	ProvisioningState ProvisioningState
	RuntimeState      RuntimeState
}

// Store persists Bots and the operator each one is assigned to, and
// reads the definitions an organization wrote of the bots it should
// have, which garam no longer accepts (ADR-0090). A
// state report carries the epoch it was produced at and is accepted
// only at the assignment's current epoch (ADR-0012).
//
// A definition is stored apart from the bot rows and never written
// alongside one: garam learns that a bot exists from the operator
// that reports it, and never from the definition it may have read
// (ADR-0026).
type Store interface {
	Create(ctx context.Context, a *Bot) error
	Get(ctx context.Context, g grn.GRN) (*Bot, error)
	// ListByOrg returns the organization's bots, ordered by GRN.
	ListByOrg(ctx context.Context, orgGRN grn.GRN, f listfilter.Filter) ([]*Bot, error)
	// ListOwn returns the bots that are the organization's own, ordered by
	// GRN: those ListByOrg does and those declared on its clusters. With
	// only, it returns that one alone, where it is one of them.
	ListOwn(ctx context.Context, orgGRN grn.GRN, only string, f listfilter.Filter) ([]Own, error)
	// ListEvents returns the bot's latest changes of state, newest
	// first, at most limit of them.
	ListEvents(ctx context.Context, g grn.GRN, f listfilter.Filter) ([]Event, error)
	// Assign binds the bot to an assignee at the next epoch,
	// replacing whichever assignee held it before and ending the
	// activation its runtime held (ADR-0078).
	Assign(ctx context.Context, botGRN, assigneeGRN grn.GRN) (*Assignment, error)
	GetAssignment(ctx context.Context, botGRN grn.GRN) (*Assignment, error)
	// ListAssignmentsByOrg returns the assignments of the
	// organization's bots, ordered by bot GRN. An unassigned bot
	// has none, so the result is not one per bot.
	ListAssignmentsByOrg(ctx context.Context, orgGRN grn.GRN) ([]*Assignment, error)
	// LatestGeneration answers the generation garam last activated for
	// the bot, whether that activation is current or has ended, or
	// nil for a bot never activated.
	LatestGeneration(ctx context.Context, botGRN grn.GRN) (*Generation, error)
	// LatestGenerationsByOrg answers LatestGeneration for each of the
	// organization's bots; one never activated has no entry.
	LatestGenerationsByOrg(ctx context.Context, orgGRN grn.GRN) (map[grn.GRN]Generation, error)
	// ReportProvisioningState records what the operator assigned at
	// epoch says about the bot's pod, or ErrStaleEpoch.
	ReportProvisioningState(ctx context.Context, botGRN grn.GRN, epoch int, state ProvisioningState) (*Bot, error)
	// ReportRuntimeState records what the bot assigned at epoch says
	// about itself, or ErrStaleEpoch, in one transaction the execution
	// fence admits first (ADR-0080).
	ReportRuntimeState(ctx context.Context, botGRN grn.GRN, epoch int, state RuntimeState, fence Fencing) (*Bot, error)
	// ReportPresence records that the bot assigned at epoch is
	// doing, into the organization's presence, or ErrStaleEpoch, in one
	// transaction the execution fence admits first (ADR-0280). A report
	// the write floor turns away is accepted and changes nothing.
	ReportPresence(ctx context.Context, botGRN grn.GRN, epoch int, doing presence.Doing, fence Fencing) error
	// ReportPlacedPresence records what a declared and placed bot is
	// doing, one its token spoke for. It holds no epoch and no
	// execution fence. A bot that is not declared, placed and live is
	// ErrBotNotFound.
	ReportPlacedPresence(ctx context.Context, botGRN grn.GRN, doing presence.Doing) error
	// CountByOrg counts the organization's bots, which deleting the
	// organization removes with it. An
	// organization that does not exist holds none, so the zero
	// OrgCounts is its answer rather than an error.
	CountByOrg(ctx context.Context, orgGRN grn.GRN) (OrgCounts, error)
	// Rename sets what the organization calls the bot, or clears it
	// where name is nil, and nothing else (ADR-0119). It answers
	// ErrBotNotFound for a bot garam does not hold.
	Rename(ctx context.Context, g grn.GRN, name *Name) (*Bot, error)
	// SetContactPublic says whether a bot of another organization may
	// send the bot a message, and changes nothing else (ADR-0321). It
	// answers ErrBotNotFound for a bot garam does not hold.
	SetContactPublic(ctx context.Context, g grn.GRN, public bool) (*Bot, error)
	// SearchByOrg answers the organization's bots whose identifier
	// or name holds n, case aside, ordered by GRN.
	SearchByOrg(ctx context.Context, orgGRN grn.GRN, n listfilter.Needle) ([]*Bot, error)
}
