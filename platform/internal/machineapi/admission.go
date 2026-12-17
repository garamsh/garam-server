package machineapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	openapi_types "github.com/oapi-codegen/runtime/types"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/wire"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// admissionReasons is the closed set of reasons agent-enrollment.v1
// names on its refusals (ADR-0102). A refusal outside it carries none.
var admissionReasons = []struct {
	err    error
	reason string
}{
	{bot.ErrApprovalBindingConflict, "binding_conflict"},
	{bot.ErrApprovalSpent, "approval_spent"},
	{bot.ErrAdmissionSuperseded, "superseded"},
	{bot.ErrDirectPlacementRequiresAdministratorApproval, "direct_placement_gated"},
}

// PrepareBotEnrollment records the hosted control service's approval
// of one admission under a member's iam:bot.create reference, or a
// replacement under an iam:bot.replace one, the first stage of
// agent-enrollment.v1 (ADR-0102, ADR-0107).
func (s *Server) PrepareBotEnrollment(w http.ResponseWriter, r *http.Request, params machinegen.PrepareBotEnrollmentParams) {
	r, cancel := lifecycleBudget(r)
	defer cancel()
	caller, binding, ok := s.admissionParties(w, r, params.BotEnrollmentContractVersion)
	if !ok {
		return
	}
	approval, created, err := s.admissions.Prepare(r.Context(), caller, binding)
	if err != nil {
		writeAdmissionError(w, r, err)
		return
	}
	b := approval.Binding
	answer := machinegen.BotEnrollmentApproval{
		ApprovalId: openapi_types.UUID(approval.ID), RequestId: string(b.RequestID),
		Placement: machinegen.BotEnrollmentApprovalPlacement(b.Placement), Assignee: b.Assignee.String(),
		OperationRef: b.OperationRef,
	}
	if r := b.Replaces; r != nil {
		answer.Replaces = &machinegen.BotEnrollmentReplacement{
			Bot: r.Bot.String(), ExpectedAssignee: r.Assignee.String(), ExpectedEpoch: strconv.Itoa(r.Epoch),
		}
	}
	if n := b.Name; n != nil {
		name := string(*n)
		answer.Name = &name
	}
	writeJSON(w, createdOrReplayed(created), answer)
}

// AdmitBotEnrollment admits the bot an approval binds, fenced and
// with no active generation, the second stage of agent-enrollment.v1:
// a new bot, or the move of an existing one a replacement binds.
// The assignee then delivers its tokens with mintBotAccessToken.
func (s *Server) AdmitBotEnrollment(w http.ResponseWriter, r *http.Request, approvalID machinegen.ApprovalId, params machinegen.AdmitBotEnrollmentParams) {
	r, cancel := lifecycleBudget(r)
	defer cancel()
	caller, binding, ok := s.admissionParties(w, r, params.BotEnrollmentContractVersion)
	if !ok {
		return
	}
	id, err := bot.ParseApprovalID(approvalID)
	if err != nil {
		writeError(w, err)
		return
	}
	approval, created, err := s.admissions.Admit(r.Context(), caller, id, binding)
	if err != nil {
		writeAdmissionError(w, r, err)
		return
	}
	c := approval.Admitted
	// A new bot raises its mark. A replacement moves a bot that
	// exists, which raises none of the bot's, and when the assignee
	// it replaces is a supervisor the move changes what that supervisor
	// holds (ADR-0164), so it waits for that mark alone.
	if err := s.awaitMarks(r.Context(), admissionMarks(approval)...); err != nil {
		writeError(w, withinBudget(r, err))
		return
	}
	writeJSON(w, createdOrReplayed(created), machinegen.BotAdmission{
		Grn: c.Bot.String(), Placement: machinegen.BotAdmissionPlacement(approval.Binding.Placement),
		Assignee: c.Controller.String(), Epoch: strconv.Itoa(c.Epoch), Lineage: openapi_types.UUID(c.Lineage),
		Mode: machinegen.BotAdmissionModeFenced, CredentialDelivery: machinegen.MintBotAccessToken,
	})
}

