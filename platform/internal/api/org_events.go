package api

import (
	"cmp"
	"context"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgevent"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithOrgEvents gives the server the store of the organizations' events
// and mail (ADR-0282). A server without it answers those routes
// unavailable.
func (s *Server) WithOrgEvents(store orgevent.Store) *Server {
	s.orgEvents = store
	return s
}

// orgEventCall is what an events or mail route reads before it acts: the
// signed-in member of the organization, who holds action in it. The
// organization's server decides, and a member without it is refused.
func (s *Server) orgEventCall(r *http.Request, orgSlug apigen.Org, action string) (*caller, error) {
	if s.orgEvents == nil {
		return nil, errorx.New(errorx.KindUnavailable, "organization events are not configured")
	}
	u, err := s.currentUser(r)
	if err != nil {
		return nil, err
	}
	c, err := s.callerIn(r, orgGRN(orgSlug), u)
	if err != nil {
		return nil, err
	}
	if err := s.authorize(r, c.org, c.user, action); err != nil {
		return nil, err
	}
	return c, nil
}

// ListOrgEvents answers what happened in the organization beyond its
// audit records, to an administrator.
func (s *Server) ListOrgEvents(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListOrgEventsParams) {
	c, err := s.orgEventCall(r, orgSlug, org.ActionOrgEventRead)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, orgevent.PageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	events, err := s.orgEvents.Events(r.Context(), c.org, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	events, next := listfilter.Cut(events, p, func(e orgevent.Event) listfilter.Cursor { return listfilter.At(e.At, e.ID) })
	out := apigen.OrgEventList{Events: make([]apigen.OrgEvent, 0, len(events)), NextPageToken: next}
	for _, e := range events {
		event := apigen.OrgEvent{
			Id: e.ID, Kind: apigen.OrgEventKind(e.Kind), Who: e.Who.String(), WhoName: e.WhoName, Detail: e.Detail, At: e.At,
		}
		if e.BotsLeft > 0 {
			event.BotsLeft = &e.BotsLeft
		}
		out.Events = append(out.Events, event)
	}
	writeJSON(w, http.StatusOK, out)
}

// SendOrgMail keeps one mail for every member of the organization, for
// an administrator.
func (s *Server) SendOrgMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.orgEventCall(r, orgSlug, org.ActionOrgMailSend)
	if err != nil {
		writeError(w, err)
		return
	}
	var req apigen.OrgMailBody
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	subject, body, err := orgevent.Draft(req.Subject, req.Body)
	if err != nil {
		writeError(w, err)
		return
	}
	m, err := s.orgEvents.SendMail(r.Context(), c.org, c.user.GRN, subject, body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, apigen.OrgMailSent{Id: m.ID, Subject: m.Subject, SentAt: m.SentAt, Recipients: m.Recipients})
}

// ListMyOrgMail answers the mail sent to every member that reached the
// caller. What Cowork tells them is ListMyCoworkNotices's.
func (s *Server) ListMyOrgMail(w http.ResponseWriter, r *http.Request, params apigen.ListMyOrgMailParams) {
	if s.orgEvents == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "organization events are not configured"))
		return
	}
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, nil, orgevent.PageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.everyMail(r, u.GRN, params.OnlyOrg, p.Size, params.PageToken)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// everyMail answers a page of the mail that reached who, each
// organization's read by itself. That of one they are not an active
// member of is answered where none is named.
func (s *Server) everyMail(r *http.Request, who grn.GRN, only *string, size int, token *string) (apigen.OrgMailList, error) {
	var out apigen.OrgMailList
	at, err := placesOf(token)
	if err != nil {
		return out, err
	}
	for _, c := range at.held {
		if _, err := c.Time(); err != nil {
			return out, err
		}
	}
	r, cancel, orgs, err := s.listOf(r, who, only, at)
	if err != nil {
		return out, err
	}
	defer cancel()
	part := func(ctx context.Context, of string, from orgevent.From) ([]orgevent.Mail, error) {
		return s.orgEvents.MailOf(ctx, who, from, listfilter.Filter{Limit: size + 1, After: at.after(of)})
	}
	var left func(*http.Request) ([]orgevent.Mail, error)
	if only == nil {
		from := orgevent.From{}
		for _, o := range orgs {
			from.Except = append(from.Except, o.grn)
		}
		left = func(r *http.Request) ([]orgevent.Mail, error) { return part(r.Context(), noOrg, from) }
	}
	read, err := eachOrg(s, r, orgs, only != nil, func(r *http.Request, o ownOrg) ([]orgevent.Mail, error) {
		return part(r.Context(), o.grn.String(), orgevent.From{Org: o.grn})
	}, left)
	if err != nil {
		return out, err
	}
	out.Orgs, out.OutsideOrgs = read.orgs, read.outside
	mail, next := mergeParts(read.values, size, at, func(a, b orgevent.Mail) int {
		return cmp.Or(b.SentAt.Compare(a.SentAt), cmp.Compare(b.ID, a.ID))
	}, func(m orgevent.Mail) listfilter.Cursor { return listfilter.At(m.SentAt, m.ID) })
	out.NextPageToken = next
	out.Mail = make([]apigen.OrgMail, 0, len(mail))
	for _, m := range mail {
		out.Mail = append(out.Mail, apigen.OrgMail{
			Id: m.ID, Org: m.Org.String(), OrgName: m.OrgName, Sender: m.Sender.String(), SenderName: m.SenderName,
			Subject: m.Subject, Body: m.Body, SentAt: m.SentAt,
		})
	}
	return out, nil
}
