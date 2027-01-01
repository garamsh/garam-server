package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgfence"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// appStores is what the app system's routes read and write: the apps,
// installations and instances, what each instance authenticates with,
// and what is declared on it and what it reported.
type appStores struct {
	records      app.Store
	credentials  app.CredentialStore
	declarations bot.DeclarationStore
	reports      bot.ReportStore
	botTokens    bot.BotTokenStore
	// declared is what the manifests declare, which an app's requested
	// actions are checked against (ADR-0192 decision 6).
	declared []grn.ActionInfo
}

// WithApps gives the server the stores the app system keeps (ADR-0192),
// the declarations placed on an instance (ADR-0187) and what it reports
// (ADR-0188) and the bot tokens a withdrawal of bot hosting revokes. A
// server without them answers the app system's routes unavailable, one
// with nil declarations the declaration routes, one with nil reports
// the report route, and one with nil bot tokens the withdrawal.
func (s *Server) WithApps(records app.Store, credentials app.CredentialStore, declarations bot.DeclarationStore, reports bot.ReportStore, botTokens bot.BotTokenStore) *Server {
	s.apps = &appStores{records: records, credentials: credentials, declarations: declarations, reports: reports,
		botTokens: botTokens, declared: grn.Actions()}
	return s
}

// appCall is what a route decided on the organization reads before it
// acts: the caller, authorized for action there, and the stores.
func (s *Server) appCall(r *http.Request, orgSlug apigen.Org, action string) (*user.User, *appStores, error) {
	return s.appCallBy(r, s.reader, orgSlug, action)
}

// appCallBy is appCall with the caller by reads.
func (s *Server) appCallBy(r *http.Request, by asker, orgSlug apigen.Org, action string) (*user.User, *appStores, error) {
	if s.apps == nil {
		return nil, nil, errorx.New(errorx.KindUnavailable, "apps are not configured")
	}
	u, err := by(r)
	if err != nil {
		return nil, nil, err
	}
	if err := s.authorize(r, orgGRN(orgSlug), u, action); err != nil {
		return nil, nil, err
	}
	return u, s.apps, nil
}

// installationCall is what a route decided on an installation reads
// before it acts: the caller by reads, the installation, and the caller
// authorized for action on it (ADR-0192 decision 9). An installation
// the organization does not hold is answered 404 before the decision.
func (s *Server) installationCall(r *http.Request, by asker, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, action string) (*user.User, *appStores, *app.Installation, error) {
	if s.apps == nil {
		return nil, nil, nil, errorx.New(errorx.KindUnavailable, "apps are not configured")
	}
	g, invalid := app.InstallationGRN(orgGRN(orgSlug), installationSlug)
	u, err := by(r, g)
	if err != nil {
		return nil, nil, nil, err
	}
	if invalid != nil {
		return nil, nil, nil, invalid
	}
	if _, err := s.callerIn(r, orgGRN(orgSlug), u); err != nil {
		return nil, nil, nil, err
	}
	installation, err := s.apps.records.GetInstallation(r.Context(), g)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := s.authorizeOn(r, orgGRN(orgSlug), g, u, action); err != nil {
		return nil, nil, nil, err
	}
	return u, s.apps, installation, nil
}

// ListApps answers the apps the organization may install.
func (s *Server) ListApps(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	_, stores, err := s.appCall(r, orgSlug, org.ActionAppRead)
	if err != nil {
		writeError(w, err)
		return
	}
	apps, err := stores.records.ListApps(r.Context(), orgGRN(orgSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]apigen.App, 0, len(apps))
	for _, a := range apps {
		out = append(out, appToAPI(a, orgGRN(orgSlug)))
	}
	writeJSON(w, http.StatusOK, out)
}

// GetApp answers one app the organization may install, by its slug.
func (s *Server) GetApp(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, appSlug apigen.AppSlug) {
	_, stores, err := s.appCall(r, orgSlug, org.ActionAppRead)
	if err != nil {
		writeError(w, err)
		return
	}
	a, err := s.visibleApp(r, stores, orgGRN(orgSlug), appSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, appToAPI(a, orgGRN(orgSlug)))
}

