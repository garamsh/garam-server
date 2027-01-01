package machineapi

import (
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/machine"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// maxAssertionRequest bounds the form the exchange reads: the
// assertion's own bound and room for the other parameters.
const maxAssertionRequest = operator.MaxAssertionLength + 4<<10

// oauthRefusal is a refusal this handler states itself, before the
// domain is asked: its code and the description it answers.
type oauthRefusal struct {
	code        machinegen.OAuthErrorError
	description string
}

func (e *oauthRefusal) Error() string { return string(e.code) + ": " + e.description }

// ExchangeClientAssertion answers a token for the operator whose live
// key signed the client assertion, under machine-token.v2 (ADR-0102):
// the client credentials grant authenticated by private_key_jwt.
//
// It reads no identity off the request: an Authorization header
// refuses rather than combining with the assertion, so a caller holds
// one credential here and never falls back to another.
func (s *Server) ExchangeClientAssertion(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	header.Set(operator.ContractVersionHeader, operator.AssertionContractVersion)
	header.Set("Cache-Control", "no-store")
	header.Set("Pragma", "no-cache")

	form, refusal := assertionForm(r)
	if refusal == nil && form.Get("grant_type") == bot.GrantTypeTokenExchange {
		// The actor's type tells a cluster's exchange for a bot's
		// token apart (ADR-0362), and the subject's the other two: a
		// bot's process presents its own access token.
		if form.Get("actor_token_type") == bot.TokenTypeBotAssertion {
			s.exchangeDelegation(w, r, form)
			return
		}
		if form.Get("subject_token_type") == bot.TokenTypeAccessToken {
			s.exchangeServiceToken(w, r, form)
			return
		}
		s.exchangeBotToken(w, r, form)
		return
	}
	if refusal == nil {
		refusal = clientCredentials(form)
	}
	if refusal != nil {
		writeOAuthError(w, refusal)
		return
	}
	client, err := grn.Parse(form.Get("client_id"))
	if err != nil {
		writeOAuthError(w, &oauthRefusal{machinegen.InvalidRequest, "client_id is not a GRN"})
		return
	}
	if identity.IsInstallationClient(form.Get("client_id")) {
		s.exchangeInstallation(w, r, form)
		return
	}
	if app.IsInstanceGRN(client) {
		s.exchangeInstance(w, r, client, form)
		return
	}
	var audience *grn.GRN
	if raw, ok := form["audience"]; ok {
		g, err := grn.Parse(raw[0])
		if err != nil {
			writeOAuthError(w, &oauthRefusal{machinegen.InvalidRequest, "audience is not a GRN"})
			return
		}
		audience = &g
	}
	token, err := s.operators.ExchangeAssertion(r.Context(), sourceOf(r), client, form.Get("client_assertion"), audience)
	if err != nil {
		writeOAuthError(w, err)
		return
	}
	machine.ReportIssuance(r, machine.Issuance{Subject: token.Operator, Audience: token.Audience != nil, Until: token.ExpiresAt})
	writeJSON(w, http.StatusOK, machinegen.OAuthToken{
		AccessToken: token.Value,
		TokenType:   machinegen.Bearer,
		ExpiresIn:   int(operator.TokenTTL.Seconds()),
	})
}

// WithInstances gives the exchange an app's instances' service
// (ADR-0184 decision 5, ADR-0192 decision 5), the bot-token mint of
// garam-bot-connector's (ADR-0189 decision 2), and the verifier of the
// DPoP proofs that bind a bot's token to its process's key, read for
// the token endpoint at any of endpoint's URLs and for a route a bot's
// token reaches at origin, this listener's external https origin
// (ADR-0191). Without the verifier or the URL the bot exchange answers
// 503, and without the verifier or the origin so does the bot's
// mailbox.
func (s *Server) WithInstances(instances app.Service, bots bot.Service, proofs *dpop.Verifier, endpoint operator.TokenEndpoint,
	origin string) *Server {
	s.instances = instances
	s.bots = bots
	s.dpopProofs = proofs
	s.endpoint = endpoint
	s.origin = origin
	return s
}

// exchangeInstance answers an instance's assertion with a token for
// garam, under the operator's profile and its OAuth answer. An
// instance's token is accepted by garam alone, so an audience refuses.
func (s *Server) exchangeInstance(w http.ResponseWriter, r *http.Request, client grn.GRN, form url.Values) {
	if s.instances == nil {
		writeOAuthError(w, operator.ErrAssertionProfileUnavailable)
		return
	}
	if _, ok := form["audience"]; ok {
		writeOAuthError(w, &oauthRefusal{machinegen.InvalidRequest, "an instance's token names no audience"})
		return
	}
	token, err := s.instances.ExchangeAssertion(r.Context(), sourceOf(r), client, form.Get("client_assertion"))
	if err != nil {
		writeOAuthError(w, err)
		return
	}
	machine.ReportIssuance(r, machine.Issuance{Subject: token.Instance, Until: token.ExpiresAt})
	writeJSON(w, http.StatusOK, machinegen.OAuthToken{
		AccessToken: token.Value,
		TokenType:   machinegen.Bearer,
		ExpiresIn:   int(app.TokenTTL.Seconds()),
	})
}

// exchangeInstallation answers an installation's assertion, signed by
// a key its app's slug holds in the service keys file, with the
// issuer's token of the audience it names, `sub` the installation
// (ADR-0192 decisions 5 and 7). The audience is required and one the
// issuer serves before the assertion is read, so a request refused for
// it spends no jti, and the installation's app must list it.
func (s *Server) exchangeInstallation(w http.ResponseWriter, r *http.Request, form url.Values) {
	if s.principals == nil {
		writeOAuthError(w, identity.ErrPrincipalsOff)
		return
	}
	registered, err := s.principals.AdmitExchange(r.Context(), sourceOf(r), form.Get("client_id"))
	if err != nil {
		writeOAuthError(w, err)
		return
	}
	if registered {
		s.exchangeAppKey(w, r, form)
		return
	}
	if s.issuer == nil {
		writeOAuthError(w, identity.ErrPrincipalsOff)
		return
	}
	audience, ok := form["audience"]
	if !ok || !identity.IsAudience(audience[0]) {
		writeOAuthError(w, &oauthRefusal{machinegen.InvalidRequest,
			"audience is one the issuer serves, for an installation"})
		return
	}
	installation, err := s.principals.AuthenticateInstallation(r.Context(),
		form.Get("client_id"), audience[0], form.Get("client_assertion"))
	if err != nil {
		writeOAuthError(w, err)
		return
	}
	issued, err := s.issuer.IssueFor(installation.GRN, audience[0])
	if err != nil {
		writeOAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, machinegen.OAuthToken{
		AccessToken: issued.Token,
		TokenType:   machinegen.Bearer,
		ExpiresIn:   issued.ExpiresIn,
	})
}

// exchangeAppKey answers the assertion of an installation of an app an
// organization registered, signed by a key its owner set, with an
// opaque token of the installation. It is accepted by garam alone, so
// an audience refuses.
func (s *Server) exchangeAppKey(w http.ResponseWriter, r *http.Request, form url.Values) {
	if _, ok := form["audience"]; ok {
		writeOAuthError(w, &oauthRefusal{machinegen.InvalidRequest,
			"an installation of a registered app names no audience"})
		return
	}
	token, err := s.principals.ExchangeAppKey(r.Context(), form.Get("client_id"), form.Get("client_assertion"))
	if err != nil {
		writeOAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, machinegen.OAuthToken{
		AccessToken: token.Value,
		TokenType:   machinegen.Bearer,
		ExpiresIn:   int(app.TokenTTL.Seconds()),
	})
}

// sourceOf answers the address the request's connection came from,
// which bounds how many unverified assertions one address may send.
// The listener terminates TLS itself, so the peer is the client and
// not a proxy; a NAT or load balancer in front of it makes its egress
// the address every client behind it shares.
func sourceOf(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// clientCredentials answers the refusal the first defect of form, read
// as the client credentials profile's, earns, or nil.
func clientCredentials(form url.Values) *oauthRefusal {
	switch grant, ok := form["grant_type"]; {
	case !ok:
		return &oauthRefusal{machinegen.InvalidRequest, "grant_type is required"}
	case grant[0] != operator.GrantTypeClientCredentials:
		return &oauthRefusal{machinegen.UnsupportedGrantType, "the grant is client_credentials or token-exchange"}
	}
	if _, ok := form["scope"]; ok {
		return &oauthRefusal{machinegen.InvalidScope, "this profile accepts no scope"}
	}
	if _, ok := form["client_secret"]; ok {
		return &oauthRefusal{machinegen.InvalidRequest, "this profile accepts no client secret"}
	}
	if form.Get("client_assertion_type") != operator.ClientAssertionTypeJWT {
		return &oauthRefusal{machinegen.InvalidRequest,
			"client_assertion_type is " + operator.ClientAssertionTypeJWT}
	}
	for _, name := range []string{"client_id", "client_assertion"} {
		if form.Get(name) == "" {
			return &oauthRefusal{machinegen.InvalidRequest, name + " is required"}
		}
	}
	return nil
}

// assertionForm reads the request's body as a form of one value for
// each parameter, with no Authorization header: what both routes that
// authenticate by a client assertion read first. Nothing it refuses for
// quotes the body: a parse error can carry part of the assertion.
func assertionForm(r *http.Request) (url.Values, *oauthRefusal) {
	if _, present := r.Header["Authorization"]; present {
		return nil, &oauthRefusal{machinegen.InvalidRequest,
			"the exchange is authenticated by its client assertion alone: send no Authorization header"}
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" {
		return nil, &oauthRefusal{machinegen.InvalidRequest, "the body is application/x-www-form-urlencoded"}
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxAssertionRequest+1))
	if err != nil || len(body) > maxAssertionRequest {
		return nil, &oauthRefusal{machinegen.InvalidRequest, "the body could not be read within its bound"}
	}
	form, err := url.ParseQuery(string(body))
	if err != nil {
		return nil, &oauthRefusal{machinegen.InvalidRequest, "the body is not a well-formed form"}
	}
	for name, values := range form {
		if len(values) > 1 {
			return nil, &oauthRefusal{machinegen.InvalidRequest, "parameter " + strconv.Quote(name) + " appears more than once"}
		}
	}
	return form, nil
}

// writeOAuthError answers err in RFC 6749's error form. It is this
// route's translator from a domain error to a status and code, as
// writeError is every other route's: the exchange's caller is a stock
// OAuth client, which reads this body and not Error.
//
// The description is fixed per code, so no refusal reveals which part
// of an assertion failed or whether a registration exists; the cause
// reaches the request log instead.
func writeOAuthError(w http.ResponseWriter, err error) {
	status, body := http.StatusServiceUnavailable, machinegen.OAuthError{Error: machinegen.TemporarilyUnavailable}
	var refusal *oauthRefusal
	var exceeded *operator.Exceeded
	switch {
	case errors.As(err, &refusal):
		status, body.Error = http.StatusBadRequest, refusal.code
		body.ErrorDescription = &refusal.description
	case errors.As(err, &exceeded):
		status = http.StatusTooManyRequests
		w.Header().Set("Retry-After", strconv.Itoa(exceeded.RetryAfterSeconds()))
	case errors.Is(err, bot.ErrActorTokenRefused):
		// RFC 6750 §3.1, not RFC 8693 §2.2.2's invalid_request: the
		// connector mints a fresh token on 401 and refuses the bot on
		// 400.
		w.Header().Set("WWW-Authenticate", `DPoP error="invalid_token"`)
		status, body.Error = http.StatusUnauthorized, machinegen.InvalidToken
	case errors.Is(err, bot.ErrBotNotPlaced), errors.Is(err, bot.ErrNotHosting),
		errors.Is(err, identity.ErrBotSwitchedOff), errors.Is(err, botrun.ErrOver), errors.Is(err, botrun.ErrNone):
		// RFC 8693 §2.2.2: a subject unacceptable by policy is
		// invalid_request, a switched-off bot's and one whose run is
		// over included.
		status, body.Error = http.StatusBadRequest, machinegen.InvalidRequest
	case errors.Is(err, dpop.ErrNonceRequired):
		// RFC 9449 §8: the client retries with the DPoP-Nonce answered
		// beside this.
		description := "retry with the nonce in DPoP-Nonce"
		status, body.Error, body.ErrorDescription = http.StatusBadRequest, machinegen.UseDpopNonce, &description
	case errors.Is(err, dpop.ErrProofInvalid), errors.Is(err, bot.ErrProofKeyNotBound):
		description := "the DPoP proof is invalid"
		status, body.Error, body.ErrorDescription = http.StatusBadRequest, machinegen.InvalidDpopProof, &description
	// A dead subject token is the request's defect, not a client
	// assertion's (RFC 8693 §2.2.2).
	case errors.Is(err, bot.ErrBotTokenInvalid), errors.Is(err, bot.ErrSubjectTokenRefused):
		status, body.Error = http.StatusBadRequest, machinegen.InvalidRequest
	case errors.Is(err, bot.ErrAudienceRefused), errors.Is(err, bot.ErrServiceAudienceRefused),
		errors.Is(err, identity.ErrInvalidTarget):
		status, body.Error = http.StatusBadRequest, machinegen.InvalidTarget
	case errors.Is(err, bot.ErrScopeUndefined), errors.Is(err, bot.ErrScopeRefused):
		status, body.Error = http.StatusBadRequest, machinegen.InvalidScope
	case errors.Is(err, identity.ErrOrganizationUnknown):
		status, body.Error = http.StatusBadRequest, machinegen.UnauthorizedClient
	case errors.Is(err, operator.ErrAudienceInvalid):
		status, body.Error = http.StatusBadRequest, machinegen.InvalidRequest
		description := "audience is another operator the organization registered"
		body.ErrorDescription = &description
	case errorx.IsKind(err, errorx.KindUnauthenticated):
		status, body.Error = http.StatusBadRequest, machinegen.InvalidClient
	case errorx.IsKind(err, errorx.KindInvalidArgument):
		status, body.Error = http.StatusBadRequest, machinegen.InvalidRequest
	case errorx.IsKind(err, errorx.KindInternal):
		status, body.Error = http.StatusInternalServerError, machinegen.ServerError
	}
	if recorder, ok := w.(causeRecorder); ok {
		recorder.RecordCause(err)
	}
	// A refusal that carries a reason names it: the code alone would
	// make a record whose key garam withdrew read as any other failed
	// authentication (OAuthError.reason).
	if carried, ok := errorx.ReasonOf(err); ok {
		body.Reason = &carried.Code
	}
	writeJSON(w, status, body)
}
