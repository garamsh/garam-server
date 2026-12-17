package api

import (
	"encoding/json"
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
)

// WithBotAvailability gives the server the service that answers a bot's
// availability (ADR-0197). A server without it answers the route
// unavailable.
func (s *Server) WithBotAvailability(a *bot.AvailabilityService) *Server {
	s.availability = a
	return s
}

// GetBotAvailability answers whether a bot of the organization can take
// a message, holding up to wait for a change of the version the caller
// holds (ADR-0197). It is decided on the organization, as the Bot
// entity reaches no decision yet; a bot of another organization is
// answered as one that does not exist.
func (s *Server) GetBotAvailability(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botID apigen.BotDeclaration, params apigen.GetBotAvailabilityParams) {
	if s.availability == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "bot availability is not configured"))
		return
	}
	if _, _, err := s.appCall(r, orgSlug, org.ActionBotRead); err != nil {
		writeError(w, err)
		return
	}
	wait := time.Duration(0)
	if params.Wait != nil {
		wait = time.Duration(*params.Wait) * time.Second
	}
	a, err := s.availability.Watch(r.Context(), bot.BotGRN(orgSlug, botID), params.After, wait)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, availabilityToAPI(a))
}

// availabilityToAPI is a as the API answers it.
func availabilityToAPI(a bot.Availability) apigen.BotAvailability {
	out := apigen.BotAvailability{
		Bot: a.Bot.String(), Place: a.Place.String(), Status: apigen.BotAvailabilityStatus(a.Verdict.Status),
		Reason: a.Verdict.Reason, ObservedGeneration: a.Verdict.ObservedGeneration, Since: a.Since,
		Version: a.Version, LastContactAt: a.LastContactAt, ObservedAt: optional(a.ObservedAt),
	}
	var reported map[string]any
	if json.Unmarshal(a.Verdict.Reported, &reported) == nil {
		out.Reported = &reported
	}
	return out
}
