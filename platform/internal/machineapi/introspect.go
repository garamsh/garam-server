package machineapi

import (
	"net/http"

	"github.com/google/uuid"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/operator"
)

// WithIdentity has the server answer introspection of the tokens
// issuer signed (ADR-0141) to the installations principals
// authenticates, and exchange an installation's assertion for the
// issuer's token (ADR-0192 decision 7). Without either the
// introspection answers 404 as any path the listener has no route for
// does, and the exchange refuses an installation as unavailable.
func (s *Server) WithIdentity(issuer *identity.Issuer, principals *identity.Principals) *Server {
	s.issuer, s.principals = issuer, principals
	return s
}

// IntrospectIssuedToken answers RFC 7662's introspection of a token
// garam issued, to the installation of the app whose audience it was
// issued for, where the app introspects it. The caller
// authenticates by `private_key_jwt` and so reads no identity off the
// request otherwise, as the client assertion exchange does.
func (s *Server) IntrospectIssuedToken(w http.ResponseWriter, r *http.Request) {
	if s.issuer == nil || s.principals == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")

	form, refusal := assertionForm(r)
	if refusal != nil {
		writeOAuthError(w, refusal)
		return
	}
	if form.Get("client_assertion_type") != operator.ClientAssertionTypeJWT {
		writeOAuthError(w, &oauthRefusal{machinegen.InvalidRequest,
			"client_assertion_type is " + operator.ClientAssertionTypeJWT})
		return
	}
	for _, name := range []string{"token", "client_id", "client_assertion"} {
		if form.Get(name) == "" {
			writeOAuthError(w, &oauthRefusal{machinegen.InvalidRequest, name + " is required"})
			return
		}
	}
	installation, err := s.principals.AuthenticateIntrospector(r.Context(),
		sourceOf(r), form.Get("client_id"), form.Get("client_assertion"))
	if err != nil {
		writeOAuthError(w, err)
		return
	}
	// An installation reads the tokens of the audience its app's slug
	// is, and no other's. A token bound to a key is active only where
	// the installation names, as dpop_jkt, the thumbprint of the key of
	// the proof it verified with the token (ADR-0374 decision 7): garam
	// holds no request of the bot's to check a proof against, so the
	// installation, which proved itself above, is the one that did.
	proofKey := ""
	if values, ok := form["dpop_jkt"]; ok {
		if proofKey = values[0]; proofKey == "" {
			writeOAuthError(w, &oauthRefusal{machinegen.InvalidRequest, "dpop_jkt is the thumbprint of the proof's key"})
			return
		}
	}
	claims, active, err := s.issuer.Introspect(r.Context(), installation.Service, form.Get("token"), proofKey)
	if err != nil {
		writeOAuthError(w, err)
		return
	}
	if !active {
		writeJSON(w, http.StatusOK, machinegen.Introspection{Active: false})
		return
	}
	iat, exp := int(claims.IssuedAt.Unix()), int(claims.IssuedAt.Add(claims.Lifetime).Unix())
	answer := machinegen.Introspection{
		Active: true,
		Iss:    &claims.Issuer,
		Sub:    &claims.Subject,
		Aud:    &claims.Audience,
		Iat:    &iat,
		Exp:    &exp,
		Jti:    &claims.JTI,
		Sid:    &claims.SessionID,
	}
	if claims.Actor != "" {
		answer.Act = &struct {
			Sub string `json:"sub"`
		}{Sub: claims.Actor}
		answer.ClientId, answer.Scope = &claims.ClientID, &claims.Scope
		if run, err := uuid.Parse(claims.BotRun); err == nil {
			answer.BotRun = &run
		}
	}
	writeJSON(w, http.StatusOK, answer)
}
