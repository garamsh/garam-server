package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/modelkey"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
)

// WithModelKeys gives the server the service that seals an
// organization's model keys for the clusters garam runs (ADR-0247
// decision 4, ADR-0307). A server without it answers the routes
// unavailable and checks no Bot against a key.
func (s *Server) WithModelKeys(keys *modelkey.Service) *Server {
	s.modelKeys = keys
	return s
}

// modelKeyCall authorizes the caller for action on the organization,
// once model keys are configured.
func (s *Server) modelKeyCall(r *http.Request, orgSlug apigen.Org, action string) error {
	if s.modelKeys == nil {
		return errorx.New(errorx.KindUnavailable, "model keys are not configured")
	}
	u, err := s.currentUser(r)
	if err != nil {
		return err
	}
	return s.authorize(r, orgGRN(orgSlug), u, action)
}

// ListModelKeys answers the organization's model keys, never a value.
func (s *Server) ListModelKeys(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	if err := s.modelKeyCall(r, orgSlug, org.ActionOrgRead); err != nil {
		writeError(w, err)
		return
	}
	keys, err := s.modelKeys.List(r.Context(), orgGRN(orgSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.ModelKeyList{Keys: make([]apigen.ModelKey, 0, len(keys))}
	for _, k := range keys {
		out.Keys = append(out.Keys, modelKeyToAPI(k))
	}
	writeJSON(w, http.StatusOK, out)
}

// PutModelKey seals the body's key for its cluster and keeps it
// sealed, answering 201 for a key entered and 200 for one replaced.
func (s *Server) PutModelKey(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, name apigen.ModelKeyName) {
	if err := s.modelKeyCall(r, orgSlug, org.ActionOrgUpdate); err != nil {
		writeError(w, err)
		return
	}
	var body apigen.ModelKeyWrite
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	write := modelkey.Write{Cluster: body.Cluster, Provider: modelkey.Provider(body.Provider),
		AllowedModels: body.AllowedModels}
	if body.Value != nil {
		write.Value = *body.Value
	}
	if body.Limits != nil {
		write.Limits = modelkey.Limits{RequestsPerMinute: body.Limits.RequestsPerMinute,
			TokensPerDay: body.Limits.TokensPerDay}
	}
	k, created, err := s.modelKeys.Put(r.Context(), orgGRN(orgSlug), name, write)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, modelKeyToAPI(k))
}

// DeleteModelKey takes the key out of its cluster and out of garam.
func (s *Server) DeleteModelKey(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, name apigen.ModelKeyName) {
	if err := s.modelKeyCall(r, orgSlug, org.ActionOrgUpdate); err != nil {
		writeError(w, err)
		return
	}
	if err := s.modelKeys.Delete(r.Context(), orgGRN(orgSlug), name); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// modelKeyToAPI is k as the API answers it: never its value.
func modelKeyToAPI(k modelkey.Key) apigen.ModelKey {
	return apigen.ModelKey{
		Name: k.Name, Cluster: k.Cluster, Provider: apigen.ModelKeyProvider(k.Provider),
		AllowedModels: k.AllowedModels,
		Limits: apigen.ModelKeyLimits{RequestsPerMinute: k.Limits.RequestsPerMinute,
			TokensPerDay: k.Limits.TokensPerDay},
		Binding: k.Binding, KeyId: k.KeyID, CreatedAt: k.CreatedAt, UpdatedAt: k.UpdatedAt,
	}
}
