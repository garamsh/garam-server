package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

func (s *Server) lifecycle(stores *appStores) app.Lifecycle {
	l := app.Lifecycle{Store: stores.records, Policies: s.policyRelay,
		ChangeNumber: s.standingChange, DrawNumber: s.takenChange,
		Unfinished: func(ctx context.Context, i *app.Installation) {
			s.writeChange(ctx, i.Organization.String(), "apps", i.GRN.String())
		}}
	if stores.botTokens != nil {
		l.BotTokens = stores.botTokens
	}
	return l
}

// withdrawDroppedSince withdraws only where the app stopped requesting
// an action installation was just granted.
func (s *Server) withdrawDroppedSince(ctx context.Context, stores *appStores, actor grn.GRN, installation *app.Installation) error {
	a, err := stores.records.GetApp(ctx, installation.App)
	if err != nil {
		return err
	}
	dropped := slices.ContainsFunc(installation.AcceptedActions, func(action string) bool {
		return !slices.Contains(a.RequestedActions, action)
	})
	if !dropped {
		return nil
	}
	return s.lifecycle(stores).Withdraw(ctx, actor, a)
}

// awaitRemoved waits for the marks of each installation removed, in the
// organization that held it.
func (s *Server) awaitRemoved(ctx context.Context, removed ...app.Removed) error {
	for _, r := range removed {
		marks := []policyfeed.Entity{{Type: policyfeed.InstallationType, ID: r.Installation.String()}}
		for _, g := range r.Instances {
			marks = append(marks, policyfeed.Entity{Type: policyfeed.InstanceType, ID: g.String()})
		}
		if err := s.awaitMarks(ctx, grn.Org(r.Installation.Organization).String(), marks...); err != nil {
			return err
		}
	}
	return nil
}

// ownedAppCall is what a route changing an app reads before it acts:
// the caller by reads, authorized for action on the organization, and
// the app that organization owns. Another's is answered as one not
// there.
func (s *Server) ownedAppCall(r *http.Request, by asker, orgSlug apigen.Org, appSlug, action string) (*user.User, *appStores, *app.App, error) {
	u, stores, err := s.appCallBy(r, by, orgSlug, action)
	if err != nil {
		return nil, nil, nil, err
	}
	g, err := app.AppGRN(orgGRN(orgSlug).Identifier, appSlug)
	if err != nil {
		return nil, nil, nil, err
	}
	a, err := stores.records.GetApp(r.Context(), g)
	if err != nil {
		return nil, nil, nil, err
	}
	return u, stores, a, nil
}

// CreateApp registers a private app of the organization.
func (s *Server) CreateApp(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	_, stores, err := s.appCallBy(r, s.manager, orgSlug, org.ActionAppCreate)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.AppRegistration
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	registration := app.Registration{Slug: body.Slug, Name: body.Name, Instances: app.Instances(body.Instances)}
	if body.Description != nil {
		registration.Description = *body.Description
	}
	if body.RequestedActions != nil {
		registration.RequestedActions = *body.RequestedActions
	}
	if body.RequestsBotHosting != nil {
		registration.RequestsBotHosting = *body.RequestsBotHosting
	}
	a, err := app.NewApp(orgGRN(orgSlug), registration, stores.declared)
	if err != nil {
		writeError(w, err)
		return
	}
	created, err := stores.records.CreateApp(r.Context(), a)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, appToAPI(created, orgGRN(orgSlug)))
}

