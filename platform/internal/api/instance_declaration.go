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

// declarationCall is what every declaration route reads before it
// acts: the instance's GRN, the caller authorized to read the instance
// on its installation, and to place a declaration on the instance
// where declare is set (iam:bot.place, ADR-0192 decision 10) of an
// instance whose installation hosts bots, and the declarations.
func (s *Server) declarationCall(r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug, declare bool) (grn.GRN, bot.DeclarationStore, string, error) {
	stores, i, installation, err := s.instanceInstallationCall(r, orgSlug, installationSlug, instanceSlug, org.ActionInstanceRead)
	if err != nil {
		return grn.GRN{}, nil, "", err
	}
	var namespace string
	if declare {
		u, err := s.currentUser(r)
		if err != nil {
			return grn.GRN{}, nil, "", err
		}
		if err := s.authorizeOn(r, orgGRN(orgSlug), i.GRN, u, org.ActionBotPlace); err != nil {
			return grn.GRN{}, nil, "", err
		}
		if installation.IsDefaultCluster() {
			// The default cluster's connector applies a bot only in its
			// organization's namespace, so a declaration naming another
			// is refused here rather than reported conflict there.
			// A stored instance whose organization names no namespace is the
			// platform's fault, not the caller's.
			if namespace, err = grn.NamespaceOf(i.Organization.String()); err != nil {
				return grn.GRN{}, nil, "", errorx.Wrap(err,
					"the default instance's organization has no namespace", errorx.KindInternal)
			}
		}
		asks, err := s.asksToHostBots(r, stores, i.Installation)
		if err != nil {
			return grn.GRN{}, nil, "", err
		}
		if err := bot.Hosts(r.Context(), s.decisions, i.Installation, asks); err != nil {
			return grn.GRN{}, nil, "", err
		}
	}
	if stores.declarations == nil {
		return grn.GRN{}, nil, "", errorx.New(errorx.KindUnavailable, "declarations are not configured")
	}
	return i.GRN, stores.declarations, namespace, nil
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
	g, declarations, _, err := s.declarationCall(r, orgSlug, installationSlug, instanceSlug, false)
	if err != nil {
		writeError(w, err)
		return
	}
	list, err := declarations.ListDeclarations(r.Context(), g)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.DeclarationList{Declarations: make([]apigen.Declaration, 0, len(list))}
	for _, d := range list {
		out.Declarations = append(out.Declarations, declarationToAPI(d))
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
	g, declarations, namespace, err := s.declarationCall(r, orgSlug, installationSlug, instanceSlug, true)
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
		// An organization's new bot reaches its model by a key unless
		// it names a subscription (garam-bot ADR 0097 decision 4).
		if object, err = bot.WithDefaultAgentAuth(g, object); err != nil {
			writeError(w, err)
			return
		}
	}
	// A Bot on the default cluster that reaches its model by a key uses
	// a key of its own organization, for a model the key allows
	// (ADR-0307), and is not made with none to use.
	if namespace != "" && s.modelKeys != nil {
		if creating {
			if err := s.modelKeys.CheckNewBot(r.Context(), orgGRN(orgSlug), object); err != nil {
				writeError(w, err)
				return
			}
		}
		if err := s.modelKeys.CheckBot(r.Context(), orgGRN(orgSlug), object); err != nil {
			writeError(w, err)
			return
		}
	}
	// A cluster with definitions older than interface 1 release 0.15.0
	// would refuse the Bot (garam-bot ADR 0098), so garam writes it there
	// not at all.
	if bot.NamesPluginFields(object) {
		support, err := s.pluginSupport(r.Context(), s.apps.records, g)
		if err == nil {
			err = support.Check()
		}
		if err != nil {
			writeError(w, err)
			return
		}
	}
	d, created, err := bot.Declare(r.Context(), declarations, s.pluginResolver(), g, id, namespace, object)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, declarationToAPI(d))
}

// GetInstanceDeclaration answers one live declaration.
func (s *Server) GetInstanceDeclaration(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug, id apigen.DeclarationID) {
	g, declarations, _, err := s.declarationCall(r, orgSlug, installationSlug, instanceSlug, false)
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
	writeJSON(w, http.StatusOK, declarationToAPI(d))
}

// DeleteInstanceDeclaration tombstones a declaration, which has the
// connector delete its object.
func (s *Server) DeleteInstanceDeclaration(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug, id apigen.DeclarationID) {
	g, declarations, _, err := s.declarationCall(r, orgSlug, installationSlug, instanceSlug, true)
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

func declarationToAPI(d bot.Declaration) apigen.Declaration {
	return apigen.Declaration{
		Id:         d.ID,
		Instance:   d.Instance.String(),
		Generation: d.Generation,
		Object:     json.RawMessage(d.Object.JSON()),
		CreatedAt:  d.CreatedAt,
		UpdatedAt:  d.UpdatedAt,
	}
}
