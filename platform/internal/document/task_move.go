package document

import (
	"context"

	"github.com/garamsh/garam/lib/grn"
)

// MayRead answers which of who may read a page as its task is moved, a bot
// only where its owner may too. Where one may not, managers are who of
// the organization manages the page, one of whom takes the place of an
// asker or an assignee left out.
type MayRead func(ctx context.Context, org grn.GRN, page string, who []string) (may map[string]bool, managers []string, err error)
