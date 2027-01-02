package connection

import (
	"context"
	"encoding/json"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	// MaxArguments is how long the arguments of a call may be (ADR-0477
	// decision 6).
	MaxArguments = 64 << 10
	// MaxOpenAsks is how many asks of one bot may wait at once.
	MaxOpenAsks = 20
)

// The refusals of a call of a bot.
var (
	ErrNotGiven = errorx.NewWithCode(errorx.KindPermissionDenied, "connection.not_given",
		"the bot was not given this connection", nil)
	// ErrNotGivenThere is a part of a connection the bot was not given, or
	// cannot use now: a channel of Slack.
	ErrNotGivenThere = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: "slack_not_given"},
		"the bot was not given this Slack channel, or cannot use it now")
	ErrBlocked = errorx.NewWithCode(errorx.KindPermissionDenied, "connection.blocked",
		"a rule of the organization blocks this", nil)
	ErrPersonOnly = errorx.NewWithCode(errorx.KindPermissionDenied, "connection.person_only",
		"this connection is used only in work a person asked for", nil)
	ErrReconnect = errorx.NewWithCode(errorx.KindFailedPrecondition, "connection.reconnect_needed",
		"the connection is to be connected again", nil)
	ErrArgumentsTooLarge = errorx.NewWithCode(errorx.KindInvalidArgument, "connection.arguments_too_large",
		"the arguments are over 64 KiB", nil)
	ErrArguments = errorx.New(errorx.KindInvalidArgument, "the arguments are a JSON object")
	ErrNoTool    = errorx.New(errorx.KindNotFound, "the connection has no such tool")
	ErrBotOff    = errorx.New(errorx.KindFailedPrecondition, "connection: the bot is switched off")
	// ErrJudgedStale is a call whose bot was set otherwise while it was
	// judged, every time it was judged.
	ErrJudgedStale = errorx.New(errorx.KindAborted, "what was decided of this call changed: send it again")
	ErrNobody      = errorx.NewWithCode(errorx.KindFailedPrecondition, "connection.nobody_answers",
		"nobody answers for this bot, so nothing can be asked", nil)
	ErrTooManyAsks = errorx.NewWithCode(errorx.KindFailedPrecondition, "connection.too_many_asks",
		"the bot has 20 asks open; wait for an answer", nil)
	// ErrWouldAsk is a call a person would be asked about, sent as one
	// that asks nobody.
	ErrWouldAsk = errorx.NewWithCode(errorx.KindFailedPrecondition, "connection.asked_first",
		"a person is asked about this call first, and it was sent as one that asks nobody", nil)
)

// Rules answers what the organization's policy decides of a bot's call:
// whether every one of targets is allowed to the bot and its owner.
type Rules interface {
	// Allowed reports whether `iam:bot.tool-call` is allowed for bot,
	// and for its owner where it has one, with each of targets as
	// context.tool, all asked in one batch.
	Allowed(ctx context.Context, bot, owner grn.GRN, targets []string) (bool, error)
	// Each answers the same of each target apart, in their order, all
	// asked in one batch.
	Each(ctx context.Context, bot, owner grn.GRN, targets []string) ([]bool, error)
}

// ToolTargets are the two names a rule may forbid a tool by: the
// connection's, so that the rule holds for a tool the service adds or
// renames later, and the tool's own.
func ToolTargets(connection, tool string) []string {
	return []string{connection, connection + "__" + tool}
}

// verdict is what becomes of a call that is not refused.
type verdict int

const (
	verdictDo verdict = iota + 1
	verdictAsk
)

// asked is one call to be decided.
type asked struct {
	Org, Bot, Owner grn.GRN
	Connection      string
	Tool            string
	Arguments       json.RawMessage
	// ForPerson is that a person asked for the run that calls, and Askers
	// are who did.
	ForPerson bool
	Askers    []grn.GRN
	// RefuseAsked is a call that asks nobody.
	RefuseAsked bool
}

func (a asked) work() Work { return Work{Org: a.Org, Bot: a.Bot, Askers: a.Askers} }

// openAsks counts the asks of a bot that wait.
type openAsks interface {
	OpenAsks(ctx context.Context, org, bot grn.GRN) (int, error)
}

