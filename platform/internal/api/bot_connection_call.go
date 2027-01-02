package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The routes by which a bot uses the connections it was given (ADR-0477
// decision 6). Each takes the bot's own token that names a run.

const (
	// scopeToolCall is the scope a bot's token names to reach them.
	scopeToolCall = "iam:bot.tool-call"
	maxWhy        = 500
	// maxCallBody bounds the body of a call, well past the arguments'
	// own bound, which is what a larger one is told.
	maxCallBody      = 1 << 20
	botToolsPageSize = 100
)

var (
	errBotsAlone     = errorx.New(errorx.KindPermissionDenied, "a bot's token alone reaches this")
	errRunRestricted = errorx.NewWithReason(errorx.KindPermissionDenied, errorx.Reason{Code: "bot.run_restricted"},
		"a run of this kind may not use connections")
	errCallID   = errorx.New(errorx.KindInvalidArgument, "requestId is a UUID the bot drew")
	errCallName = errorx.New(errorx.KindInvalidArgument, "connection and tool are names of at most 128 characters")
	errCallWhy  = errorx.New(errorx.KindInvalidArgument, "why is at most 500 characters")
	errCallPage = errorx.New(errorx.KindInvalidArgument, "pageToken is not one this list gave")
)

var callNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// WithConnectionCalls serves the calls bots make of their connections.
func (s *Server) WithConnectionCalls(calls *connection.Calls) *Server {
	s.connectionCalls = calls
	return s
}

// botRun is the run of the bot that calls.
type botRun struct {
	org, bot grn.GRN
	id       uuid.UUID
}

// connectionRun admits the bot of the path with its delegated token for a
// run that may use connections. The run is the token's alone.
func (s *Server) connectionRun(r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) (botRun, error) {
	if !delegatedPresented(r) {
		if botCredentialPresented(r) {
			return botRun{}, botrun.ErrNone
		}
		if _, err := s.currentUser(r); err != nil {
			return botRun{}, err
		}
		return botRun{}, errBotsAlone
	}
	u, err := s.delegated(r)
	if err != nil {
		return botRun{}, err
	}
	of := botRun{org: orgGRN(orgSlug), bot: botGRN(orgSlug, botSlug)}
	if u.GRN != of.bot {
		return botRun{}, registration.ErrBotNotFound
	}
	if err := identity.RequireScope(u.Scope, scopeToolCall); err != nil {
		return botRun{}, err
	}
	at := forRun(r)
	if at == nil {
		return botRun{}, botrun.ErrNone
	}
	// The kinds are named one by one: one added later is restricted until
	// it is put here.
	if !slices.Contains([]botrun.Kind{botrun.KindChat, botrun.KindOwner, botrun.KindGiven,
		botrun.KindAutomation, botrun.KindWait, botrun.KindSlack}, at.run.Kind) {
		return botRun{}, errRunRestricted
	}
	if of.id, err = uuid.Parse(at.run.ID); err != nil {
		return botRun{}, botrun.ErrOver
	}
	if s.connectionCalls == nil {
		return botRun{}, connection.ErrNotConfigured
	}
	return of, nil
}

// ListBotConnectionTools implements apigen.ServerInterface.
func (s *Server) ListBotConnectionTools(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug, params apigen.ListBotConnectionToolsParams) {
	out, err := s.botConnectionTools(r, orgSlug, botSlug, params)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) botConnectionTools(r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug,
	params apigen.ListBotConnectionToolsParams) (apigen.BotConnectionToolList, error) {
	refuses := true
	out := apigen.BotConnectionToolList{Tools: []apigen.BotConnectionTool{}, RefusesAsked: &refuses}
	of, err := s.connectionRun(r, orgSlug, botSlug)
	if err != nil {
		return out, err
	}
	page, err := listfilter.ParsePage(params.PageSize, nil, botToolsPageSize)
	if err != nil {
		return out, err
	}
	after := ""
	if params.PageToken != nil {
		name, err := base64.RawURLEncoding.DecodeString(*params.PageToken)
		if err != nil {
			return out, errCallPage
		}
		after = string(name)
	}
	tools, err := s.connectionCalls.Tools(r.Context(), of.org, of.bot, of.id)
	if err != nil {
		return out, err
	}
	from, found := slices.BinarySearchFunc(tools, after, func(t connection.BotTool, name string) int {
		return strings.Compare(t.Name, name)
	})
	if found {
		from++
	}
	tools = tools[from:]
	if len(tools) > page.Size {
		tools = tools[:page.Size]
		next := base64.RawURLEncoding.EncodeToString([]byte(tools[page.Size-1].Name))
		out.NextPageToken = &next
	}
	for _, t := range tools {
		tool := apigen.BotConnectionTool{Connection: t.Connection, Name: t.Name, Tool: t.Tool.Name,
			Description: optional(t.Tool.Description)}
		if t.Tool.Reads {
			tool.Reads = &t.Tool.Reads
		}
		if t.PersonOnly {
			tool.PersonOnly = &t.PersonOnly
		}
		// Its numbers are given with the digits the service wrote.
		var schema map[string]any
		d := json.NewDecoder(bytes.NewReader(t.Tool.InputSchema))
		d.UseNumber()
		if err := d.Decode(&schema); err != nil {
			return out, errorx.Wrap(err, "read the schema of a tool", errorx.KindInternal)
		}
		tool.InputSchema = &schema
		out.Tools = append(out.Tools, tool)
	}
	return out, nil
}

// CallBotConnectionTool implements apigen.ServerInterface.
func (s *Server) CallBotConnectionTool(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) {
	shown, err := s.callBotConnectionTool(w, r, orgSlug, botSlug)
	s.writeBotCall(w, r, orgSlug, shown, err)
}

func (s *Server) callBotConnectionTool(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org,
	botSlug apigen.BotSlug) (connection.Shown, error) {
	of, err := s.connectionRun(r, orgSlug, botSlug)
	if err != nil {
		return connection.Shown{}, err
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxCallBody)
	var body apigen.ConnectionCallRequest
	if err := decodeJSON(r, &body); err != nil {
		return connection.Shown{}, err
	}
	why := ""
	if body.Why != nil {
		why = *body.Why
	}
	switch {
	// The run's own ID is the key of what the bot says last in it.
	case body.RequestId == uuid.Nil || body.RequestId == of.id:
		return connection.Shown{}, errCallID
	case !callNamePattern.MatchString(body.Connection) || !callNamePattern.MatchString(body.Tool):
		return connection.Shown{}, errCallName
	case utf8.RuneCountInString(why) > maxWhy:
		return connection.Shown{}, errCallWhy
	}
	call, err := s.connectionCalls.Make(r.Context(), connection.Request{
		Org: of.org, Bot: of.bot, Run: of.id, Connection: body.Connection, Tool: body.Tool,
		Arguments: body.Arguments, Why: why, ID: body.RequestId,
		RefuseAsked: body.RefuseAsked != nil && *body.RefuseAsked,
	})
	var past *operator.Exceeded
	if errors.As(err, &past) {
		err = errorx.WrapWithCode(past, "connection.call_limit",
			"the bot made as many calls of this connection as it may in a minute", nil)
	}
	if errors.Is(err, connection.ErrNobody) {
		s.tellNobodyAnswers(r, of, body.Connection)
	}
	if err != nil {
		return connection.Shown{}, err
	}
	return s.connectionCalls.Shown(r.Context(), call)
}

// tellNobodyAnswers tells who may configure the bot of a run that a call
// of its through the connection name would be asked and nobody answers
// for it (ADR-0483 decision 7). The call is refused whether or not they
// could be told, so a failure is logged and not answered.
func (s *Server) tellNobodyAnswers(r *http.Request, of botRun, name string) {
	done, err := s.connections.NobodyAnswersTold(r.Context(), of.org, of.bot)
	if done {
		return
	}
	var told []connection.Told
	if err == nil {
		told, err = s.mayConfigure(r, of.org, of.bot)
	}
	if err == nil {
		err = s.connections.NobodyAnswers(r.Context(), of.org, name, told)
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "could not tell that nobody answers for a bot",
			slog.String("bot", of.bot.String()), slog.String("error", err.Error()))
	}
}

