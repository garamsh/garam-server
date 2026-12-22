package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
)

// The operations of the pinned specification this server does not serve
// yet: tasks (garam ADR-0377) and a change of one's own password. Each
// answers as a path with no route does, which is how a client tells a
// server that does not know one.

func unserved(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }

// ListMyCoworkTasks is not served.
func (s *Server) ListMyCoworkTasks(w http.ResponseWriter, r *http.Request, _ apigen.ListMyCoworkTasksParams) {
	unserved(w, r)
}

// ListMyDoneCoworkTasks is not served.
func (s *Server) ListMyDoneCoworkTasks(w http.ResponseWriter, r *http.Request, _ apigen.ListMyDoneCoworkTasksParams) {
	unserved(w, r)
}

// ChangeMyPassword is not served.
func (s *Server) ChangeMyPassword(w http.ResponseWriter, r *http.Request) {
	unserved(w, r)
}

// ListCoworkQuestions is not served.
func (s *Server) ListCoworkQuestions(w http.ResponseWriter, r *http.Request, _ apigen.Org, _ apigen.CoworkPageID) {
	unserved(w, r)
}

// AnswerCoworkQuestion is not served.
func (s *Server) AnswerCoworkQuestion(w http.ResponseWriter, r *http.Request, _ apigen.Org, _ apigen.CoworkPageID, _ apigen.QuestionId) {
	unserved(w, r)
}

// WithdrawCoworkQuestion is not served.
func (s *Server) WithdrawCoworkQuestion(w http.ResponseWriter, r *http.Request, _ apigen.Org, _ apigen.CoworkPageID, _ apigen.QuestionId) {
	unserved(w, r)
}

// GetCoworkTask is not served.
func (s *Server) GetCoworkTask(w http.ResponseWriter, r *http.Request, _ apigen.Org, _ apigen.CoworkPageID) {
	unserved(w, r)
}

// ResumeCoworkTask is not served.
func (s *Server) ResumeCoworkTask(w http.ResponseWriter, r *http.Request, _ apigen.Org, _ apigen.CoworkPageID) {
	unserved(w, r)
}

// DeferCoworkTask is not served.
func (s *Server) DeferCoworkTask(w http.ResponseWriter, r *http.Request, _ apigen.Org, _ apigen.CoworkPageID) {
	unserved(w, r)
}

// ListCoworkTaskMoves is not served.
func (s *Server) ListCoworkTaskMoves(w http.ResponseWriter, r *http.Request, _ apigen.Org, _ apigen.CoworkPageID, _ apigen.ListCoworkTaskMovesParams) {
	unserved(w, r)
}

// MoveCoworkTask is not served.
func (s *Server) MoveCoworkTask(w http.ResponseWriter, r *http.Request, _ apigen.Org, _ apigen.CoworkPageID) {
	unserved(w, r)
}

// ListCoworkPageTasks is not served.
func (s *Server) ListCoworkPageTasks(w http.ResponseWriter, r *http.Request, _ apigen.Org, _ apigen.CoworkPageID) {
	unserved(w, r)
}

// CreateCoworkTask is not served.
func (s *Server) CreateCoworkTask(w http.ResponseWriter, r *http.Request, _ apigen.Org) {
	unserved(w, r)
}

// ListBotCoworkTasks is not served.
func (s *Server) ListBotCoworkTasks(w http.ResponseWriter, r *http.Request, _ apigen.Org, _ apigen.RegisteredBotSlug, _ apigen.ListBotCoworkTasksParams) {
	unserved(w, r)
}