// decided is the answer of decide.
type decided struct {
	Verdict verdict
	Record  Record
	Tool    Tool
	// Answerer is who is asked, where the call waits.
	Answerer grn.GRN
	// Anyway is that they are asked though the bot's value is allow.
	Anyway bool
	// Counted is that the call was counted among the bot's, as Slack was
	// to be asked of it.
	Counted bool
}

// decide decides one call of a bot whose run stands, in the order of
// ADR-0477 decision 6: that the run stands is the caller's to read
// first.
func (s *Service) decide(ctx context.Context, rules Rules, asks openAsks, a asked) (decided, error) {
	record, err := s.permitted(ctx, rules, a)
	if err != nil {
		return decided{}, err
	}
	tool, found, err := s.Tool(ctx, a.Org, a.Connection, a.Tool)
	if err != nil {
		return decided{}, err
	}
	if !found {
		return decided{}, ErrNoTool
	}
	out := decided{Verdict: verdictDo, Record: record, Tool: tool}
	if tool.Reads {
		return out, nil
	}
	value, err := s.store.ValueOf(ctx, a.Org, a.Connection, a.Bot)
	if err != nil {
		return decided{}, err
	}
	if s.OfSlackApp(record.Provider) {
		// Slack is asked of it, so past the bot's calls a minute nothing is.
		if err := s.countCall(a.Org, a.Connection, a.Bot); err != nil {
			return decided{}, err
		}
		out.Counted = true
		asks, err := s.slack.Judge(ctx, a.work(), a.Tool, a.Arguments)
		if err != nil {
			return decided{}, err
		}
		out.Anyway = asks && value == ValueAllow
	}
	if value == ValueAllow && !out.Anyway {
		return out, nil
	}
	// Before who answers is read: a call that asks nobody is refused the
	// same whether or not somebody could be asked.
	if a.RefuseAsked {
		return decided{}, ErrWouldAsk
	}
	who, err := s.store.Answerer(ctx, a.Org, a.Bot)
	if err != nil {
		return decided{}, err
	}
	if who.Person.IsZero() {
		return decided{}, ErrNobody
	}
	open, err := asks.OpenAsks(ctx, a.Org, a.Bot)
	if err != nil {
		return decided{}, err
	}
	if open >= MaxOpenAsks {
		return decided{}, ErrTooManyAsks
	}
	out.Verdict, out.Answerer = verdictAsk, who.Person
	return out, nil
}

// permitted is the part of decide that a press asks again: that the bot
// is switched on, what it was given, the rules, the connection and the
// arguments.
func (s *Service) permitted(ctx context.Context, rules Rules, a asked) (Record, error) {
	off, err := s.switchedOff(ctx, a.Org, a.Bot)
	if err != nil {
		return Record{}, err
	}
	if off {
		return Record{}, ErrBotOff
	}
	given, err := s.store.Given(ctx, a.Org, a.Connection, a.Bot)
	if err != nil {
		return Record{}, err
	}
	if !given {
		return Record{}, ErrNotGiven
	}
	allowed, err := rules.Allowed(ctx, a.Bot, a.Owner, ToolTargets(a.Connection, a.Tool))
	if err != nil {
		return Record{}, err
	}
	if !allowed {
		return Record{}, ErrBlocked
	}
	record, _, err := s.called(ctx, a.Org, a.Connection)
	if err != nil {
		return Record{}, err
	}
	if s.providers[record.Provider].PersonOnly && !a.ForPerson {
		return Record{}, ErrPersonOnly
	}
	if record.Status != StatusConnected {
		return Record{}, ErrReconnect
	}
	if len(a.Arguments) > MaxArguments {
		return Record{}, ErrArgumentsTooLarge
	}
	var object map[string]any
	if !utf8.Valid(a.Arguments) || json.Unmarshal(a.Arguments, &object) != nil || object == nil {
		return Record{}, ErrArguments
	}
	if s.OfSlackApp(record.Provider) {
		if err := s.slack.Given(ctx, a.work(), a.Tool, a.Arguments); err != nil {
			return Record{}, err
		}
	}
	return record, nil
}
