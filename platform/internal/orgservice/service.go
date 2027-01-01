package orgservice

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// Preview is what a link to a service's page shows (garam ADR-0475
// decision 14).
type Preview struct {
	Title, Kind string
	ChangedAt   time.Time
	// Unreadable is one whose words do not open. It has no title.
	Unreadable bool
	// Outside is whether outside words are in it (garam ADR-0481).
	Outside bool
}

// Service is a service as the base reaches it (ADR-0467 decision 3),
// passed in by its name at the composition root. Each part is declared
// with the first of the base that calls it.
//
// It answers what is there and decides nothing about who asks but for a
// copy: whether they may read a page is the caller's to ask.
type Service interface {
	Sayings
	// Previews answers those of the pages of org that are outside the
	// trash, by the ID each was asked by.
	Previews(ctx context.Context, org grn.GRN, ids []string) (map[string]Preview, error)
	// CopyPreviews answers those of the copies of personal pages that
	// reader owns or was shared, by the ID each was asked by.
	CopyPreviews(ctx context.Context, reader string, ids []string) (map[string]Preview, error)
	// Holds reports whether the block, the comment or the message that
	// origin names is on its page of org. It answers nothing of whether
	// the page is there.
	Holds(ctx context.Context, org grn.GRN, origin rules.Origin) (bool, error)
}
