package document

import (
	"context"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ErrShareAlone is a share of a page without what is under it, which is
// made no more: those from before stay, and may be lowered or taken away.
var ErrShareAlone = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.role",
	"a page is no longer shared without what is under it: share the page", nil)

// Asker is what a store asks of the policy service while it holds the
// organization's lock. The store reads the lists itself, since the
// service may be a change behind.
type Asker struct {
	// Denied answers which of pages the caller may not read.
	Denied func(ctx context.Context, pages []string) ([]string, error)
	// Ruled refuses with ErrPageRule where a rule of the organization's
	// own names one of pages.
	Ruled func(ctx context.Context, pages []string) error
}

// ScopeRight is by what a caller changes who a page is open to. The zero
// value is document.manage, which the policy service was asked for.
type ScopeRight struct {
	Asker
	// Author is a caller who does not manage the page and made it. It
	// holds while the page has no list of its own, which is read again
	// under the lock (ADR-0507 decision 6).
	Author bool
}

// ScopePlace is who decides who a page is open to, as a caller is asked about
// it.
type ScopePlace struct {
	// List is the page whose list decides, the page itself or one above
	// it, and empty where none does.
	List string
	// Follows is whether the page has no scope of its own, and Own
	// whether it has a list of its own.
	Follows, Own bool
	// Maker is the person who made the page, or whose bot did.
	Maker string
}

// ScopeWrite is a scope for a page.
type ScopeWrite struct {
	// Scope is the page's own from then on. The empty kind has it follow
	// the page above.
	Scope Scope
	// Confirmed is the stamp of the preview that was confirmed, empty for
	// none.
	Confirmed string
}

// ScopeStore keeps whom a page is open to.
type ScopeStore interface {
	// PlaceOf answers what decides who the page id is open to. The top,
	// the empty ID, is everyone's.
	PlaceOf(ctx context.Context, org grn.GRN, id string) (ScopePlace, error)
	// SetScope gives the page id a scope of its own or has it follow the
	// one above it. It refuses with ErrFolderHolds, ErrPageRule,
	// ErrNoManager, ErrUnconfirmed or ErrScopeChanged.
	SetScope(ctx context.Context, org grn.GRN, by, id string, w ScopeWrite, right ScopeRight) error
	// PreviewScope answers whom the same change would open which pages
	// to, of those by may read, and the stamp that confirms it. It refuses
	// what SetScope refuses, but for the confirmation.
	PreviewScope(ctx context.Context, org grn.GRN, by, id string, w ScopeWrite, right ScopeRight) (Opening, string, error)
}
