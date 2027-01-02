package api

import (
	"context"
	"log/slog"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// What a task links and is made from is checked as its writer reads it
// now: one they may not read and one that is not there are refused
// alike, with [errTaskReference].

// serviceTasks is the service of a link to a task, which is the base's.
const serviceTasks = "task"

// linkPlace is a locator: a kind of place and its ID, and no words.
var linkPlace = regexp.MustCompile(`^[a-z]+=[A-Za-z0-9_.:-]{1,100}$`)

// taskLink reads one link as a task of the organization of keeps it.
func taskLink(of grn.GRN, text string) (task.Link, error) {
	target, place, placed := strings.Cut(text, "#")
	t, err := grn.Parse(target)
	if err != nil || placed && !linkPlace.MatchString(place) {
		return task.Link{}, rules.ErrLinks
	}
	document := t.Service == "iam" && t.Ancestors == "" && t.ServiceType == serviceTypeDocument
	switch {
	// The copy of a personal page is of no organization.
	case document && t.Organization == grn.RootOwner:
		return task.Link{}, rules.ErrLinks
	case t.Organization != of.Identifier:
		return task.Link{}, errTaskReference
	}
	service := orgservice.Cowork
	switch {
	case document:
	case t.Service == "iam" && t.Ancestors == "" && t.ServiceType == serviceTasks:
		service = serviceTasks
	default:
		return task.Link{}, errTaskReference
	}
	id, err := uuid.Parse(t.Identifier)
	if err != nil {
		return task.Link{}, errTaskReference
	}
	t.Identifier = id.String()
	return task.Link{Service: service, Target: t.String(), Locator: place}, nil
}

// taskLinks reads the links of a task to be made. Their shape and their
// number are refused before anything is asked of them.
func (s *Server) taskLinks(r *http.Request, c *caller, sent []string) ([]task.Link, error) {
	if err := rules.CheckLinks(sent); err != nil {
		return nil, err
	}
	out := make([]task.Link, 0, len(sent))
	for _, text := range sent {
		link, err := taskLink(c.org, text)
		if err != nil {
			return nil, err
		}
		out = append(out, link)
	}
	return out, s.mayLink(r, c, out)
}

// linked is the ID of what a link leads to.
func linked(l task.Link) string { return l.Target[strings.LastIndexByte(l.Target, '/')+1:] }

// mayLink refuses links of which the caller may not read every one.
func (s *Server) mayLink(r *http.Request, c *caller, links []task.Link) error {
	var pages, tasks []string
	for _, l := range links {
		if l.Service == serviceTasks {
			tasks = append(tasks, linked(l))
		} else {
			pages = append(pages, linked(l))
		}
	}
	if len(tasks) > 0 {
		allowed, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, org.ActionTaskRead)
		if err != nil {
			return err
		}
		if !allowed {
			return errTaskReference
		}
		slices.Sort(tasks)
		tasks = slices.Compact(tasks)
		read, err := s.tasks.Those(r.Context(), c.org, c.user.GRN.String(), tasks)
		if err != nil {
			return err
		}
		if len(read) != len(tasks) {
			return errTaskReference
		}
	}
	if len(pages) == 0 {
		return nil
	}
	slices.Sort(pages)
	_, err := s.linkablePages(r, c, slices.Compact(pages))
	return err
}

// linkablePages refuses pages of which the caller may not read every
// one, and answers the service that keeps them.
func (s *Server) linkablePages(r *http.Request, c *caller, ids []string) (orgservice.Service, error) {
	if err := s.requireCowork(r.Context(), c.org); err != nil {
		return nil, err
	}
	// A page is no token's without the scope to read it.
	if requireNamedScope(r, c, org.ActionDocumentRead) != nil {
		return nil, errTaskReference
	}
	cowork := s.reached[orgservice.Cowork]
	if cowork == nil {
		return nil, errorx.New(errorx.KindUnavailable, "the service is not configured")
	}
	within, cancel := context.WithTimeout(r.Context(), previewWait)
	defer cancel()
	held, err := cowork.Previews(within, c.org, ids)
	if err != nil {
		return nil, errorx.Wrap(err, "ask the service of a link", errorx.KindUnavailable)
	}
	there := slices.Collect(maps.Keys(held))
	may, err := visible(s, r, c, org.ActionDocumentRead, there, func(id string) grn.GRN { return docOf(c.org, id) })
	if err != nil {
		return nil, err
	}
	if len(may) != len(ids) {
		return nil, errTaskReference
	}
	return cowork, nil
}

