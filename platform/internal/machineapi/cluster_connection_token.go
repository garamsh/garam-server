package machineapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	connectiongen "github.com/garamsh/garam-server/platform/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/identity"
	spec "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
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

// WithDelegations has the route accept a bot's delegated token
// presented as DPoP, which issuer verifies for the proofs naming the
// routes of origin (ADR-0374 decision 1), and records a refused one
// through audit. Without it the route reads only the instance's token.
func (c *ClusterConnection) WithDelegations(issuer *identity.Issuer, origin string, audit CredentialAudit) *ClusterConnection {
	c.issuer, c.origin, c.audit = issuer, origin, audit
	return c
}

// IssueConnectionToken answers the access token of an app connection
// for a workspace of a Bot placed on the calling record (CTOK-1 to
// CTOK-5). It authenticates the record (AUTH-1, AUTH-2) and reads the
// request; the connections decide the rest, and take the request's
// principal for a comparison alone.
//
// A bot's delegated token presented as DPoP is read instead of the
// instance's: the bot is the token's, the device that asked for it is the
// instance, and the request names nothing the token does not (ADR-0374).
func (c *ClusterConnection) IssueConnectionToken(w http.ResponseWriter, r *http.Request) {
	var delegated *identity.Accepted
	var caller grn.GRN
	if presentsDPoP(r) {
		accepted, ok := c.acceptDelegated(w, r)
		if !ok {
			return
		}
		delegated, caller = &accepted.Accepted, accepted.Device
	} else {
		var ok bool
		if caller, ok = connectedInstance(w, r, true); !ok {
			return
		}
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
	asked := bot.BotGRN(caller.Organization, req.Bot)
	var owner grn.GRN
	if delegated != nil {
		// The token names the bot; a request that names another is no
		// bot's to make, and the connections would refuse it as a
		// principal mismatch only after reading them.
		if asked != delegated.Bot || req.Principal != delegated.Bot.String() {
			writeConnectionError(w, connection.ErrNotAllowed)
			return
		}
		owner = delegated.Owner
	}
	t, err := c.tokens.Issue(r.Context(), connection.Issuance{
		Cluster: caller, Bot: asked, Connection: req.Connection,
		Principal: req.Principal,
		Sandbox:   connection.Sandbox{Namespace: req.Sandbox.Namespace, Name: req.Sandbox.Name, UID: req.Sandbox.UID},
	})
	if err != nil {
		writeConnectionError(w, err)
		return
	}
	out := connectionTokenAnswer{
		ConnectionToken:  connectiongen.ConnectionToken{AccessToken: t.AccessToken, ExpiresAt: t.ExpiresAt, Hosts: t.Hosts},
		Kind:             connection.TokenKind,
		UserAgentComment: connection.UserAgentComment(asked, owner),
	}
	out.Header.Name, out.Header.Scheme = t.Header.Name, t.Header.Scheme
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// connectionTokenAnswer is the connection token beside what the
// specification's answer does not yet name: how the token is presented
// and the comment a gateway appends to its User-Agent (ADR-0374
// decision 5).
type connectionTokenAnswer struct {
	connectiongen.ConnectionToken
	Kind             string `json:"kind"`
	UserAgentComment string `json:"user_agent_comment"`
}

// acceptDelegated answers the bot's token the request presents, whose
// device is the instance that asked for it, and writes the refusal
// itself. A token refused after the bot it was for was read is
// recorded, as at the mailbox.
func (c *ClusterConnection) acceptDelegated(w http.ResponseWriter, r *http.Request) (delegatedCall, bool) {
	token, err := dpop.Presented(r.Header.Get("Authorization"))
	if err == nil && len(r.Header.Values("Authorization")) > 1 {
		err = dpop.ErrSchemeRefused
	}
	if err == nil && (c.issuer == nil || c.origin == "") {
		err = errorx.New(errorx.KindUnavailable, "no bot token is accepted on this listener")
	}
	var accepted identity.Accepted
	if err == nil {
		accepted, err = c.issuer.AcceptDelegation(r.Context(), r, c.origin+r.URL.EscapedPath(), token)
	}
	if err == nil {
		err = identity.RequireScope(accepted.Scope, connection.ActionSecretUse)
	}
	if err == nil {
		device, perr := grn.Parse(accepted.ClientID)
		if perr != nil || !app.IsInstanceGRN(device) || device.Organization != accepted.Bot.Organization {
			err = identity.ErrDelegationRefused
		} else {
			return delegatedCall{Accepted: accepted, Device: device}, true
		}
	}
	if !accepted.Bot.IsZero() {
		device, _ := grn.Parse(accepted.ClientID)
		recordCredential(c.audit, r, audit.DelegationUseRefused(accepted.Bot,
			audit.Delegation{Owner: accepted.Owner, Device: device, Audience: c.issuer.Identifier()}, errorx.KindOf(err)))
	}
	challenge := dpop.Challenge(err)
	if errors.Is(err, identity.ErrInsufficientScope) {
		challenge = dpop.TokenType + ` error="insufficient_scope"`
	}
	if challenge != "" {
		w.Header().Set("WWW-Authenticate", challenge)
	}
	writeConnectionError(w, err)
	return delegatedCall{}, false
}

// delegatedCall is a bot's token accepted at the connection token
// route, with the instance that asked for it.
type delegatedCall struct {
	identity.Accepted
	Device grn.GRN
}