// UpdateApp changes an organization's app, and withdraws from every
// installation what the change drops from its approved request.
func (s *Server) UpdateApp(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, appSlug apigen.AppSlug) {
	u, stores, a, err := s.ownedAppCall(r, s.manager, orgSlug, appSlug, org.ActionAppUpdate)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.policyRelay == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "policy service is not configured"))
		return
	}
	var body apigen.AppChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	change := app.Change{Name: body.Name, Description: body.Description,
		RequestedActions: body.RequestedActions, RequestsBotHosting: body.RequestsBotHosting}
	if body.Visibility != nil {
		v := app.Visibility(*body.Visibility)
		change.Visibility = &v
	}
	if body.Instances != nil {
		i := app.Instances(*body.Instances)
		change.Instances = &i
	}
	// The withdrawal runs on every update, so one that failed part way
	// is completed by asking again.
	changed, err := s.lifecycle(stores).Change(r.Context(), u.GRN, a.GRN, false, func(held *app.App) error {
		return held.Apply(change, stores.declared)
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, appToAPI(changed, orgGRN(orgSlug)))
}

// DeleteApp deletes an organization's app and every installation of
// it.
func (s *Server) DeleteApp(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, appSlug apigen.AppSlug) {
	u, stores, a, err := s.ownedAppCall(r, s.manager, orgSlug, appSlug, org.ActionAppDelete)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.policyRelay == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "policy service is not configured"))
		return
	}
	removed, err := s.lifecycle(stores).Delete(r.Context(), u.GRN, a)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitRemoved(r.Context(), removed...); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListAppKeys answers the app's public keys.
func (s *Server) ListAppKeys(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, appSlug apigen.AppSlug) {
	_, stores, a, err := s.ownedAppCall(r, s.reader, orgSlug, appSlug, org.ActionAppUpdate)
	if err != nil {
		writeError(w, err)
		return
	}
	keys, err := stores.records.ListAppKeys(r.Context(), a.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]apigen.AppKey, 0, len(keys))
	for _, k := range keys {
		out = append(out, apigen.AppKey{Kid: k.KID, CreatedAt: k.CreatedAt})
	}
	writeJSON(w, http.StatusOK, out)
}

// AddAppKey gives the app a public key its owner holds the private half
// of.
func (s *Server) AddAppKey(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, appSlug apigen.AppSlug) {
	u, stores, a, err := s.ownedAppCall(r, s.manager, orgSlug, appSlug, org.ActionAppUpdate)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorizeAppKey(r, orgGRN(orgSlug), u, stores, a); err != nil {
		writeError(w, err)
		return
	}
	var body apigen.AppKeyCreation
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	raw, err := json.Marshal(body.Jwk)
	if err != nil {
		writeError(w, app.ErrInvalidKey)
		return
	}
	key, err := app.ParseAppKey(raw)
	if err != nil {
		writeError(w, err)
		return
	}
	added, err := stores.records.AddAppKey(r.Context(), a.GRN, key)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, apigen.AppKey{Kid: added.KID, CreatedAt: added.CreatedAt})
}

// DeleteAppKey withdraws a key, and with it every token exchanged under
// it.
func (s *Server) DeleteAppKey(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, appSlug apigen.AppSlug, kid string) {
	_, stores, a, err := s.ownedAppCall(r, s.manager, orgSlug, appSlug, org.ActionAppUpdate)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := stores.records.DeleteAppKey(r.Context(), a.GRN, kid); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// AcceptInstallationActions writes the permits of what the app's
// approved request holds that the installation's owner had not
// accepted, as that owner (ADR-0192 decision 4). A permit already
// written is activated again, so a repeat completes one that failed.
func (s *Server) AcceptInstallationActions(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug) {
	u, stores, installation, err := s.installationCall(r, s.manager, orgSlug, installationSlug, org.ActionInstallationUpdate)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.policyRelay == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "policy service is not configured"))
		return
	}
	var body apigen.InstallationAcceptance
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if err := s.hold(r); err != nil {
		writeError(w, err)
		return
	}
	installation, err = s.lifecycle(stores).Accept(r.Context(), u.GRN, installation, body.Actions, stores.declared)
	if err != nil {
		writeError(w, err)
		return
	}
	hosting, err := s.botHosting(r.Context(), installation)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, installationToAPI(installation, hosting[0]))
}
