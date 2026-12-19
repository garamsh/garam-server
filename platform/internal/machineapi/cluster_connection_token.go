package machineapi

import (
	"context"
	"encoding/json"
	"net/http"

	connectiongen "github.com/garamsh/garam-server/platform/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/connection"
	spec "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam/lib/errorx"
)

// connectionTokenMaxBytes bounds a connection token request's body,
// which CTOK-1's members fit well within at their bounds.
const connectionTokenMaxBytes = 16 << 10

// ConnectionTokens issues an app connection's access token to the
// connector of a record; a *connection.Service is one.
type ConnectionTokens interface {
	Issue(ctx context.Context, iss connection.Issuance) (connection.Token, error)
}

// WithConnections issues app connections' access tokens from tokens
// (garam ADR-0344). Without it the route answers 503.
func (c *ClusterConnection) WithConnections(tokens ConnectionTokens) *ClusterConnection {
	c.tokens = tokens
	return c
}

// IssueConnectionToken answers the access token of an app connection
// for a workspace of a Bot placed on the calling record (CTOK-1 to
// CTOK-5). It authenticates the record (AUTH-1, AUTH-2) and reads the
// request; the connections decide the rest, and take the request's
// principal for a comparison alone.
func (c *ClusterConnection) IssueConnectionToken(w http.ResponseWriter, r *http.Request) {
	caller, ok := connectedInstance(w, r, true)
	if !ok {
		return
	}
	if c.tokens == nil {
		writeConnectionError(w, connection.ErrNotConfigured)
		return
	}
	var req spec.ConnectionTokenRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, connectionTokenMaxBytes)).Decode(&req); err != nil {
		writeConnectionError(w, errorx.New(errorx.KindInvalidArgument, "the body is not a connection token request"))
		return
	}
	if err := spec.CheckConnectionTokenRequest(req); err != nil {
		writeConnectionError(w, errorx.Wrap(err, "connection token request", errorx.KindInvalidArgument))
		return
	}
	t, err := c.tokens.Issue(r.Context(), connection.Issuance{
		Cluster: caller, Bot: bot.BotGRN(caller.Organization, req.Bot), Connection: req.Connection,
		Principal: req.Principal,
		Sandbox:   connection.Sandbox{Namespace: req.Sandbox.Namespace, Name: req.Sandbox.Name, UID: req.Sandbox.UID},
	})
	if err != nil {
		writeConnectionError(w, err)
		return
	}
	out := connectiongen.ConnectionToken{AccessToken: t.AccessToken, ExpiresAt: t.ExpiresAt, Hosts: t.Hosts}
	out.Header.Name, out.Header.Scheme = t.Header.Name, t.Header.Scheme
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}
