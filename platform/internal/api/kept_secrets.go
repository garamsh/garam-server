package api

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/keptsecret"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithKeptSecrets serves the secrets that wait for a person to take
// (ADR-0473 decision 8). Without it the routes answer unavailable.
func (s *Server) WithKeptSecrets(store keptsecret.Store) *Server {
	s.keptSecrets = store
	return s
}

// keptCaller is a member of the organization asking by their session,
// which is all currentUser reads.
func (s *Server) keptCaller(r *http.Request, orgGRN grn.GRN) (*caller, error) {
	u, err := s.currentUser(r)
	if err != nil {
		return nil, err
	}
	c, err := s.callerIn(r, orgGRN, u)
	if err != nil {
		return nil, err
	}
	if s.keptSecrets == nil {
		return nil, errorx.New(errorx.KindUnavailable, "kept secrets are not configured")
	}
	return c, nil
}

// ListKeptSecrets answers what waits for the caller, without the
// secrets.
func (s *Server) ListKeptSecrets(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.keptCaller(r, orgGRN(orgSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	waiting, err := s.keptSecrets.Waiting(r.Context(), c.org, c.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	// What follows decides what a line is named: the reader is refused
	// nothing by being told less.
	r = r.WithContext(policydecision.AsProbe(r.Context()))
	names := newAccessNames(s, r, c)
	things := make([]grn.GRN, 0, 2*len(waiting))
	for _, one := range waiting {
		// What has no declared type is not parsed, and has no name.
		of, _ := grn.Parse(one.Of)
		things = append(things, one.Bot, of)
	}
	if err := names.read(things); err != nil {
		writeError(w, err)
		return
	}
	out := apigen.KeptSecretList{Secrets: make([]apigen.KeptSecret, 0, len(waiting))}
	for i, one := range waiting {
		id, err := uuid.Parse(one.ID)
		if err != nil {
			writeError(w, err)
			return
		}
		of := apigen.AccessLogName{Grn: one.Of}
		if g := things[2*i+1]; !g.IsZero() {
			of = nameOf(names, g, "")
		}
		out.Secrets = append(out.Secrets, apigen.KeptSecret{
			Id: id, Operation: apigen.KeptSecretOperation(one.Operation), Of: of,
			Bot: nameOf(names, one.Bot, ""), CreatedAt: one.CreatedAt.UTC(), ExpiresAt: one.ExpiresAt.UTC(),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// TakeKeptSecret answers a kept secret once, to a caller who may still
// do what made it.
func (s *Server) TakeKeptSecret(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, keptSecret openapi_types.UUID) {
	c, err := s.keptCaller(r, orgGRN(orgSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	ctx, id := r.Context(), keptSecret.String()
	one, err := s.keptSecrets.Find(ctx, c.org, c.user.GRN, id)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.mayStill(r, c, one); err != nil {
		writeError(w, err)
		return
	}
	answer, err := s.keptSecrets.Take(ctx, c.org, c.user.GRN, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var out apigen.TakenKeptSecret
	if err := json.Unmarshal(answer, &out); err != nil {
		writeError(w, errorx.Wrap(err, "read a kept secret", errorx.KindInternal))
		return
	}
	out.Operation = apigen.KeptSecretOperation(one.Operation)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// mayStill asks whether the caller may now do the operation that made
// one, as that operation's own route asks.
func (s *Server) mayStill(r *http.Request, c *caller, one keptsecret.Secret) error {
	switch one.Operation {
	case keptsecret.CreateInvitation:
		return s.mayStillInvite(r, c, one)
	case keptsecret.IssueOperatorKey:
		return s.mayStillIssueKey(r, c, one)
	case keptsecret.CreateInstance:
		return s.mayStillOnInstance(r, c, one, org.ActionInstanceRegister)
	case keptsecret.ReissueInstanceRegistrationToken:
		return s.mayStillOnInstance(r, c, one, org.ActionInstanceReissue)
	}
	return errorx.New(errorx.KindPermissionDenied, "insufficient role")
}

// mayStillInvite asks for the right to invite, and over members where
// the kept invitation is to more than a member.
func (s *Server) mayStillInvite(r *http.Request, c *caller, one keptsecret.Secret) error {
	if err := s.authorize(r, c.org, c.user, org.ActionOrgInvite); err != nil {
		return err
	}
	answer, err := s.keptSecrets.Read(r.Context(), c.org, c.user.GRN, one.ID)
	if err != nil {
		return err
	}
	var kept apigen.TakenKeptSecret
	if err := json.Unmarshal(answer, &kept); err != nil || kept.Invitation == nil {
		return errorx.New(errorx.KindInternal, "a kept invitation does not read")
	}
	if org.Role(kept.Invitation.Role) == org.RoleMember {
		return nil
	}
	return s.authorizeOverMember(r, c.org, c.user)
}

// mayStillIssueKey asks for the right to reissue. The right to register
// alone issues an operator's first key, and so takes one only while the
// operator has had no other.
func (s *Server) mayStillIssueKey(r *http.Request, c *caller, one keptsecret.Secret) error {
	reissue, err := s.authorizeKeyIssuance(r, c.org.Identifier, c.user)
	if err != nil || reissue {
		return err
	}
	g, err := grn.Parse(one.Of)
	if err != nil || g.ServiceType != operator.ServiceType {
		return errorx.New(errorx.KindInternal, "a kept operator key names no operator")
	}
	keys, err := s.operators.ListKeys(r.Context(), g)
	if err != nil {
		return err
	}
	if len(keys) > 1 {
		return errorx.New(errorx.KindPermissionDenied, "insufficient role")
	}
	return nil
}

// mayStillOnInstance asks for action on the installation of the
// instance one is of.
func (s *Server) mayStillOnInstance(r *http.Request, c *caller, one keptsecret.Secret, action string) error {
	if s.apps == nil {
		return errorx.New(errorx.KindUnavailable, "apps are not configured")
	}
	g, err := grn.Parse(one.Of)
	if err != nil || g.ServiceType != app.InstanceType {
		return errorx.New(errorx.KindInternal, "a kept token names no instance")
	}
	i, err := s.apps.records.GetInstance(r.Context(), g)
	if err != nil {
		return err
	}
	return s.authorizeOn(r, c.org, i.Installation, c.user, action)
}
