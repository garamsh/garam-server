package api

import (
	"context"
	"encoding/json"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// declarationCall is what every declaration route reads before it
// acts: the instance's GRN, the caller authorized to read the instance
// on its installation, and to place a declaration on the instance
// where declare is set (iam:bot.place, ADR-0192 decision 10) of an
// instance whose installation hosts bots, and the declarations.
func (s *Server) declarationCall(r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug, declare bool) (grn.GRN, bot.DeclarationStore, error) {
	by := s.reader
	if declare {
		by = s.manager
	}
	stores, i, _, err := s.instanceInstallationCall(r, by, orgSlug, installationSlug, instanceSlug, org.ActionInstanceRead)
	if err != nil {
		return grn.GRN{}, nil, err
	}
	if declare {
		u, err := s.currentUser(r)
		if err == nil {
			err = s.restsOn(r, i.GRN)
		}
		if err != nil {
			return grn.GRN{}, nil, err
		}
		if err := s.authorizeOn(r, orgGRN(orgSlug), i.GRN, u, org.ActionBotPlace); err != nil {
			return grn.GRN{}, nil, err
		}
		asks, err := s.asksToHostBots(r, stores, i.Installation)
		if err != nil {
			return grn.GRN{}, nil, err
		}
		if err := bot.Hosts(r.Context(), s.decisions, i.Installation, asks); err != nil {
			return grn.GRN{}, nil, err
		}
	}
	if stores.declarations == nil {
		return grn.GRN{}, nil, errorx.New(errorx.KindUnavailable, "declarations are not configured")
	}
	return i.GRN, stores.declarations, nil
}

// asksToHostBots reads whether installation's app asks to host bots,
// which bot.Hosts requires whatever a permit grants.
func (s *Server) asksToHostBots(r *http.Request, stores *appStores, installation grn.GRN) (bool, error) {
	held, err := stores.records.GetInstallation(r.Context(), installation)
	if err != nil {
		return false, err
	}
	a, err := stores.records.GetApp(r.Context(), held.App)
	if err != nil {
		return false, err
	}
	return a.RequestsBotHosting, nil
}

// ListInstanceDeclarations answers the instance's live declarations.
func (s *Server) ListInstanceDeclarations(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug) {
	g, declarations, err := s.declarationCall(r, orgSlug, installationSlug, instanceSlug, false)
	if err != nil {
		writeError(w, err)
		return
	}
	list, err := declarations.ListDeclarations(r.Context(), g)
	if err != nil {
		writeError(w, err)
		return
	}
	report, err := s.instanceReport(r.Context(), g)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.DeclarationList{Declarations: make([]apigen.Declaration, 0, len(list))}
	for _, d := range list {
		out.Declarations = append(out.Declarations, declarationToAPI(d, report))
	}
	writeJSON(w, http.StatusOK, out)
}

// CreateInstanceDeclaration places a new declaration under an
// identifier garam draws.
func (s *Server) CreateInstanceDeclaration(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug) {
	s.declare(w, r, orgSlug, installationSlug, instanceSlug, "")
}

// PutInstanceDeclaration places a declaration under the identifier
// named, or its next generation.
func (s *Server) PutInstanceDeclaration(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug, id apigen.DeclarationID) {
	if err := bot.CheckDeclarationID(id); err != nil {
		writeError(w, err)
		return
	}
	s.declare(w, r, orgSlug, installationSlug, instanceSlug, id)
}

// declare writes the body's object under id, or a drawn identifier
// where id is empty, answering 201 for a declaration placed and 200
// for a next generation.
func (s *Server) declare(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug, id string) {
	g, declarations, err := s.declarationCall(r, orgSlug, installationSlug, instanceSlug, true)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.DeclarationWrite
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	creating, err := bot.IsNewDeclaration(r.Context(), declarations, g, id)
	if err != nil {
		writeError(w, err)
		return
	}
	object := body.Object
	if creating {
		// A new bot that names no engine is made with the server's, and
		// the declaration says so from then on (garam-server ADR-0437).
		if object, err = bot.WithDefaultHarness(object, s.defaultEngine()); err != nil {
			writeError(w, err)
			return
		}
		// An organization's new bot reaches its model by a key unless
		// it names a subscription (garam-bot ADR 0097 decision 4).
		if object, err = bot.WithDefaultAgentAuth(g, object); err != nil {
			writeError(w, err)
			return
		}
	}
	// A Bot's service is garam's to fill: a client names it (ADR-0431
	// decision 5).
	if object, err = bot.FillServices(r.Context(), s.cfg.Deployments, s.cfg.Installations, declarations,
		g, id, object); err != nil {
		writeError(w, err)
		return
	}
	// A cluster with definitions older than interface 1 release 0.15.0
	// would refuse the Bot (garam-bot ADR 0098), so garam writes it there
	// not at all.
	if bot.NamesPluginFields(object) {
		support, err := s.pluginSupport(r.Context(), s.apps, g)
		if err == nil {
			err = support.Check()
		}
		if err != nil {
			writeError(w, err)
			return
		}
	}
	// A Bot that reaches its model by a key names a model route its
	// cluster reported, for a model the route allows, and is not made
	// with none to use (garam ADR-0341). The routes are this instance's
	// alone, so another organization's are never among them. It is asked
	// of an object the declaration admits, so a malformed one is refused
	// as such first.
	routes := func(object json.RawMessage) error { return s.checkBotRoutes(r.Context(), g, object, creating) }
	// A Listed organization takes no new tool or service on a server its
	// bots do not reach (ADR-0431 decision 4). What is handed out leaves
	// such an entry out whatever is stored, so a change of the setting
	// that lands beside this write opens nothing.
	o, err := s.orgs.GetOrg(r.Context(), orgGRN(orgSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	reach := bot.Reach{Listed: o.BotInternet == org.BotInternetListed, Hosts: o.BotHosts, Own: s.cfg.OwnHosts}
	// A cluster of an earlier release refuses a Bot written now
	// (ADR-0431 decision 2).
	upToDate := func(object json.RawMessage) error {
		return bot.CheckClusterRelease(r.Context(), clusterReleases{records: s.apps.records, reports: s.apps.reports}, g, object)
	}
	d, created, err := bot.Declare(r.Context(), declarations, s.pluginResolver(), g, id, object, reach, upToDate, routes)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	s.writeDeclaration(w, r, status, g, d)
}

// GetInstanceDeclaration answers one live declaration.
func (s *Server) GetInstanceDeclaration(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug, id apigen.DeclarationID) {
	g, declarations, err := s.declarationCall(r, orgSlug, installationSlug, instanceSlug, false)
	if err != nil {
		writeError(w, err)
		return
	}
	if bot.CheckDeclarationID(id) != nil {
		writeError(w, bot.ErrDeclarationNotFound)
		return
	}
	d, err := declarations.GetDeclaration(r.Context(), g, id)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeDeclaration(w, r, http.StatusOK, g, d)
}

// DeleteInstanceDeclaration tombstones a declaration, which has the
// connector delete its object.
func (s *Server) DeleteInstanceDeclaration(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug, id apigen.DeclarationID, params apigen.DeleteInstanceDeclarationParams) {
	g, declarations, err := s.declarationCall(r, orgSlug, installationSlug, instanceSlug, true)
	if err == nil && params.DeleteEmail != nil && *params.DeleteEmail {
		// Deleting the bot and keeping the email it was asked to delete
		// would be the worse answer.
		err = agentemail.ErrKeepsEmail
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if bot.CheckDeclarationID(id) != nil {
		writeError(w, bot.ErrDeclarationNotFound)
		return
	}
	if _, err := declarations.Tombstone(r.Context(), g, id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// instanceReport is g's latest report, nil where it made none or the
// server keeps none.
func (s *Server) instanceReport(ctx context.Context, g grn.GRN) (*bot.Report, error) {
	if s.apps == nil || s.apps.reports == nil {
		return nil, nil
	}
	kept, err := s.apps.reports.LatestReport(ctx, g)
	return kept.Report, err
}

// writeDeclaration answers d, a declaration of g.
func (s *Server) writeDeclaration(w http.ResponseWriter, r *http.Request, status int, g grn.GRN, d bot.Declaration) {
	report, err := s.instanceReport(r.Context(), g)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, status, declarationToAPI(d, report))
}

// declarationToAPI is d, whose instance's latest report is r, nil for
// none.
func declarationToAPI(d bot.Declaration, r *bot.Report) apigen.Declaration {
	out := apigen.Declaration{
		Id:         d.ID,
		Instance:   d.Instance.String(),
		Generation: d.Generation,
		Object:     json.RawMessage(d.Object.JSON()),
		CreatedAt:  d.CreatedAt,
		UpdatedAt:  d.UpdatedAt,
	}
	if support, ok := bot.SkillSupportOf(json.RawMessage(d.Object.JSON()), r); ok {
		out.SkillSupport = &apigen.SkillSupport{
			State: apigen.SkillSupportState(support.State), Reason: optional(support.Reason),
		}
	}
	return out
}

// SetDeclaredBotLook records how a declared bot is drawn (ADR-0438),
// for whoever may write its declaration: iam:bot.place on its instance.
// The declaration itself is not written.
func (s *Server) SetDeclaredBotLook(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botID apigen.BotSlug) {
	u, stores, err := s.appCall(r, orgSlug, org.ActionBotRead)
	if err != nil {
		writeError(w, err)
		return
	}
	var req apigen.BotLook
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	look, err := lookFromAPI(&req)
	if err == nil {
		err = look.Check()
	}
	// A body with no colour is no look, and none cannot be kept.
	if err == nil && look.IsZero() {
		err = botlook.ErrInvalid
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if stores.declarations == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "declarations are not configured"))
		return
	}
	g := bot.BotGRN(orgSlug, botID)
	place, err := stores.declarations.PlaceOfDeclaredBot(r.Context(), orgGRN(orgSlug), g)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorizeOn(r, orgGRN(orgSlug), place, u, org.ActionBotPlace); err != nil {
		writeError(w, err)
		return
	}
	if err := stores.declarations.SetDeclaredBotLook(r.Context(), orgGRN(orgSlug), g, look); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, lookToAPI(look))
}
