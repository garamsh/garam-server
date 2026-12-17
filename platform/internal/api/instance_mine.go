package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The routes under /me/installations are a person's own cluster
// (ADR-0254): the person installs an app for themselves, creates
// instances of it and places declarations on them, the way an
// organization does under /orgs. The person is the session's and no one
// else; the person alone decides what they install and place, so no
// policy is asked, and what is checked is what an organization's route
// would check of the same record.

// ownerText is an owner as the API says it: empty where the record has
// none of that kind.
func ownerText(g grn.GRN) string {
	if g == (grn.GRN{}) {
		return ""
	}
	return g.String()
}

// optionalOwnerText is ownerText for a field the API leaves out.
func optionalOwnerText(g grn.GRN) *string {
	if g == (grn.GRN{}) {
		return nil
	}
	s := g.String()
	return &s
}

// myCall is what every route on a person's own installations reads
// before it acts: the session's person and the stores.
func (s *Server) myCall(r *http.Request) (*user.User, *appStores, app.PersonalStore, error) {
	if s.apps == nil {
		return nil, nil, nil, errorx.New(errorx.KindUnavailable, "apps are not configured")
	}
	personal, ok := s.apps.records.(app.PersonalStore)
	if !ok {
		return nil, nil, nil, errorx.New(errorx.KindUnavailable, "a person's installations are not configured")
	}
	u, err := s.currentUser(r)
	if err != nil {
		return nil, nil, nil, err
	}
	return u, s.apps, personal, nil
}

// myInstallationCall is myCall that also reads the person's
// installation under slug. The GRN is derived from the person, so an
// installation of another owner is not reachable by it and is answered
// 404, as one that is not there is.
func (s *Server) myInstallationCall(r *http.Request, slug apigen.InstallationSlug) (*user.User, *appStores, *app.Installation, error) {
	u, stores, _, err := s.myCall(r)
	if err != nil {
		return nil, nil, nil, err
	}
	g, err := app.PersonalInstallationGRN(u.GRN, slug)
	if err != nil {
		return nil, nil, nil, app.ErrInstallationNotFound
	}
	installation, err := stores.records.GetInstallation(r.Context(), g)
	if err != nil {
		return nil, nil, nil, err
	}
	if installation.User != u.GRN {
		return nil, nil, nil, app.ErrInstallationNotFound
	}
	return u, stores, installation, nil
}

// myInstanceCall is myInstallationCall that also reads the person's
// instance under slug. An instance of another installation is answered
// 404. Where change is set, an instance of the default cluster is
// answered 403, as garam runs it (ADR-0246 decision 2).
func (s *Server) myInstanceCall(r *http.Request, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug, change bool) (*appStores, *app.Instance, *app.Installation, error) {
	u, stores, installation, err := s.myInstallationCall(r, installationSlug)
	if err != nil {
		return nil, nil, nil, err
	}
	g, err := app.PersonalInstanceGRN(u.GRN, instanceSlug)
	if err != nil {
		return nil, nil, nil, app.ErrInstanceNotFound
	}
	i, err := stores.records.GetInstance(r.Context(), g)
	if err != nil {
		return nil, nil, nil, err
	}
	if i.Installation != installation.GRN {
		return nil, nil, nil, app.ErrInstanceNotFound
	}
	if change && installation.IsDefaultCluster() {
		return nil, nil, nil, app.ErrDefaultCluster
	}
	return stores, i, installation, nil
}

// personalBotHosting reports whether the person's installation hosts
// bots: its app asks to, which is the whole of it, as no permit holds
// it for a person's installation.
func personalBotHosting(r *http.Request, stores *appStores, installation *app.Installation) (bool, error) {
	a, err := stores.records.GetApp(r.Context(), installation.App)
	if err != nil {
		return false, err
	}
	return a.RequestsBotHosting, nil
}

// CreateMyInstallation installs an app for the session's person.
func (s *Server) CreateMyInstallation(w http.ResponseWriter, r *http.Request) {
	u, stores, _, err := s.myCall(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.MyInstallationCreation
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	a, err := visibleApp(r, stores, grn.GRN{}, body.App)
	if err != nil {
		writeError(w, err)
		return
	}
	installation, err := app.NewPersonalInstallation(u.GRN, a)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := a.Requestable(stores.declared); err != nil {
		writeError(w, err)
		return
	}
	created, err := stores.records.CreateInstallation(r.Context(), installation)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, installationToAPI(created, a.RequestsBotHosting))
}

// ListMyInstallations answers the person's installations.
func (s *Server) ListMyInstallations(w http.ResponseWriter, r *http.Request) {
	u, stores, personal, err := s.myCall(r)
	if err != nil {
		writeError(w, err)
		return
	}
	installations, err := personal.ListUserInstallations(r.Context(), u.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]apigen.Installation, 0, len(installations))
	for _, i := range installations {
		hosting, err := personalBotHosting(r, stores, i)
		if err != nil {
			writeError(w, err)
			return
		}
		out = append(out, installationToAPI(i, hosting))
	}
	writeJSON(w, http.StatusOK, out)
}

// GetMyInstallation answers one of the person's installations.
func (s *Server) GetMyInstallation(w http.ResponseWriter, r *http.Request, installationSlug apigen.InstallationSlug) {
	_, stores, installation, err := s.myInstallationCall(r, installationSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	hosting, err := personalBotHosting(r, stores, installation)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, installationToAPI(installation, hosting))
}

