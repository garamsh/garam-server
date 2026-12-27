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
// bot's workspace its place stopped on its own run again, as the bot's
// spec.workspaceStart (garam-bot ADR 0093). It is taken only while the
// bot's availability names a reason a start is for, and decided as
// iam:bot.place on the instance the bot is placed on, the right that
// places the bot there (ADR-0192 decision 10).
func (s *Server) StartBotWorkspace(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botID apigen.BotDeclaration) {
	if s.availability == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "bot availability is not configured"))
		return
	}
	u, stores, err := s.appCall(r, orgSlug, org.ActionBotRead)
	if err != nil {
		writeError(w, err)
		return
	}
	a, err := s.availability.Read(r.Context(), bot.BotGRN(orgSlug, botID))
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorizeOn(r, orgGRN(orgSlug), a.Place, u, org.ActionBotPlace); err != nil {
		writeError(w, err)
		return
	}
	if !bot.StartsWorkspace(a.Verdict.Reason) {
		writeError(w, bot.ErrWorkspaceNotStoppedByPlace)
		return
	}
	if stores.declarations == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "declarations are not configured"))
		return
	}
	if _, err := bot.StartWorkspace(r.Context(), stores.declarations,
		clusterReleases{records: stores.records, reports: stores.reports}, a.Place, botID, time.Now()); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