// visibleApp answers the app under slug where orgGRN may see it: its
// own, or a public one.
// Any other is ErrAppNotFound, as one that is not there is. A slug is
// unique across every owner, so it names one app.
func (s *Server) visibleApp(r *http.Request, stores *appStores, orgGRN grn.GRN, slug string) (*app.App, error) {
	apps, err := stores.records.ListApps(r.Context(), orgGRN)
	if err != nil {
		return nil, err
	}
	for _, a := range apps {
		if a.Slug == slug {
			return a, nil
		}
	}
	return nil, app.ErrAppNotFound
}

// CreateInstallation installs an app in the organization over the scope
// the body names, writing a `permit` of each action the app requests
// (ADR-0192 decision 4).
func (s *Server) CreateInstallation(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	u, stores, err := s.appCallBy(r, s.manager, orgSlug, org.ActionInstallationCreate)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.policyRelay == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "policy service is not configured"))
		return
	}
	var body apigen.InstallationCreation
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	a, err := s.visibleApp(r, stores, orgGRN(orgSlug), body.App)
	if err != nil {
		writeError(w, err)
		return
	}
	scope, err := s.installationScope(r, orgSlug, body.Projects)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := a.Requestable(stores.declared); err != nil {
		writeError(w, err)
		return
	}
	installation, err := app.NewInstallation(orgGRN(orgSlug), a, u.GRN, scope)
	if err != nil {
		writeError(w, err)
		return
	}
	created, err := stores.records.CreateInstallation(r.Context(), installation)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), orgGRN(orgSlug).String(),
		policyfeed.Entity{Type: policyfeed.InstallationType, ID: created.GRN.String()}); err != nil {
		writeError(w, err)
		return
	}
	if err := s.grantInstallation(r.Context(), stores, a, created); err != nil {
		writeError(w, err)
		return
	}
	// An action dropped while the grants were being written is
	// withdrawn here, since that withdrawal may have run before them.
	if err := s.withdrawDroppedSince(r.Context(), stores, u.GRN, created); err != nil {
		writeError(w, err)
		return
	}
	// A new incarnation holds no grant of bot hosting yet.
	writeJSON(w, http.StatusCreated, installationToAPI(created, false))
}

// undoTimeout bounds the undo of a failed install, which runs past the
// request's own end so a client that left does not stop it.
const undoTimeout = 30 * time.Second

// grantInstallation writes and activates each `permit` an install
// grants, as the owner who installed, since writing one is
// `iam:permit.write`. It first purges the `permit`s an earlier
// incarnation's install wrote and an uninstall left, those under
// [app.GrantPrefix] naming the installation, and nothing a person
// wrote. A failure uninstalls what was written, the installation and
// its `permit`s, on a context of its own, and answers the failure.
func (s *Server) grantInstallation(ctx context.Context, stores *appStores, a *app.App, installation *app.Installation) error {
	owner := installation.CreatedBy
	grants, err := installation.Grants(a, stores.declared)
	if err == nil {
		_, err = s.policyRelay.Purge(ctx, policyrelay.Purge{Actor: owner, Org: installation.Organization,
			Entities: []grn.GRN{installation.GRN}, Within: app.GrantPrefix})
	}
	if err == nil {
		err = s.lifecycle(stores).GrantInstallation(ctx, owner, installation, grants, false)
	}
	if err == nil {
		return nil
	}
	undo, cancel := context.WithTimeout(orgfence.TakingBack(context.WithoutCancel(ctx)), undoTimeout)
	defer cancel()
	if _, failed := s.lifecycle(stores).Uninstall(undo, owner, installation); failed != nil {
		return errors.Join(err, errorx.Wrap(failed, "undo the installation", errorx.KindInternal))
	}
	return err
}

