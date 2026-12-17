package api

import (
	"net/http"
	"time"
	"uuid"

	openapi_types "github.com/oapi-codegen/runtime/types"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithdrawBotEnrollment withdraws an approval no host has spent.
func (s *Server) WithdrawBotEnrollment(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, enrollmentID openapi_types.UUID) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.standalone.Withdraw(r.Context(), u.GRN, orgGRN(orgSlug), bot.EnrollmentID(enrollmentID)); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RevokeBotSupervisor ends a standalone host's supervisor and the
// activation its bot runs under. It waits for the supervisor's
// delete in the policy service (ADR-0164), which a repeat of an
// ended registration finds delivered already.
func (s *Server) RevokeBotSupervisor(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, supervisorSlug string) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	supervisor, err := grn.Parse(grn.New(orgSlug, bot.ServiceTypeSupervisor, supervisorSlug).String())
	if err != nil {
		writeError(w, errorx.Wrap(err, "supervisor", errorx.KindInvalidArgument))
		return
	}
	if err := s.standalone.Revoke(r.Context(), u.GRN, orgGRN(orgSlug), supervisor); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), orgGRN(orgSlug).String(),
		policyfeed.Entity{Type: policyfeed.SupervisorType, ID: supervisor.String()}); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListBotEnrollments pages the organization's standalone approvals
// in every state. Authorization is the service's iam:bot.read,
// decided from current state as the writes beside it are. No secret,
// hash, fingerprint or certificate reaches the answer: the summary the
// store reads carries none.
func (s *Server) ListBotEnrollments(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListBotEnrollmentsParams) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, listfilter.MaxPageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	enrollments, err := s.standalone.ListEnrollments(r.Context(), u.GRN, orgGRN(orgSlug), p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	enrollments, next := listfilter.Cut(enrollments, p, func(e bot.EnrollmentSummary) listfilter.Cursor {
		return listfilter.At(e.CreatedAt, uuid.UUID(e.ID).String())
	})
	now := time.Now()
	out := apigen.BotEnrollmentPage{Enrollments: make([]apigen.BotEnrollmentListing, 0, len(enrollments)), NextPageToken: next}
	for _, e := range enrollments {
		out.Enrollments = append(out.Enrollments, enrollmentListingToAPI(e, now))
	}
	writeJSON(w, http.StatusOK, out)
}

func enrollmentListingToAPI(e bot.EnrollmentSummary, now time.Time) apigen.BotEnrollmentListing {
	out := apigen.BotEnrollmentListing{
		Id: openapi_types.UUID(e.ID), Placement: apigen.BotEnrollmentListingPlacement(e.Placement),
		State: apigen.BotEnrollmentListingState(e.State(now)), BotGrn: e.Bot.String(),
		SupervisorGrn: e.Supervisor.String(), HostName: string(e.HostName), ApprovedBy: e.ApprovedBy.String(),
		CreatedAt: e.CreatedAt.UTC(), ExpiresAt: e.ExpiresAt.UTC(),
		SpentAt: utcOf(e.SpentAt), WithdrawnAt: utcOf(e.WithdrawnAt),
	}
	if e.SpentAt != nil {
		epoch := e.Epoch
		out.Epoch = &epoch
	}
	if r := e.Replaces; r != nil {
		out.Replaces = &apigen.BotEnrollmentReplacement{BotGrn: r.Bot.String(), AssigneeGrn: r.Assignee.String(), Epoch: r.Epoch}
	}
	return out
}

// ListBotSupervisors pages the organization's supervisor
// registrations, active and revoked. Authorization is
// ListBotEnrollments'; no serial, certificate or credential reaches
// the answer.
func (s *Server) ListBotSupervisors(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListBotSupervisorsParams) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, listfilter.MaxPageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	supervisors, err := s.standalone.ListSupervisors(r.Context(), u.GRN, orgGRN(orgSlug), p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	supervisors, next := listfilter.Cut(supervisors, p, func(sv bot.SupervisorSummary) listfilter.Cursor {
		return listfilter.At(sv.RegisteredAt, sv.GRN.String())
	})
	out := apigen.BotSupervisorPage{Supervisors: make([]apigen.BotSupervisor, 0, len(supervisors)), NextPageToken: next}
	for _, sv := range supervisors {
		state := apigen.SupervisorActive
		if sv.EndedAt != nil {
			state = apigen.SupervisorRevoked
		}
		listed := apigen.BotSupervisor{
			Grn: sv.GRN.String(), BotGrn: sv.Bot.String(), EnrollmentId: openapi_types.UUID(sv.Enrollment),
			Placement: apigen.BotSupervisorPlacement(sv.Placement), State: state, HostName: string(sv.HostName),
			Epoch: sv.Epoch, RegisteredAt: sv.RegisteredAt.UTC(), EndedAt: utcOf(sv.EndedAt),
			LastActivatedAt: utcOf(sv.LastActivatedAt), Isolation: apigen.BotSupervisorIsolation(sv.Isolation),
		}
		out.Supervisors = append(out.Supervisors, listed)
	}
	writeJSON(w, http.StatusOK, out)
}

// utcOf renders an optional time in UTC.
func utcOf(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}
