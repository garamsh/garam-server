package api

import (
	"net/http"
	"strings"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/garamsh/garam/lib/errorx"
	apigen "github.com/garamsh/garam/platform/api"
	"github.com/garamsh/garam/platform/internal/agent"
	"github.com/garamsh/garam/platform/internal/policyfeed"
)

// HostBotCreationRequest approves the signed-in person's PC as the host
// of the bot an accepted request of theirs created (ADR-0315). Their
// acceptance is the approval, so no role is asked; the service reads
// the request and the membership from current state. The machine
// listener the PC spends it on is the one whose token endpoint the
// deployment configured (ADR-0102), which an operator's key names too.
func (s *Server) HostBotCreationRequest(w http.ResponseWriter, r *http.Request, id apigen.BotCreationRequestID) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotCreationHostApproval
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	requestID, err := agent.ParseRequestID(body.RequestId)
	if err != nil {
		writeError(w, err)
		return
	}
	hostName, err := agent.ParseName(body.HostName)
	if err != nil {
		writeError(w, err)
		return
	}
	secret, err := parseSHA256(body.SecretSha256)
	if err != nil {
		writeError(w, errorx.Wrap(err, "secretSha256"))
		return
	}
	enrollmentURL, ok := strings.CutSuffix(s.cfg.TokenURL, "/oauth/token")
	if !ok {
		writeError(w, errorx.New(errorx.KindUnavailable, "this deployment names no machine listener to enroll with"))
		return
	}
	e, created, err := s.standalone.Host(r.Context(), agent.HostInput{
		Actor: u.GRN, BotRequest: id, RequestID: requestID, HostName: hostName,
		ExpiresAt: body.ExpiresAt, SecretSHA256: secret,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, apigen.BotCreationHostEnrollment{
		Id: openapi_types.UUID(e.ID), AgentGrn: e.Agent.String(), SupervisorGrn: e.Supervisor.String(),
		HostName: string(e.HostName), ExpiresAt: e.ExpiresAt.UTC(), Spent: e.Spent != nil,
		EnrollmentUrl: enrollmentURL + "/agent-enrollments",
	})
}

// UnhostBotCreationRequest gives the bot back: the supervisor the
// person's approval registered is revoked and the bot stays the
// organization's, held by no host. It waits for the supervisor's delete
// in the policy service, as revokeAgentSupervisor does (ADR-0164).
func (s *Server) UnhostBotCreationRequest(w http.ResponseWriter, r *http.Request, id apigen.BotCreationRequestID) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	supervisor, err := s.standalone.Unhost(r.Context(), u.GRN, id)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), orgGRN(supervisor.Organization).String(),
		policyfeed.Entity{Type: policyfeed.SupervisorType, ID: supervisor.String()}); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetBotCreationRequestHostIsolation records how the person's PC
// isolates the bot it hosts, which the organization reads in its
// supervisor list (ADR-0315).
func (s *Server) SetBotCreationRequestHostIsolation(w http.ResponseWriter, r *http.Request, id apigen.BotCreationRequestID) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotIsolationBody
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	isolation, err := agent.ParseIsolation(string(body.Isolation))
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.standalone.SetHostIsolation(r.Context(), u.GRN, id, isolation); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
