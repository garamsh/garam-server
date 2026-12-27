package api

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam/lib/errorx"
)

// WithIdentity makes the server garam's OIDC issuer (ADR-0141): its
// discovery document, its key set, its token endpoint, and the
// authorization and UserInfo endpoints of its registered clients
// (garam ADR 0340). Without it every one of them answers 404 as any
// path the listener has no route for does.
func (s *Server) WithIdentity(issuer *identity.Issuer) *Server {
	s.issuer = issuer
	return s
}

// GetIssuerConfiguration serves the discovery document.
func (s *Server) GetIssuerConfiguration(w http.ResponseWriter, r *http.Request) {
	if s.issuer == nil {
		http.NotFound(w, r)
		return
	}
	writeBytes(w, s.issuer.Discovery())
}

// GetIssuerKeys serves the issuer's key set.
func (s *Server) GetIssuerKeys(w http.ResponseWriter, r *http.Request) {
	if s.issuer == nil {
		http.NotFound(w, r)
		return
	}
	writeBytes(w, s.issuer.JWKS())
}

// writeBytes answers body, already JSON, as 200.
func writeBytes(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// Authorize answers the authorization endpoint (garam ADR 0340): a
// redirect to the client with a code or an error, or to the site's
// sign-in page. The sign-in it reads is the browser's cookie on the
// issuer's host; a bearer is a CLI's and signs no client in. An
// unknown client or an unregistered redirect URI is answered 400 here,
// never redirected.
func (s *Server) Authorize(w http.ResponseWriter, r *http.Request, _ apigen.AuthorizeParams) {
	if s.issuer == nil {
		http.NotFound(w, r)
		return
	}
	signIn := ""
	if token, bearer, ok := presentedSession(r); ok && !bearer {
		signIn = token
	}
	location, err := s.issuer.Authorize(r.Context(), r.URL.Query(), signIn)
	s.sendOn(w, r, location, err, http.StatusFound)
}

// AnswerAuthorization answers what the site's confirmation page sends
// when the person presses a button. The page is of this origin and a
// browser names the origin of every form it posts, so a request that
// names none or another's is refused whether or not it holds a cookie.
func (s *Server) AnswerAuthorization(w http.ResponseWriter, r *http.Request) {
	if s.issuer == nil {
		http.NotFound(w, r)
		return
	}
	if r.Header.Get("Origin") == "" || fromOtherSite(r) {
		writeError(w, errOtherSite)
		return
	}
	form, refusal := oauthForm(r)
	if refusal != nil {
		writeOAuthError(w, *refusal)
		return
	}
	decision := apigen.AuthorizationDecisionDecision(form.Get("decision"))
	request, err := url.ParseQuery(form.Get("request"))
	if err != nil || !decision.Valid() {
		writeError(w, errorx.New(errorx.KindInvalidArgument,
			"request is an authorization request's query, and decision approve or cancel"))
		return
	}
	signIn := ""
	if token, bearer, ok := presentedSession(r); ok && !bearer {
		signIn = token
	}
	location, err := s.issuer.Answer(r.Context(), identity.Decision{
		Request: request, Confirmation: form.Get("confirmation"), Account: form.Get("account"),
		Approved: decision == apigen.AuthorizationDecisionDecisionApprove,
	}, signIn)
	s.sendOn(w, r, location, err, http.StatusSeeOther)
}

// sendOn redirects the browser to where the issuer said, or answers
// its refusal.
func (s *Server) sendOn(w http.ResponseWriter, r *http.Request, location string, err error, status int) {
	switch {
	case errors.Is(err, identity.ErrInvalidClient), errors.Is(err, identity.ErrInvalidRedirectURI),
		errors.Is(err, identity.ErrInvalidRequest):
		writeError(w, errorx.New(errorx.KindInvalidArgument,
			"client_id names no registered client, or redirect_uri is not one it registered"))
		return
	case err != nil:
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, location, status)
}

// RequestIssuerToken answers the issuer's token endpoint, which takes
// an authorization code, a native client's refresh token, or RFC
// 8693's exchange of a CLI session's access token (ADR-0141, garam
// ADR 0340).
func (s *Server) RequestIssuerToken(w http.ResponseWriter, r *http.Request, params apigen.RequestIssuerTokenParams) {
	if s.issuer == nil {
		http.NotFound(w, r)
		return
	}
	form, refusal := oauthForm(r)
	if refusal != nil {
		writeOAuthError(w, *refusal)
		return
	}
	switch form.Get("grant_type") {
	case identity.GrantTypeTokenExchange:
		s.exchangeSessionToken(w, r, form)
	case identity.GrantTypeAuthorizationCode:
		tokens, err := s.issuer.RedeemCode(r.Context(), identity.CodeRequest{
			ClientID:     form.Get("client_id"),
			Code:         form.Get("code"),
			RedirectURI:  form.Get("redirect_uri"),
			CodeVerifier: form.Get("code_verifier"),
			DeviceName:   form.Get("device_name"),
			Proof:        dpopProof(params),
		})
		s.writeClientTokens(w, r, tokens, err)
	case identity.GrantTypeRefreshToken:
		tokens, err := s.issuer.RefreshClient(r.Context(), form.Get("client_id"), form.Get("refresh_token"),
			dpopProof(params))
		s.writeClientTokens(w, r, tokens, err)
	default:
		writeOAuthError(w, oauthRefusal(apigen.UnsupportedGrantType,
			"the grant is authorization_code, refresh_token or token exchange"))
	}
}

// dpopProof is the DPoP header of a token request, empty where it
// sent none.
func dpopProof(params apigen.RequestIssuerTokenParams) string {
	if params.DPoP == nil {
		return ""
	}
	return *params.DPoP
}

// writeClientTokens answers a registered client's token request. A
// native client's proof refused is RFC 9449's invalid_dpop_proof, and
// one without the nonce garam issued use_dpop_nonce with the nonce
// beside it.
func (s *Server) writeClientTokens(w http.ResponseWriter, r *http.Request, tokens identity.ClientTokens, err error) {
	switch {
	case errors.Is(err, dpop.ErrNonceRequired):
		nonce, nonceErr := s.issuer.Nonce(r.Context())
		if nonceErr != nil {
			writeError(w, nonceErr)
			return
		}
		w.Header().Set(dpop.NonceHeader, nonce)
		writeOAuthError(w, oauthRefusal(apigen.UseDpopNonce, "retry with the nonce in DPoP-Nonce"))
		return
	case errors.Is(err, dpop.ErrProofInvalid):
		writeOAuthError(w, oauthRefusal(apigen.InvalidDpopProof, "the DPoP proof is invalid"))
		return
	case errors.Is(err, identity.ErrInvalidClient):
		writeOAuthError(w, oauthRefusal(apigen.InvalidClient, "client_id names no registered client"))
		return
	case errors.Is(err, identity.ErrInvalidRequest):
		writeOAuthError(w, oauthRefusal(apigen.InvalidRequest,
			"a parameter is missing, or code_verifier is not RFC 7636's"))
		return
	case errors.Is(err, identity.ErrInvalidGrant):
		writeOAuthError(w, oauthRefusal(apigen.InvalidGrant,
			"the code or refresh token is not live for this client, redirect URI and verifier"))
		return
	case err != nil:
		writeError(w, err)
		return
	}
	answer := apigen.ClientTokenResponse{
		AccessToken: tokens.AccessToken,
		TokenType:   "Bearer",
		ExpiresIn:   tokens.ExpiresIn,
	}
	if tokens.IDToken != "" {
		answer.IdToken = &tokens.IDToken
	}
	if tokens.RefreshToken != "" {
		answer.RefreshToken = &tokens.RefreshToken
	}
	if tokens.Scope != "" {
		answer.Scope = &tokens.Scope
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	writeJSON(w, http.StatusOK, answer)
}

// GetUserInfo answers OpenID Connect's UserInfo endpoint.
func (s *Server) GetUserInfo(w http.ResponseWriter, r *http.Request) { s.userInfo(w, r) }

// PostUserInfo answers the UserInfo endpoint by POST, as OpenID Connect
// Core §5.3.1 asks.
func (s *Server) PostUserInfo(w http.ResponseWriter, r *http.Request) { s.userInfo(w, r) }

// userInfo answers the person of the session whose access token the
// request presents as a bearer, or 401 as RFC 6750 words it.
func (s *Server) userInfo(w http.ResponseWriter, r *http.Request) {
	if s.issuer == nil {
		http.NotFound(w, r)
		return
	}
	token := ""
	if scheme, value, found := strings.Cut(r.Header.Get("Authorization"), " "); found && strings.EqualFold(scheme, "Bearer") {
		token = value
	}
	info, err := s.issuer.UserInfo(r.Context(), token)
	switch {
	case errors.Is(err, identity.ErrInvalidToken):
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		w.WriteHeader(http.StatusUnauthorized)
		return
	case err != nil:
		writeError(w, err)
		return
	}
	answer := apigen.UserInfo{Sub: info.Subject}
	if info.Name != "" {
		answer.Name = &info.Name
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, answer)
}

// exchangeSessionToken answers RFC 8693's token exchange: the access
// token of a CLI session for a token signed for one service.
func (s *Server) exchangeSessionToken(w http.ResponseWriter, r *http.Request, form url.Values) {
	// The profile takes none of RFC 8693's other parameters, and
	// ignoring one would answer a token that is not the one asked for.
	// The scope is a desktop's exchange for a bot's, which an actor
	// token makes (ADR-0372).
	refused := []string{"resource"}
	if _, ok := form["actor_token"]; !ok {
		refused = append(refused, "scope", "errand")
	}
	for _, name := range refused {
		if _, ok := form[name]; ok {
			writeOAuthError(w, oauthRefusal(apigen.InvalidRequest, name+" is not accepted"))
			return
		}
	}
	exchanged, err := s.issuer.Exchange(r.Context(), identity.ExchangeRequest{
		SubjectToken:       form.Get("subject_token"),
		SubjectTokenType:   form.Get("subject_token_type"),
		Audience:           form.Get("audience"),
		RequestedTokenType: form.Get("requested_token_type"),
		ActorToken:         form.Get("actor_token"),
		ActorTokenType:     form.Get("actor_token_type"),
		Scope:              form.Get("scope"),
		Errand:             form.Get("errand"),
	})
	switch {
	case errors.Is(err, identity.ErrInvalidRequest):
		writeOAuthError(w, oauthRefusal(apigen.InvalidRequest, "a parameter is missing or not one the exchange takes"))
		return
	case errors.Is(err, identity.ErrInvalidTarget):
		writeOAuthError(w, oauthRefusal(apigen.InvalidTarget, "the audience is policy or codehub, or garam itself for a bot"))
		return
	case errors.Is(err, identity.ErrInvalidGrant):
		writeOAuthError(w, oauthRefusal(apigen.InvalidGrant,
			"the subject token is not a live session's access token, or the actor token is not an assertion of the session's key for a bot it owns"))
		return
	case err != nil:
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, apigen.TokenExchangeResponse{
		AccessToken:     exchanged.Token,
		IssuedTokenType: apigen.TokenExchangeResponseIssuedTokenType(identity.TokenTypeAccessToken),
		TokenType:       exchanged.Type,
		ExpiresIn:       exchanged.ExpiresIn,
	})
}
