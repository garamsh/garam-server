package connection

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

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
	// toolsSoonest is how soon a list is read again at the earliest,
	// after it was read or after a reading of it failed.
	toolsSoonest = 30 * time.Second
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
	// maxDigits bounds how long a number of a schema is.
	maxDigits = 100
	// keepWithin bounds keeping what a renewal was answered.
	keepWithin = 5 * time.Second
	// callWithin bounds a call, the wait for the connection's lock
	// included. A renewal begun at its end outlasts it, so the whole is
	// two minutes at most.
	callWithin = 2*time.Minute - providerTimeout - keepWithin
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
// cannot be read again is answered as it was, and one never read is an
// error.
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
	if ok {
		return read, nil
	}
	if err == nil {
		// Another is reading it, or has just done so.
		if list, err = s.store.ToolList(ctx, org, name); err != nil {
			return nil, err
		}
	}
	switch {
	case list.ReadAt.IsZero() && err != nil:
		return nil, err
	case list.ReadAt.IsZero():
		return nil, ErrProviderUnavailable
	case err != nil:
		s.logger.WarnContext(ctx, "app connection tools were not read again", slog.String("org", org.String()),
			slog.String("connection", name), slog.String("reason", reasonOf(err)))
	}
	return list.Tools, nil
}

// Tool answers the connection's tool of that name. One that is not in
// the list is looked for once more in a list read again, where the list
// is not too new for that.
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
	read, _, err := s.readTools(ctx, r, p, s.now().Add(-toolsSoonest))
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
// the call made again, unless the connection was made again meanwhile.
func (s *Service) Call(ctx context.Context, org grn.GRN, name string, bot grn.GRN, tool string,
	arguments json.RawMessage) (Answer, error) {
	return s.callAs(ctx, name, 0, Work{Org: org, Bot: bot}, tool, arguments)
}

// callAs is Call, of the connection as it was connected the number-th
// time where number is not zero: the account that was shown to a person
// is the one that acts.
func (s *Service) callAs(ctx context.Context, name string, number int, work Work, tool string,
	arguments json.RawMessage) (Answer, error) {
	org, never := work.Org, Answer{Outcome: CallNeverHandedOver}
	ctx, cancel := context.WithTimeout(ctx, callWithin)
	defer cancel()
	r, p, err := s.called(ctx, org, name)
	if err != nil {
		return never, err
	}
	if number != 0 && r.Number != number {
		return never, ErrNotFound
	}
	if !work.counted {
		if err := s.countCall(org, name, work.Bot); err != nil {
			return never, err
		}
	}
	token, err := s.tokenFor(ctx, r, "")
	if err != nil {
		return never, err
	}
	caller := s.callerOf(p)
	answer := caller.Call(ctx, endpointOf(p, token.AccessToken), work, tool, arguments)
	if !answer.TokenRefused {
		return answer, nil
	}
	renewed, err := s.tokenFor(ctx, r, token.AccessToken)
	if err != nil {
		// The service refused the call, so it did nothing, whatever came
		// of the renewal.
		s.logger.WarnContext(ctx, "app connection renewal after a refused call failed",
			slog.String("org", org.String()), slog.String("connection", name), slog.String("reason", reasonOf(err)))
		return answer, nil
	}
	return caller.Call(ctx, endpointOf(p, renewed.AccessToken), work, tool, arguments), nil
}

// countCall counts one call of bot of the connection against its calls
// a minute.
func (s *Service) countCall(org grn.GRN, name string, bot grn.GRN) error {
	return s.callLimit.Check(org.String() + "\x00" + name + "\x00" + bot.String())
}

func endpointOf(p Provider, token string) Endpoint {
	at := Endpoint{Token: token, Header: p.Header}
	if p.MCP != nil {
		at.URL = p.MCP.URL
	}
	return at
}

// callerOf is what calls p's service, nil where nothing does.
func (s *Service) callerOf(p Provider) Caller {
	if p.SlackApp == nil {
		return s.caller
	}
	if s.slack == nil {
		return nil
	}
	return s.slack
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
	if !ok || !p.Called() || !r.Called {
		return Record{}, Provider{}, ErrNotFound
	}
	if s.callerOf(p) == nil {
		return Record{}, Provider{}, ErrNotConfigured
	}
	return r, p, nil
}

