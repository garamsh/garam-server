package api

import (
	"context"
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// instanceCall is what a route addressing one instance reads before it
// acts: the stores and the instance's GRN, the caller authorized for
// action on the instance's installation (ADR-0192 decision 9). An
// instance of another installation is answered 404, as one that is not
// there is.
func (s *Server) instanceCall(r *http.Request, by asker, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug, action string) (*appStores, *app.Instance, error) {
	stores, i, _, err := s.instanceInstallationCall(r, by, orgSlug, installationSlug, instanceSlug, action)
	return stores, i, err
}

// instanceInstallationCall is instanceCall that also answers the
// installation the instance belongs to.
func (s *Server) instanceInstallationCall(r *http.Request, by asker, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug, action string) (*appStores, *app.Instance, *app.Installation, error) {
	_, stores, installation, err := s.installationCall(r, by, orgSlug, installationSlug, action)
	if err != nil {
		return nil, nil, nil, err
	}
	g, err := app.InstanceGRN(orgGRN(orgSlug), instanceSlug)
	if err != nil {
		return nil, nil, nil, err
	}
	i, err := stores.records.GetInstance(r.Context(), g)
	if err != nil {
		return nil, nil, nil, err
	}
	if i.Installation != installation.GRN {
		return nil, nil, nil, app.ErrInstanceNotFound
	}
	return stores, i, installation, nil
}

// CreateInstance records an instance of the installation under an
// identifier garam mints, where its app's instance setting admits one
// more, and answers its registration token. The two are two writes: a
// record whose token was not answered is re-registered with
// reissueInstanceRegistrationToken.
func (s *Server) CreateInstance(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug) {
	u, stores, installation, err := s.installationCall(r, s.manager, orgSlug, installationSlug, org.ActionInstanceRegister)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorizeInstallation(r, orgGRN(orgSlug), u, installation); err != nil {
		writeError(w, err)
		return
	}
	var body apigen.InstanceCreation
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	details, err := app.NewDetailsPatch(body.Name, body.Description, body.Kind)
	if err != nil {
		writeError(w, err)
		return
	}
	i, err := app.NewInstance(installation, u.GRN, details)
	if err != nil {
		writeError(w, err)
		return
	}
	created, err := stores.records.CreateInstance(r.Context(), i)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), orgGRN(orgSlug).String(),
		policyfeed.Entity{Type: policyfeed.InstanceType, ID: created.GRN.String()}); err != nil {
		writeError(w, err)
		return
	}
	registration, err := s.issueRegistration(r, stores, created.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, apigen.CreatedInstance{Instance: instanceToAPI(created, installation, nil), Registration: registration})
}

// ReissueInstanceRegistrationToken answers a new registration token,
// spending any the instance held (ADR-0184 decisions 3 and 7).
func (s *Server) ReissueInstanceRegistrationToken(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug) {
	var u *user.User
	by := func(r *http.Request, of ...grn.GRN) (who *user.User, err error) {
		u, err = s.manager(r, of...)
		return u, err
	}
	stores, i, installation, err := s.instanceInstallationCall(r, by, orgSlug, installationSlug, instanceSlug, org.ActionInstanceReissue)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorizeInstallation(r, orgGRN(orgSlug), u, installation, i.GRN); err != nil {
		writeError(w, err)
		return
	}
	registration, err := s.issueRegistration(r, stores, i.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, registration)
}

// issueRegistration answers a registration token for g, with where its
// connector reaches garam where the deployment configures it.
func (s *Server) issueRegistration(r *http.Request, stores *appStores, g grn.GRN) (apigen.InstanceRegistrationToken, error) {
	token, expiresAt, err := app.IssueRegistrationToken(r.Context(), stores.credentials, g)
	if err != nil {
		return apigen.InstanceRegistrationToken{}, err
	}
	return apigen.InstanceRegistrationToken{RegistrationToken: token, ExpiresAt: expiresAt,
		Connection: s.cfg.Connection}, nil
}

