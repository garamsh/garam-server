package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// personalCall is what every route on a person's own default-cluster
// instance reads before it acts: the instance's GRN, the declarations,
// and the namespace the person's bots are declared in (ADR-0250). The
// person is the session's and no one else, and the person alone decides
// what is placed on their own instance, so no policy is asked. Where
// place is set the instance is written on first use; otherwise a person
// with no instance yet has no GRN, which is the zero value.
func (s *Server) personalCall(r *http.Request, place bool) (grn.GRN, bot.DeclarationStore, string, error) {
	if s.apps == nil {
		return grn.GRN{}, nil, "", errorx.New(errorx.KindUnavailable, "apps are not configured")
	}
	personal, ok := s.apps.records.(app.PersonalStore)
	if !ok || s.apps.declarations == nil {
		return grn.GRN{}, nil, "", errorx.New(errorx.KindUnavailable, "declarations are not configured")
	}
	u, err := s.currentUser(r)
	if err != nil {
		return grn.GRN{}, nil, "", err
	}
	namespace, err := grn.NamespaceOf(u.GRN.String())
	if err != nil {
		return grn.GRN{}, nil, "", errorx.Wrap(err,
			"the person has no namespace on the default cluster", errorx.KindFailedPrecondition)
	}
	var i *app.Instance
	if place {
		i, err = personal.EnsurePersonalDefaultInstance(r.Context(), u.GRN)
	} else {
		i, err = personal.PersonalDefaultInstance(r.Context(), u.GRN)
	}
	missing := errorx.IsKind(err, errorx.KindNotFound)
	if missing && !place {
		return grn.GRN{}, s.apps.declarations, namespace, nil
	}
	// A write is never placed on no instance: where the ensure answers
	// none (no default-cluster app, no user row), it is the platform's
	// fault and not a missing resource of the caller's.
	if missing || err == nil && (i == nil || i.GRN == (grn.GRN{})) {
		return grn.GRN{}, nil, "", errorx.New(errorx.KindInternal,
			"the person's default-cluster instance could not be written")
	}
	if err != nil {
		return grn.GRN{}, nil, "", err
	}
	return i.GRN, s.apps.declarations, namespace, nil
}

// ListMyDeclarations answers the declarations on the person's own
// instance, none where they have no instance yet.
func (s *Server) ListMyDeclarations(w http.ResponseWriter, r *http.Request) {
	g, declarations, _, err := s.personalCall(r, false)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.DeclarationList{Declarations: []apigen.Declaration{}}
	if g != (grn.GRN{}) {
		list, err := declarations.ListDeclarations(r.Context(), g)
		if err != nil {
			writeError(w, err)
			return
		}
		for _, d := range list {
			out.Declarations = append(out.Declarations, declarationToAPI(d))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// CreateMyDeclaration places a declaration on the person's own
// instance under an identifier garam draws.
func (s *Server) CreateMyDeclaration(w http.ResponseWriter, r *http.Request) {
	s.declareMine(w, r, "")
}

// PutMyDeclaration places a declaration on the person's own instance
// under the identifier named, or its next generation.
func (s *Server) PutMyDeclaration(w http.ResponseWriter, r *http.Request, id apigen.DeclarationID) {
	if err := bot.CheckDeclarationID(id); err != nil {
		writeError(w, err)
		return
	}
	s.declareMine(w, r, id)
}

func (s *Server) declareMine(w http.ResponseWriter, r *http.Request, id string) {
	g, declarations, namespace, err := s.personalCall(r, true)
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

// GetMyDeclaration answers one live declaration on the person's own
// instance.
func (s *Server) GetMyDeclaration(w http.ResponseWriter, r *http.Request, id apigen.DeclarationID) {
	g, declarations, _, err := s.personalCall(r, false)
	if err != nil {
		writeError(w, err)
		return
	}
	if g == (grn.GRN{}) || bot.CheckDeclarationID(id) != nil {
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

// DeleteMyDeclaration tombstones a declaration on the person's own
// instance.
func (s *Server) DeleteMyDeclaration(w http.ResponseWriter, r *http.Request, id apigen.DeclarationID) {
	g, declarations, _, err := s.personalCall(r, false)
	if err != nil {
		writeError(w, err)
		return
	}
	if g == (grn.GRN{}) || bot.CheckDeclarationID(id) != nil {
		writeError(w, bot.ErrDeclarationNotFound)
		return
	}
	if _, err := declarations.Tombstone(r.Context(), g, id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