// ReadConnectionCall implements apigen.ServerInterface.
func (s *Server) ReadConnectionCall(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug, callID apigen.ConnectionCallID) {
	shown, err := s.readBotCall(r, orgSlug, botSlug, callID)
	s.writeBotCall(w, r, orgSlug, shown, err)
}

func (s *Server) readBotCall(r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug,
	callID apigen.ConnectionCallID) (connection.Shown, error) {
	of, err := s.connectionRun(r, orgSlug, botSlug)
	if err != nil {
		return connection.Shown{}, err
	}
	id, err := uuid.Parse(callID)
	if err != nil {
		return connection.Shown{}, connection.ErrNoCall
	}
	call, err := s.connectionCalls.Read(r.Context(), of.org, of.bot, of.id, id)
	if err != nil {
		return connection.Shown{}, err
	}
	return s.connectionCalls.Shown(r.Context(), call)
}

// writeBotCall answers the bot a call. Words of the service in it mean
// that the run was marked before they were given (connection.Calls), so
// the rest of the request is held to the mark.
func (s *Server) writeBotCall(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, shown connection.Shown, err error) {
	if at := forRun(r); err == nil && at != nil {
		at.said = true
		if shown.Result.Answer != "" || shown.Result.Words != "" {
			at.run.Outside = true
		}
	}
	s.writeConnectionCall(w, r, orgSlug, grn.GRN{}, shown, err)
}