// readTools reads r's tools where the list was last read before since
// and no other replica is reading it, and answers whether it did. A
// reading that fails lets go of its claim.
func (s *Service) readTools(ctx context.Context, r Record, p Provider, since time.Time) (_ []Tool, _ bool, err error) {
	now := s.now()
	claimed, err := s.store.ClaimToolRead(ctx, r.Org, r.Name, since, now.Add(-toolsClaim), now)
	if err != nil || !claimed {
		return nil, false, err
	}
	defer func() {
		if err == nil {
			return
		}
		kept, cancel := context.WithTimeout(context.WithoutCancel(ctx), keepWithin)
		defer cancel()
		// Held as a claim that lapses once it may be tried again.
		if e := s.store.ReleaseToolRead(kept, r.Org, r.Name, now, now.Add(toolsSoonest-toolsClaim)); e != nil {
			err = errors.Join(err, e)
		}
	}()
	token, err := s.tokenFor(ctx, r, "")
	if err != nil {
		return nil, false, err
	}
	caller := s.callerOf(p)
	tools, err := caller.Tools(ctx, endpointOf(p, token.AccessToken))
	if errors.Is(err, ErrTokenRefused) {
		if token, err = s.tokenFor(ctx, r, token.AccessToken); err != nil {
			return nil, false, err
		}
		tools, err = caller.Tools(ctx, endpointOf(p, token.AccessToken))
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

// ReadAsConnected reads the tools of a connection just kept, where
// garam calls its service. A service that does not answer leaves the
// connection made.
func (s *Service) ReadAsConnected(ctx context.Context, kept Record) {
	if !kept.Called {
		return
	}
	org, name := kept.Org, kept.Name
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
// that TOOLS-1 refuses or whose schema the database does not take.
// Control and direction characters leave descriptions.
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
			json.Unmarshal(t.InputSchema, &schema) != nil || schema.Type != "object" || !storable(t.InputSchema) {
			continue
		}
		t.Description = strings.Map(printed, t.Description)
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

// storable reports whether the database takes document as it is: it
// refuses a NUL, half of a surrogate pair, a number past its range and
// bytes that are no UTF-8, and one such value would keep a whole list
// from being stored.
func storable(document json.RawMessage) bool {
	if !utf8.Valid(document) || halfSurrogate(document) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(document))
	d.UseNumber()
	for {
		token, err := d.Token()
		if err != nil {
			return errors.Is(err, io.EOF)
		}
		switch v := token.(type) {
		case string:
			if strings.ContainsRune(v, 0) {
				return false
			}
		case json.Number:
			if !inRange(string(v)) {
				return false
			}
		}
	}
}

// inRange holds a number to what a float holds, well inside what the
// database does.
func inRange(number string) bool {
	f, err := strconv.ParseFloat(number, 64)
	// A zero with a digit of its own elsewhere underflowed, or has an
	// exponent the database refuses even for a zero.
	return err == nil && len(number) <= maxDigits && (f != 0 || !strings.ContainsAny(number, "123456789"))
}

// halfSurrogate reports whether document escapes one half of a surrogate
// pair alone. A backslash is only inside a text of a JSON document.
func halfSurrogate(document []byte) bool {
	for i := 0; i < len(document)-1; i++ {
		if document[i] != '\\' {
			continue
		}
		r := escaped(document[i:])
		switch {
		case r < 0:
			i++
		case !utf16.IsSurrogate(r):
			i += 5
		case utf16.DecodeRune(r, escaped(document[i+6:])) == unicode.ReplacementChar:
			return true
		default:
			i += 11
		}
	}
	return false
}

// escaped is the code unit of the \uXXXX at the start of b, or -1.
func escaped(b []byte) rune {
	if len(b) < 6 || b[0] != '\\' || b[1] != 'u' {
		return -1
	}
	n, err := strconv.ParseUint(string(b[2:6]), 16, 16)
	if err != nil {
		return -1
	}
	return rune(n)
}

// printed drops a control or direction character, and keeps the line
// break and the tab.
func printed(r rune) rune {
	if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
		return -1
	}
	return r
}

// CheckForms refuses providers that changed, while a connection of
// theirs is there, between having hosts, an MCP server and the Slack app.
func (s *Service) CheckForms(ctx context.Context) error {
	forms, err := s.store.Forms(ctx)
	if err != nil {
		return err
	}
	for _, f := range forms {
		p, ok := s.providers[f.Provider]
		if ok && (p.Called() != f.Called || (p.SlackApp != nil) != f.SlackApp) {
			return errorx.New(errorx.KindFailedPrecondition, "the connection providers file: the provider "+f.Provider+
				" changed between hosts, mcpServer and slackApp while a connection of it is there")
		}
	}
	return nil
}