// installationScope parses the projects an install names: none is the
// whole organization, and each named must be a project the organization
// holds.
func (s *Server) installationScope(r *http.Request, orgSlug string, projects *[]string) (app.Scope, error) {
	if projects == nil {
		return app.Scope{}, nil
	}
	grns := make([]grn.GRN, 0, len(*projects))
	for _, slug := range *projects {
		g := projectGRN(orgSlug, slug)
		if err := g.Validate(); err != nil {
			return app.Scope{}, err
		}
		if _, err := s.orgs.GetProject(r.Context(), g); err != nil {
			return app.Scope{}, err
		}
		grns = append(grns, g)
	}
	return app.ProjectScope(orgGRN(orgSlug), grns)
}

// ListInstallations answers the organization's installations.
func (s *Server) ListInstallations(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	_, stores, err := s.appCall(r, orgSlug, org.ActionInstallationRead)
	if err != nil {
		writeError(w, err)
		return
	}
	listed, err := stores.records.ListInstallations(r.Context(), orgGRN(orgSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	hosting, err := s.botHosting(r.Context(), listed...)
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]apigen.Installation, 0, len(listed))
	for n, i := range listed {
		out = append(out, installationToAPI(i, hosting[n]))
	}
	writeJSON(w, http.StatusOK, out)
}

// GetInstallation answers one of the organization's installations.
func (s *Server) GetInstallation(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug) {
	_, _, installation, err := s.installationCall(r, s.reader, orgSlug, installationSlug, org.ActionInstallationRead)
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

// botHosting answers, for each installation, whether it holds
// iam:bot.host on itself, as the gates on placing a declaration and on
// a bot token exchange ask it.
func (s *Server) botHosting(ctx context.Context, installations ...*app.Installation) ([]bool, error) {
	questions := make([]policydecision.Question, 0, len(installations))
	for _, i := range installations {
		questions = append(questions, policydecision.Question{Subject: i.GRN, Action: bot.ActionHost, Resource: i.GRN})
	}
	if len(questions) == 0 {
		return nil, nil
	}
	decisions, err := s.decisions.Evaluations(ctx, questions)
	if err != nil {
		return nil, err
	}
	hosting := make([]bool, 0, len(decisions))
	for _, d := range decisions {
		hosting = append(hosting, d.Allowed)
	}
	return hosting, nil
}

// GrantInstallationBotHosting writes and activates, as the owner who
// asks, the `permit` of iam:bot.host on the installation (ADR-0192
// decision 10). A grant already written is activated again, so the
// route answers a repeat as it answered the first.
func (s *Server) GrantInstallationBotHosting(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug) {
	u, stores, installation, err := s.installationCall(r, s.manager, orgSlug, installationSlug, org.ActionInstallationUpdate)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.policyRelay == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "policy service is not configured"))
		return
	}
	a, err := stores.records.GetApp(r.Context(), installation.App)
	if err != nil {
		writeError(w, err)
		return
	}
	grant, err := installation.BotHostGrant(a)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.hold(r); err != nil {
		writeError(w, err)
		return
	}
	change, err := s.takenChange(r.Context(), installation.Organization)
	if err != nil {
		writeError(w, err)
		return
	}
	write := policyrelay.Write{Writer: u.GRN, Org: installation.Organization, ID: grant.ID, Change: change}
	err = s.policyRelay.Create(r.Context(), write, grant.Name, policyrelay.Body{Kind: policyrelay.KindPermit, Text: grant.Text})
	if err != nil && !errorx.IsKind(err, errorx.KindAlreadyExists) {
		writeError(w, err)
		return
	}
	if err := s.policyRelay.Activate(r.Context(), write); err != nil {
		// The permit is written under the number drawn, so that number
		// gets its row.
		s.recordChange(r, installation.Organization.String(), "apps", installation.GRN.String())
		writeError(w, err)
		return
	}
	s.recordChange(r, installation.Organization.String(), "apps", installation.GRN.String())
	writeJSON(w, http.StatusOK, installationToAPI(installation, true))
}

