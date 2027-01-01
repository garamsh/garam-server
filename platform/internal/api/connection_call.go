package api

import (
	"bytes"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// errCallByPerson refuses a route of an ask to a caller that is not a
// person: a bot presses nothing.
var errCallByPerson = errorx.New(errorx.KindPermissionDenied, "only a person answers what a bot asks")

var errPress = errorx.New(errorx.KindInvalidArgument, "press is allow, deny, send_again or end")

// WithConnectionAsks serves the reading and the pressing of what bots
// ask of their connections.
func (s *Server) WithConnectionAsks(asks *connection.Asks) *Server {
	s.connectionAsks = asks
	return s
}

// errByHand refuses a session a person does not sit at: a command line
// one is read by whatever has their shell, a bot among them.
var errByHand = errorx.New(errorx.KindPermissionDenied, "do this in a browser or in garam's app")

// byHand admits a person in person whose session is a browser's, or an
// app's, which is bound to a key. A CLI's is neither.
func (s *Server) byHand(r *http.Request, notInPerson error) (*user.User, error) {
	current, err := s.currentSession(r)
	if err != nil {
		return nil, err
	}
	if !current.user.InPerson() {
		return nil, notInPerson
	}
	if current.session.Kind != authn.SessionBrowser && current.session.Key == "" {
		return nil, errByHand
	}
	return current.user, nil
}

// asksCall admits a member by hand.
func (s *Server) asksCall(r *http.Request, orgSlug apigen.Org) (grn.GRN, error) {
	u, err := s.byHand(r, errCallByPerson)
	if err != nil {
		return grn.GRN{}, err
	}
	if err := s.authorize(r, orgGRN(orgSlug), u, org.ActionOrgRead); err != nil {
		return grn.GRN{}, err
	}
	if s.connectionAsks == nil {
		return grn.GRN{}, connection.ErrNotConfigured
	}
	return u.GRN, nil
}

// GetConnectionCall answers an ask of a call.
func (s *Server) GetConnectionCall(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, callID apigen.ConnectionCallID) {
	person, err := s.asksCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	id, err := uuid.Parse(callID)
	if err != nil {
		writeError(w, connection.ErrNoCall)
		return
	}
	shown, err := s.connectionAsks.Get(r.Context(), orgGRN(orgSlug), person, id)
	s.writeCallFor(w, r, orgSlug, person, shown, err)
}

// AnswerConnectionCall presses what a bot asked.
func (s *Server) AnswerConnectionCall(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, callID apigen.ConnectionCallID) {
	person, err := s.asksCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	id, err := uuid.Parse(callID)
	if err != nil {
		writeError(w, connection.ErrNoCall)
		return
	}
	var body apigen.ConnectionCallAnswer
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if !body.Press.Valid() {
		writeError(w, errPress)
		return
	}
	shown, err := s.connectionAsks.Press(r.Context(), orgGRN(orgSlug), person, id, body.Revision, body.Digest,
		connection.Press(body.Press))
	s.writeCallFor(w, r, orgSlug, person, shown, err)
}

// writeCallFor is writeConnectionCall for a person, who is told of a Slack
// channel what they may see of it.
func (s *Server) writeCallFor(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, person grn.GRN, shown connection.Shown, err error) {
	var out apigen.ConnectionCall
	if err == nil {
		out, err = connectionCallToAPI(orgSlug, shown)
	}
	if err == nil {
		err = s.nameSlackChannels(r.Context(), orgGRN(orgSlug), person, &out)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func writeConnectionCall(w http.ResponseWriter, orgSlug apigen.Org, shown connection.Shown, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := connectionCallToAPI(orgSlug, shown)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func connectionCallToAPI(orgSlug apigen.Org, c connection.Shown) (apigen.ConnectionCall, error) {
	name, orgName := c.Connection+"__"+c.Tool, string(orgSlug)
	out := apigen.ConnectionCall{
		Id: c.ID.String(), Org: &orgName, Bot: c.Bot.String(), Connection: c.Connection, Provider: &c.Provider,
		Service: c.Service, Tool: c.Tool, Name: &name, State: string(c.State), Revision: c.Revision,
	}
	if c.Reads {
		out.Reads = &c.Reads
	}
	if c.Result.Answer != "" {
		out.Answer = &c.Result.Answer
	}
	if c.Result.Cut {
		out.Cut = &c.Result.Cut
	}
	if !c.AskedAt.IsZero() {
		out.AskedAt = &c.AskedAt
	}
	if !c.EndedAt.IsZero() {
		out.EndedAt = &c.EndedAt
	}
	if c.Reason != "" {
		reason := string(c.Reason)
		out.Reason = &reason
	}
	if c.Result.Words != "" {
		out.Words = &c.Result.Words
	}
	if !c.WaitsFor.IsZero() {
		out.WaitsFor = &apigen.TaskPerson{Id: c.WaitsFor.String(), Name: c.WaitsName}
	}
	if !c.AnsweredBy.IsZero() {
		out.AnsweredBy = &apigen.TaskPerson{Id: c.AnsweredBy.String(), Name: c.AnsweredName}
	}
	if len(c.Presses) > 0 {
		presses := make([]string, len(c.Presses))
		for i, p := range c.Presses {
			presses[i] = string(p)
		}
		out.Presses = &presses
	}
	if c.Contents == nil {
		return out, nil
	}
	arguments, err := callArguments(c.Contents.Arguments)
	if err != nil {
		return apigen.ConnectionCall{}, err
	}
	out.Asked = &apigen.ConnectionCallAsked{Arguments: arguments, Digest: c.Digest}
	if c.Contents.Account != "" {
		out.Asked.Account = &c.Contents.Account
	}
	if c.Contents.Why != "" {
		out.Asked.Why = &c.Contents.Why
	}
	return out, nil
}

// callArguments answers each member of the arguments in their order, a
// member written twice both times, with every digit as it is sent.
func callArguments(object string) ([]apigen.ConnectionCallArgument, error) {
	d := json.NewDecoder(bytes.NewReader([]byte(object)))
	if _, err := d.Token(); err != nil {
		return nil, errorx.Wrap(err, "read the arguments of a call", errorx.KindInternal)
	}
	out := []apigen.ConnectionCallArgument{}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return nil, errorx.Wrap(err, "read the arguments of a call", errorx.KindInternal)
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return nil, errorx.Wrap(err, "read the arguments of a call", errorx.KindInternal)
		}
		name, _ := key.(string)
		text := string(value)
		if len(value) > 0 && value[0] == '"' {
			if err := json.Unmarshal(value, &text); err != nil {
				return nil, errorx.Wrap(err, "read the arguments of a call", errorx.KindInternal)
			}
		}
		out = append(out, apigen.ConnectionCallArgument{Name: name, Text: text, Value: value})
	}
	return out, nil
}
