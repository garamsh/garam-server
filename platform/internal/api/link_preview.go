package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The bounds of a read of previews, as the contract says them.
const (
	previewsAtOnce    = 100
	previewLinkRunes  = 512
	previewTitleRunes = 200
	// A service slower than this costs its links their previews and
	// not the screen its rows (garam ADR-0475 decision 14).
	previewWait = 2 * time.Second
)

// asked is the links of one read of previews, with the answer to each
// as far as it is known. One starts hidden, which what may not be read
// and what is not there both stay.
type asked struct {
	previews []apigen.LinkPreview
	// pages, tasks and copies are the places among previews that name
	// each ID.
	pages, tasks, copies map[string][]int
}

// askedLinks reads the links of a request.
func askedLinks(r *http.Request) (asked, []grn.GRN, error) {
	var body apigen.LinkPreviewRequest
	if err := decodeJSON(r, &body); err != nil {
		return asked{}, nil, err
	}
	if len(body.Links) == 0 || len(body.Links) > previewsAtOnce {
		return asked{}, nil, errorx.New(errorx.KindInvalidArgument, "links names 1 to 100 links")
	}
	a := asked{
		previews: make([]apigen.LinkPreview, len(body.Links)),
		pages:    map[string][]int{}, tasks: map[string][]int{}, copies: map[string][]int{},
	}
	targets := make([]grn.GRN, len(body.Links))
	for i, link := range body.Links {
		a.previews[i] = apigen.LinkPreview{Link: link, State: apigen.LinkPreviewHidden}
		if utf8.RuneCountInString(link) > previewLinkRunes {
			return asked{}, nil, errorx.New(errorx.KindInvalidArgument, "a link is at most 512 characters")
		}
		// garam fetches nothing outside itself.
		if strings.HasPrefix(link, "https://") {
			a.previews[i].State = apigen.LinkPreviewUnavailable
			continue
		}
		target, err := grn.Parse(link)
		if err != nil {
			return asked{}, nil, errorx.New(errorx.KindInvalidArgument, "a link is a GRN or an https address")
		}
		targets[i] = target
	}
	return a, targets, nil
}

// namedID keeps that the link at i names the ID identifier among of. What
// is no ID names nothing, and stays hidden.
func namedID(of map[string][]int, identifier string, i int) {
	if id, err := uuid.Parse(identifier); err == nil {
		of[id.String()] = append(of[id.String()], i)
	}
}

func (a asked) state(at []int, state apigen.LinkPreviewState) {
	for _, i := range at {
		a.previews[i].State = state
	}
}

func (a asked) read(at []int, title, kind string, changedAt time.Time) {
	if r := []rune(title); len(r) > previewTitleRunes {
		title = string(r[:previewTitleRunes])
	}
	for _, i := range at {
		p := &a.previews[i]
		p.State, p.Title, p.Kind, p.ChangedAt = apigen.LinkPreviewRead, &title, &kind, &changedAt
	}
}

// give answers the links at with what they lead to, and leaves those of
// a marked one hidden and counted for a run that is given nothing marked.
func (s *Server) give(r *http.Request, a asked, at []int, marked bool,
	title, kind string, changedAt time.Time,
) error {
	may, err := s.nameable(r, marked)
	if err != nil {
		return err
	}
	if !may {
		forRun(r).leaveOut(len(at))
		return nil
	}
	a.read(at, title, kind, changedAt)
	return nil
}

// fromService asks the service of name for previews, and marks the
// links unavailable where it has none to give in time.
func (s *Server) fromService(ctx context.Context, a asked, of map[string][]int, name string,
	ask func(context.Context, orgservice.Service, []string) (map[string]orgservice.Preview, error),
) map[string]orgservice.Preview {
	ids := make([]string, 0, len(of))
	for id := range of {
		ids = append(ids, id)
	}
	var held map[string]orgservice.Preview
	err := errorx.New(errorx.KindUnavailable, "the service is not configured")
	if service := s.reached[name]; service != nil {
		within, cancel := context.WithTimeout(ctx, previewWait)
		defer cancel()
		var failed error
		if held, failed = ask(within, service, ids); failed == nil {
			return held
		}
		err = errorx.Wrap(failed, "read previews", errorx.KindUnavailable)
	}
	slog.WarnContext(ctx, "previews are not read", slog.String("service", name), slog.String("error", err.Error()))
	for _, at := range of {
		a.state(at, apigen.LinkPreviewUnavailable)
	}
	return nil
}

