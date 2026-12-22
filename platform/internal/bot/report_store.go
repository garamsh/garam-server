package bot

import (
	"context"

	connection "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam/lib/grn"
)

// ReportStore keeps what an instance's connector reports (ADR-0188):
// its latest report. Its last contact is app.Store's.
// app.ErrInstanceNotFound where the organization holds no record under
// g.
type ReportStore interface {
	// PlacedDeclarationIDs answers which of ids a declaration of g
	// holds, live or tombstoned (REP-8).
	PlacedDeclarationIDs(ctx context.Context, g grn.GRN, ids []string) (map[string]bool, error)
	// KeepReport replaces g's kept report with r, whenever r was
	// observed (REP-5), and renews its arrival. A record deleted
	// meanwhile is app.ErrInstanceNotFound.
	KeepReport(ctx context.Context, g grn.GRN, r Report) error
	// KeepUsage keeps each of events g's connector reported once by its
	// source and id, where it names a Bot declaration placed on g
	// (REP-14, REP-8), and ignores the rest.
	KeepUsage(ctx context.Context, g grn.GRN, events []connection.UsageEvent) error
	// LatestReport answers what garam holds of g's reports.
	LatestReport(ctx context.Context, g grn.GRN) (KeptReport, error)
}
