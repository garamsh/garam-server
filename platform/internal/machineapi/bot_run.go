package machineapi

import (
	"net/http"

	"github.com/google/uuid"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithBotRuns gives the server the runs of the bots placed on clusters
// (ADR-0475). A server without them answers their route unavailable.
func (s *Server) WithBotRuns(runs botrun.Runs) *Server {
	s.runs = runs
	return s
}

// GetBotRunState answers the instance a bot is placed on whether a run
// of it stands (ADR-0475 decision 11). Any other caller, and a run that
// is not of the bot there, is told of none.
func (s *Server) GetBotRunState(w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn, run uuid.UUID) {
	instance, ok := caller(w, r)
	if !ok {
		return
	}
	if s.runs == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "the runs of bots are not configured"))
		return
	}
	bot, err := grn.Parse(botGRN)
	if err != nil {
		writeError(w, errorx.Wrap(err, "bot", errorx.KindInvalidArgument))
		return
	}
	if !app.IsInstanceGRN(instance) || bot.Organization != instance.Organization {
		writeError(w, botrun.ErrNotFound)
		return
	}
	stands, err := s.runs.Stands(r.Context(), run.String(), bot, instance)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, machinegen.BotRunState{Stands: stands})
}
