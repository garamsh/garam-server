package api

import (
	"context"
	"errors"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// What a run of an errand reads and writes (ADR-0395 decisions 13, 14
// and 19): which pages, held to who else reads them, and as whom.

// errandMoves are the moves a run makes on its task.
var errandMoves = map[cowork.Move]bool{
	cowork.MoveProgress: true, cowork.MoveWait: true, cowork.MoveReturn: true, cowork.MoveFinish: true,
}

// maxErrandReaders is how many readers of an organization that wrote
// policies of its own are each asked about. Where there are more, no page
// is covered.
const maxErrandReaders = evaluationsPerCall

// scoped reports whether u speaks by a token that names its actions.
func scoped(u *user.User) bool { return !u.OnBehalfOf.IsZero() || u.Errand != nil }

// requireScope refuses an action that u's token was not asked for
// (ADR-0374 decision 2). An errand's token names reading and writing
// alone, and a comment is one of its writes.
func requireScope(u *user.User, action string) error {
	if !scoped(u) {
		return nil
	}
	if u.Errand != nil && action == org.ActionDocumentComment {
		action = org.ActionDocumentWrite
	}
	return identity.RequireScope(u.Scope, action)
}

// plainDraft reports whether a page to be made has a title, a text and a
// parent alone: a value gives a task to somebody, and a kind makes more
// than a page.
func plainDraft(d apigen.CoworkPageDraft) bool {
	return d == apigen.CoworkPageDraft{Title: d.Title, Body: d.Body, Parent: d.Parent}
}

// errandWord is what the token of a run said of it.
func errandWord(u *user.User) document.ErrandWord {
	return document.ErrandWord{
		Owner: u.GRN.String(), Bot: u.Errand.Bot.String(), ID: u.Errand.ID,
		Run: u.Errand.Run, Session: u.Errand.Session, Key: u.Errand.Key,
	}
}

// admitErrand counts a write of an errand's bot as a registered bot's is
// counted.
func (s *Server) admitErrand(ctx context.Context, c *caller) error {
	if c.user.Errand == nil {
		return nil
	}
	return s.cowork.AdmitBotWrite(ctx, c.org, c.user.Errand.Bot.String())
}

// readOnErrand answers which of the pages ids the caller's run may read,
// and keeps those as read before it answers.
func (s *Server) readOnErrand(r *http.Request, c *caller, ids []string) (map[string]bool, error) {
	return s.cowork.ReadOnErrand(r.Context(), errandWord(c.user), ids, func(ids []string) (map[string]bool, error) {
		return s.readersCovered(r, c.org, c.user.Errand.Page, ids)
	})
}

// ofErrand leaves out of pages those the caller's run may not read.
func (s *Server) ofErrand(r *http.Request, c *caller, pages []document.Node) ([]document.Node, error) {
	if len(pages) == 0 {
		return pages, nil
	}
	ids := make([]string, len(pages))
	for i, n := range pages {
		ids[i] = n.ID
	}
	reads, err := s.readOnErrand(r, c, ids)
	if err != nil {
		return nil, err
	}
	kept := make([]document.Node, 0, len(pages))
	for _, n := range pages {
		if reads[n.ID] {
			kept = append(kept, n)
		}
	}
	return visible(s, r, c, org.ActionDocumentErrand, kept, func(n document.Node) grn.GRN { return docOf(c.org, n.ID) })
}

// writes runs do with the store a write to the page target goes to and
// who writes it: the caller, and under an errand its bot, held to what
// the run has read. It is run again where the run read more meanwhile.
func (s *Server) writes(r *http.Request, c *caller, target string, do func(to document.NodeStore, who string) error) error {
	on := c.user.Errand
	if on == nil {
		return do(s.cowork, c.user.GRN.String())
	}
	var err error
	for range grantTries {
		read, err2 := s.cowork.ErrandRead(r.Context(), on.Page, on.Bot.String())
		if err2 != nil {
			return err2
		}
		asked, err2 := s.readersCovered(r, c.org, target, read)
		if err2 != nil {
			return err2
		}
		err = do(s.cowork.Under(document.ErrandWrite{Word: errandWord(c.user), Target: target, Asked: asked}), on.Bot.String())
		if !errors.Is(err, document.ErrErrandReadMore) {
			return err
		}
	}
	return err
}

// readersCovered answers of each of pages whether the policy service
// lets every reader of the page to read it. Shares, roles and links the
// store compares by itself, so the service is asked only where the
// organization wrote a policy of its own.
func (s *Server) readersCovered(r *http.Request, orgGRN grn.GRN, to string, pages []string) (map[string]bool, error) {
	out := make(map[string]bool, len(pages))
	for _, id := range pages {
		out[id] = true
	}
	if len(pages) == 0 || len(pages) == 1 && pages[0] == to {
		return out, nil
	}
	if s.policyRelay == nil {
		return nil, errorx.New(errorx.KindUnavailable, "whether the organization wrote policies cannot be read")
	}
	own, err := s.policyRelay.WroteAny(r.Context(), orgGRN)
	if err != nil || !own {
		return out, err
	}
	who, err := s.cowork.OrgReaders(r.Context(), orgGRN, maxErrandReaders+1)
	if err != nil {
		return nil, err
	}
	if len(who) > maxErrandReaders {
		for _, id := range pages {
			out[id] = id == to
		}
		return out, nil
	}
	readers := make([]policydecision.Question, 0, len(who))
	for _, p := range who {
		q, asked, err := s.readerQuestion(r, p)
		if err != nil {
			return nil, err
		}
		if asked {
			readers = append(readers, q)
		}
	}
	may, err := s.mayRead(r.Context(), readers, docOf(orgGRN, to))
	if err != nil {
		return nil, err
	}
	of := readers[:0]
	for i, q := range readers {
		if may[i] {
			of = append(of, q)
		}
	}
	for _, id := range pages {
		if id == to {
			continue
		}
		may, err := s.mayRead(r.Context(), of, docOf(orgGRN, id))
		if err != nil {
			return nil, err
		}
		for _, reads := range may {
			out[id] = out[id] && reads
		}
	}
	return out, nil
}

// mayRead answers of each of who, a question's parties, whether they may
// read the page.
func (s *Server) mayRead(ctx context.Context, who []policydecision.Question, page grn.GRN) ([]bool, error) {
	if len(who) == 0 {
		return nil, nil
	}
	questions := make([]policydecision.Question, len(who))
	for i, q := range who {
		q.Action, q.Resource, q.Probe = org.ActionDocumentRead, page, true
		questions[i] = q
	}
	decisions, err := s.decisions.Evaluations(ctx, questions)
	if err != nil {
		return nil, errorx.Wrap(err, "policy decision", errorx.KindUnavailable)
	}
	out := make([]bool, len(who))
	for i := range out {
		out[i] = decisions[i].Allowed
	}
	return out, nil
}
