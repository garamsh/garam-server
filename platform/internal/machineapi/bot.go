package machineapi

import (
	"encoding/json"
	"net/http"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/machine"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ReportProvisioningState records what the calling operator says about
// the bot's pod, which garam dials no cluster to learn (ADR-0012).
// `internal/bot` decides which bots an operator may report on. The
// answer carries nothing: what the store holds beside it is the runtime
// state the bot reports about itself, which is the other party's
// fact.
func (s *Server) ReportProvisioningState(w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn) {
	operator, subject, ok := parties(w, r, botGRN)
	if !ok {
		return
	}
	var report machinegen.ProvisioningStateReport
	if err := json.NewDecoder(r.Body).Decode(&report); err != nil {
		writeError(w, errorx.Wrap(err, "provisioning state report", errorx.KindInvalidArgument))
		return
	}
	state, err := bot.ParseProvisioningState(string(report.State))
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.records.ReportProvisioningState(r.Context(), operator, subject, report.Epoch, state); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ReportRuntimeState records what a bot says about itself
// (ADR-0012). The caller reports for the bot it authenticates as and
// is refused every other one, as it is on its own queue and its own
// turn events.
func (s *Server) ReportRuntimeState(w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn) {
	caller, subject, fence, ok := fencedParties(w, r, botGRN)
	if !ok {
		return
	}
	var report machinegen.RuntimeStateReport
	if err := json.NewDecoder(r.Body).Decode(&report); err != nil {
		writeError(w, errorx.Wrap(err, "runtime state report", errorx.KindInvalidArgument))
		return
	}
	state, err := bot.ParseRuntimeState(string(report.State))
	if err != nil {
		writeError(w, err)
		return
	}
	if fence == nil {
		// Not a bot: a runtime report is the bot's own, and the
		// domain refuses another caller before anything is admitted.
		fence = &bot.Fencing{Bot: caller}
	}
	if err := s.records.ReportRuntimeState(r.Context(), caller, subject, report.Epoch, state, *fence); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ReportBotPresence records that a bot is online, at work, away or
// offline (ADR-0280, ADR-0395 decision 3). The caller reports for the
// bot it authenticates as and is refused every other one. A declared
// bot presents its bot token as DPoP, delegated or not, and holds no
// epoch or fence (ADR-0374 decision 1); no action is asked of the
// token, so what a bot may send does not decide whether it is here.
// Every other caller reports under the same execution fence and epoch
// as ReportRuntimeState.
func (s *Server) ReportBotPresence(w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn) {
	if presentsDPoP(r) {
		s.reportPlacedPresence(w, r, botGRN)
		return
	}
	caller, subject, fence, ok := fencedParties(w, r, botGRN)
	if !ok {
		return
	}
	report, doing, ok := presenceReport(w, r)
	if !ok {
		return
	}
	if report.Epoch == nil {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "a report under an execution fence carries the epoch"))
		return
	}
	if fence == nil {
		fence = &bot.Fencing{Bot: caller}
	}
	if err := s.records.ReportPresence(r.Context(), caller, subject, *report.Epoch, doing, *fence); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) reportPlacedPresence(w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn) {
	caller, ok := s.botCaller(w, r, anyAction)
	if !ok {
		return
	}
	subject, err := grn.Parse(botGRN)
	if err != nil {
		writeError(w, errorx.Wrap(err, "bot", errorx.KindInvalidArgument))
		return
	}
	_, doing, ok := presenceReport(w, r)
	if !ok {
		return
	}
	if err := s.records.ReportPlacedPresence(r.Context(), caller.Bot, subject, doing); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// presenceReport reads the report of a request's body. It writes the
// refusal itself.
func presenceReport(w http.ResponseWriter, r *http.Request) (machinegen.BotPresenceReport, presence.Doing, bool) {
	var report machinegen.BotPresenceReport
	if err := json.NewDecoder(r.Body).Decode(&report); err != nil {
		writeError(w, errorx.Wrap(err, "presence report", errorx.KindInvalidArgument))
		return report, presence.Doing{}, false
	}
	doing, err := presence.ParseDoing(string(report.Status), report.Page)
	if err != nil {
		writeError(w, err)
		return report, presence.Doing{}, false
	}
	return report, doing, true
}

// MintBotAccessToken answers a token for a bot the calling operator
// holds at the current epoch, which the bot authenticates with in
// place of a certificate (ADR-0100). The assignment, the bot's
// admission and the epoch and lineage the token is minted in are the
// bot domain's to decide; this reads the caller, the path and the
// audience asked for.
func (s *Server) MintBotAccessToken(w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn, params machinegen.MintBotAccessTokenParams) {
	w.Header().Set("Garam-Contract-Version", operator.TokenContractVersion)
	if params.TokenContractVersion != operator.TokenContractVersion {
		writeError(w, operator.ErrUnsupportedTokenContract)
		return
	}
	caller, subject, ok := parties(w, r, botGRN)
	if !ok {
		return
	}
	var body machinegen.TokenExchange
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, errorx.Wrap(err, "token request", errorx.KindInvalidArgument))
		return
	}
	var audience *grn.GRN
	if body.Audience != nil {
		g, err := grn.Parse(*body.Audience)
		if err != nil {
			writeError(w, errorx.Wrap(err, "audience", errorx.KindInvalidArgument))
			return
		}
		audience = &g
	}
	token, err := s.records.MintAccessToken(r.Context(), caller, subject, audience)
	if err != nil {
		s.refusedCredential(r, subject, audit.CredentialBotAccessToken, audit.ActionIssue, err)
		writeError(w, err)
		return
	}
	s.auditCredential(r, audit.CredentialIssued(token.Bot, audit.CredentialBotAccessToken, audit.ActionIssue, "",
		audit.Validity{NotBefore: token.IssuedAt, NotAfter: token.ExpiresAt}, false))
	machine.ReportIssuance(r, machine.Issuance{Subject: token.Bot, Audience: token.Audience != nil, Until: token.ExpiresAt})
	answer := machinegen.BotAccessToken{Token: token.Value, Grn: token.Bot.String(), Epoch: token.Epoch,
		ExpiresAt: token.ExpiresAt, ServerRootPem: string(token.ServerRootPEM)}
	if token.Audience != nil {
		named := token.Audience.String()
		answer.Audience = &named
	}
	writeJSON(w, http.StatusCreated, answer)
}
