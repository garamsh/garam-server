package machineapi

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/givenwork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// What a process names in its poll to be handed given work, calls from
// Slack, the end of its waits, and what automations began. One that names
// calls deletes the conversations it is told to forget (ADR-0478 decision
// 13).
const (
	takesGiven      = "given"
	takesSlack      = "slack"
	takesWait       = "wait"
	takesAutomation = "automation"
)

// WithGivenWork starts the bots on what was given to them (ADR-0475
// decision 9). A server without it hands out none.
func (s *Server) WithGivenWork(work *givenwork.Service) *Server {
	s.given = work
	return s
}

// givenTo is what starts by itself for the poll, of the kinds the
// process says it takes, the given work first.
func (s *Server) givenTo(bot grn.GRN, holder string, takes *[]string) []chat.Given {
	if s.given == nil || takes == nil {
		return nil
	}
	var out []chat.Given
	at := grn.Org(bot.Organization)
	if slices.Contains(*takes, takesGiven) {
		out = append(out, s.given.Of(at, bot, holder, s.mayGive))
	}
	if slices.Contains(*takes, takesSlack) {
		out = append(out, s.given.CallsOf(at, bot, holder, s.mayGive))
	}
	if slices.Contains(*takes, takesWait) {
		out = append(out, s.given.WaitsOf(at, bot, holder, s.mayGive))
	}
	if slices.Contains(*takes, takesAutomation) {
		out = append(out, s.given.AutomationsOf(at, bot, holder, s.mayGive))
	}
	return out
}

// mayGive is [givenwork.MayGive] of the server's policy service.
func (s *Server) mayGive(ctx context.Context, who, bot grn.GRN) (bool, error) {
	return givenwork.MayGive(s.decisions)(ctx, who, bot)
}

// BeginBotChatTurn keeps that a bot's process is about to start on a
// turn nobody typed, from when it is not handed out again.
func (s *Server) BeginBotChatTurn(w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn, turn string) {
	bot, ok := s.chatCaller(w, r, botGRN)
	if !ok {
		return
	}
	if s.given == nil {
		writeError(w, botrun.ErrNotFound)
		return
	}
	var beginning machinegen.BotChatTurnBeginning
	if err := json.NewDecoder(r.Body).Decode(&beginning); err != nil {
		writeError(w, errorx.Wrap(err, "beginning", errorx.KindInvalidArgument))
		return
	}
	if beginning.ClaimId == "" {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "claim_id is empty"))
		return
	}
	standing, err := s.given.Begin(r.Context(), grn.Org(bot.Organization), bot, turn, beginning.ClaimId, s.mayGive)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, machinegen.BotChatTurnState{Stop: standing.Stop, Gone: standing.Gone})
}
