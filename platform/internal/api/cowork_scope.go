package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Whom a page is open to (ADR-0507): by what a caller changes it, and
// what the store asks the policy service while it holds the change.

// mayScope refuses unless the caller may change who the page id is open
// to: who manages it, and who made it while it has no list of its own.
func (s *Server) mayScope(r *http.Request, c *caller, id string) (document.ScopeRight, error) {
	right := document.ScopeRight{Asker: s.pagesAsked(r, c)}
	target, err := documentGRN(c.org, id)
	if err != nil {
		return right, err
	}
	if err := requireScope(c.user, org.ActionDocumentManage); err != nil {
		return right, err
	}
	if err := s.mayUnderErrand(r, c, id); err != nil {
		return right, err
	}
	d, err := s.asks(r, c, target, org.ActionDocumentManage)
	if err != nil || d.Allowed {
		return right, err
	}
	if right.Author, err = s.madeIt(r, c, id, target, d); err != nil || right.Author {
		return right, err
	}
	return right, s.denial(r, c, c.org, target, org.ActionDocumentManage)
}

// madeIt says whether the caller, whom refused denies managing the page
// id, changes who it is open to for having made it: a person who reads it,
// while it has no list of its own and nothing but the lists of pages
// refuses them (ADR-0507 decision 6). A rule of the organization's own that
// forbids it holds for who made the page too.
func (s *Server) madeIt(r *http.Request, c *caller, id string, page grn.GRN, refused policydecision.Decision) (bool, error) {
	if isRegisteredBot(c.user) || refused.ActorRefused || !byLists(refused.Reasons) {
		return false, nil
	}
	at, err := s.cowork.PlaceOf(r.Context(), c.org, id)
	if errorx.KindOf(err) == errorx.KindNotFound {
		// The denial says what a page that is not there is.
		return false, nil
	}
	if err != nil || at.Own || at.Maker != c.user.GRN.String() {
		return false, err
	}
	return s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, page, org.ActionDocumentRead)
}

// byLists says whether nothing but the lists of pages refuses: each
// reason is the forbid of a listed page, or there is none, since nothing
// allows it.
func byLists(reasons policydecision.Reasons) bool {
	for reason := range reasons {
		g, err := grn.Parse(reason.PolicyID)
		if err != nil || reason.Error != "" || g.ServiceType != serviceTypePolicy ||
			!strings.HasPrefix(g.Identifier, "doc-narrowed-") && !strings.HasPrefix(g.Identifier, "doc-listed-") {
			return false
		}
	}
	return true
}

// pagesAsked is what the store asks for the caller while it changes who
// a page is open to.
func (s *Server) pagesAsked(r *http.Request, c *caller) document.Asker {
	asker := document.Asker{
		Denied: func(ctx context.Context, pages []string) ([]string, error) {
			questions := make([]policydecision.Question, len(pages))
			for i, id := range pages {
				questions[i] = questionOf(r, c, docOf(c.org, id), org.ActionDocumentRead, nil)
				questions[i].Probe = true
			}
			decisions, err := s.together(ctx, questions)
			if err != nil {
				return nil, err
			}
			var denied []string
			for i, id := range pages {
				if !decisions[i].Allowed {
					denied = append(denied, id)
				}
			}
			return denied, nil
		},
		Ruled: func(context.Context, []string) error {
			return errorx.New(errorx.KindUnavailable, "policy service is not configured")
		},
	}
	if s.policyRelay != nil {
		asker.Ruled = policyrelay.PageRules(s.policyRelay, c.org)
	}
	return asker
}
