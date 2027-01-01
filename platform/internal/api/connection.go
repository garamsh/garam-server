package api

import (
	"errors"
	"net/http"
	"net/url"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithConnections gives the server the service that keeps an
// organization's app connections (ADR 0342). A server without it
// answers their routes unavailable.
func (s *Server) WithConnections(connections *connection.Service) *Server {
	s.connections = connections
	return s
}

// connectionManager authorizes who changes a connection the
// organization has, and answers who they are.
func (s *Server) connectionManager(r *http.Request, orgSlug apigen.Org) (grn.GRN, error) {
	if s.connections == nil {
		return grn.GRN{}, connection.ErrNotConfigured
	}
	u, err := s.manager(r)
	if err != nil {
		return grn.GRN{}, err
	}
	return u.GRN, s.authorize(r, orgGRN(orgSlug), u, org.ActionConnectionManage)
}

// ListConnectionProviders answers the apps the deployment offers: none
// where it offers no app connections.
func (s *Server) ListConnectionProviders(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	u, err := s.currentUser(r)
	if err == nil {
		err = s.authorize(r, orgGRN(orgSlug), u, org.ActionOrgRead)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.ConnectionProviderList{Providers: []apigen.ConnectionProvider{}}
	if s.connections != nil {
		for _, p := range s.connections.Providers() {
			out.Providers = append(out.Providers, apigen.ConnectionProvider{Id: p.ID, DisplayName: p.DisplayName,
				Scopes: nonNil(p.Scopes), Hosts: nonNil(p.Hosts), SlackApp: isTrue(p.SlackApp != nil),
				PersonOnly: isTrue(p.PersonOnly), EveryScope: isTrue(p.EveryScope),
				ChosenThereForEveryone: isTrue(p.ChosenThereForEveryone),
				Attribution:            attributionToAPI(p.Attribution)})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// ListConnections answers the organization's connections; never a
// token. A deployment that offers no app connections answers none, as
// ListConnectionProviders answers no app, rather than unavailable: the
// list is read, and it is empty.
func (s *Server) ListConnections(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	u, err := s.currentUser(r)
	if err == nil {
		err = s.authorize(r, orgGRN(orgSlug), u, org.ActionOrgRead)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if s.connections == nil {
		writeJSON(w, http.StatusOK, apigen.ConnectionList{Connections: []apigen.Connection{}})
		return
	}
	records, err := s.connections.List(r.Context(), orgGRN(orgSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	detail, err := s.connectionDetail(r, orgSlug, u)
	if err != nil {
		writeError(w, err)
		return
	}
	var given map[string][]connection.GivenBot
	if detail {
		if given, err = s.connections.GivenBots(r.Context(), orgGRN(orgSlug)); err != nil {
			writeError(w, err)
			return
		}
	}
	out := apigen.ConnectionList{Connections: make([]apigen.Connection, 0, len(records))}
	for _, rec := range records {
		c := s.connectionToAPI(rec)
		if detail {
			c.Account = optional(rec.Account)
			c.GivenBots = givenToAPI(rec, given[rec.Name])
		}
		out.Connections = append(out.Connections, c)
	}
	writeJSON(w, http.StatusOK, out)
}

// StartConnection answers where the person signs in to the app. It
// connects nothing: CompleteConnection asks again and does.
func (s *Server) StartConnection(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	if s.connections == nil {
		writeError(w, connection.ErrNotConfigured)
		return
	}
	u, err := s.currentUser(r)
	if err == nil {
		err = s.authorize(r, orgGRN(orgSlug), u, org.ActionConnectionManage)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.ConnectionStart
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	var scopes []string
	if body.Scopes != nil {
		scopes = *body.Scopes
	}
	location, err := s.connections.Start(r.Context(), orgGRN(orgSlug), u.GRN, body.Name, body.Provider, scopes)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.ConnectionAuthorization{AuthorizationUrl: location})
}

// CompleteConnection takes the provider's redirect back: it spends the
// flow the state names for the person signed in, and redirects to the
// organization's connections with the result. A state no live flow of
// theirs holds is refused, since there is no organization to send them
// to.
func (s *Server) CompleteConnection(w http.ResponseWriter, r *http.Request, params apigen.CompleteConnectionParams) {
	if s.connections == nil {
		writeError(w, connection.ErrNotConfigured)
		return
	}
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	flow, err := s.connections.Take(r.Context(), u.GRN, params.State)
	if err != nil {
		writeError(w, err)
		return
	}
	result, reason := "connected", ""
	switch {
	case params.Error != nil:
		result = "denied"
	case params.Code == nil || *params.Code == "":
		result = "failed"
	default:
		if err := s.authorizeOn(r, flow.Org, flow.Org, u, org.ActionConnectionManage); err != nil {
			result = "failed"
		} else if err := s.finishConnection(r, flow, params.State, *params.Code); err != nil {
			// A provider's refusal or absence, or a refusal of the
			// connection, is the person's to see on the console; anything
			// else is garam's own failure.
			if kind := errorx.KindOf(err); kind == errorx.KindInternal || kind == errorx.KindUnknown {
				writeError(w, err)
				return
			}
			result, reason = "failed", slackReason(err)
		}
	}
	q := url.Values{"connection": {flow.Name}, "result": {result}}
	if reason != "" {
		q.Set("reason", reason)
	}
	http.Redirect(w, r, "/console/orgs/"+url.PathEscape(flow.Org.Identifier)+"/connections?"+q.Encode(), http.StatusFound)
}

// slackReason is why garam did not take what Slack installed, as the
// console is told, and empty of any other refusal.
func slackReason(err error) string {
	for _, why := range []error{connection.ErrWorkspaceTaken, connection.ErrEnterprise, connection.ErrOtherWorkspace} {
		if errors.Is(err, why) {
			reason, _ := errorx.ReasonOf(why)
			return reason.Code
		}
	}
	return ""
}

// finishConnection exchanges the code and keeps what it gave. A provider
// may take long and takes a code once, so whether who connects may still
// is asked again after it, and the write alone is held to that. The
// service's tools are read after it, so nothing held waits on them.
func (s *Server) finishConnection(r *http.Request, flow connection.Flow, state, code string) error {
	exchanged, err := s.connections.Exchange(r.Context(), flow, state, code, r.URL.Query().Get("iss"))
	if err != nil {
		return err
	}
	// Asked before anything is held: the policy service is asked once for
	// each member and bot.
	told, err := s.toldOfConnection(r, flow.Org, exchanged)
	if err != nil {
		s.connections.Discard(r.Context(), exchanged, err)
		return err
	}
	var kept connection.Record
	err = s.heldTo(r, flow.Org, func(r *http.Request) error {
		u, err := s.manager(r)
		if err == nil {
			err = s.authorizeOn(r, flow.Org, flow.Org, u, org.ActionConnectionManage)
		}
		if err == nil {
			kept, err = s.connections.Keep(r.Context(), exchanged, told...)
		}
		return err
	})
	if err != nil {
		s.connections.Discard(r.Context(), exchanged, err)
		return err
	}
	if err := s.connections.Stands(r.Context(), exchanged, kept); err != nil {
		return err
	}
	s.connections.ReadAsConnected(r.Context(), kept)
	return nil
}

// toldOfConnection are who is told that the connection made by exchanged
// reaches more than it did: each member who may configure a bot that has
// it (ADR-0477 decision 4).
func (s *Server) toldOfConnection(r *http.Request, of grn.GRN, exchanged connection.Exchanged) ([]connection.Told, error) {
	bots, err := s.connections.ReachedBots(r.Context(), exchanged)
	if err != nil {
		return nil, err
	}
	return s.mayConfigure(r, of, bots...)
}

// mayConfigure are the members of of, each with a bot of bots they may
// configure.
func (s *Server) mayConfigure(r *http.Request, of grn.GRN, bots ...grn.GRN) ([]connection.Told, error) {
	if len(bots) == 0 {
		return nil, nil
	}
	members, err := s.orgs.ListMembers(r.Context(), of)
	if err != nil {
		return nil, err
	}
	probe := r.WithContext(policydecision.AsProbe(r.Context()))
	var told []connection.Told
	for _, m := range members {
		if m.SuspendedAt != nil {
			continue
		}
		c := &caller{org: of, user: &user.User{GRN: m.User}}
		for _, bot := range bots {
			may, err := s.allows(probe, c, bot, org.ActionBotConfigure)
			if err != nil {
				return nil, err
			}
			if may {
				told = append(told, connection.Told{Person: m.User, Bot: bot})
			}
		}
	}
	return told, nil
}

// DeleteConnection disconnects an app and forgets its tokens.
func (s *Server) DeleteConnection(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, name apigen.ConnectionName) {
	user, err := s.connectionManager(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.connections.Disconnect(r.Context(), orgGRN(orgSlug), name, user); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PutConnectionAllowList sets which of the organization's bots may use
// a connection.
func (s *Server) PutConnectionAllowList(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, name apigen.ConnectionName) {
	user, err := s.connectionManager(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.ConnectionAllowList
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	list := connection.AllowList{All: body.AllBots}
	if !body.AllBots {
		for _, b := range body.Bots {
			g, err := grn.Parse(b)
			if err != nil {
				writeError(w, connection.ErrAllowList)
				return
			}
			list.Bots = append(list.Bots, g)
		}
	}
	rec, err := s.connections.SetAllowList(r.Context(), orgGRN(orgSlug), name, list, user)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.connectionToAPI(rec))
}

func (s *Server) connectionToAPI(rec connection.Record) apigen.Connection {
	bots := make([]string, 0, len(rec.AllowList.Bots))
	for _, b := range rec.AllowList.Bots {
		bots = append(bots, b.String())
	}
	var tools *bool
	if rec.Called {
		tools = &rec.Called
	}
	return apigen.Connection{PersonOnly: isTrue(s.connections.Provider(rec.Provider).PersonOnly),
		Attribution: attributionToAPI(s.connections.Provider(rec.Provider).Attribution), Tools: tools, Name: rec.Name, Provider: rec.Provider, Scopes: nonNil(rec.Scopes),
		ConnectedBy: rec.ConnectedBy, ConnectedAt: rec.ConnectedAt.UTC().Truncate(time.Microsecond),
		Status:    apigen.ConnectionStatus(rec.Status),
		AllowList: apigen.ConnectionAllowList{AllBots: rec.AllowList.All, Bots: bots},
		SlackApp:  isTrue(s.connections.OfSlackApp(rec.Provider))}
}

// isTrue is a mark of the contract that is absent where it is not so.
func isTrue(is bool) *bool {
	if !is {
		return nil
	}
	return &is
}

// connectionDetail reports whether u is told which account a connection
// acts as and which bots were given it: who holds iam:connection.manage
// or iam:bot.configure on the organization.
func (s *Server) connectionDetail(r *http.Request, orgSlug apigen.Org, u *user.User) (bool, error) {
	c, err := s.callerIn(r, orgGRN(orgSlug), u)
	if err != nil {
		return false, err
	}
	for _, action := range []string{org.ActionConnectionManage, org.ActionBotConfigure} {
		if !u.OnBehalfOf.IsZero() && !org.Holds(u.Scope, action) {
			continue
		}
		allowed, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, orgGRN(orgSlug), action)
		if err != nil || allowed {
			return allowed, err
		}
	}
	return false, nil
}

// givenToAPI is the bots given rec of those its list allows.
func givenToAPI(rec connection.Record, given []connection.GivenBot) *[]apigen.GivenBot {
	out := []apigen.GivenBot{}
	for _, g := range given {
		if !connection.Allows(rec, g.Bot) {
			continue
		}
		b := apigen.GivenBot{Bot: g.Bot.String()}
		if rec.Called {
			b.Value = optional(string(g.Value))
		}
		out = append(out, b)
	}
	return &out
}
