package api

import (
	"net/http"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	apigen "github.com/garamsh/garam/platform/api"
	"github.com/garamsh/garam/platform/internal/org"
	"github.com/garamsh/garam/platform/internal/orgevent"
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

// pageOf reads the before, its entry's id and the limit of a newest-first
// read: the page's cursor is the (time, id) of the oldest entry held.
func pageOf(before *time.Time, beforeID *string, limit *int) (time.Time, string, int, error) {
	at := time.Now().UTC().Add(time.Minute)
	if before != nil {
		at = *before
	}
	id := ""
	if beforeID != nil {
		id = *beforeID
	}
	max := orgevent.PageSize
	if limit != nil {
		if *limit < 1 || *limit > max {
			return at, id, 0, orgevent.ErrPage
		}
		max = *limit
	}
	return at, id, max, nil
}

// ListOrgEvents answers what happened in the organization beyond its
// audit records, to an administrator.
func (s *Server) ListOrgEvents(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListOrgEventsParams) {
	c, err := s.orgEventCall(r, orgSlug, org.ActionOrgEventRead)
	if err != nil {
		writeError(w, err)
		return
	}
	before, beforeID, max, err := pageOf(params.Before, params.BeforeId, params.Limit)
	if err != nil {
		writeError(w, err)
		return
	}
	events, err := s.orgEvents.Events(r.Context(), c.org, before, beforeID, max)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.OrgEventList{Events: make([]apigen.OrgEvent, 0, len(events))}
	for _, e := range events {
		out.Events = append(out.Events, apigen.OrgEvent{
			Id: e.ID, Kind: apigen.OrgEventKind(e.Kind), Who: e.Who.String(), WhoName: e.WhoName, Detail: e.Detail, At: e.At,
		})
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
// caller.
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
	before, beforeID, max, err := pageOf(params.Before, params.BeforeId, params.Limit)
	if err != nil {
		writeError(w, err)
		return
	}
	mail, err := s.orgEvents.MailOf(r.Context(), u.GRN, before, beforeID, max)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.OrgMailList{Mail: make([]apigen.OrgMail, 0, len(mail))}
	for _, m := range mail {
		out.Mail = append(out.Mail, apigen.OrgMail{
			Id: m.ID, Org: m.Org.String(), OrgName: m.OrgName, Sender: m.Sender.String(), SenderName: m.SenderName,
			Subject: m.Subject, Body: m.Body, SentAt: m.SentAt,
		})
	}
	writeJSON(w, http.StatusOK, out)
}
