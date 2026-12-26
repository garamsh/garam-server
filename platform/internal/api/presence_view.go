package api

import (
	"log/slog"
	"net/http"
	"slices"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// maxWorkTitle is the most characters of a page's title an entry says.
const maxWorkTitle = 100

// presenceSight is what one caller may be told of an organization's
// statuses (ADR-0395 decision 5), asked once of each participant and
// page. A stream drops it and begins another to ask again.
type presenceSight struct {
	s *Server
	c *caller
	// persons is whether the caller may read who the members are, nil
	// until a person was seen.
	persons *bool
	bots    map[string]bool
	// pages holds each page in hand that was asked about, nil where
	// the caller is told of none.
	pages map[string]*apigen.PresenceWork
}

func (s *Server) sightOf(c *caller) *presenceSight {
	return &presenceSight{s: s, c: c, bots: map[string]bool{}, pages: map[string]*apigen.PresenceWork{}}
}

// view answers the entries the caller is told of. Without working, a
// bot at work is told as online and of no page, since a client of
// before refuses a word it does not know (decision 4).
func (v *presenceSight) view(r *http.Request, entries []presence.Entry, working bool) ([]apigen.PresenceEntry, error) {
	if err := v.askWho(r, entries); err != nil {
		return nil, err
	}
	seen := make([]presence.Entry, 0, len(entries))
	for _, e := range entries {
		g, err := grn.Parse(e.Who)
		if err != nil {
			continue
		}
		if g.ServiceType == user.ServiceType && *v.persons || g.ServiceType != user.ServiceType && v.bots[e.Who] {
			seen = append(seen, e)
		}
	}
	if working {
		if err := v.askPages(r, seen); err != nil {
			return nil, err
		}
	}
	out := make([]apigen.PresenceEntry, 0, len(seen))
	for _, e := range seen {
		entry := apigen.PresenceEntry{Who: e.Who, Status: apigen.PresenceState(e.Status), SeenAt: e.SeenAt}
		if !e.Since.IsZero() {
			since := e.Since
			entry.Since = &since
		}
		if e.Status == presence.AtWork {
			if working {
				entry.Work = v.pages[e.Page]
			} else {
				entry.Status = apigen.PresenceState(presence.Online)
			}
		}
		out = append(out, entry)
	}
	return out, nil
}

// askWho asks of the participants not asked about yet.
func (v *presenceSight) askWho(r *http.Request, entries []presence.Entry) error {
	// What is left out of a list is no refused attempt, and a stream asks
	// again every minute, so none of it is recorded (ADR-0303).
	r = r.WithContext(policydecision.AsProbe(r.Context()))
	var bots []grn.GRN
	persons := false
	for _, e := range entries {
		g, err := grn.Parse(e.Who)
		if err != nil {
			continue
		}
		if g.ServiceType == user.ServiceType {
			persons = persons || v.persons == nil
		} else if _, asked := v.bots[e.Who]; !asked {
			bots = append(bots, g)
		}
	}
	// Whether the members may be read and which bots may are asked at
	// once, since neither answer rests on the other.
	var allowed []grn.GRN
	err := sideBySide(r,
		func(r *http.Request) error {
			if !persons {
				return nil
			}
			ok, err := v.s.allows(r, v.c, v.c.org, org.ActionOrgMemberList)
			if err != nil {
				return err
			}
			v.persons = &ok
			return nil
		},
		func(r *http.Request) (err error) {
			allowed, err = visible(v.s, r, v.c, org.ActionBotRead, bots, func(g grn.GRN) grn.GRN { return g })
			return err
		},
	)
	if err != nil {
		return err
	}
	for _, g := range bots {
		v.bots[g.String()] = slices.Contains(allowed, g)
	}
	return nil
}

// askPages reads the pages in hand not asked about yet: the title of
// each the caller may read, and nothing of one in the trash or in the
// bots' memory. A title that cannot be read costs its entry the page and
// no more, since the statuses do not rest on it.
func (v *presenceSight) askPages(r *http.Request, entries []presence.Entry) error {
	var pages []string
	for _, e := range entries {
		if _, asked := v.pages[e.Page]; e.Page != "" && !asked && !slices.Contains(pages, e.Page) {
			pages = append(pages, e.Page)
		}
	}
	if len(pages) == 0 || v.s.cowork == nil {
		return nil
	}
	allowed, err := visible(v.s, r, v.c, org.ActionDocumentRead, pages, func(id string) grn.GRN { return docOf(v.c.org, id) })
	if err != nil {
		return err
	}
	titles, err := v.s.titles.of(r.Context(), v.s.cowork, v.c.org, allowed)
	if err != nil {
		slog.WarnContext(r.Context(), "the pages in hand are told without their titles",
			slog.String("org", v.c.org.String()), slog.String("error", err.Error()))
		return nil
	}
	for _, id := range pages {
		v.pages[id] = nil
		if title, ok := titles[id]; ok {
			runes := []rune(title)
			v.pages[id] = &apigen.PresenceWork{Page: id, Title: string(runes[:min(len(runes), maxWorkTitle)])}
		}
	}
	return nil
}
