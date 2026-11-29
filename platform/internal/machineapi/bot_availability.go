package machineapi

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	machinegen "github.com/garamsh/garam/platform/api/machine"
	"github.com/garamsh/garam/platform/internal/agent"
	"github.com/garamsh/garam/platform/internal/bot"
	"github.com/garamsh/garam/platform/internal/org"
)

// WithBotAvailability gives the server the service that answers a bot's
// availability (ADR-0197). A server without it answers the route
// unavailable.
func (s *Server) WithBotAvailability(a *bot.AvailabilityService) *Server {
	s.availability = a
	return s
}

// errBotNotVisible answers a bot the caller may not read, whether it is
// of another organization, does not exist, or the policy withholds it,
// so none of the three is learnable by asking (ADR-0197 decision 6).
var errBotNotVisible = bot.ErrBotNotFound

// GetBotAvailability answers whether a bot of the caller's own
// organization can take a message, holding up to wait for a change of
// the version the caller holds (ADR-0197). Only an agent reads, under
// policy as `iam:bot.read` on its organization; a bot is not yet a
// principal this route admits.
func (s *Server) GetBotAvailability(w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn, params machinegen.GetBotAvailabilityParams) {
	reader, _, ok := fenced(w, r)
	if !ok {
		return
	}
	if s.availability == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "bot availability is not configured"))
		return
	}
	target, err := grn.Parse(botGRN)
	if err != nil {
		writeError(w, errorx.Wrap(err, "bot", errorx.KindInvalidArgument))
		return
	}
	if reader.ServiceType != agent.ServiceType || target != bot.BotGRN(target.Organization, target.Identifier) ||
		reader.Organization != target.Organization {
		writeError(w, errBotNotVisible)
		return
	}
	allowed, err := s.allows(r.Context(), reader, org.ActionBotRead, grn.Org(reader.Organization))
	if err != nil {
		writeError(w, err)
		return
	}
	if !allowed {
		writeError(w, errBotNotVisible)
		return
	}
	wait := time.Duration(0)
	if params.Wait != nil {
		wait = time.Duration(*params.Wait) * time.Second
	}
	a, err := s.availability.Watch(r.Context(), target, params.After, wait)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, availabilityBody(a))
}

// availabilityBody is a as the machine API answers it.
func availabilityBody(a bot.Availability) machinegen.BotAvailability {
	out := machinegen.BotAvailability{
		Bot: a.Bot.String(), Place: a.Place.String(), Status: machinegen.BotAvailabilityStatus(a.Verdict.Status),
		Reason: a.Verdict.Reason, ObservedGeneration: a.Verdict.ObservedGeneration, Since: a.Since,
		Version: a.Version, LastContactAt: a.LastContactAt,
	}
	if !a.ObservedAt.IsZero() {
		out.ObservedAt = &a.ObservedAt
	}
	var reported map[string]any
	if json.Unmarshal(a.Verdict.Reported, &reported) == nil {
		out.Reported = &reported
	}
	return out
}
