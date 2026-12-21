package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam/lib/errorx"
)

// IssueRegisteredBotConnectionToken answers the access token of an app
// connection for the registered bot whose token the PC presents, for
// that bot's egress gateway (garam ADR-0346). The token must stand for
// the bot the path names; the connections decide the rest.
func (s *Server) IssueRegisteredBotConnectionToken(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	who, err := s.botActor(r, orgSlug, bot, connection.ActionSecretUse)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.connections == nil {
		writeError(w, connection.ErrNotConfigured)
		return
	}
	var req apigen.RegisteredBotConnectionTokenRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := connection.CheckName(req.Connection); err != nil {
		writeError(w, errorx.Wrap(err, "connection token request", errorx.KindInvalidArgument))
		return
	}
	t, err := s.connections.IssueRegistered(r.Context(), orgGRN(orgSlug), who.GRN, req.Connection)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.ConnectionAccessToken{
		AccessToken: t.AccessToken, ExpiresAt: t.ExpiresAt, Hosts: nonNil(t.Hosts),
		Kind: connection.TokenKind, UserAgentComment: connection.UserAgentComment(who.GRN, who.OnBehalfOf),
	}
	out.Header.Name, out.Header.Scheme = t.Header.Name, t.Header.Scheme
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}
