package api

import (
	"net/http"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
)

// WithBotUsage gives the server the store that reads an organization's
// month of the default bot cluster, and the policy that sets its limit
// and warning (ADR-0237). A server without it answers the route
// unavailable.
func (s *Server) WithBotUsage(store bot.UsageStore, policy bot.UsagePolicy) *Server {
	s.usage, s.usagePolicy = store, policy
	return s
}

// GetBotUsage answers the organization's use of the default bot
// cluster this month, which a member of the organization reads so that
// the Store can show it.
func (s *Server) GetBotUsage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	if s.usage == nil || !s.usagePolicy.Valid() {
		writeError(w, errorx.New(errorx.KindUnavailable, "bot usage is not configured"))
		return
	}
	if _, _, err := s.appCall(r, orgSlug, org.ActionBotRead); err != nil {
		writeError(w, err)
		return
	}
	u, err := s.usage.Usage(r.Context(), orgGRN(orgSlug), s.usagePolicy.DefaultHours)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, usageToAPI(u, s.usagePolicy))
}

// usageToAPI is u as the API answers it.
func usageToAPI(u bot.Usage, policy bot.UsagePolicy) apigen.BotUsage {
	out := apigen.BotUsage{
		Period: openapi_types.Date{Time: u.Period}, Hours: u.Hours, Limit: u.Limit,
		State: apigen.BotUsageState(policy.State(u.Hours, u.Limit)),
	}
	notices := make([]struct {
		At   time.Time                  `json:"at"`
		Bot  *string                    `json:"bot,omitempty"`
		Kind apigen.BotUsageNoticesKind `json:"kind"`
	}, len(u.Notices))
	for i, n := range u.Notices {
		notices[i].At, notices[i].Kind = n.At, apigen.BotUsageNoticesKind(n.Kind)
		if !n.Bot.IsZero() {
			bot := n.Bot.String()
			notices[i].Bot = &bot
		}
	}
	out.Notices = notices
	return out
}
