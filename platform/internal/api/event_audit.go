package api

import (
	"context"
	"net/http"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	apigen "github.com/garamsh/garam/platform/api"
	"github.com/garamsh/garam/platform/internal/audit"
	"github.com/garamsh/garam/platform/internal/listfilter"
	"github.com/garamsh/garam/platform/internal/org"
)

// EventAudit reads the send and change events an organization's audit
// holds (ADR-0201). internal/audit/postgres's EventStore implements
// it.
type EventAudit interface {
	ListSends(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]audit.RecordedSend, error)
	ListChanges(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]audit.RecordedChange, error)
}

// WithEventAudit has the server answer listSendEvents and
// listChangeEvents from a, and answers the server. A server without
// one answers those reads unavailable.
func (s *Server) WithEventAudit(a EventAudit) *Server {
	s.eventAudit = a
	return s
}

// auditReader authorizes a read of the organization's events on
// `iam:audit.read`, which the policy service decides current, and
// answers the page the caller asked for (ADR-0201).
func (s *Server) auditReader(w http.ResponseWriter, r *http.Request, orgSlug string, limit, offset *int) (grn.GRN, listfilter.Filter, bool) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return grn.GRN{}, listfilter.Filter{}, false
	}
	orgG := orgGRN(orgSlug)
	if err := s.authorize(r, orgG, u, org.ActionAuditRead); err != nil {
		writeError(w, err)
		return grn.GRN{}, listfilter.Filter{}, false
	}
	f, err := listfilter.Parse(limit, offset)
	if err != nil {
		writeError(w, err)
		return grn.GRN{}, listfilter.Filter{}, false
	}
	if s.eventAudit == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "events are not read by this server"))
		return grn.GRN{}, listfilter.Filter{}, false
	}
	return orgG, f, true
}

// ListSendEvents answers the send events naming the organization,
// newest first.
func (s *Server) ListSendEvents(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListSendEventsParams) {
	orgG, f, ok := s.auditReader(w, r, orgSlug, params.Limit, params.Offset)
	if !ok {
		return
	}
	events, err := s.eventAudit.ListSends(r.Context(), orgG, f)
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]apigen.SendEvent, 0, len(events))
	for _, e := range events {
		out = append(out, sendEventToAPI(e))
	}
	writeJSON(w, http.StatusOK, out)
}

// ListChangeEvents answers the organization's change events, newest
// first.
func (s *Server) ListChangeEvents(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListChangeEventsParams) {
	orgG, f, ok := s.auditReader(w, r, orgSlug, params.Limit, params.Offset)
	if !ok {
		return
	}
	events, err := s.eventAudit.ListChanges(r.Context(), orgG, f)
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]apigen.ChangeEvent, 0, len(events))
	for _, e := range events {
		out = append(out, changeEventToAPI(e))
	}
	writeJSON(w, http.StatusOK, out)
}

func sendEventToAPI(e audit.RecordedSend) apigen.SendEvent {
	out := apigen.SendEvent{
		SenderGrn:    e.Sender().String(),
		RecipientGrn: e.Recipient().String(),
		Decision:     apigen.SendEventDecision(e.Decision()),
		RecordedAt:   e.RecordedAt.UTC(),
	}
	if id, stored, ok := e.Message(); ok {
		stored = stored.UTC()
		out.MessageId = &id
		out.MessageCreatedAt = &stored
	}
	return out
}

func changeEventToAPI(e audit.RecordedChange) apigen.ChangeEvent {
	out := apigen.ChangeEvent{
		SubjectGrn: e.Subject.String(),
		Change:     apigen.ChangeEventChange(e.Change),
		RecordedAt: e.RecordedAt.UTC(),
	}
	if e.RoleBefore != "" {
		out.RoleBefore = &e.RoleBefore
	}
	if e.RoleAfter != "" {
		out.RoleAfter = &e.RoleAfter
	}
	return out
}
