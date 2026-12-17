package machineapi

import (
	"encoding/json"
	"net/http"
	"strconv"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// CreateManagedBot creates a bot assigned to a controller for the
// hosted control service calling, under a member's iam:bot.create
// reference (ADR-0077). The caller's own credential and registration
// are read again first, as on every lifecycle decision. Creation opens
// the bot's lineage under managed-enrollment.v1 and v2 alike; under
// v2 its assignee then mints the bot's access tokens in it (ADR-0100).
func (s *Server) CreateManagedBot(w http.ResponseWriter, r *http.Request, controllerGRN machinegen.ControllerGrn, params machinegen.CreateManagedBotParams) {
	if !served(w, params.EnrollmentContractVersion, enrollmentValues) {
		return
	}
	r, cancel := lifecycleBudget(r)
	defer cancel()
	identity, ok := identityOf(w, r)
	if !ok || !s.recheck(w, r, identity) {
		return
	}
	caller := identity.GRN()
	controller, err := grn.Parse(controllerGRN)
	if err != nil {
		writeError(w, errorx.Wrap(err, "controller", errorx.KindInvalidArgument))
		return
	}
	var body machinegen.ManagedBotRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, errorx.Wrap(err, "managed bot", errorx.KindInvalidArgument))
		return
	}
	requestID, err := bot.ParseRequestID(body.RequestId)
	if err != nil {
		writeError(w, err)
		return
	}
	name, err := optionalName(body.Name)
	if err != nil {
		writeError(w, err)
		return
	}
	creation, created, err := s.executions.CreateManaged(r.Context(), caller, bot.ManagedCreationInput{
		Controller: controller, RequestID: requestID, OperationRef: body.OperationRef, Name: name,
	})
	if err != nil {
		writeError(w, withinBudget(r, err))
		return
	}
	if err := s.awaitMarks(r.Context(), botMark(creation.Bot)); err != nil {
		writeError(w, withinBudget(r, err))
		return
	}
	writeJSON(w, createdOrReplayed(created), machinegen.ManagedBot{
		Grn: creation.Bot.String(), Epoch: strconv.Itoa(creation.Epoch),
	})
}

// optionalName parses a name a body may carry, nil where it carries
// none (ADR-0119).
func optionalName(sent *string) (*bot.Name, error) {
	if sent == nil {
		return nil, nil
	}
	n, err := bot.ParseName(*sent)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// createdOrReplayed is 201 for what this request wrote and 200 for
// what an identical earlier one did.
func createdOrReplayed(created bool) int {
	if created {
		return http.StatusCreated
	}
	return http.StatusOK
}
