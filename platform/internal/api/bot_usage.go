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

// WithBotUsage gives the server the store that reads the stops of an
// organization's bots. A server without it answers the route
// unavailable.
func (s *Server) WithBotUsage(store bot.UsageStore) *Server {
	s.usage = store
	return s
}

// GetBotUsage answers the stops of the organization's bots this month,
// which a member of the organization reads. garam counts no bot run time
// (ADR-0326).
func (s *Server) GetBotUsage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	if s.usage == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "bot usage is not configured"))
		return
	}
	if _, _, err := s.appCall(r, orgSlug, org.ActionBotRead); err != nil {
		writeError(w, err)
		return
	}
	u, err := s.usage.Usage(r.Context(), orgGRN(orgSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, usageToAPI(u))
}

// usageToAPI is u as the API answers it.
func usageToAPI(u bot.Usage) apigen.BotUsage {
	out := apigen.BotUsage{Period: openapi_types.Date{Time: u.Period}}
	notices := make([]struct {
		At   time.Time                  `json:"at"`
		Bot  string                     `json:"bot"`
		Kind apigen.BotUsageNoticesKind `json:"kind"`
	}, len(u.Notices))
	for i, n := range u.Notices {
		notices[i].At, notices[i].Kind, notices[i].Bot = n.At, apigen.BotUsageNoticesKind(n.Kind), n.Bot.String()
	}
	out.Notices = notices
	return out
}

// GetBotModelUsage answers the organization's bots' model usage this
// month, per route and model, which a member of the organization reads:
// the egress gateway's counts, display data (garam#3103).
func (s *Server) GetBotModelUsage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	if s.usage == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "bot usage is not configured"))
		return
	}
	if _, _, err := s.appCall(r, orgSlug, org.ActionBotRead); err != nil {
		writeError(w, err)
		return
	}
	u, err := s.usage.ModelUsage(r.Context(), orgGRN(orgSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, modelUsageToAPI(u))
}

// modelUsageToAPI is u as the API answers it.
func modelUsageToAPI(u bot.ModelUsageMonth) apigen.BotModelUsageMonth {
	out := apigen.BotModelUsageMonth{Period: openapi_types.Date{Time: u.Period}, Models: make([]apigen.BotModelUsage, len(u.Models))}
	for i, m := range u.Models {
		out.Models[i] = apigen.BotModelUsage{
			Bot: m.Bot.String(), Route: m.Route, Model: m.Model, Requests: m.Requests, InputTokens: m.InputTokens,
			OutputTokens: m.OutputTokens, Refused: m.Refused, Limits: m.Limits,
		}
		if !m.LastLimitAt.IsZero() {
			at := m.LastLimitAt
			out.Models[i].LastLimitAt = &at
		}
	}
	return out
}
