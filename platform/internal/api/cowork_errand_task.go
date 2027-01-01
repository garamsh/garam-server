package api

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
)

// What a run of a task's errand reads of documents (garam ADR-0475
// decision 18): the pages its task links and those under them, each only
// where everybody in the task may read it.

// keptUnder is what the reads of the caller's run are kept under.
func keptUnder(c *caller) document.TaskReading {
	on := c.user.Errand
	return document.TaskReading{
		Org: on.Org, Task: on.Task, Bot: on.Bot.String(), Conversation: on.Conversation,
		Owner: c.user.GRN.String(), Errand: on.ID,
	}
}

// taskReading is the caller's run with what its task links and who is
// in it, as they are now, and who is in it by name.
func (s *Server) taskReading(r *http.Request, c *caller) (document.TaskReading, []string, error) {
	return s.readingOf(r, c.user.GRN.String(), keptUnder(c))
}

// readingOf is out with what its task links and who is in it, as owner
// reads the task, and who is in it by name.
func (s *Server) readingOf(r *http.Request, owner string, out document.TaskReading) (document.TaskReading, []string, error) {
	t, err := s.tasks.Read(r.Context(), out.Org, owner, out.Task)
	if err != nil {
		return out, nil, err
	}
	out.Linked = linkedPages(t.Links)
	out.Readers = document.TaskReaders(t.People, out.Bot)
	return out, t.People, nil
}

// linkedPages are the pages links lead to.
func linkedPages(links []task.Link) []string {
	var out []string
	for _, l := range links {
		g, err := grn.Parse(l.Target)
		if l.Service == orgservice.Cowork && err == nil && g.ServiceType == serviceTypeDocument {
			out = append(out, g.Identifier)
		}
	}
	return out
}

// mayReadOnTask answers which of the pages ids the caller's run of a
// task's errand may read. It keeps none as read (keepOnTask).
func (s *Server) mayReadOnTask(r *http.Request, c *caller, ids []string) (map[string]bool, error) {
	reading, people, err := s.taskReading(r, c)
	if err != nil {
		return nil, err
	}
	return s.cowork.MayReadForTask(r.Context(), reading, ids, func(ids []string) (map[string]bool, error) {
		asked, err := s.coveredFor(r, reading.Org, "", people, ids)
		return asked.Lets, err
	})
}

// keepOnTask keeps pages as read by the conversation of the caller's
// run, before they are answered. A page with outside words marks the
// run, whatever its PC said: the server's own knowledge wins.
func (s *Server) keepOnTask(r *http.Request, c *caller, ids []string) error {
	marked, err := s.cowork.KeepTaskReads(r.Context(), keptUnder(c), ids)
	if err != nil || !marked {
		return err
	}
	return s.tasks.MarkErrand(r.Context(), c.user.GRN.String(), c.user.Errand.ID)
}

// holdToReads has a write that by makes in a run of a task's errand
// asked, in its transaction, whether everybody in the task may read all
// that the run has read. The policy service is asked before, of the
// pages and the people there are then.
func (s *Server) holdToReads(r *http.Request, c *caller, by task.Actor) error {
	if by.Under == nil || c.user.Errand.Task == "" || s.cowork == nil {
		return nil
	}
	reading, people, err := s.taskReading(r, c)
	if err != nil {
		return err
	}
	read, err := s.cowork.TaskReads(r.Context(), reading)
	if err != nil {
		return err
	}
	asked, err := s.coveredFor(r, reading.Org, "", people, read)
	if err != nil {
		return err
	}
	owner, errand := c.user.GRN.String(), c.user.Errand.ID
	slices.Sort(people)
	by.Under.May = func(ctx context.Context, tx any, now []string) error {
		// Somebody added since was not asked about.
		if !slices.Equal(people, slices.Sorted(slices.Values(now))) {
			return document.ErrandAgain(errandAgain)
		}
		past, err := s.cowork.CheckTaskReads(ctx, tx, reading, owner, errand, asked)
		switch {
		case errors.Is(err, document.ErrErrandReadMore):
			return document.ErrandAgain(errandAgain)
		case err != nil || len(past) == 0:
			return err
		}
		q := document.ErrandQuestion{Kind: document.ErrandAsksReaders, Pages: past}.Bound()
		out := &task.ReadersError{Many: q.Many, Err: document.ErrErrandReaders}
		for _, p := range q.Pages {
			out.Pages = append(out.Pages, task.ErrandPage(p))
		}
		return out
	}
	return nil
}