// admissionMarks are the marks an admission raised that its answer
// waits for: the bot's when it is new, and the replaced assignee's
// when that is a supervisor.
func admissionMarks(approval *bot.EnrollmentApproval) []policyfeed.Entity {
	r := approval.Binding.Replaces
	switch {
	case r == nil:
		return []policyfeed.Entity{botMark(approval.Admitted.Bot)}
	case r.Assignee.ServiceType == bot.ServiceTypeSupervisor:
		return []policyfeed.Entity{supervisorMark(r.Assignee)}
	}
	return nil
}

// admissionParties stamps agent-enrollment.v1 on the answer and
// answers the caller and the binding its body carries, once the
// request names that value, presents a token and its caller is still
// registered; it writes the refusal itself otherwise. The contract
// takes no certificate.
func (s *Server) admissionParties(w http.ResponseWriter, r *http.Request, version string) (grn.GRN, bot.EnrollmentBinding, bool) {
	w.Header().Set(operator.ContractVersionHeader, bot.AdmissionContractVersion)
	if version != bot.AdmissionContractVersion {
		writeError(w, bot.ErrUnsupportedAdmissionContract)
		return grn.GRN{}, bot.EnrollmentBinding{}, false
	}
	identity, ok := identityOf(w, r)
	if !ok {
		return grn.GRN{}, bot.EnrollmentBinding{}, false
	}
	if !s.recheck(w, r, identity) {
		return grn.GRN{}, bot.EnrollmentBinding{}, false
	}
	var body machinegen.BotEnrollmentBinding
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, errorx.Wrap(err, "bot enrollment", errorx.KindInvalidArgument))
		return grn.GRN{}, bot.EnrollmentBinding{}, false
	}
	binding, err := bindingOf(body)
	if err != nil {
		writeError(w, err)
		return grn.GRN{}, bot.EnrollmentBinding{}, false
	}
	return identity.GRN(), binding, true
}

// bindingOf parses an agent-enrollment.v1 body.
func bindingOf(body machinegen.BotEnrollmentBinding) (bot.EnrollmentBinding, error) {
	requestID, err := bot.ParseRequestID(body.RequestId)
	if err != nil {
		return bot.EnrollmentBinding{}, err
	}
	placement, err := bot.ParsePlacement(string(body.Placement))
	if err != nil {
		return bot.EnrollmentBinding{}, err
	}
	assignee, err := grn.Parse(body.Assignee)
	if err != nil {
		return bot.EnrollmentBinding{}, errorx.Wrap(err, "assignee", errorx.KindInvalidArgument)
	}
	name, err := optionalName(body.Name)
	if err != nil {
		return bot.EnrollmentBinding{}, err
	}
	b := bot.EnrollmentBinding{
		RequestID: requestID, Placement: placement, Assignee: assignee, OperationRef: body.OperationRef, Name: name,
	}
	if r := body.Replaces; r != nil {
		replaced, err := grn.Parse(r.Bot)
		if err != nil {
			return bot.EnrollmentBinding{}, errorx.Wrap(err, "replaced bot", errorx.KindInvalidArgument)
		}
		expected, err := grn.Parse(r.ExpectedAssignee)
		if err != nil {
			return bot.EnrollmentBinding{}, errorx.Wrap(err, "expected assignee", errorx.KindInvalidArgument)
		}
		epoch, err := parseEpoch(r.ExpectedEpoch)
		if err != nil {
			return bot.EnrollmentBinding{}, err
		}
		b.Replaces = &bot.Replacement{Bot: replaced, Assignee: expected, Epoch: epoch}
	}
	return b, nil
}

// writeAdmissionError answers a refusal with the reason its contract
// names for it, and every other refusal at its kind's status.
func writeAdmissionError(w http.ResponseWriter, r *http.Request, err error) {
	err = withinBudget(r, err)
	for _, c := range admissionReasons {
		if errors.Is(err, c.err) {
			writeErrorReason(w, wire.StatusOf(errorx.KindOf(err)), err, c.reason)
			return
		}
	}
	writeError(w, err)
}
