package connection

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	// DefaultCallsPerMinute is how many calls a minute a bot makes of one
	// connection where `serve` names no other bound (ADR-0477 decision
	// 14).
	DefaultCallsPerMinute = 120
	// toolsStale is how old a tools' list is when it is read again.
	toolsStale = 10 * time.Minute
	// toolsClaim is how long one replica's reading keeps the others from
	// reading the same list: longer than a listing lasts.
	toolsClaim = 2 * time.Minute
	// readAsMade is how long a connection that is being made waits for
	// its tools; a list not read by then is read when asked for.
	readAsMade = 10 * time.Second
	// maxTools and maxToolsBytes cut a list as garam's ADR-0223 decision
	// 5 cuts one.
	maxTools      = 128
	maxToolsBytes = 1 << 20
)

// toolNamePattern is a tool's name as bot interface 12's TOOLS-1 takes
// one.
var toolNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// ToolList is a connection's tools as last read. ReadAt is zero where
// none were.
type ToolList struct {
	Tools  []Tool
	ReadAt time.Time
}

// Tools answers the tools of a connection whose service garam calls,
// reading them again where the list is 10 minutes old. A list that
// cannot be read again is answered as it was.
func (s *Service) Tools(ctx context.Context, org grn.GRN, name string) ([]Tool, error) {
	r, p, err := s.called(ctx, org, name)
	if err != nil {
		return nil, err
	}
	list, err := s.store.ToolList(ctx, org, name)
	if err != nil {
		return nil, err
	}
	if !list.ReadAt.IsZero() && s.now().Sub(list.ReadAt) < toolsStale {
		return list.Tools, nil
	}
	read, ok, err := s.readTools(ctx, r, p, s.now().Add(-toolsStale))
	switch {
	case ok:
		return read, nil
	case err != nil && list.ReadAt.IsZero():
		return nil, err
	case err != nil:
		s.logger.WarnContext(ctx, "app connection tools were not read again", slog.String("org", org.String()),
			slog.String("connection", name), slog.String("reason", reasonOf(err)))
	}
	return list.Tools, nil
}

// Tool answers the connection's tool of that name. One that is not in
// the list is looked for once more in a list read again.
func (s *Service) Tool(ctx context.Context, org grn.GRN, name, tool string) (Tool, bool, error) {
	tools, err := s.Tools(ctx, org, name)
	if err != nil {
		return Tool{}, false, err
	}
	if t, ok := toolNamed(tools, tool); ok {
		return t, true, nil
	}
	r, p, err := s.called(ctx, org, name)
	if err != nil {
		return Tool{}, false, err
	}
	read, _, err := s.readTools(ctx, r, p, s.now())
	if err != nil {
		return Tool{}, false, err
	}
	t, ok := toolNamed(read, tool)
	return t, ok, nil
}

