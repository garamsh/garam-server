package policyrelay

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/grn"
)

// Namer reads the policies that name an entity, as [Service] has it.
type Namer interface {
	Naming(ctx context.Context, org, entity grn.GRN, parties ...grn.GRN) ([]Named, bool, error)
}

// PageRules refuses with document.ErrPageRule pages of org one of which a
// policy names that the platform did not write. Such a policy holds for
// what is under the page too, and a page with a scope of its own is under
// the organization alone for the policy service (ADR-0507 decision 22).
// A policy service that does not answer refuses.
func PageRules(from Namer, org grn.GRN) func(ctx context.Context, pages []string) error {
	return func(ctx context.Context, pages []string) error {
		for _, id := range pages {
			named, _, err := from.Naming(ctx, org, grn.New(org.Identifier, "document", id))
			if err != nil {
				return err
			}
			if len(named) > 0 {
				return document.ErrPageRule
			}
		}
		return nil
	}
}