// DeleteMyInstallation uninstalls the person's installation with its
// instances, their keys and tokens.
func (s *Server) DeleteMyInstallation(w http.ResponseWriter, r *http.Request, installationSlug apigen.InstallationSlug) {
	u, stores, installation, err := s.myInstallationCall(r, installationSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	if installation.IsDefaultCluster() {
		writeError(w, app.ErrDefaultCluster)
		return
	}
	if _, err := s.lifecycle(stores).Uninstall(r.Context(), u.GRN, installation); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CreateMyInstance records an instance of the person's installation
// and answers its registration token.
func (s *Server) CreateMyInstance(w http.ResponseWriter, r *http.Request, installationSlug apigen.InstallationSlug) {
	u, stores, installation, err := s.myInstallationCall(r, installationSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	if installation.IsDefaultCluster() {
		writeError(w, app.ErrDefaultCluster)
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
	registration, err := issueRegistration(r, stores, created.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, apigen.CreatedInstance{Instance: instanceToAPI(created, installation), Registration: registration})
}

// ListMyInstances lists the instances of the person's installation.
func (s *Server) ListMyInstances(w http.ResponseWriter, r *http.Request, installationSlug apigen.InstallationSlug) {
	_, stores, installation, err := s.myInstallationCall(r, installationSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	instances, err := stores.records.ListInstances(r.Context(), installation.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]apigen.Instance, 0, len(instances))
	for _, i := range instances {
		out = append(out, instanceToAPI(i, installation))
	}
	writeJSON(w, http.StatusOK, out)
}

// GetMyInstance answers one of the person's instances.
func (s *Server) GetMyInstance(w http.ResponseWriter, r *http.Request, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug) {
	_, i, installation, err := s.myInstanceCall(r, installationSlug, instanceSlug, false)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, instanceToAPI(i, installation))
}

// DeleteMyInstance removes the person's instance, which is what it
// authenticates as.
func (s *Server) DeleteMyInstance(w http.ResponseWriter, r *http.Request, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug) {
	stores, i, _, err := s.myInstanceCall(r, installationSlug, instanceSlug, true)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := stores.records.DeleteInstance(r.Context(), i.GRN); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ReissueMyInstanceRegistrationToken answers a new registration token,
// spending any the instance held.
func (s *Server) ReissueMyInstanceRegistrationToken(w http.ResponseWriter, r *http.Request, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug) {
	stores, i, _, err := s.myInstanceCall(r, installationSlug, instanceSlug, true)
	if err != nil {
		writeError(w, err)
		return
	}
	registration, err := issueRegistration(r, stores, i.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, registration)
}

// myDeclarationCall is what every declaration route on the person's
// instance reads before it acts: the instance's GRN and the
// declarations. Placing needs an installation whose app hosts bots. The
// namespace is empty: a cluster the person registered is theirs whole,
// and accepts an object in any (ADR-0254 decision 4).
func (s *Server) myDeclarationCall(r *http.Request, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug, declare bool) (grn.GRN, bot.DeclarationStore, string, error) {
	stores, i, installation, err := s.myInstanceCall(r, installationSlug, instanceSlug, false)
	if err != nil {
		return grn.GRN{}, nil, "", err
	}
	var namespace string
	if declare {
		hosting, err := personalBotHosting(r, stores, installation)
		if err != nil {
			return grn.GRN{}, nil, "", err
		}
		if !hosting {
			return grn.GRN{}, nil, "", bot.ErrNotHosting
		}
		if installation.IsDefaultCluster() {
			// garam's cluster applies a person's object in their
			// namespace alone, whichever route placed it (ADR-0250
			// decision 3).
			if namespace, err = grn.NamespaceOf(i.User.String()); err != nil {
				return grn.GRN{}, nil, "", errorx.Wrap(err,
					"the person has no namespace on the default cluster", errorx.KindInternal)
			}
		}
	}
	if stores.declarations == nil {
		return grn.GRN{}, nil, "", errorx.New(errorx.KindUnavailable, "declarations are not configured")
	}
	return i.GRN, stores.declarations, namespace, nil
}

// ListMyInstanceDeclarations answers the live declarations on the
// person's instance.
func (s *Server) ListMyInstanceDeclarations(w http.ResponseWriter, r *http.Request, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug) {
	g, declarations, _, err := s.myDeclarationCall(r, installationSlug, instanceSlug, false)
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

// CreateMyInstanceDeclaration places a declaration under an identifier
// garam draws.
func (s *Server) CreateMyInstanceDeclaration(w http.ResponseWriter, r *http.Request, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug) {
	s.declareOnMine(w, r, installationSlug, instanceSlug, "")
}

// PutMyInstanceDeclaration places a declaration under the identifier
// named, or its next generation.
func (s *Server) PutMyInstanceDeclaration(w http.ResponseWriter, r *http.Request, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug, id apigen.DeclarationID) {
	if err := bot.CheckDeclarationID(id); err != nil {
		writeError(w, err)
		return
	}
	s.declareOnMine(w, r, installationSlug, instanceSlug, id)
}

func (s *Server) declareOnMine(w http.ResponseWriter, r *http.Request, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug, id string) {
	g, declarations, namespace, err := s.myDeclarationCall(r, installationSlug, instanceSlug, true)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.DeclarationWrite
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	d, created, err := bot.Declare(r.Context(), declarations, g, id, namespace, body.Object)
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

// GetMyInstanceDeclaration answers one live declaration.
func (s *Server) GetMyInstanceDeclaration(w http.ResponseWriter, r *http.Request, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug, id apigen.DeclarationID) {
	g, declarations, _, err := s.myDeclarationCall(r, installationSlug, instanceSlug, false)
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

// DeleteMyInstanceDeclaration tombstones a declaration.
func (s *Server) DeleteMyInstanceDeclaration(w http.ResponseWriter, r *http.Request, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug, id apigen.DeclarationID) {
	g, declarations, _, err := s.myDeclarationCall(r, installationSlug, instanceSlug, false)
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
