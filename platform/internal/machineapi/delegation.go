package machineapi

import (
	"net/http"
	"net/url"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/machine"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/errorx"
)

// exchangeDelegation answers a bot's token for its owner to a cluster's
// device (ADR-0362 decisions 3, 4 and 8). The subject is the device's
// access token, the actor the bot assertion the device's key signed,
// and the client assertion the device's workload proof: the projected
// service account token, or a JWT-SVID. The token answered is bound to
// the key the bot assertion carries, so it is a DPoP one. Every answer
// past the form records a credential event naming owner, bot, device
// and audience, the device standing in for a bot it did not read.
func (s *Server) exchangeDelegation(w http.ResponseWriter, r *http.Request, form url.Values) {
	if s.bots == nil || !s.endpoint.Configured() {
		writeOAuthError(w, operator.ErrAssertionProfileUnavailable)
		return
	}
	if refusal := delegationExchange(form); refusal != nil {
		writeOAuthError(w, refusal)
		return
	}
	delegated, err := s.bots.MintDelegation(r.Context(), bot.DelegationExchange{
		SubjectToken: form.Get("subject_token"), BotAssertion: form.Get("actor_token"),
		WorkloadProof: form.Get("client_assertion"), WorkloadProofType: form.Get("client_assertion_type"),
		Audience: form.Get("audience"), Scope: form.Get("scope"),
	})
	event := audit.Delegation{Owner: delegated.Owner, Device: delegated.Device, Audience: delegated.Audience}
	subject := delegated.Bot
	if subject.IsZero() {
		subject = delegated.Device
	}
	if err != nil {
		if !subject.IsZero() {
			s.auditCredential(r, audit.DelegationRefused(subject, event, errorx.KindOf(err)))
		}
		writeOAuthError(w, err)
		return
	}
	s.auditCredential(r, audit.DelegationIssued(delegated.Bot, event,
		audit.Validity{NotBefore: delegated.ExpiresAt.Add(-delegated.ExpiresIn), NotAfter: delegated.ExpiresAt}))
	machine.ReportIssuance(r, machine.Issuance{Subject: delegated.Bot, Audience: true, Until: delegated.ExpiresAt})
	issued := machinegen.OAuthTokenIssuedTokenType(bot.TokenTypeJWT)
	writeJSON(w, http.StatusOK, machinegen.OAuthToken{
		AccessToken:     delegated.Token,
		TokenType:       machinegen.DPoP,
		ExpiresIn:       int(delegated.ExpiresIn.Seconds()),
		IssuedTokenType: &issued,
	})
}

// delegationExchange answers the refusal the first defect of form,
// read as a cluster's exchange for a bot's token, earns, or nil.
func delegationExchange(form url.Values) *oauthRefusal {
	for _, name := range []string{"client_id", "client_secret"} {
		if _, ok := form[name]; ok {
			return &oauthRefusal{machinegen.InvalidRequest, "this exchange takes no " + name}
		}
	}
	if _, ok := form["resource"]; ok {
		return &oauthRefusal{machinegen.InvalidTarget, "name the deployment by audience, not resource"}
	}
	if requested, ok := form["requested_token_type"]; ok && requested[0] != bot.TokenTypeJWT {
		return &oauthRefusal{machinegen.InvalidRequest, "requested_token_type is " + bot.TokenTypeJWT}
	}
	switch {
	case form.Get("actor_token_type") != bot.TokenTypeBotAssertion:
		return &oauthRefusal{machinegen.InvalidRequest, "actor_token_type is " + bot.TokenTypeBotAssertion}
	case form.Get("subject_token_type") != bot.TokenTypeAccessToken:
		return &oauthRefusal{machinegen.InvalidRequest, "subject_token_type is " + bot.TokenTypeAccessToken}
	case form.Get("subject_token") == "":
		return &oauthRefusal{machinegen.InvalidRequest, "subject_token is required"}
	case form.Get("actor_token") == "":
		return &oauthRefusal{machinegen.InvalidRequest, "actor_token is required"}
	case form.Get("client_assertion_type") == "" || form.Get("client_assertion") == "":
		return &oauthRefusal{machinegen.InvalidClient, "the workload proof is the client assertion"}
	case form.Get("audience") == "":
		return &oauthRefusal{machinegen.InvalidTarget, "audience is required"}
	case form.Get("scope") == "":
		return &oauthRefusal{machinegen.InvalidScope, "scope is required"}
	}
	return nil
}
