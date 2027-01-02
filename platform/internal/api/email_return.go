package api

import (
	"context"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam/lib/grn"
)

// RemoveEmailReturn lets the organization write again to an address an
// email came back from.
func (s *Server) RemoveEmailReturn(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	o, err := s.emailAdministrator(r, orgSlug)
	if err == nil && (s.emailOutbound == nil || s.emailOutbound.Standing == nil) {
		err = agentemail.ErrUnconfigured
	}
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.EmailReturnRemoval
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if err := s.emailOutbound.Standing.RemoveReturn(r.Context(), o, body.Address); err != nil {
		writeError(w, err)
		return
	}
	// The line names no address (ADR-0476 decision 21).
	s.recordChange(r, o.String(), "organization", "")
	w.WriteHeader(http.StatusNoContent)
}

// sendingStopped is set where garam stopped the organization from
// sending, and nil where it did not.
func (s *Server) sendingStopped(ctx context.Context, o grn.GRN) (*bool, error) {
	if s.emailOutbound == nil || s.emailOutbound.Standing == nil {
		return nil, nil
	}
	status, err := s.emailOutbound.Standing.Status(ctx, o)
	if err != nil || !status.Stopped {
		return nil, err
	}
	return &status.Stopped, nil
}