// goesOn answers what says, in the transaction a run of e begins in,
// whether it may go on in the errand's last conversation. Where that
// cannot be told, it begins another.
func (s *Server) goesOn(r *http.Request, c *caller, e task.OwnErrand) (func(context.Context, any, []string, int) (bool, error), error) {
	if s.cowork == nil {
		return nil, nil
	}
	last, err := s.tasks.LastConversation(r.Context(), e.Org, e.Task, e.Bot)
	if err != nil || last == 0 {
		return nil, err
	}
	on := document.TaskReading{Org: e.Org, Task: e.Task, Bot: e.Bot, Conversation: last}
	reading, people, err := s.readingOf(r, c.user.GRN.String(), on)
	if err != nil {
		return nil, err
	}
	read, err := s.cowork.TaskReads(r.Context(), reading)
	if err != nil {
		return nil, err
	}
	asked, err := s.coveredFor(r, e.Org, "", people, read)
	if err != nil {
		return nil, err
	}
	slices.Sort(people)
	return func(ctx context.Context, tx any, now []string, conversation int) (bool, error) {
		if conversation != last || !slices.Equal(people, slices.Sorted(slices.Values(now))) {
			return false, nil
		}
		past, err := s.cowork.CheckTaskReads(ctx, tx, reading, e.Owner, e.ID, asked)
		if errors.Is(err, document.ErrErrandReadMore) {
			return false, nil
		}
		return err == nil && len(past) == 0, err
	}, nil
}

// letTaskPages answers what keeps the pages an owner's answer lets the
// bot tell of, where the owner was found to read each of may.
func (s *Server) letTaskPages(e task.OwnErrand, may []task.ErrandPage) task.ErrandLetting {
	return func(ctx context.Context, tx any, q task.ErrandQuestion) error {
		pages := make([]document.ErrandPage, 0, len(q.Pages))
		for _, p := range q.Pages {
			if !slices.ContainsFunc(may, func(m task.ErrandPage) bool { return m.Page == p.Page }) {
				return document.ErrandAgain(errandAgain)
			}
			pages = append(pages, document.ErrandPage(p))
		}
		on := document.TaskReading{Org: e.Org, Task: e.Task, Bot: e.Bot, Conversation: q.Conversation}
		return s.cowork.LetTaskPages(ctx, tx, on, e.Owner, e.ID, q.ID, q.Kind == task.ErrandAsksRead, pages)
	}
}

// mayLetTask answers the pages of the question the caller is about to
// let the bot tell of, each of which they must read themself.
func (s *Server) mayLetTask(r *http.Request, c *caller, e task.OwnErrand, question string) ([]task.ErrandPage, error) {
	t, err := s.tasks.Read(r.Context(), c.org, c.user.GRN.String(), e.Task)
	if err != nil {
		return nil, meErrandError(err)
	}
	if t.Errand == nil || t.Errand.Question == nil || t.Errand.Question.ID != question || s.cowork == nil {
		return nil, nil
	}
	pages := t.Errand.Question.Pages
	of := slices.Clone(pages)
	// The task's own entry is no page, and its owner is in the task.
	if i := slices.IndexFunc(of, func(p task.ErrandPage) bool { return p.Page == e.Task }); i >= 0 {
		page, err := s.cowork.PageTitles(r.Context(), c.org, []string{e.Task})
		if err != nil {
			return nil, err
		}
		if _, is := page[e.Task]; !is {
			of = slices.Delete(of, i, i+1)
		}
	}
	reads, err := visible(s, r, c, org.ActionDocumentRead, of, func(p task.ErrandPage) grn.GRN { return docOf(c.org, p.Page) })
	if err == nil && len(reads) < len(of) {
		err = document.ErrUnknownNode
	}
	// A page the bot is let read is one its owner may have it read. One
	// that is not known of is let by nothing.
	if q := t.Errand.Question; err == nil && q.Kind == task.ErrandAsksRead && !q.Many {
		err = s.mayErrand(r, c, pages[0].Page)
	}
	return pages, err
}

