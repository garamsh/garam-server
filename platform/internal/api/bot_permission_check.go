package api

import (
	"context"
	"errors"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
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
	self, err := s.checkedBot(r.Context(), orgSlug, botID)
	if err != nil {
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

// checkedBot answers the GRN of the bot the route asks about: the bot
// the organization holds a declaration of, or else the bot registered
// with it and active, named by its registration's slug. Any other bot,
// including a member's personal bot the organization holds nothing of,
// is not found (ADR-0259).
func (s *Server) checkedBot(ctx context.Context, orgSlug apigen.Org, id apigen.BotDeclaration) (grn.GRN, error) {
	declared := bot.BotGRN(orgSlug, id)
	err := s.availability.Known(ctx, declared)
	if !errors.Is(err, bot.ErrBotNotFound) || s.registrations == nil {
		return declared, err
	}
	registered, rerr := s.registrations.Get(ctx, registration.NewBotGRN(orgGRN(orgSlug), id))
	if errors.Is(rerr, registration.ErrBotNotFound) {
		return grn.GRN{}, err
	}
	if rerr != nil {
		return grn.GRN{}, rerr
	}
	if registered.State != registration.StateActive || registered.Organization != orgGRN(orgSlug) {
		return grn.GRN{}, err
	}
	return registered.GRN, nil
}