func toolNamed(tools []Tool, name string) (Tool, bool) {
	for _, t := range tools {
		if t.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}

// Call hands one call of the connection's tool to its service for bot,
// once the caller has decided that bot may make it. An error means that
// nothing was asked of the service; past the bot's calls a minute it is
// *operator.Exceeded. A token the service refuses is renewed once and
// the call made again.
func (s *Service) Call(ctx context.Context, org grn.GRN, name string, bot grn.GRN, tool string,
	arguments json.RawMessage) (Answer, error) {
	never := Answer{Outcome: CallNeverHandedOver}
	_, p, err := s.called(ctx, org, name)
	if err != nil {
		return never, err
	}
	if err := s.callLimit.Check(org.String() + "\x00" + name + "\x00" + bot.String()); err != nil {
		return never, err
	}
	token, err := s.AccessToken(ctx, org, name)
	if err != nil {
		return never, err
	}
	answer := s.caller.Call(ctx, endpointOf(p, token.AccessToken), tool, arguments)
	if !answer.TokenRefused {
		return answer, nil
	}
	renewed, err := s.renewRefused(ctx, org, name, token.AccessToken)
	if err != nil {
		// The service refused the call, so it did nothing, whatever came
		// of the renewal.
		s.logger.WarnContext(ctx, "app connection renewal after a refused call failed",
			slog.String("org", org.String()), slog.String("connection", name), slog.String("reason", reasonOf(err)))
		return answer, nil
	}
	return s.caller.Call(ctx, endpointOf(p, renewed.AccessToken), tool, arguments), nil
}

func endpointOf(p Provider, token string) Endpoint {
	return Endpoint{URL: p.MCP.URL, Token: token, Header: p.Header}
}

// called answers the connection and its provider where garam calls its
// service, and ErrNotFound where it does not.
func (s *Service) called(ctx context.Context, org grn.GRN, name string) (Record, Provider, error) {
	if err := s.configured(); err != nil {
		return Record{}, Provider{}, err
	}
	r, _, err := s.store.Get(ctx, org, name)
	if err != nil {
		return Record{}, Provider{}, err
	}
	p, ok := s.providers[r.Provider]
	if !ok || p.MCP == nil {
		return Record{}, Provider{}, ErrNotFound
	}
	if s.caller == nil {
		return Record{}, Provider{}, ErrNotConfigured
	}
	return r, p, nil
}

// readTools reads r's tools where the list was last read before since
// and no other replica is reading it, and answers whether it did.
func (s *Service) readTools(ctx context.Context, r Record, p Provider, since time.Time) ([]Tool, bool, error) {
	now := s.now()
	claimed, err := s.store.ClaimToolRead(ctx, r.Org, r.Name, since, now.Add(-toolsClaim), now)
	if err != nil || !claimed {
		return nil, false, err
	}
	token, err := s.AccessToken(ctx, r.Org, r.Name)
	if err != nil {
		return nil, false, err
	}
	tools, err := s.caller.Tools(ctx, endpointOf(p, token.AccessToken))
	if errors.Is(err, ErrTokenRefused) {
		if token, err = s.renewRefused(ctx, r.Org, r.Name, token.AccessToken); err != nil {
			return nil, false, err
		}
		tools, err = s.caller.Tools(ctx, endpointOf(p, token.AccessToken))
	}
	if err != nil {
		return nil, false, err
	}
	tools = cutTools(tools)
	if err := s.store.PutToolList(ctx, r.Org, r.Name, r.Number, ToolList{Tools: tools, ReadAt: now}); err != nil {
		return nil, false, err
	}
	return tools, true, nil
}

// readAsConnected reads the tools of a connection just made. A service
// that does not answer leaves the connection made.
func (s *Service) readAsConnected(ctx context.Context, org grn.GRN, name string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), readAsMade)
	defer cancel()
	r, p, err := s.called(ctx, org, name)
	if err == nil {
		_, _, err = s.readTools(ctx, r, p, s.now())
	}
	if err != nil {
		s.logger.WarnContext(ctx, "app connection tools were not read", slog.String("org", org.String()),
			slog.String("connection", name), slog.String("reason", reasonOf(err)))
	}
}

// cutTools keeps tools in order up to 128 and 1 MiB, leaving out each
// that TOOLS-1 refuses.
func cutTools(tools []Tool) []Tool {
	out := []Tool{}
	seen := map[string]bool{}
	size := 0
	for _, t := range tools {
		if len(out) == maxTools {
			break
		}
		var schema struct {
			Type string `json:"type"`
		}
		if !toolNamePattern.MatchString(t.Name) || seen[t.Name] ||
			json.Unmarshal(t.InputSchema, &schema) != nil || schema.Type != "object" {
			continue
		}
		n := len(t.Name) + len(t.Description) + len(t.InputSchema)
		if size+n > maxToolsBytes {
			break
		}
		size += n
		seen[t.Name] = true
		out = append(out, t)
	}
	return out
}

// CheckForms refuses providers that changed, while a connection of
// theirs is there, from having hosts to having an MCP server or back.
func (s *Service) CheckForms(ctx context.Context) error {
	forms, err := s.store.Forms(ctx)
	if err != nil {
		return err
	}
	for _, f := range forms {
		p, ok := s.providers[f.Provider]
		if ok && (p.MCP != nil) != f.Called {
			return errorx.New(errorx.KindFailedPrecondition, "the connection providers file: the provider "+f.Provider+
				" changed between hosts and mcpServer while a connection of it is there")
		}
	}
	return nil
}
