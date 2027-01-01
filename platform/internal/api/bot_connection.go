package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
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
)

// errBotSettingByPerson refuses a route of what a bot is given to a
// caller that is not a person: a bot widens nothing of its own.
var errBotSettingByPerson = errorx.New(errorx.KindPermissionDenied, "only a person sets what a bot is given")

// botSetting admits a person who may configure the bot: what the routes
// of a bot's connections and answerer take. No bot's token does, and
// what changes a setting takes a session held by hand.
func (s *Server) botSetting(r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) (bot, person grn.GRN, err error) {
	if s.connections == nil {
		return grn.GRN{}, grn.GRN{}, connection.ErrNotConfigured
	}
	var u *user.User
	if r.Method == http.MethodGet {
		if u, err = s.currentUser(r); err == nil && !u.InPerson() {
			err = errBotSettingByPerson
		}
	} else {
		u, err = s.byHand(r, errBotSettingByPerson)
	}
	if err != nil {
		return grn.GRN{}, grn.GRN{}, err
	}
	bot = botGRN(orgSlug, botSlug)
	if err := s.authorizeOn(r, orgGRN(orgSlug), bot, u, org.ActionBotConfigure); err != nil {
		return grn.GRN{}, grn.GRN{}, err
	}
	return bot, u.GRN, nil
}

// ListBotConnections answers the connections a bot can have and which
// it has.
func (s *Server) ListBotConnections(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) {
	bot, _, err := s.botSetting(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	had, err := s.connections.BotConnections(r.Context(), orgGRN(orgSlug), bot)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.BotConnectionList{Connections: make([]apigen.BotConnection, len(had))}
	for i, c := range had {
		out.Connections[i] = s.botConnectionToAPI(c, had)
	}
	writeJSON(w, http.StatusOK, out)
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
	writeJSON(w, http.StatusOK, s.botConnectionToAPI(c, nil))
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
func (s *Server) botConnectionToAPI(c connection.BotConnection, had []connection.BotConnection) apigen.BotConnection {
	out := apigen.BotConnection{Connection: c.Name, Provider: c.Provider, Account: optional(c.Account),
		Given: c.Value != ""}
	switch {
	case !c.Called:
		out.NoValue = optional(noValueShell)
	case out.Given:
		out.Value = optional(string(c.Value))
	}
	switch {
	case c.Status == connection.StatusReconnectNeeded:
		out.Unusable = optional(unusableReconnect)
	case !out.Given && s.connections.SameService(c, had):
		out.Unusable = optional(unusableSameService)
	}
	return out
}

// GetBotAnswerer answers who a bot's asks go to.
func (s *Server) GetBotAnswerer(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) {
	bot, _, err := s.botSetting(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	a, err := s.connections.Answerer(r.Context(), orgGRN(orgSlug), bot)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, answererToAPI(a))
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
