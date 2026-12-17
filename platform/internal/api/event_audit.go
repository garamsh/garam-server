package api

import (
	"context"
	"net/http"
	"strconv"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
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
func (s *Server) auditReader(w http.ResponseWriter, r *http.Request, orgSlug string, size *int32, token *string) (grn.GRN, listfilter.Page, bool) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return grn.GRN{}, listfilter.Page{}, false
	}
	orgG := orgGRN(orgSlug)
	if err := s.authorize(r, orgG, u, org.ActionAuditRead); err != nil {
		writeError(w, err)
		return grn.GRN{}, listfilter.Page{}, false
	}
	p, err := listfilter.ParsePage(size, token, listfilter.MaxPageSize)
	if err != nil {
		writeError(w, err)
		return grn.GRN{}, listfilter.Page{}, false
	}
	if s.eventAudit == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "events are not read by this server"))
		return grn.GRN{}, listfilter.Page{}, false
	}
	return orgG, p, true
}

// ListSendEvents answers the send events naming the organization,
// newest first.
func (s *Server) ListSendEvents(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListSendEventsParams) {
	orgG, p, ok := s.auditReader(w, r, orgSlug, params.PageSize, params.PageToken)
	if !ok {
		return
	}
	events, err := s.eventAudit.ListSends(r.Context(), orgG, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	events, next := listfilter.Cut(events, p, func(e audit.RecordedSend) listfilter.Cursor {
		return listfilter.At(e.RecordedAt, strconv.FormatInt(e.ID, 10))
	})
	out := apigen.SendEventPage{Events: make([]apigen.SendEvent, 0, len(events)), NextPageToken: next}
	for _, e := range events {
		out.Events = append(out.Events, sendEventToAPI(e))
	}
	writeJSON(w, http.StatusOK, out)
}

// ListChangeEvents answers the organization's change events, newest
// first.
func (s *Server) ListChangeEvents(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListChangeEventsParams) {
	orgG, p, ok := s.auditReader(w, r, orgSlug, params.PageSize, params.PageToken)
	if !ok {
		return
	}
	events, err := s.eventAudit.ListChanges(r.Context(), orgG, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	events, next := listfilter.Cut(events, p, func(e audit.RecordedChange) listfilter.Cursor {
		return listfilter.At(e.RecordedAt, strconv.FormatInt(e.ID, 10))
	})
	out := apigen.ChangeEventPage{Events: make([]apigen.ChangeEvent, 0, len(events)), NextPageToken: next}
	for _, e := range events {
		out.Events = append(out.Events, changeEventToAPI(e))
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
