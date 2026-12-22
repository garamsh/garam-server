package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam/lib/errorx"
)

// errNoErrands answers every route of an errand (ADR-0395 decisions 9
// to 19): this garam has none, so each is not found, as a route an
// older garam does not know is. No task says `mayErrand` either, which
// is what a screen draws "Assign to my bot" from.
var errNoErrands = errorx.New(errorx.KindNotFound, "this garam has no errands")

func (s *Server) AssignTaskToMyBot(w http.ResponseWriter, _ *http.Request, _ apigen.Org, _ apigen.CoworkPageID) {
	writeError(w, errNoErrands)
}

func (s *Server) ReleaseTaskFromMyBot(w http.ResponseWriter, _ *http.Request, _ apigen.Org, _ apigen.CoworkPageID) {
	writeError(w, errNoErrands)
}

func (s *Server) ListMyErrands(w http.ResponseWriter, _ *http.Request, _ apigen.ListMyErrandsParams) {
	writeError(w, errNoErrands)
}

func (s *Server) GetMyErrand(w http.ResponseWriter, _ *http.Request, _ apigen.ErrandId) {
	writeError(w, errNoErrands)
}

func (s *Server) TakeMyErrand(w http.ResponseWriter, _ *http.Request, _ apigen.ErrandId) {
	writeError(w, errNoErrands)
}

func (s *Server) KeepMyErrandRun(w http.ResponseWriter, _ *http.Request, _ apigen.ErrandId) {
	writeError(w, errNoErrands)
}

func (s *Server) EndMyErrandRun(w http.ResponseWriter, _ *http.Request, _ apigen.ErrandId) {
	writeError(w, errNoErrands)
}

func (s *Server) RestartMyErrand(w http.ResponseWriter, _ *http.Request, _ apigen.ErrandId) {
	writeError(w, errNoErrands)
}

func (s *Server) AskMyOwner(w http.ResponseWriter, _ *http.Request, _ apigen.ErrandId) {
	writeError(w, errNoErrands)
}

func (s *Server) HandBackToMyOwner(w http.ResponseWriter, _ *http.Request, _ apigen.ErrandId) {
	writeError(w, errNoErrands)
}

func (s *Server) AnswerErrandQuestion(w http.ResponseWriter, _ *http.Request, _ apigen.ErrandId, _ apigen.QuestionId) {
	writeError(w, errNoErrands)
}
