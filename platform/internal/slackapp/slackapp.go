// Package slackapp is garam's own Slack app (ADR-0478): which workspace an
// organization's connection of it is of, what Slack tells garam of that
// workspace, and which member a person there is.
package slackapp

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// App is the app as Slack knows it: its ID, and the secrets Slack signs
// what it sends with, two while one takes the other's place.
type App struct {
	ID             string
	SigningSecrets [][]byte
}

// Workspace is a Slack workspace an organization connected.
type Workspace struct {
	// Team is Slack's ID of it.
	Team string
	Org  grn.GRN
	// Connection is the name of the organization's connection.
	Connection string
	// BotUser is the app's own user there.
	BotUser string
	// InstalledAt is when the app was last installed there.
	InstalledAt time.Time
}

// ReasonNotConnected is the reason of ErrNotConnected.
const ReasonNotConnected = "slack_not_connected"

// ErrNotConnected answers for a workspace, or an organization, that has no
// connection of the app.
var ErrNotConnected = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonNotConnected},
	"the organization connected no Slack workspace")

// Store keeps the workspaces, who is who in them, and which events were
// taken.
type Store interface {
	// Writer answers the workspace of that ID and the active member whose
	// own account there slackUser is, zero where it is nobody's, or
	// ErrNotConnected.
	Writer(ctx context.Context, team, slackUser string) (Workspace, grn.GRN, error)
	// End ends the workspace's connection, and what hangs on it, in one
	// transaction, where of answers true of it, and answers whether it did.
	// With an event's ID it takes that event, and does nothing where it was
	// taken before.
	End(ctx context.Context, team, eventID string, of func(Workspace) bool) (bool, error)
	// EndLinks ends the links of those people, each made before the event
	// was, and answers whether it ended one. It takes the event as End
	// does.
	EndLinks(ctx context.Context, team, eventID string, people []string, before time.Time) (bool, error)
}
