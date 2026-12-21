package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam/lib/errorx"
)

// IssueRegisteredBotConnectionToken answers the access token of an app
// connection for the registered bot whose credential the PC presents,
// for that bot's egress gateway (garam ADR-0346). The credential must
// stand for the bot the path names; the connections decide the rest.
func (s *Server) IssueRegisteredBotConnectionToken(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	held, owner, err := s.botOrDelegated(r, orgSlug, bot)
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
	t, err := s.connections.IssueRegistered(r.Context(), orgGRN(orgSlug), held, req.Connection)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.ConnectionAccessToken{AccessToken: t.AccessToken, ExpiresAt: t.ExpiresAt, Hosts: nonNil(t.Hosts)}
	out.Header.Name, out.Header.Scheme = t.Header.Name, t.Header.Scheme
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, connectionTokenAnswer{
		ConnectionAccessToken: out, Kind: connection.TokenKind, UserAgentComment: connection.UserAgentComment(held, owner),
	})
}

// connectionTokenAnswer is the access token with the two fields the
// egress gateway reads to speak for the bot: the kind of the token's
// header and the comment it appends to its User-Agent (ADR-0374
// decision 5). The specification names them in a later change.
type connectionTokenAnswer struct {
	apigen.ConnectionAccessToken
	Kind             string `json:"kind"`
	UserAgentComment string `json:"user_agent_comment"`
}
