package api

import (
	"net/http"
	"strconv"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
)

// Why an undoing is refused (ADR-0473 decision 10).
const (
	ReasonUndoNone    = "undo_none"
	ReasonUndoChanged = "undo_changed"
)

var (
	errUndoByPerson = errorx.New(errorx.KindPermissionDenied, "only a person undoes a change")
	errUndoNone     = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonUndoNone},
		"this line is not undone")
	errUndoChanged = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonUndoChanged},
		"it was changed since")
	errNoSuchLine = errorx.New(errorx.KindNotFound, "the access log has no such line")
)

// What a line's ID opens with says which source the line is of.
const (
	lineOfChange  = 'c'
	lineOfRecord  = 'p'
	lineOfCall    = 'k'
	lineOfOpening = 'o'
	lineOfStaff   = 's'
)

// UndoOrgChange does the reverse of one line of the access log, with all
// that the reverse asks of the caller (ADR-0473 decision 10).
func (s *Server) UndoOrgChange(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, line string) {
	u, err := s.byHand(r, errUndoByPerson)
	if err != nil {
		writeError(w, err)
		return
	}
	o := orgGRN(orgSlug)
	c, err := s.authorizedCaller(r, o, o, u, org.ActionAuditRead)
	if err != nil {
		writeError(w, err)
		return
	}
	if line == "" {
		writeError(w, errNoSuchLine)
		return
	}
	switch line[0] {
	case lineOfRecord:
		s.undoRule(w, r, c, line[1:])
	case lineOfChange:
		s.undoChange(w, r, orgSlug, c, line[1:])
	case lineOfCall, lineOfOpening, lineOfStaff:
		writeError(w, errUndoNone)
	default:
		writeError(w, errNoSuchLine)
	}
}

// undoRule relays a rule's line to the policy service, which holds it
// and asks what its reverse asks.
func (s *Server) undoRule(w http.ResponseWriter, r *http.Request, c *caller, id string) {
	record, err := strconv.ParseInt(id, 10, 64)
	if err != nil || record <= 0 {
		writeError(w, errNoSuchLine)
		return
	}
	if s.policyRelay == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "policy service is not configured"))
		return
	}
	done, err := s.policyRelay.Undo(r.Context(), policyrelay.Write{Writer: c.user.GRN, Org: c.org}, record)
	if err != nil {
		writeError(w, err)
		return
	}
	switch done.Result {
	case policyrelay.UndoDone:
		w.WriteHeader(http.StatusNoContent)
	case policyrelay.UndoNever:
		s.writeUndoRefused(w, r, c, errUndoNone, done)
	case policyrelay.UndoChanged:
		s.writeUndoRefused(w, r, c, errUndoChanged, done)
	default:
		writeError(w, errorx.New(errorx.KindInternal, "the undoing came to nothing known"))
	}
}

// writeUndoRefused refuses with who stands in the way and when, where a
// write is recorded, of a name the caller may read.
func (s *Server) writeUndoRefused(
	w http.ResponseWriter, r *http.Request, c *caller, refusal error, done policyrelay.Undone,
) {
	who := parsed(done.Actor)
	if who.IsZero() {
		who = parsed(done.By)
	}
	if who.IsZero() || done.At.IsZero() {
		writeError(w, refusal)
		return
	}
	names := newAccessNames(s, r, c)
	if err := names.read(accessRefs{who: who}.all()); err != nil {
		writeError(w, err)
		return
	}
	body := problemOf(w, refusal)
	by, at := nameOf(names, who, ""), done.At.UTC()
	body.ChangedBy, body.ChangedAt = &by, &at
	writeProblem(w, body.Status, body)
}
