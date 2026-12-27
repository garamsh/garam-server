package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
)

// RenameIamPolicy relays a policy's new name.
func (s *Server) RenameIamPolicy(
	w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.IamPolicyId,
) {
	pw, ok := s.relayedByHand(w, r, orgSlug, id)
	if !ok {
		return
	}
	var req apigen.IamPolicyRename
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	name, err := policyrelay.CleanName(req.Name)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.policyRelay.Rename(r.Context(), pw, name); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DeactivateIamPolicy relays a deactivation.
func (s *Server) DeactivateIamPolicy(
	w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.IamPolicyId,
) {
	pw, ok := s.relayedByHand(w, r, orgSlug, id)
	if !ok {
		return
	}
	if err := s.policyRelay.Deactivate(r.Context(), pw); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
