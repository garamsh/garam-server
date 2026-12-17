package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrequest"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithBotRequests gives the server the store of the requests an
// organization makes of a member to create a bot for it (ADR-0257). A
// server without it answers those routes unavailable.
func (s *Server) WithBotRequests(store botrequest.Store) *Server {
	s.botRequests = store
	return s
}

func (s *Server) botRequestsReady() error {
	if s.botRequests == nil {
		return errorx.New(errorx.KindUnavailable, "bot requests are not configured")
	}
	return nil
}

// botRequestCall is what an organization's route reads before it acts:
// the signed-in person, who holds iam:bot.request in the organization.
func (s *Server) botRequestCall(r *http.Request, orgSlug apigen.Org) (*caller, error) {
	if err := s.botRequestsReady(); err != nil {
		return nil, err
	}
	u, err := s.currentUser(r)
	if err != nil {
		return nil, err
	}
	c, err := s.callerIn(r, orgGRN(orgSlug), u)
	if err != nil {
		return nil, err
	}
	if err := s.authorize(r, c.org, c.user, org.ActionBotRequest); err != nil {
		return nil, err
	}
	return c, nil
}

// RequestBotCreation asks a member to create a bot the organization
// will own.
func (s *Server) RequestBotCreation(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.botRequestCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var req apigen.BotCreationAsk
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	person, err := grn.Parse(req.User)
	if err != nil {
		writeError(w, errorx.Wrap(err, "user is not a GRN", errorx.KindInvalidArgument))
		return
	}
	if err := botrequest.ValidateName(req.Name); err != nil {
		writeError(w, err)
		return
	}
	if err := botrequest.ValidateSoul(req.Soul); err != nil {
		writeError(w, err)
		return
	}
	b, err := s.botRequests.Ask(r.Context(), c.org, c.user.GRN, person, req.Name, req.Soul)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, botRequestToAPI(b))
}

// ListBotCreationRequests lists what the organization asked, in every
// state.
func (s *Server) ListBotCreationRequests(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.botRequestCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	list, err := s.botRequests.ListByOrg(r.Context(), c.org)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, botRequestsToAPI(list))
}

// WithdrawBotCreationRequest takes back a request the member has not
// answered.
func (s *Server) WithdrawBotCreationRequest(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.BotCreationRequestID) {
	c, err := s.botRequestCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	b, err := s.botRequests.Withdraw(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, botRequestToAPI(b))
}

// ListMyBotCreationRequests lists what organizations asked the signed-in
// person.
func (s *Server) ListMyBotCreationRequests(w http.ResponseWriter, r *http.Request) {
	u, err := s.mineBotRequests(r)
	if err != nil {
		writeError(w, err)
		return
	}
	list, err := s.botRequests.ListByPerson(r.Context(), u)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, botRequestsToAPI(list))
}

// AcceptBotCreationRequest creates the bot the signed-in person was
// asked for.
func (s *Server) AcceptBotCreationRequest(w http.ResponseWriter, r *http.Request, id apigen.BotCreationRequestID) {
	u, err := s.mineBotRequests(r)
	if err != nil {
		writeError(w, err)
		return
	}
	b, err := s.botRequests.Accept(r.Context(), u, id)
	if err != nil {
		writeError(w, err)
		return
	}
	// The new bot raises a mark of its own, and the answer waits for
	// the policy service to hold it, so the organization can place
	// and permit the bot from the moment it is told it exists
	// (ADR-0165).
	if err := s.awaitMarks(r.Context(), b.Organization.String(),
		policyfeed.Entity{Type: policyfeed.BotType, ID: b.Bot.String()}); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, botRequestToAPI(b))
}

// RefuseBotCreationRequest declines a request of the signed-in person.
func (s *Server) RefuseBotCreationRequest(w http.ResponseWriter, r *http.Request, id apigen.BotCreationRequestID) {
	u, err := s.mineBotRequests(r)
	if err != nil {
		writeError(w, err)
		return
	}
	b, err := s.botRequests.Refuse(r.Context(), u, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, botRequestToAPI(b))
}

// mineBotRequests answers the signed-in person's GRN, for the routes
// that act on a request made of them. The answer is theirs alone, so
// no organization role is asked.
func (s *Server) mineBotRequests(r *http.Request) (grn.GRN, error) {
	if err := s.botRequestsReady(); err != nil {
		return grn.GRN{}, err
	}
	u, err := s.currentUser(r)
	if err != nil {
		return grn.GRN{}, err
	}
	return u.GRN, nil
}

func botRequestsToAPI(list []botrequest.Request) apigen.BotCreationRequestList {
	out := apigen.BotCreationRequestList{Requests: make([]apigen.BotCreationRequest, 0, len(list))}
	for _, b := range list {
		out.Requests = append(out.Requests, botRequestToAPI(b))
	}
	return out
}

func botRequestToAPI(b botrequest.Request) apigen.BotCreationRequest {
	out := apigen.BotCreationRequest{
		Id: b.ID, Org: b.Organization.Identifier, Name: b.Name, Soul: b.Soul,
		State:       apigen.BotCreationRequestState(b.State),
		OwnedBy:     apigen.BotCreationRequestOwnedByOrganization,
		Person:      apigen.BotCreationPerson{Grn: b.Person.String(), Name: b.PersonName},
		RequestedBy: apigen.BotCreationPerson{Grn: b.RequestedBy.String(), Name: b.RequestedByName},
		CreatedAt:   b.CreatedAt,
		ExpiresAt:   b.ExpiresAt,
	}
	if b.Bot != (grn.GRN{}) {
		bot := b.Bot.String()
		out.Bot = &bot
	}
	if !b.DecidedAt.IsZero() {
		out.DecidedAt = &b.DecidedAt
	}
	return out
}
