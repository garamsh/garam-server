package api

import (
	"context"
	"errors"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// noValueShell is why a connection garam does not call has no value.
const noValueShell = "shell"

var errBotConnectionValue = errorx.New(errorx.KindInvalidArgument, "value is allow or ask")

// The reasons a bot's connection cannot be used.
const (
	unusableReconnect   = "reconnect_needed"
	unusableSameService = "same_service"
	unusableBlocked     = "blocked"
)

// errBotSettingByPerson refuses a route of what a bot is given to a
// caller that is not a person: a bot widens nothing of its own.
var errBotSettingByPerson = errorx.New(errorx.KindPermissionDenied, "only a person sets what a bot is given")

// botSetting admits a person who may configure the bot: what the routes
// that change a bot's connections and answerer take. No bot's token
// does, and what changes a setting takes a session held by hand.
func (s *Server) botSetting(r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) (bot, person grn.GRN, err error) {
	if s.connections == nil {
		return grn.GRN{}, grn.GRN{}, connection.ErrNotConfigured
	}
	u, err := s.byHand(r, errBotSettingByPerson)
	if err != nil {
		return grn.GRN{}, grn.GRN{}, err
	}
	bot = botGRN(orgSlug, botSlug)
	if err := s.authorizeOn(r, orgGRN(orgSlug), bot, u, org.ActionBotConfigure); err != nil {
		return grn.GRN{}, grn.GRN{}, err
	}
	return bot, u.GRN, nil
}

// botReader is a person who reads what a bot is given.
type botReader struct {
	bot grn.GRN
	// mayChange is that they may configure the bot.
	mayChange bool
	// accounts is that they are told which accounts connections are of.
	accounts bool
}

// botReading admits a person who may configure the bot, and the owner of
// a registered bot, who reads and changes nothing by it.
func (s *Server) botReading(r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) (botReader, error) {
	if s.connections == nil {
		return botReader{}, connection.ErrNotConfigured
	}
	u, err := s.currentUser(r)
	if err != nil {
		return botReader{}, err
	}
	if !u.InPerson() {
		return botReader{}, errBotSettingByPerson
	}
	out := botReader{bot: botGRN(orgSlug, botSlug)}
	c, err := s.callerIn(r, orgGRN(orgSlug), u)
	if err != nil {
		return botReader{}, err
	}
	// Whether they may change is no refusal of theirs to record.
	probe := r.WithContext(policydecision.AsProbe(r.Context()))
	if out.mayChange, err = s.allows(probe, c, out.bot, org.ActionBotConfigure); err != nil {
		return botReader{}, err
	}
	out.accounts = out.mayChange
	if !out.mayChange {
		owns, err := s.ownsRegistration(r.Context(), c, out.bot)
		if err != nil {
			return botReader{}, err
		}
		if !owns {
			return botReader{}, s.authorizeOn(r, orgGRN(orgSlug), out.bot, u, org.ActionBotConfigure)
		}
		if out.accounts, err = s.allows(probe, c, c.org, org.ActionOrgUpdate); err != nil {
			return botReader{}, err
		}
	}
	return out, nil
}

// ownsRegistration reports whether the caller registered bot, the
// registration stands and their membership is not suspended.
func (s *Server) ownsRegistration(ctx context.Context, c *caller, bot grn.GRN) (bool, error) {
	if s.registrations == nil {
		return false, nil
	}
	b, err := s.registrations.Get(ctx, bot)
	if errors.Is(err, registration.ErrBotNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if b.Organization != c.org || b.Owner != c.user.GRN || b.State != registration.StateActive {
		return false, nil
	}
	// No policy is asked of the owner, so a suspension is read here.
	m, err := s.orgs.GetMember(ctx, c.org, c.user.GRN)
	if err != nil {
		return false, err
	}
	return m.SuspendedAt == nil, nil
}

// ListBotConnections answers the connections a bot can have and which
// it has.
func (s *Server) ListBotConnections(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) {
	reader, err := s.botReading(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	had, err := s.connections.BotConnections(r.Context(), orgGRN(orgSlug), reader.bot)
	if err != nil {
		writeError(w, err)
		return
	}
	blocked, err := s.blockedConnections(r, orgGRN(orgSlug), reader.bot, had)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.BotConnectionList{Connections: make([]apigen.BotConnection, len(had)), MayChange: &reader.mayChange}
	for i, c := range had {
		if !reader.accounts {
			c.Account = ""
		}
		out.Connections[i] = s.botConnectionToAPI(c, had, blocked[c.Name])
	}
	writeJSON(w, http.StatusOK, out)
}

// blockedConnections are those of had that garam calls itself and a rule
// keeps the bot from.
func (s *Server) blockedConnections(r *http.Request, of, bot grn.GRN, had []connection.BotConnection) (map[string]bool, error) {
	if s.connectionCalls == nil {
		return nil, nil
	}
	var names []string
	for _, c := range had {
		if c.Called {
			names = append(names, c.Name)
		}
	}
	// Reading a screen is no use of a tool, so no refusal is recorded.
	return s.connectionCalls.Blocked(policydecision.AsProbe(r.Context()), of, bot, names)
}

// SetBotConnection gives a bot a connection, or sets whether it asks
// first.
func (s *Server) SetBotConnection(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug, name apigen.ConnectionName) {
	bot, person, err := s.botSetting(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotConnectionSettings
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if !body.Value.Valid() {
		writeError(w, errBotConnectionValue)
		return
	}
	// An ask is answered in the Inbox, which an organization whose tasks
	// are not moved has none of.
	if connection.Value(body.Value) == connection.ValueAsk && s.tasks != nil {
		if err := s.tasks.Open(r.Context(), orgGRN(orgSlug)); err != nil {
			writeError(w, err)
			return
		}
	}
	c, err := s.connections.SetBotConnection(r.Context(), orgGRN(orgSlug), name, bot, connection.Value(body.Value), person)
	if err != nil {
		writeError(w, err)
		return
	}
	blocked, err := s.blockedConnections(r, orgGRN(orgSlug), bot, []connection.BotConnection{c})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.botConnectionToAPI(c, nil, blocked[c.Name]))
}

// RemoveBotConnection takes a connection from a bot.
func (s *Server) RemoveBotConnection(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug, name apigen.ConnectionName) {
	bot, _, err := s.botSetting(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.connections.RemoveBotConnection(r.Context(), orgGRN(orgSlug), name, bot); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// botConnectionToAPI renders c among the bot's connections had.
func (s *Server) botConnectionToAPI(c connection.BotConnection, had []connection.BotConnection, blocked bool) apigen.BotConnection {
	out := apigen.BotConnection{Connection: c.Name, Provider: c.Provider, Account: optional(c.Account),
		Given: c.Value != "", PersonOnly: isTrue(s.connections.Provider(c.Provider).PersonOnly),
		Attribution: attributionToAPI(s.connections.Provider(c.Provider).Attribution)}
	switch {
	case !c.Called:
		out.NoValue = optional(noValueShell)
	case out.Given:
		out.Value = optional(string(c.Value))
	}
	// In the order a call is refused.
	switch {
	case blocked:
		out.Unusable = optional(unusableBlocked)
	case c.Status == connection.StatusReconnectNeeded:
		out.Unusable = optional(unusableReconnect)
	case !out.Given && s.connections.SameService(c, had):
		out.Unusable = optional(unusableSameService)
	}
	return out
}

// GetBotAnswerer answers who a bot's asks go to.
func (s *Server) GetBotAnswerer(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) {
	reader, err := s.botReading(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	a, err := s.connections.Answerer(r.Context(), orgGRN(orgSlug), reader.bot)
	if err != nil {
		writeError(w, err)
		return
	}
	out := answererToAPI(a)
	out.MayChange = &reader.mayChange
	writeJSON(w, http.StatusOK, out)
}

// SetBotAnswerer names who a bot's asks go to.
func (s *Server) SetBotAnswerer(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) {
	bot, _, err := s.botSetting(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotAnswererSettings
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	person, err := grn.Parse(body.Answerer)
	if err != nil {
		writeError(w, connection.ErrAnswerer)
		return
	}
	a, err := s.connections.NameAnswerer(r.Context(), orgGRN(orgSlug), bot, person)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, answererToAPI(a))
}

func answererToAPI(a connection.Answerer) apigen.BotAnswerer {
	out := apigen.BotAnswerer{Settable: a.Settable}
	if !a.Person.IsZero() {
		out.Answerer = &apigen.TaskPerson{Id: a.Person.String(), Name: a.Name}
	}
	return out
}