// ListInstanceKeys answers every key the instance held.
func (s *Server) ListInstanceKeys(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug) {
	stores, i, err := s.instanceCall(r, s.reader, orgSlug, installationSlug, instanceSlug, org.ActionInstanceRead)
	if err != nil {
		writeError(w, err)
		return
	}
	keys, err := stores.credentials.ListKeys(r.Context(), i.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.InstanceKeyList{Keys: make([]apigen.InstanceKey, 0, len(keys))}
	for _, k := range keys {
		out.Keys = append(out.Keys, apigen.InstanceKey{Kid: k.KID, State: apigen.InstanceKeyState(k.State),
			CreatedAt: k.CreatedAt, RetiresAt: k.RetiresAt, RevokedAt: k.RevokedAt})
	}
	writeJSON(w, http.StatusOK, out)
}

// RevokeInstanceKey withdraws the key and its tokens (ADR-0184 decision
// 7), on the action that withdraws an operator's key.
func (s *Server) RevokeInstanceKey(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug, kid apigen.KeyID) {
	stores, i, _, err := s.instanceInstallationCall(r, s.manager, orgSlug, installationSlug, instanceSlug, org.ActionInstanceReissue)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := stores.credentials.RevokeKey(r.Context(), i.GRN, kid); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListInstances lists the installation's instances.
func (s *Server) ListInstances(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug) {
	_, stores, installation, err := s.installationCall(r, s.reader, orgSlug, installationSlug, org.ActionInstanceRead)
	if err != nil {
		writeError(w, err)
		return
	}
	instances, err := stores.records.ListInstances(r.Context(), installation.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	since, err := s.namesRunsSince(r.Context(), instances...)
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]apigen.Instance, 0, len(instances))
	for _, i := range instances {
		out = append(out, instanceToAPI(i, installation, since))
	}
	writeJSON(w, http.StatusOK, out)
}

// GetInstance answers one of the installation's instances.
func (s *Server) GetInstance(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug) {
	_, i, installation, err := s.instanceInstallationCall(r, s.reader, orgSlug, installationSlug, instanceSlug, org.ActionInstanceRead)
	if err != nil {
		writeError(w, err)
		return
	}
	since, err := s.namesRunsSince(r.Context(), i)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, instanceToAPI(i, installation, since))
}

// UpdateInstance changes the instance's name, description and kind,
// and nothing it authenticates by.
func (s *Server) UpdateInstance(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug) {
	stores, i, installation, err := s.instanceInstallationCall(r, s.manager, orgSlug, installationSlug, instanceSlug, org.ActionInstanceUpdate)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.InstancePatch
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	patch, err := app.NewDetailsPatch(body.Name, body.Description, body.Kind)
	if err != nil {
		writeError(w, err)
		return
	}
	updated, err := stores.records.UpdateInstance(r.Context(), i.GRN, patch)
	if err != nil {
		writeError(w, err)
		return
	}
	since, err := s.namesRunsSince(r.Context(), updated)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, instanceToAPI(updated, installation, since))
}

// DeleteInstance removes the instance's record, which is what it
// authenticates as (ADR-0184 decision 7).
func (s *Server) DeleteInstance(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug) {
	stores, i, _, err := s.instanceInstallationCall(r, s.manager, orgSlug, installationSlug, instanceSlug, org.ActionInstanceDelete)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := stores.records.DeleteInstance(r.Context(), i.GRN); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), orgGRN(orgSlug).String(),
		policyfeed.Entity{Type: policyfeed.InstanceType, ID: i.GRN.String()}); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ForgetInstanceBotRuns has the instance be one that never named the runs
// of its bots, for an earlier connector put back in its place (ADR-0475
// decision 3). No bot asks it: it takes a person's session alone.
func (s *Server) ForgetInstanceBotRuns(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug) {
	if s.runs == nil {
		writeError(w, errNoBotRuns)
		return
	}
	_, i, _, err := s.instanceInstallationCall(r, s.reader, orgSlug, installationSlug, instanceSlug, org.ActionInstanceUpdate)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.runs.ForgetInstance(r.Context(), i.Organization, i.GRN); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// namesRunsSince answers since when each of the instances names the runs
// of its bots (ADR-0475 decision 3).
func (s *Server) namesRunsSince(ctx context.Context, instances ...*app.Instance) (map[grn.GRN]time.Time, error) {
	if s.runs == nil || len(instances) == 0 {
		return nil, nil
	}
	names := make([]grn.GRN, 0, len(instances))
	for _, i := range instances {
		names = append(names, i.GRN)
	}
	return s.runs.Since(ctx, names)
}

func instanceToAPI(i *app.Instance, installation *app.Installation, since map[grn.GRN]time.Time) apigen.Instance {
	var namesRuns *time.Time
	if at, ok := since[i.GRN]; ok {
		namesRuns = &at
	}
	return apigen.Instance{
		NamesRunsSince:  namesRuns,
		Grn:             i.GRN.String(),
		InstallationGrn: i.Installation.String(),
		Name:            i.Name,
		Description:     i.Description,
		Kind:            i.Kind,
		OrgGrn:          i.Organization.String(),
		CreatedBy:       i.CreatedBy.String(),
		CreatedAt:       i.CreatedAt,
	}
}
