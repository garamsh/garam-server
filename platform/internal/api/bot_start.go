package api

import (
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
)

// StartBotWorkspace writes an owner's or administrator's word that a
// bot run again, as the bot's spec.workspaceStart: one someone stopped
// (garam-bot ADR 0154), or one whose workspace its place stopped on its
// own (garam-bot ADR 0093), which the bot's availability names a reason
// of.
func (s *Server) StartBotWorkspace(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botID apigen.BotDeclaration) {
	a, stores, err := s.botRunCall(r, orgSlug, botID)
	if err != nil {
		writeError(w, err)
		return
	}
	paused, err := bot.WorkspacePaused(r.Context(), stores.declarations, a.Place, botID)
	if err != nil {
		writeError(w, err)
		return
	}
	if !paused && !bot.StartsWorkspace(a.Verdict.Reason) {
		writeError(w, bot.ErrWorkspaceNotStopped)
		return
	}
	if _, err := bot.StartWorkspace(r.Context(), stores.declarations,
		clusterReleases{records: stores.records, reports: stores.reports}, a.Place, botID, time.Now()); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// StopBotWorkspace writes an owner's or administrator's word that a bot
// stop until someone starts it, as the bot's spec.workspaceStop
// (garam-bot ADR 0154).
func (s *Server) StopBotWorkspace(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botID apigen.BotDeclaration) {
	a, stores, err := s.botRunCall(r, orgSlug, botID)
	if err != nil {
		writeError(w, err)
		return
	}
	if _, err := bot.StopWorkspace(r.Context(), stores.declarations,
		clusterReleases{records: stores.records, reports: stores.reports}, a.Place, botID, time.Now()); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// botRunCall authorizes a call that stops or starts a bot, as
// iam:bot.place on the instance the bot is placed on, the right that
// places the bot there (ADR-0192 decision 10), and answers the bot's
// availability, which names that instance, with the stores.
func (s *Server) botRunCall(r *http.Request, orgSlug, botID string) (bot.Availability, *appStores, error) {
	if s.availability == nil {
		return bot.Availability{}, nil, errorx.New(errorx.KindUnavailable, "bot availability is not configured")
	}
	u, stores, err := s.appCall(r, orgSlug, org.ActionBotRead)
	if err != nil {
		return bot.Availability{}, nil, err
	}
	a, err := s.availability.Read(r.Context(), bot.BotGRN(orgSlug, botID))
	if err != nil {
		return bot.Availability{}, nil, err
	}
	if err := s.authorizeOn(r, orgGRN(orgSlug), a.Place, u, org.ActionBotPlace); err != nil {
		return bot.Availability{}, nil, err
	}
	if stores.declarations == nil {
		return bot.Availability{}, nil, errorx.New(errorx.KindUnavailable, "declarations are not configured")
	}
	return a, stores, nil
}
