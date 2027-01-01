package api

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/registration"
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
// policies of its own are each asked about. Where there are more, no
// page is covered.
const maxErrandReaders = evaluationsPerCall

// errandPauses are how long a write waits before each time it asks
// again who reads what the run read, which is about how long a change
// takes to reach the policy service. errandAgain is when the bot is
// told to try where that was not enough.
var errandPauses = []time.Duration{200 * time.Millisecond, 800 * time.Millisecond}

const errandAgain = 5 * time.Second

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

// plainDraft reports whether a page to be made has a title, a text and
// a parent alone: a value gives a task to somebody, and a kind makes
// more than a page.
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

// admitErrand counts a write of an errand's bot as a registered bot's
// is counted.
func (s *Server) admitErrand(ctx context.Context, c *caller) error {
	if c.user.Errand == nil {
		return nil
	}
	return s.cowork.AdmitBotWrite(ctx, c.org, c.user.Errand.Bot.String())
}

// readOnErrand answers which of the pages ids the caller's run may
// read, and keeps those as read before it answers.
func (s *Server) readOnErrand(r *http.Request, c *caller, ids []string) (map[string]bool, error) {
	if c.user.Errand.Task == "" {
		return s.cowork.ReadOnErrand(r.Context(), errandWord(c.user), ids, s.coveredOnErrand(r, c))
	}
	may, err := s.mayReadOnTask(r, c, ids)
	if err != nil {
		return nil, err
	}
	return may, s.keepOnTask(r, c, slices.Sorted(maps.Keys(may)))
}

// coveredOnErrand asks the policy service of pages the caller's run
// would read. What is written after is held to the answer of then, so
// one that is a moment old here gives nobody more.
func (s *Server) coveredOnErrand(r *http.Request, c *caller) func([]string) (map[string]bool, error) {
	return func(ids []string) (map[string]bool, error) {
		asked, err := s.readersCovered(r, c.org, c.user.Errand.Page, ids)
		return asked.Lets, err
	}
}

