package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
)

// The operations of the pinned specification this server does not serve
// yet: a comment held to a page's words (garam ADR-0379) and a change of
// one's own password. Each answers as a path with no route does, which
// is how a client tells a server that does not know one.

func unserved(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }

// ListCoworkCopyComments is not served.
func (s *Server) ListCoworkCopyComments(w http.ResponseWriter, r *http.Request, _ apigen.CoworkCopySource, _ apigen.ListCoworkCopyCommentsParams) {
	unserved(w, r)
}

// DeleteCoworkCopyComment is not served.
func (s *Server) DeleteCoworkCopyComment(w http.ResponseWriter, r *http.Request, _ apigen.CoworkCopySource, _ apigen.CoworkCommentID) {
	unserved(w, r)
}

// ChangeCoworkCopyComment is not served.
func (s *Server) ChangeCoworkCopyComment(w http.ResponseWriter, r *http.Request, _ apigen.CoworkCopySource, _ apigen.CoworkCommentID) {
	unserved(w, r)
}

// ListCoworkSharedPageComments is not served.
func (s *Server) ListCoworkSharedPageComments(w http.ResponseWriter, r *http.Request, _ apigen.CoworkShareID, _ apigen.ListCoworkSharedPageCommentsParams) {
	unserved(w, r)
}

// DeleteCoworkSharedPageComment is not served.
func (s *Server) DeleteCoworkSharedPageComment(w http.ResponseWriter, r *http.Request, _ apigen.CoworkShareID, _ apigen.CoworkCommentID) {
	unserved(w, r)
}

// ChangeCoworkSharedPageComment is not served.
func (s *Server) ChangeCoworkSharedPageComment(w http.ResponseWriter, r *http.Request, _ apigen.CoworkShareID, _ apigen.CoworkCommentID) {
	unserved(w, r)
}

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

// DeleteCoworkComment is not served.
func (s *Server) DeleteCoworkComment(w http.ResponseWriter, r *http.Request, _ apigen.Org, _ apigen.CoworkNodeID, _ apigen.CoworkCommentID) {
	unserved(w, r)
}

// ChangeCoworkComment is not served.
func (s *Server) ChangeCoworkComment(w http.ResponseWriter, r *http.Request, _ apigen.Org, _ apigen.CoworkNodeID, _ apigen.CoworkCommentID) {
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

// ListBotCoworkSharedPageComments is not served.
func (s *Server) ListBotCoworkSharedPageComments(w http.ResponseWriter, r *http.Request, _ apigen.Org, _ apigen.RegisteredBotSlug, _ apigen.CoworkShareID, _ apigen.ListBotCoworkSharedPageCommentsParams) {
	unserved(w, r)
}

// DeleteBotCoworkSharedPageComment is not served.
func (s *Server) DeleteBotCoworkSharedPageComment(w http.ResponseWriter, r *http.Request, _ apigen.Org, _ apigen.RegisteredBotSlug, _ apigen.CoworkShareID, _ apigen.CoworkCommentID) {
	unserved(w, r)
}

// ChangeBotCoworkSharedPageComment is not served.
func (s *Server) ChangeBotCoworkSharedPageComment(w http.ResponseWriter, r *http.Request, _ apigen.Org, _ apigen.RegisteredBotSlug, _ apigen.CoworkShareID, _ apigen.CoworkCommentID) {
	unserved(w, r)
}

// ListBotCoworkTasks is not served.
func (s *Server) ListBotCoworkTasks(w http.ResponseWriter, r *http.Request, _ apigen.Org, _ apigen.RegisteredBotSlug, _ apigen.ListBotCoworkTasksParams) {
	unserved(w, r)
}
