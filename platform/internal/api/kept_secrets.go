package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/keptsecret"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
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
// which is all currentUser reads. A suspended one is refused.
func (s *Server) keptCaller(
	r *http.Request, orgGRN grn.GRN, who func(*http.Request) (*user.User, error),
) (*caller, error) {
	u, err := who(r)
	if err != nil {
		return nil, err
	}
	c, err := s.callerIn(r, orgGRN, u)
	if err != nil {
		return nil, err
	}
	m, err := s.orgs.GetMember(r.Context(), orgGRN, u.GRN)
	if err != nil {
		return nil, err
	}
	if m.SuspendedAt != nil {
		return nil, errorx.New(errorx.KindPermissionDenied, "your membership is suspended")
	}
	if s.keptSecrets == nil {
		return nil, errorx.New(errorx.KindUnavailable, "kept secrets are not configured")
	}
	return c, nil
}

// ListKeptSecrets answers what waits for the caller and still opens
// something, without the secrets.
func (s *Server) ListKeptSecrets(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.keptCaller(r, orgGRN(orgSlug), s.currentUser)
	if err != nil {
		writeError(w, err)
		return
	}
	waiting, err := s.keptSecrets.Waiting(r.Context(), c.org, c.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	open := waiting[:0]
	for _, one := range waiting {
		_, err := s.keptAnswer(r.Context(), one)
		if errorx.IsKind(err, errorx.KindNotFound) {
			continue
		}
		if err != nil {
			writeError(w, err)
			return
		}
		open = append(open, one)
	}
	waiting = open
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
	c, err := s.keptCaller(r, orgGRN(orgSlug), func(r *http.Request) (*user.User, error) { return s.manager(r) })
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
	// The answer is read whole before anything is deleted.
	out, err := s.keptAnswer(ctx, one)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.mayStill(r, c, one, out); err != nil {
		writeError(w, err)
		return
	}
	// What was asked is what stands when the secret is given out.
	if err := s.hold(r); err != nil {
		writeError(w, err)
		return
	}
	if _, err := s.keptSecrets.Take(ctx, c.org, c.user.GRN, id); err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// keptAnswer reads one's answer, or keptsecret.ErrNotFound where it is
// no longer kept or what it opens has ended.
func (s *Server) keptAnswer(ctx context.Context, one keptsecret.Secret) (apigen.TakenKeptSecret, error) {
	var out apigen.TakenKeptSecret
	answer, err := s.keptSecrets.Read(ctx, one.Org, one.For, one.ID)
	if err != nil {
		return out, err
	}
	if err := keptsecret.Check(one.Operation, answer); err != nil {
		return out, errorx.Wrap(err, "read a kept secret", errorx.KindInternal)
	}
	if err := json.Unmarshal(answer, &out); err != nil {
		return out, errorx.Wrap(err, "read a kept secret", errorx.KindInternal)
	}
	out.Operation = apigen.KeptSecretOperation(one.Operation)
	open, err := s.stillOpens(ctx, one, out)
	if errorx.IsKind(err, errorx.KindNotFound) || (err == nil && !open) {
		return out, keptsecret.ErrNotFound
	}
	return out, err
}

// stillOpens asks whether the invitation, key or token kept is one that
// would still be accepted. A NotFound error says it would not.
func (s *Server) stillOpens(ctx context.Context, one keptsecret.Secret, kept apigen.TakenKeptSecret) (bool, error) {
	switch one.Operation {
	case keptsecret.CreateInvitation:
		if kept.Invitation.Token == nil {
			return false, nil
		}
		inv, err := s.orgs.GetInvitation(ctx, *kept.Invitation.Token)
		if err != nil {
			return false, err
		}
		return inv.Organization == one.Org && inv.AcceptedAt.IsZero() && time.Now().Before(inv.ExpiresAt), nil
	case keptsecret.IssueOperatorKey:
		g, err := grn.Parse(one.Of)
		if err != nil {
			return false, errorx.Wrap(err, "a kept operator key names no operator", errorx.KindInternal)
		}
		keys, err := s.operators.ListKeys(ctx, g)
		if err != nil {
			return false, err
		}
		return slices.ContainsFunc(keys, func(k operator.Key) bool {
			return k.KID == kept.OperatorKey.Key.Kid && k.State != operator.KeyStateRevoked &&
				(k.RetiresAt == nil || time.Now().Before(*k.RetiresAt))
		}), nil
	case keptsecret.CreateInstance, keptsecret.ReissueInstanceRegistrationToken:
		if s.apps == nil {
			return false, errorx.New(errorx.KindUnavailable, "apps are not configured")
		}
		g, err := grn.Parse(one.Of)
		if err != nil {
			return false, errorx.Wrap(err, "a kept token names no instance", errorx.KindInternal)
		}
		return s.apps.credentials.RegistrationTokenLive(ctx, g,
			app.HashSecret(kept.RegistrationToken.RegistrationToken))
	}
	return false, nil
}

// mayStill asks whether the caller may now do the operation that made
// one, as that operation's own route asks.
func (s *Server) mayStill(r *http.Request, c *caller, one keptsecret.Secret, kept apigen.TakenKeptSecret) error {
	switch one.Operation {
	case keptsecret.CreateInvitation:
		return s.mayStillInvite(r, c, org.Role(kept.Invitation.Role))
	case keptsecret.IssueOperatorKey:
		return s.mayStillIssueKey(r, c, one)
	case keptsecret.CreateInstance:
		return s.mayStillOnInstance(r, c, one, org.ActionInstanceRegister)
	case keptsecret.ReissueInstanceRegistrationToken:
		return s.mayStillOnInstance(r, c, one, org.ActionInstanceReissue)
	}
	return errorx.New(errorx.KindPermissionDenied, "insufficient role")
}

// mayStillInvite asks what creating an invitation to role asks.
func (s *Server) mayStillInvite(r *http.Request, c *caller, role org.Role) error {
	if err := s.authorize(r, c.org, c.user, org.ActionOrgInvitationManage); err != nil {
		return err
	}
	return s.authorizeInvitationTo(r, c.org, c.user, role)
}

// mayStillIssueKey asks for the right to reissue. The right to register
// alone issues an operator's first key, and so takes one only while the
// operator has had no other. Either asks what the operator holds.
func (s *Server) mayStillIssueKey(r *http.Request, c *caller, one keptsecret.Secret) error {
	reissue, err := s.authorizeKeyIssuance(r, c.org.Identifier, c.user)
	if err != nil {
		return err
	}
	g, err := grn.Parse(one.Of)
	if err != nil || g.ServiceType != operator.ServiceType {
		return errorx.New(errorx.KindInternal, "a kept operator key names no operator")
	}
	if err := s.authorizeOperatorKey(r, c.org, c.user, g); err != nil || reissue {
		return err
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
// instance one is of, and what the instance holds.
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
	if err := s.authorizeOn(r, c.org, i.Installation, c.user, action); err != nil {
		return err
	}
	installation, err := s.apps.records.GetInstallation(r.Context(), i.Installation)
	if err != nil {
		return err
	}
	return s.authorizeInstallation(r, c.org, c.user, installation, g)
}