// PreviewLinks implements apigen.ServerInterface.
func (s *Server) PreviewLinks(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	out, err := s.previewLinks(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) previewLinks(r *http.Request, orgSlug apigen.Org) (apigen.LinkPreviewList, error) {
	var none apigen.LinkPreviewList
	c, err := s.taskParty(r, orgSlug)
	if err != nil {
		return none, err
	}
	// A token is held to the scope of a task's reads. A person, and a
	// bot with its own credential, is asked of what each link leads to
	// alone.
	if err := requireNamedScope(r, c, org.ActionTaskRead); err != nil {
		return none, err
	}
	if s.tasks == nil {
		return none, errorx.New(errorx.KindUnavailable, "tasks are not configured")
	}
	if err := s.tasks.Open(r.Context(), c.org); err != nil {
		return none, err
	}
	a, targets, err := askedLinks(r)
	if err != nil {
		return none, err
	}
	for i, t := range targets {
		switch {
		// A link of https, which has its answer, and one of another
		// organization, which stays hidden.
		case t.Organization != c.org.Identifier:
		case t.Service == "iam" && t.Ancestors == "" && t.ServiceType == serviceTypeDocument:
			namedID(a.pages, t.Identifier, i)
		case t.Service == "iam" && t.Ancestors == "" && t.ServiceType == "task":
			namedID(a.tasks, t.Identifier, i)
		default:
			a.previews[i].State = apigen.LinkPreviewUnavailable
		}
	}
	if err := s.previewPages(r, c, a); err != nil {
		return none, err
	}
	if err := s.previewTasks(r, c, a); err != nil {
		return none, err
	}
	// Whatever else is answered is what was sent and garam's own.
	saysOwn(r)
	return apigen.LinkPreviewList{Previews: a.previews}, nil
}

// requireNamedScope is [requireScope] of who presents a token. A bot's
// own credential names no scope to hold an action to.
func requireNamedScope(r *http.Request, c *caller, action string) error {
	if !delegatedPresented(r) && botCredentialPresented(r) {
		return nil
	}
	return requireScope(c.user, action)
}

// previewPages answers the links to pages: each is what the policy
// service lets the caller read, as it is now.
func (s *Server) previewPages(r *http.Request, c *caller, a asked) error {
	if len(a.pages) == 0 {
		return nil
	}
	off, err := s.coworkOff(r.Context(), c.org)
	if err != nil {
		return err
	}
	if off {
		for _, at := range a.pages {
			a.state(at, apigen.LinkPreviewOff)
		}
		return nil
	}
	// A page's words are no token's without the scope to read them.
	if requireNamedScope(r, c, org.ActionDocumentRead) != nil {
		return nil
	}
	held := s.fromService(r.Context(), a, a.pages, orgservice.Cowork,
		func(ctx context.Context, cowork orgservice.Service, ids []string) (map[string]orgservice.Preview, error) {
			return cowork.Previews(ctx, c.org, ids)
		})
	found := make([]string, 0, len(held))
	for id := range held {
		found = append(found, id)
	}
	may, err := visible(s, r, c, org.ActionDocumentRead, found, func(id string) grn.GRN {
		return docOf(c.org, id)
	})
	if err != nil {
		return err
	}
	if may, err = s.previewedToErrand(r, c, may); err != nil {
		return err
	}
	for _, id := range may {
		p := held[id]
		if p.Unreadable {
			a.state(a.pages[id], apigen.LinkPreviewUnavailable)
			continue
		}
		if err := s.give(r, a, a.pages[id], p.Outside, p.Title, p.Kind, p.ChangedAt); err != nil {
			return err
		}
	}
	return nil
}

// previewTasks answers the links to tasks: each is one the caller is in
// and may read.
func (s *Server) previewTasks(r *http.Request, c *caller, a asked) error {
	if len(a.tasks) == 0 {
		return nil
	}
	allowed, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, org.ActionTaskRead)
	if err != nil || !allowed {
		return err
	}
	ids := make([]string, 0, len(a.tasks))
	for id := range a.tasks {
		ids = append(ids, id)
	}
	read, err := s.tasks.Those(r.Context(), c.org, c.user.GRN.String(), ids)
	if err != nil {
		return err
	}
	for _, t := range read {
		if t.Unreadable {
			a.state(a.tasks[t.ID], apigen.LinkPreviewUnavailable)
			continue
		}
		if err := s.give(r, a, a.tasks[t.ID], t.Outside, t.Head.Title, "task", t.MovedAt); err != nil {
			return err
		}
	}
	return nil
}

// PreviewMyLinks implements apigen.ServerInterface. Its links are of no
// organization: the copies of personal pages.
func (s *Server) PreviewMyLinks(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a, targets, err := askedLinks(r)
	if err != nil {
		writeError(w, err)
		return
	}
	for i, t := range targets {
		if t.Organization == grn.RootOwner && t.Service == "iam" && t.Ancestors == "" && t.ServiceType == serviceTypeDocument {
			namedID(a.copies, t.Identifier, i)
		}
	}
	if len(a.copies) > 0 {
		held := s.fromService(r.Context(), a, a.copies, orgservice.Cowork,
			func(ctx context.Context, cowork orgservice.Service, ids []string) (map[string]orgservice.Preview, error) {
				return cowork.CopyPreviews(ctx, u.GRN.String(), ids)
			})
		for id, p := range held {
			if p.Unreadable {
				a.state(a.copies[id], apigen.LinkPreviewUnavailable)
				continue
			}
			a.read(a.copies[id], p.Title, p.Kind, p.ChangedAt)
		}
	}
	writeJSON(w, http.StatusOK, apigen.LinkPreviewList{Previews: a.previews})
}