// askedTitles answers the titles of the pages that the errands of tasks
// ask c about, for one they may not read any more none.
func (s *Server) askedTitles(r *http.Request, c *caller, tasks []task.State) (map[string]string, error) {
	var asked []string
	// A task a run's words are read from is asked about under its ID.
	own := map[string]string{}
	for _, t := range tasks {
		e := t.Errand
		if e == nil || e.Question == nil || !c.user.InPerson() || e.Owner != c.user.GRN.String() {
			continue
		}
		for _, p := range e.Question.Pages {
			asked = append(asked, p.Page)
			if p.Page == t.ID {
				own[t.ID] = t.Head.Title
			}
		}
	}
	if len(asked) == 0 || s.cowork == nil {
		return nil, nil
	}
	reads, err := visible(s, r, c, org.ActionDocumentRead, asked, func(id string) grn.GRN { return docOf(c.org, id) })
	if err != nil {
		return nil, err
	}
	titles, err := s.cowork.PageTitles(r.Context(), c.org, reads)
	if err != nil {
		return nil, err
	}
	for id, title := range own {
		if _, page := titles[id]; !page {
			titles[id] = title
		}
	}
	return titles, nil
}

// previewedToErrand is those of the pages ids a preview may show the
// caller: all of them but under an errand, whose run is shown what it
// may read by itself, and has then read it.
func (s *Server) previewedToErrand(r *http.Request, c *caller, ids []string) ([]string, error) {
	if c.user.Errand == nil || len(ids) == 0 {
		return ids, nil
	}
	reads, err := s.readOnErrand(r, c, ids)
	if err != nil {
		return nil, err
	}
	shown := make([]document.Node, 0, len(reads))
	for _, id := range slices.Sorted(maps.Keys(reads)) {
		shown = append(shown, document.Node{ID: id})
	}
	shown, err = visible(s, r, c, org.ActionDocumentErrand, shown, func(n document.Node) grn.GRN { return docOf(c.org, n.ID) })
	return idsOfPages(shown), err
}

// errandPreviews answers what the links of a task lead to, as its
// errand's run is shown it: its pages alone, since it reaches no other
// task (decision 18).
func (s *Server) errandPreviews(r *http.Request, c *caller, links []string) ([]apigen.LinkPreview, error) {
	a := asked{previews: make([]apigen.LinkPreview, len(links)), pages: map[string][]int{}}
	for i, link := range links {
		a.previews[i] = apigen.LinkPreview{Link: link, State: apigen.LinkPreviewHidden}
		if strings.HasPrefix(link, "https://") {
			a.previews[i].State = apigen.LinkPreviewUnavailable
			continue
		}
		g, err := grn.Parse(link)
		if err == nil && g.Organization == c.org.Identifier && g.Service == "iam" && g.Ancestors == "" &&
			g.ServiceType == serviceTypeDocument {
			namedID(a.pages, g.Identifier, i)
		}
	}
	if err := s.previewPages(r, c, a); err != nil {
		return nil, err
	}
	return a.previews, nil
}

// taskPageWrite is what a write the caller's run makes on a page asks
// the base in its transaction, and the pages the run has read, of which
// the policy service is asked before.
func (s *Server) taskPageWrite(r *http.Request, c *caller) (*document.TaskErrandWrite, []string, error) {
	kept := keptUnder(c)
	read, err := s.cowork.TaskReads(r.Context(), kept)
	if err != nil {
		return nil, nil, err
	}
	by, err := s.taskActor(r, c)
	if err != nil {
		return nil, nil, err
	}
	word := *by.Under
	return &document.TaskErrandWrite{
		Hold: func(ctx context.Context, tx any) (document.TaskErrandRun, error) {
			run, err := s.tasks.HoldErrandRun(ctx, tx, kept.Org, word)
			if err != nil {
				return document.TaskErrandRun{}, meErrandError(err)
			}
			on := kept
			on.Task, on.Conversation = run.Task, run.Conversation
			on.Linked, on.Readers = linkedPages(run.Links), document.TaskReaders(run.People, on.Bot)
			return document.TaskErrandRun{Reading: on, BotName: run.Bot.Name, BotLook: run.Bot.Look}, nil
		},
		Ask: func(ctx context.Context, pages []document.ErrandPage) error {
			q := document.ErrandQuestion{Kind: document.ErrandAsksReaders, Pages: pages}.Bound()
			asked := task.ErrandQuestion{Kind: task.ErrandAsksReaders, Many: q.Many}
			for _, p := range q.Pages {
				asked.Pages = append(asked.Pages, task.ErrandPage(p))
			}
			e, err := s.tasks.OwnErrand(ctx, word.Owner, word.ID)
			if err == nil {
				err = s.tasks.AskOwner(ctx, e, word, asked)
			}
			// A run that is no longer at work asks nothing.
			if errors.Is(err, task.ErrErrandState) || errors.Is(err, task.ErrErrandOver) {
				return nil
			}
			return meErrandError(err)
		},
	}, read, nil
}