// ofErrand leaves out of pages those the caller's run may not read. It
// keeps none as read: whoever answers a page keeps it first
// (keepAnswered).
func (s *Server) ofErrand(r *http.Request, c *caller, pages []document.Node) ([]document.Node, error) {
	if len(pages) == 0 {
		return pages, nil
	}
	var reads map[string]bool
	var err error
	if c.user.Errand.Task == "" {
		reads, err = s.cowork.MayReadOnErrand(r.Context(), errandWord(c.user), idsOfPages(pages), s.coveredOnErrand(r, c))
	} else {
		reads, err = s.mayReadOnTask(r, c, idsOfPages(pages))
	}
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

// keepAnswered keeps the pages a list is about to answer as read by the
// caller's run. One that was left for the next page of the list is not
// among them, since the run was not told of it.
func (s *Server) keepAnswered(r *http.Request, c *caller, pages []document.Node) error {
	switch {
	case c.user.Errand == nil:
		return nil
	case c.user.Errand.Task != "":
		return s.keepOnTask(r, c, idsOfPages(pages))
	}
	return s.cowork.KeepErrandReads(r.Context(), errandWord(c.user), idsOfPages(pages))
}

func idsOfPages(pages []document.Node) []string {
	ids := make([]string, len(pages))
	for i, n := range pages {
		ids[i] = n.ID
	}
	return ids
}

// writes runs do with the store a write to the page target goes to and
// who writes it: the caller, and under an errand its bot, held to what
// the run has read. It is run again where the run read more meanwhile,
// or the policy service has yet to be told who reads the pages.
func (s *Server) writes(r *http.Request, c *caller, target string, do func(to document.NodeStore, who string) error) error {
	on := c.user.Errand
	if on == nil {
		return do(s.cowork, c.user.GRN.String())
	}
	for i := 0; ; i++ {
		var read []string
		var ofTask *document.TaskErrandWrite
		var err2 error
		if on.Task == "" {
			read, err2 = s.cowork.ErrandRead(r.Context(), on.Org, on.Page, on.Bot.String())
		} else {
			ofTask, read, err2 = s.taskPageWrite(r, c)
		}
		if err2 != nil {
			return err2
		}
		asked, err2 := s.coveredFor(r, c.org, target, nil, read, ofTask != nil)
		if err2 != nil {
			return err2
		}
		err := do(s.cowork.Under(document.ErrandWrite{Word: errandWord(c.user), Target: target, Asked: asked, Task: ofTask}), on.Bot.String())
		switch {
		case !errors.Is(err, document.ErrErrandReadMore):
			return err
		case i == len(errandPauses):
			return document.ErrandAgain(errandAgain)
		}
		select {
		case <-time.After(errandPauses[i]):
		case <-r.Context().Done():
			return errorx.Wrap(r.Context().Err(), "write on an errand", errorx.KindUnavailable)
		}
	}
}

// readersCovered answers of each of pages whether the policy service
// lets every reader of the page to read it, and who of them it does
// not. Shares, roles and links the
// store compares by itself, so the service is asked only where the
// organization wrote a policy of its own.
func (s *Server) readersCovered(r *http.Request, orgGRN grn.GRN, to string, pages []string) (document.ErrandAsked, error) {
	return s.coveredFor(r, orgGRN, to, nil, pages, false)
}

// coveredFor is readersCovered, and of a task's readers where to names
// no page: then they are people, who are all in the task. bots has it
// answer which bots read to, whatever the pages.
func (s *Server) coveredFor(r *http.Request, orgGRN grn.GRN, to string, people, pages []string, bots bool) (document.ErrandAsked, error) {
	out := document.ErrandAsked{Lets: make(map[string]bool, len(pages)), Past: map[string][]string{}}
	for _, id := range pages {
		out.Lets[id] = true
	}
	if !bots && (len(pages) == 0 || len(pages) == 1 && pages[0] == to) {
		return out, nil
	}
	if s.policyRelay == nil {
		return document.ErrandAsked{}, errorx.New(errorx.KindUnavailable, "whether the organization wrote policies cannot be read")
	}
	own, err := s.policyRelay.WroteAny(r.Context(), orgGRN)
	if err != nil || !own {
		return out, err
	}
	// The stamp is read before anybody is asked about, and the store
	// holds the write to it.
	stamped := slices.Clone(pages)
	if to != "" {
		stamped = append(stamped, to)
	}
	if out.Stamp, err = s.cowork.ErrandStamp(r.Context(), orgGRN, stamped); err != nil {
		return document.ErrandAsked{}, err
	}
	var who []document.ErrandReader
	if to == "" {
		who, err = s.cowork.ReadersAmong(r.Context(), orgGRN, people)
	} else {
		who, err = s.cowork.OrgReaders(r.Context(), orgGRN, maxErrandReaders+1)
	}
	if err != nil {
		return document.ErrandAsked{}, err
	}
	if len(who) > maxErrandReaders {
		for _, id := range pages {
			out.Lets[id] = id == to
		}
		if bots {
			out.Bots, err = s.botsReading(r.Context(), orgGRN, to)
		}
		return out, err
	}
	readers := make([]policydecision.Question, 0, len(who))
	for _, p := range who {
		q, err := errandReader(p)
		if err != nil {
			return document.ErrandAsked{}, err
		}
		readers = append(readers, q)
	}
	// Of a page's readers, those are asked about whom the policy service
	// lets read it. Everybody in a task reads it.
	of := readers
	if to != "" {
		may, err := s.mayRead(r.Context(), readers, []grn.GRN{docOf(orgGRN, to)})
		if err != nil {
			return document.ErrandAsked{}, err
		}
		of = readers[:0]
		for i, q := range readers {
			if may[i] {
				of = append(of, q)
				if bots && q.Actor.ServiceType == registration.ServiceType {
					out.Bots = append(out.Bots, q.Actor.String())
				} else if bots && q.Subject.ServiceType == registration.ServiceType {
					out.Bots = append(out.Bots, q.Subject.String())
				}
			}
		}
	}
	var others []string
	var asked []grn.GRN
	for _, id := range pages {
		if id != to {
			others, asked = append(others, id), append(asked, docOf(orgGRN, id))
		}
	}
	may, err := s.mayRead(r.Context(), of, asked)
	if err != nil {
		return document.ErrandAsked{}, err
	}
	for i, reads := range may {
		id := others[i/len(of)]
		if !reads {
			out.Lets[id] = false
			out.Past[id] = append(out.Past[id], readerOf(of[i%len(of)]))
		}
	}
	return out, nil
}

// errandReader is a question's parties for a reader. A member's bot is
// asked about with its owner, as its own calls are.
func errandReader(p document.ErrandReader) (policydecision.Question, error) {
	who, err := grn.Parse(p.ID)
	if err != nil || p.Owner == "" {
		return policydecision.Question{Subject: who}, err
	}
	owner, err := grn.Parse(p.Owner)
	return policydecision.Question{Subject: owner, Actor: who}, err
}

// botsReading answers which bots of the organization the policy service
// lets read the page to, of an organization with more readers than are
// asked about. Its bots alone are counted: a task's words go to its
// people as the page's sharing says, which asks the service nothing.
func (s *Server) botsReading(ctx context.Context, orgGRN grn.GRN, to string) ([]string, error) {
	bots, err := s.cowork.OrgBots(ctx, orgGRN, maxErrandReaders+1)
	if err != nil || len(bots) == 0 {
		return nil, err
	}
	if len(bots) > maxErrandReaders {
		return []string{document.ReadersUncountedWord}, nil
	}
	who := make([]policydecision.Question, len(bots))
	for i, b := range bots {
		if who[i], err = errandReader(b); err != nil {
			return nil, err
		}
	}
	may, err := s.mayRead(ctx, who, []grn.GRN{docOf(orgGRN, to)})
	if err != nil {
		return nil, err
	}
	var out []string
	for i, q := range who {
		if may[i] {
			out = append(out, readerOf(q))
		}
	}
	return out, nil
}

// readerOf is the reader a question's parties stand for.
func readerOf(q policydecision.Question) string {
	if !q.Actor.IsZero() {
		return q.Actor.String()
	}
	return q.Subject.String()
}

// mayRead answers whether each of who, a question's parties, may read
// each of pages: all of who for the first page, then for the next. The
// service reads the organization's policies once a call, so the
// questions of all pages are asked together.
func (s *Server) mayRead(ctx context.Context, who []policydecision.Question, pages []grn.GRN) ([]bool, error) {
	questions := make([]policydecision.Question, 0, len(who)*len(pages))
	for _, page := range pages {
		for _, q := range who {
			q.Action, q.Resource, q.Probe = org.ActionDocumentRead, page, true
			questions = append(questions, q)
		}
	}
	out := make([]bool, 0, len(questions))
	for chunk := range slices.Chunk(questions, evaluationsPerCall) {
		decisions, err := s.decisions.Evaluations(ctx, chunk)
		if err != nil {
			return nil, errorx.Wrap(err, "policy decision", errorx.KindUnavailable)
		}
		for i := range chunk {
			out = append(out, decisions[i].Allowed)
		}
	}
	return out, nil
}
