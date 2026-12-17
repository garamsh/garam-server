package machineapi

import (
	"net/http"
	"net/url"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/machine"
	"github.com/garamsh/garam-server/platform/internal/operator"
)

// exchangeServiceToken answers a JWT of a deployment's audience for
// the bot whose own token is the subject (ADR-0209). The request is
// authenticated by that token and a proof of the key it is bound to,
// which names it by ath (ADR-0191 decision 3). The token answered is a
// bearer one.
func (s *Server) exchangeServiceToken(w http.ResponseWriter, r *http.Request, form url.Values) {
	subject := form.Get("subject_token")
	checked, ok := s.checkExchangeProof(w, r, serviceExchange(form), subject)
	if !ok {
		return
	}
	token, err := s.bots.MintServiceToken(r.Context(), bot.ServiceExchange{
		SubjectToken: subject, Audience: form.Get("audience"),
		KeyThumbprint: checked.KeyThumbprint, SpendProof: checked.Spend,
	})
	if err != nil {
		writeOAuthError(w, err)
		return
	}
	machine.ReportIssuance(r, machine.Issuance{Subject: token.Bot, Audience: true, Until: token.ExpiresAt})
	issued := machinegen.OAuthTokenIssuedTokenType(bot.TokenTypeJWT)
	writeJSON(w, http.StatusOK, machinegen.OAuthToken{
		AccessToken:     token.Value,
		TokenType:       machinegen.Bearer,
		ExpiresIn:       int(token.ExpiresIn.Seconds()),
		IssuedTokenType: &issued,
	})
}

// checkExchangeProof is what both of a bot's exchanges begin with: the
// current nonce on the answer, the form's refusal, and the proof of
// the request, naming token by ath where one is given. It answers the
// request itself where it reports false.
func (s *Server) checkExchangeProof(w http.ResponseWriter, r *http.Request, refusal *oauthRefusal,
	token string) (dpop.Checked, bool) {
	if s.bots == nil || s.dpopProofs == nil || !s.endpoint.Configured() {
		writeOAuthError(w, operator.ErrAssertionProfileUnavailable)
		return dpop.Checked{}, false
	}
	nonce, err := s.dpopProofs.Nonce(r.Context())
	if err != nil {
		writeOAuthError(w, err)
		return dpop.Checked{}, false
	}
	w.Header().Set(dpop.NonceHeader, nonce)
	if refusal != nil {
		writeOAuthError(w, refusal)
		return dpop.Checked{}, false
	}
	proof, err := dpop.Proof(r.Header)
	if err != nil {
		writeOAuthError(w, err)
		return dpop.Checked{}, false
	}
	checked, err := s.dpopProofs.Check(r.Context(), proof,
		dpop.Request{Method: r.Method, URL: s.endpoint.URLs()[0], Aliases: s.endpoint.URLs()[1:],
			Token: token, Nonce: true})
	if err != nil {
		writeOAuthError(w, err)
		return dpop.Checked{}, false
	}
	return checked, true
}

// serviceExchange answers the refusal the first defect of form, read
// as a bot's exchange for a deployment's audience, earns, or nil.
func serviceExchange(form url.Values) *oauthRefusal {
	for _, name := range []string{"client_id", "client_assertion", "client_assertion_type", "client_secret",
		"actor_token", "actor_token_type"} {
		if _, ok := form[name]; ok {
			return &oauthRefusal{machinegen.InvalidRequest, "this exchange takes no " + name}
		}
	}
	if _, ok := form["resource"]; ok {
		return &oauthRefusal{machinegen.InvalidTarget, "name the deployment by audience, not resource"}
	}
	if _, ok := form["scope"]; ok {
		return &oauthRefusal{machinegen.InvalidScope, "no scope is defined for a bot's token"}
	}
	switch {
	case form.Get("requested_token_type") != bot.TokenTypeJWT:
		return &oauthRefusal{machinegen.InvalidRequest, "requested_token_type is " + bot.TokenTypeJWT}
	case form.Get("subject_token") == "":
		return &oauthRefusal{machinegen.InvalidRequest, "subject_token is required"}
	case form.Get("audience") == "":
		return &oauthRefusal{machinegen.InvalidTarget, "audience is required"}
	}
	return nil
}