// taskOrigin reads what a task is made from, as it is kept. It is named
// and never quoted, and nothing of it is read into the task.
func (s *Server) taskOrigin(r *http.Request, c *caller, text string) (string, error) {
	if text == "" {
		return "", nil
	}
	o, err := rules.ParseOrigin(text)
	if err != nil {
		return "", err
	}
	held := true
	if o.Page == "" {
		held, err = s.tasks.HoldsOrigin(r.Context(), c.org, c.user.GRN.String(), o)
	} else {
		page, invalid := uuid.Parse(o.Page)
		if invalid != nil {
			return "", errTaskReference
		}
		o.Page = page.String()
		var cowork orgservice.Service
		cowork, err = s.linkablePages(r, c, []string{o.Page})
		if err == nil && o.ID != "" {
			held, err = cowork.Holds(r.Context(), c.org, o)
		}
	}
	if err != nil {
		return "", err
	}
	if !held {
		return "", errTaskReference
	}
	return o.String(), nil
}

// unshared is the pages t links that one of whom, its assignee and
// helpers, may not read and the caller may (garam ADR-0475 decision 14,
// ADR-0521). helpers are t's as the answer names them. The task is
// written by now, so what cannot be asked is left unsaid.
func (s *Server) unshared(r *http.Request, c *caller, t task.State, whom []string,
	helpers *[]apigen.TaskPerson,
) []apigen.TaskUnshared {
	if len(whom) == 0 || requireNamedScope(r, c, org.ActionDocumentRead) != nil {
		return nil
	}
	links := map[string][]task.Link{}
	for _, l := range t.Links {
		if l.Service == orgservice.Cowork {
			links[linked(l)] = append(links[linked(l)], l)
		}
	}
	if len(links) == 0 {
		return nil
	}
	said := []apigen.TaskUnshared{}
	for _, who := range whom {
		one, err := grn.Parse(who)
		if err != nil || one == c.user.GRN {
			continue
		}
		out, err := s.unsharedWith(r, c, one, slices.Sorted(maps.Keys(links)))
		if err != nil {
			slog.WarnContext(r.Context(), "what a task's assignee or helper cannot read is not said",
				slog.String("error", err.Error()))
			return nil
		}
		var helper *apigen.TaskPerson
		if i := slices.Index(t.Head.Helpers, who); i >= 0 && helpers != nil {
			helper = &(*helpers)[i]
		}
		for _, l := range t.Links {
			if may, named := out[linked(l)]; named && l.Service == orgservice.Cowork {
				said = append(said, apigen.TaskUnshared{Link: l.String(), MayShare: may, Helper: helper})
			}
		}
	}
	return said
}

// unsharedWith is, by page, whether the caller may share the pages of
// ids that they read and one does not.
func (s *Server) unsharedWith(r *http.Request, c *caller, assignee grn.GRN, ids []string) (map[string]bool, error) {
	if off, err := s.coworkOff(r.Context(), c.org); err != nil || off {
		return nil, err
	}
	page := func(id string) grn.GRN { return docOf(c.org, id) }
	read, err := visible(s, r, c, org.ActionDocumentRead, ids, page)
	if err != nil {
		return nil, err
	}
	var kept []string
	for _, id := range read {
		reads, err := s.reads(r.Context(), assignee, page(id))
		if err != nil {
			return nil, err
		}
		if !reads {
			kept = append(kept, id)
		}
	}
	shares, err := visible(s, r, c, org.ActionDocumentManage, kept, page)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(kept))
	for _, id := range kept {
		out[id] = slices.Contains(shares, id)
	}
	return out, nil
}
