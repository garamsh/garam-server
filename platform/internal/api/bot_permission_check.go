package api

import (
	"net/http"

	"github.com/garamsh/garam/lib/errorx"
	apigen "github.com/garamsh/garam/platform/api"
	"github.com/garamsh/garam/platform/internal/bot"
	"github.com/garamsh/garam/platform/internal/org"
	"github.com/garamsh/garam/platform/internal/policydecision"
)

// maxBotPermissionChecks bounds one request, as maxPermissionChecks
// does for a person's.
const maxBotPermissionChecks = 50

// maxBotPermissionTarget bounds a target's length, as the specification
// declares: the longest host name.
const maxBotPermissionTarget = 253

// botActions is the action the policy service decides each choice of
// BotPermissionAction as, and the context key its target is carried
// under (ADR-0248).
var botActions = map[apigen.BotPermissionAction]struct{ action, key string }{
	apigen.ToolCall:  {"iam:bot.tool-call", "tool"},
	apigen.SiteReach: {"iam:bot.site-reach", "site"},
	apigen.SecretUse: {"iam:bot.secret-use", "secret"},
}

// CheckBotPermissions answers what the organization's policy decides
// for a bot of the organization taking each of a list of actions on its
// PC, with the bot as the principal and as the resource. The caller
// needs only to read bots of the organization: it asks on the bot's
// behalf and is told nothing but allow or deny (ADR-0248).
func (s *Server) CheckBotPermissions(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botID apigen.BotDeclaration) {
	if s.availability == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "bot permission checks are not configured"))
		return
	}
	if _, _, err := s.appCall(r, orgSlug, org.ActionBotRead); err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotPermissionCheckRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if n := len(body.Checks); n == 0 || n > maxBotPermissionChecks {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "a bot permission check asks 1 to 50 pairs"))
		return
	}
	self := bot.BotGRN(orgSlug, botID)
	if err := s.availability.Known(r.Context(), self); err != nil {
		writeError(w, err)
		return
	}
	questions := make([]policydecision.Question, len(body.Checks))
	for i, check := range body.Checks {
		kind, ok := botActions[check.Action]
		if !ok || check.Target == "" || len(check.Target) > maxBotPermissionTarget {
			writeError(w, errorx.New(errorx.KindInvalidArgument, "a bot permission check names an action and a target of 1 to 253 bytes"))
			return
		}
		questions[i] = policydecision.Question{
			Subject: self, Action: kind.action, Resource: self, Probe: true,
			Context: map[string]string{kind.key: check.Target},
		}
	}
	decisions, err := s.decisions.Evaluations(r.Context(), questions)
	if err != nil {
		writeError(w, errorx.Wrap(err, "policy decision", errorx.KindUnavailable))
		return
	}
	results := make([]apigen.BotPermissionCheckResult, len(body.Checks))
	for i, check := range body.Checks {
		decision := apigen.BotPermissionCheckResultDecision("deny")
		if decisions[i].Allowed {
			decision = apigen.BotPermissionCheckResultDecision("allow")
		}
		results[i] = apigen.BotPermissionCheckResult{Action: check.Action, Target: check.Target, Decision: decision}
	}
	writeJSON(w, http.StatusOK, apigen.BotPermissionCheckAnswer{Results: results})
}
