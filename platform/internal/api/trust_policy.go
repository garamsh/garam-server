package api

import (
	"encoding/json"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithTrustPolicies gives the server the store of the trusted signers
// each organization keeps for its clusters (garam-server#45, DECL-17).
// A server without it answers the trust policy routes unavailable.
func (s *Server) WithTrustPolicies(store bot.TrustPolicyStore) *Server {
	s.trustPolicies = store
	return s
}

// trustPolicyCall authorizes the caller for action on the
// organization, once trusted signers are configured.
func (s *Server) trustPolicyCall(r *http.Request, by asker, orgSlug apigen.Org, action string) error {
	if s.trustPolicies == nil {
		return errorx.New(errorx.KindUnavailable, "trusted signers are not configured")
	}
	u, err := by(r)
	if err != nil {
		return err
	}
	return s.authorize(r, orgGRN(orgSlug), u, action)
}

// GetTrustPolicy answers the organization's trusted signers and what
// each of its instances reported of its cluster's policy.
func (s *Server) GetTrustPolicy(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	if err := s.trustPolicyCall(r, s.reader, orgSlug, org.ActionOrgRead); err != nil {
		writeError(w, err)
		return
	}
	s.writeTrustPolicy(w, r, orgGRN(orgSlug))
}

// PutTrustPolicy keeps the body as the organization's trusted signers.
// garam writes nothing on a cluster: a connector whose access is write
// takes it from its next declarations answer.
func (s *Server) PutTrustPolicy(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	if err := s.trustPolicyCall(r, s.manager, orgSlug, org.ActionTrustPolicyManage); err != nil {
		writeError(w, err)
		return
	}
	// The body is read as the wire's TrustPolicySpec, whose members the
	// generated type and bot.TrustPolicy name alike.
	var policy bot.TrustPolicy
	if err := decodeJSON(r, &policy); err != nil {
		writeError(w, err)
		return
	}
	if err := bot.ValidateTrustPolicy(policy); err != nil {
		writeError(w, err)
		return
	}
	if err := s.trustPolicies.PutTrustPolicy(r.Context(), orgGRN(orgSlug), policy); err != nil {
		writeError(w, err)
		return
	}
	s.writeTrustPolicy(w, r, orgGRN(orgSlug))
}

// DeleteTrustPolicy keeps no trusted signers for the organization,
// which leaves every cluster's policy as it stands.
func (s *Server) DeleteTrustPolicy(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	if err := s.trustPolicyCall(r, s.manager, orgSlug, org.ActionTrustPolicyManage); err != nil {
		writeError(w, err)
		return
	}
	if err := s.trustPolicies.DeleteTrustPolicy(r.Context(), orgGRN(orgSlug)); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) writeTrustPolicy(w http.ResponseWriter, r *http.Request, g grn.GRN) {
	policy, err := s.trustPolicies.TrustPolicy(r.Context(), g)
	if err != nil {
		writeError(w, err)
		return
	}
	instances, err := s.trustPolicies.InstanceTrustPolicies(r.Context(), g)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.TrustPolicyView{Instances: make([]apigen.InstanceTrustPolicy, 0, len(instances))}
	if policy != nil {
		out.TrustPolicy, err = trustPolicyToAPI(policy)
		if err != nil {
			writeError(w, err)
			return
		}
	}
	for _, i := range instances {
		entry := apigen.InstanceTrustPolicy{Instance: i.Instance.String(), Name: i.Name,
			Access: apigen.InstanceTrustPolicyAccess(i.Access)}
		if i.Policy != nil {
			// The cluster's policy is display data (REP-9): one that does
			// not read as a spec is left out rather than refused.
			entry.TrustPolicy, _ = trustPolicySpecToAPI(i.Policy)
		}
		out.Editable = out.Editable || i.Access == bot.TrustPolicyAccessWrite
		out.Instances = append(out.Instances, entry)
	}
	writeJSON(w, http.StatusOK, out)
}

// trustPolicyToAPI is p as the browser API's TrustPolicySpec, whose
// members are the wire's.
func trustPolicyToAPI(p *bot.TrustPolicy) (*apigen.TrustPolicySpec, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, errorx.Wrap(err, "encode trust policy", errorx.KindInternal)
	}
	return trustPolicySpecToAPI(raw)
}

// trustPolicySpecToAPI is a TrustPolicy spec's JSON as the browser
// API's TrustPolicySpec.
func trustPolicySpecToAPI(raw json.RawMessage) (*apigen.TrustPolicySpec, error) {
	var out apigen.TrustPolicySpec
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errorx.Wrap(err, "decode trust policy", errorx.KindDataLoss)
	}
	return &out, nil
}