// WithdrawInstallationBotHosting deletes the `permit` the grant wrote,
// then every bot token minted for an instance of the installation, so
// neither a new exchange nor a token already minted outlives it. The
// permit is the policy service's and the tokens this database's, so
// the two are not one transaction: the permit goes first, and a token
// whose exchange was decided before it went is the one the revocation
// takes. One never written is answered as withdrawn, whether or not
// the app still asks to host bots.
func (s *Server) WithdrawInstallationBotHosting(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug) {
	u, stores, installation, err := s.installationCall(r, s.manager, orgSlug, installationSlug, org.ActionInstallationUpdate)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.policyRelay == nil || stores.botTokens == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "the policy service or the bot domain is not configured"))
		return
	}
	if err := s.hold(r); err != nil {
		writeError(w, err)
		return
	}
	change, err := s.takenChange(r.Context(), installation.Organization)
	if err != nil {
		writeError(w, err)
		return
	}
	write := policyrelay.Write{
		Writer: u.GRN, Org: installation.Organization, ID: installation.BotHostGrantID(), Change: change,
	}
	if err := s.policyRelay.Delete(r.Context(), write); err != nil && !errorx.IsKind(err, errorx.KindNotFound) {
		writeError(w, err)
		return
	}
	// The rule is gone from here on, whatever becomes of the tokens.
	s.recordChange(r, installation.Organization.String(), "apps", installation.GRN.String())
	if err := stores.botTokens.RevokeInstallationBotTokens(r.Context(), installation.GRN); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DeleteInstallation uninstalls the app: the installation goes with its
// instances, their keys and their tokens, and so does every policy
// naming any of them (ADR-0192 decision 4).
func (s *Server) DeleteInstallation(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug) {
	u, stores, installation, err := s.installationCall(r, s.manager, orgSlug, installationSlug, org.ActionInstallationDelete)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.policyRelay == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "policy service is not configured"))
		return
	}
	a, err := stores.records.GetApp(r.Context(), installation.App)
	if err != nil {
		writeError(w, err)
		return
	}
	if a.AutomaticInstall {
		writeError(w, app.ErrAutomaticInstallation)
		return
	}
	if err := s.hold(r); err != nil {
		writeError(w, err)
		return
	}
	// The deletion takes the installation's instances, and each of
	// those marks its instance, so the answer waits for those it took.
	removed, err := s.lifecycle(stores).Uninstall(r.Context(), u.GRN, installation)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitRemoved(r.Context(), app.Removed{Installation: installation.GRN, Instances: removed}); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// appToAPI answers a as viewer reads it: the review and its rejection
// are the owning organization's alone.
func appToAPI(a *app.App, viewer grn.GRN) apigen.App {
	out := apigen.App{
		Grn:                a.GRN.String(),
		Slug:               a.Slug,
		Name:               a.Name,
		Description:        a.Description,
		Visibility:         apigen.AppVisibility(a.Visibility),
		RequestedActions:   append([]string{}, a.RequestedActions...),
		RequestsBotHosting: a.RequestsBotHosting,
		Instances:          apigen.AppInstances(a.Instances),
		Delivery:           apigen.AppDelivery(a.Delivery),
	}
	if a.GRN.Organization != viewer.Identifier {
		return out
	}
	if r := a.Review; r != nil {
		out.Review = &apigen.AppReview{Number: r.Number, RequestsBotHosting: r.RequestsBotHosting,
			RequestedActions: append([]string{}, r.RequestedActions...)}
	}
	if a.RejectionReason != "" {
		out.RejectionReason = &a.RejectionReason
	}
	return out
}

func installationToAPI(i *app.Installation, botHosting bool) apigen.Installation {
	projects := make([]string, 0, len(i.Scope.Projects()))
	for _, p := range i.Scope.Projects() {
		projects = append(projects, p.String())
	}
	return apigen.Installation{
		Grn:         i.GRN.String(),
		OrgGrn:      i.Organization.String(),
		AppGrn:      i.App.String(),
		Incarnation: i.Incarnation,
		Projects:    projects,
		BotHosting:  botHosting,

		AcceptedActions: append([]string{}, i.AcceptedActions...),
		CreatedBy:       i.CreatedBy.String(),
		CreatedAt:       i.CreatedAt,
	}
}
