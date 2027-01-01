package api

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/grn"
)

// noOwner stands for the rules of an organization nobody can read them in.
const noOwner = "(no active owner reads the rules)"

// namedDocumentActions finds the actions on documents that a rule of tasks
// would have to say again, as a rule's text names them.
var namedDocumentActions = regexp.MustCompile(`"document\.(read|write|errand)\b`)

// everyDocument finds a head that names the kind, which holds no task
// even where the rule names no action.
var everyDocument = regexp.MustCompile(`\bis\s+(Iam::)?Document\b`)

// MoveRules answers the move of tasks the names of the rules of an
// organization, drafts too, that forbid reading, writing or the errands
// of documents on more than one page or folder, and those that cannot be
// read for it (garam-server ADR-0494). owner is who reads them.
func (s *Server) MoveRules(
	owner func(context.Context, grn.GRN) (grn.GRN, bool, error),
) func(context.Context, grn.GRN) ([]string, error) {
	return func(ctx context.Context, org grn.GRN) ([]string, error) {
		reader, found, err := owner(ctx, org)
		if err != nil {
			return nil, err
		}
		if !found {
			return []string{noOwner}, nil
		}
		policies, err := s.policyRelay.ListWithBodies(ctx, reader, org)
		if err != nil {
			return nil, err
		}
		var out []string
		for _, p := range policies {
			if forbidsDocumentsWidely(org, p) {
				out = append(out, p.Name)
			}
		}
		slices.Sort(out)
		return out, nil
	}
}

// forbidsDocumentsWidely reports whether p may forbid an action on
// documents, named or by their kind, on more than one of them. What
// cannot be read counts. One of every action and resource forbids those
// of tasks already.
func forbidsDocumentsWidely(org grn.GRN, p policyrelay.Policy) bool {
	if p.Kind != policyrelay.KindGuardrail {
		return false
	}
	if on, err := grn.Parse(p.Resource); err == nil && on == docOf(org, on.Identifier) {
		return false
	}
	switch {
	case p.Body != nil:
		// An escape could spell a name this does not see.
		text := p.Body.Text
		return namedDocumentActions.MatchString(text) || everyDocument.MatchString(text) ||
			strings.Contains(text, `\u`) || strings.Contains(text, `\x`)
	case p.Choices != nil:
		if len(p.Choices.Actions) == 0 {
			return slices.ContainsFunc(p.Choices.Where, func(t policyrelay.Target) bool {
				return strings.HasSuffix(t.Kind, "Document")
			})
		}
		return slices.ContainsFunc(p.Choices.Actions, func(a string) bool {
			return namedDocumentActions.MatchString(`"` + strings.TrimPrefix(a, "iam:"))
		})
	default:
		return true
	}
}
