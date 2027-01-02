// Package givenwork starts a bot of a cluster on what was given to it
// (garam ADR-0481, ADR-0475 decisions 8 and 9), and hands it what an
// automation began and what it waited for (decisions 13 and 14).
package givenwork

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Turns are the turns of given work, as they are kept.
type Turns interface {
	Claim(ctx context.Context, bot grn.GRN, kind botrun.Kind, holder string, lease, waited time.Duration, l botrun.Limits) (botrun.Handed, error)
	TakeBack(ctx context.Context, bot grn.GRN, turn, claim string) error
	EndLeft(ctx context.Context, bot grn.GRN, kind botrun.Kind) error
	BeginTurn(ctx context.Context, bot grn.GRN, turn, claim string, may func(askers []string) (bool, error)) (botrun.GivenStanding, error)
	CompleteTurn(ctx context.Context, bot grn.GRN, turn, claim string) error
	Placed(ctx context.Context, bot grn.GRN) (bool, error)
}

// Work is what waits for the bots, as it is kept.
type Work interface {
	Waiting(ctx context.Context, org, bot grn.GRN) ([]botrun.Candidate, error)
	Start(ctx context.Context, org, bot grn.GRN, c botrun.Candidate, l botrun.Limits) error
	PutOff(ctx context.Context, rows []string) error
	NoteLimit(ctx context.Context, rows []string, after time.Duration) error
	Held(ctx context.Context, org, bot grn.GRN) (bool, error)
	Active(ctx context.Context, org grn.GRN, who []string) (bool, error)
	// Stands reports whether a task that bot was at since is still one
	// to go on with: open, and given to nobody else meanwhile.
	Stands(ctx context.Context, org, bot grn.GRN, task string, since time.Time) (bool, error)
}

// May answers whether who may now give bot work.
type May = botrun.May

// MayGive asks the policy service decisions whether who may now give bot
// work: a person who may chat with it, and a bot that may message it.
func MayGive(decisions policydecision.Service) May {
	return mayGive(decisions, false)
}

// MayStill is MayGive of who asked before, asked again by garam itself:
// a denial is recorded as nobody's attempt.
func MayStill(decisions policydecision.Service) May {
	return mayGive(decisions, true)
}

func mayGive(decisions policydecision.Service, probe bool) May {
	return func(ctx context.Context, who, bot grn.GRN) (bool, error) {
		action := org.ActionBotChat
		if who.ServiceType == "bot" {
			action = message.ActionSend
		}
		d, err := decisions.Evaluate(ctx, policydecision.Question{
			Subject: who, Action: action, Resource: bot, Probe: probe,
		})
		if err != nil {
			return false, errorx.Wrap(err, "policy decision", errorx.KindUnavailable)
		}
		return d.Allowed, nil
	}
}

// Calls are the calls from Slack that wait for the bots, as they are kept,
// each a run of its own.
type Calls interface {
	Waiting(ctx context.Context, org, bot grn.GRN) ([]botrun.Candidate, error)
	Start(ctx context.Context, org, bot grn.GRN, c botrun.Candidate, l botrun.Limits) error
	// Refuse closes the rows of a caller who may not give the bot work.
	Refuse(ctx context.Context, rows []string) error
	// Answer ends the turn that bot answered with said, or that failed with
	// nothing said, and is botrun.ErrNotFound where the turn is of no call.
	Answer(ctx context.Context, bot grn.GRN, turn, claim, said string, failed bool) error
}

// Service hands the bots their given work.
type Service struct {
	turns       Turns
	work        Work
	calls       Calls
	automations Automations
	chats       Chats
	limits      botrun.Limits
}

// New constructs the service. A zero limit is the ADR's.
func New(turns Turns, work Work, limits botrun.Limits) *Service {
	d := botrun.DefaultLimits
	limits = botrun.Limits{Org: cmp.Or(limits.Org, d.Org), Bot: cmp.Or(limits.Bot, d.Bot), Asker: cmp.Or(limits.Asker, d.Asker),
		Slack: cmp.Or(limits.Slack, d.Slack)}
	return &Service{turns: turns, work: work, limits: limits}
}

// WithCalls has the service start the bots on the calls from Slack. A
// service without them starts none.
func (s *Service) WithCalls(c Calls) *Service {
	s.calls = c
	return s
}

// Of is the given work of one bot's poll, as [chat.PollTurn] takes it.
func (s *Service) Of(org, bot grn.GRN, holder string, may May) chat.Given {
	return &poll{s: s, org: org, bot: bot, holder: holder, may: may, kind: botrun.KindGiven, from: s.work, refuse: s.work.PutOff}
}

// CallsOf is the calls from Slack of one bot's poll.
func (s *Service) CallsOf(org, bot grn.GRN, holder string, may May) chat.Given {
	if s.calls == nil {
		return nothing{}
	}
	return &poll{s: s, org: org, bot: bot, holder: holder, may: may, kind: botrun.KindSlack, from: s.calls, refuse: s.calls.Refuse}
}

// nothing is work there never is.
type nothing struct{}

// Left implements chat.Given.
func (nothing) Left(context.Context) error { return nil }

// Next implements chat.Given.
func (nothing) Next(context.Context, time.Duration) (chat.Turn, error) {
	return chat.Turn{}, chat.ErrNoTurn
}

// Begin keeps that bot began on the turn it holds under claim, where
// everything that let it be handed out still does.
func (s *Service) Begin(ctx context.Context, org, bot grn.GRN, turn, claim string, may May) (botrun.GivenStanding, error) {
	return s.turns.BeginTurn(ctx, bot, turn, claim, func(askers []string) (bool, error) {
		return s.allowed(ctx, org, bot, askers, may)
	})
}

// Answered ends the turn that bot answered with said, which goes to whoever
// called it from Slack and else to nobody. With failed the bot said nothing
// of its own before its work failed, and nobody is given said. It is botrun.ErrNotFound where
// the turn is none of given work.
func (s *Service) Answered(ctx context.Context, bot grn.GRN, turn, claim, said string, failed bool) error {
	if s.calls != nil {
		if err := s.calls.Answer(ctx, bot, turn, claim, said, failed); !errorx.IsKind(err, errorx.KindNotFound) {
			return err
		}
	}
	return s.turns.CompleteTurn(ctx, bot, turn, claim)
}

// allowed reports whether everybody of who is still active and may give
// bot work.
func (s *Service) allowed(ctx context.Context, org, bot grn.GRN, who []string, may May) (bool, error) {
	if active, err := s.work.Active(ctx, org, who); err != nil || !active {
		return false, err
	}
	for _, w := range who {
		one, err := grn.Parse(w)
		if err != nil {
			return false, nil
		}
		if ok, err := may(ctx, one, bot); err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// poll is the given work of one kind of one bot's poll.
type poll struct {
	s        *Service
	org, bot grn.GRN
	holder   string
	may      May
	kind     botrun.Kind
	// from is what waits, and refuse what becomes of the rows of it whose
	// askers may not give the bot work.
	from interface {
		Waiting(ctx context.Context, org, bot grn.GRN) ([]botrun.Candidate, error)
		Start(ctx context.Context, org, bot grn.GRN, c botrun.Candidate, l botrun.Limits) error
	}
	refuse func(ctx context.Context, rows []string) error
}

// Left implements chat.Given.
func (p *poll) Left(ctx context.Context) error {
	return p.s.turns.EndLeft(ctx, p.bot, p.kind)
}

// Next implements chat.Given. With waited it hands out only a turn that
// waited that long, and starts none.
func (p *poll) Next(ctx context.Context, waited time.Duration) (chat.Turn, error) {
	if named, err := p.s.turns.Placed(ctx, p.bot); err != nil {
		return chat.Turn{}, err
	} else if !named {
		return chat.Turn{}, chat.ErrNoTurn
	}
	held, err := p.s.work.Held(ctx, p.org, p.bot)
	if err != nil {
		// Nothing starts where the switches do not answer, and the
		// bot's poll goes on to what people typed.
		slog.WarnContext(ctx, "read the switches of a bot", "bot", p.bot.String(), "error", err)
		return chat.Turn{}, chat.ErrNoTurn
	}
	if held {
		return chat.Turn{}, chat.ErrNoTurn
	}
	t, ok, err := p.claim(ctx, waited)
	if err != nil || ok {
		return t, err
	}
	if waited > 0 {
		return chat.Turn{}, chat.ErrNoTurn
	}
	found, err := p.from.Waiting(ctx, p.org, p.bot)
	if err != nil {
		return chat.Turn{}, err
	}
	for _, c := range found {
		who := append(append([]string{}, c.Askers...), c.Also...)
		allowed, err := p.s.allowed(ctx, p.org, p.bot, who, p.may)
		if err != nil {
			if err := p.leave(ctx, c, err); err != nil {
				return chat.Turn{}, err
			}
			continue
		}
		if !allowed {
			if err := p.refuse(ctx, c.Rows); err != nil {
				return chat.Turn{}, err
			}
			continue
		}
		switch err := p.from.Start(ctx, p.org, p.bot, c, p.s.limits); {
		case errorx.IsKind(err, errorx.KindOf(botrun.ErrTooMany)):
			if err := p.s.work.PutOff(ctx, c.Rows); err != nil {
				return chat.Turn{}, err
			}
			p.s.noteLimit(ctx, p.s.work, c.Rows, err)
		case errorx.IsKind(err, errorx.KindOf(botrun.ErrState)):
			// It moved since it was read, and is read again next time.
		case err != nil:
			if err := p.leave(ctx, c, err); err != nil {
				return chat.Turn{}, err
			}
		default:
			t, ok, err := p.claim(ctx, 0)
			if err != nil || ok {
				return t, err
			}
		}
	}
	return chat.Turn{}, chat.ErrNoTurn
}

// noteLimit keeps when err, a limit's refusal, lets rows through, for
// whoever reads their task. A failure to keep it holds nothing up.
func (s *Service) noteLimit(ctx context.Context, work interface {
	NoteLimit(context.Context, []string, time.Duration) error
}, rows []string, err error,
) {
	var limited *botrun.Limited
	if !errors.As(err, &limited) {
		return
	}
	if err := work.NoteLimit(ctx, rows, limited.After); err != nil {
		slog.WarnContext(ctx, "keep that a limit holds work", "error", err)
	}
}

// leave puts off work that could not be started for cause, so that it
// keeps no other from starting. A poll that is over ends with cause.
func (p *poll) leave(ctx context.Context, c botrun.Candidate, cause error) error {
	if ctx.Err() != nil {
		return cause
	}
	slog.WarnContext(ctx, "start a bot on given work", "bot", p.bot.String(), "kind", string(p.kind), "task", c.Task, "error", cause)
	return p.s.work.PutOff(ctx, c.Rows)
}

// claim hands out a turn there already is, where it may still start, and
// takes back one that may not.
func (p *poll) claim(ctx context.Context, waited time.Duration) (chat.Turn, bool, error) {
	for {
		h, err := p.s.turns.Claim(ctx, p.bot, p.kind, p.holder, chat.TurnLease, waited, p.s.limits)
		if errorx.IsKind(err, errorx.KindNotFound) || errorx.IsKind(err, errorx.KindOf(botrun.ErrTooMany)) {
			return chat.Turn{}, false, nil
		}
		if err != nil {
			return chat.Turn{}, false, err
		}
		allowed, err := p.s.allowed(ctx, p.org, p.bot, h.Askers, p.may)
		if err != nil {
			// The hand-out spends no attempt where the question was not
			// answered: the turn is undone, and the work waits.
			return chat.Turn{}, false, errors.Join(err, p.s.turns.TakeBack(context.WithoutCancel(ctx), p.bot, h.Turn, h.Claim))
		}
		if allowed {
			return turnOf(p.kind, h), true, nil
		}
		if err := p.s.turns.TakeBack(ctx, p.bot, h.Turn, h.Claim); err != nil {
			return chat.Turn{}, false, err
		}
	}
}

// turnOf is the turn as the poll answers it. Its body is garam's one
// line: how much came and on what, and no word of anybody's.
func turnOf(kind botrun.Kind, h botrun.Handed) chat.Turn {
	out := chat.Turn{
		ID: h.Turn, Cursor: h.Claim, Attempt: h.Attempt, Kind: string(kind), On: h.On, Run: h.Run,
		Context: h.Conversation, Continued: h.Continued, SentAt: h.At, Traceparent: h.Traceparent,
	}
	if kind == botrun.KindSlack {
		out.Body = "[garam] In your Inbox: 1 call from Slack. Everybody in that channel reads your answer."
		return out
	}
	var came []string
	for _, k := range []struct {
		n    int
		noun string
	}{{h.Moves, "change"}, {h.Comments, "comment"}} {
		switch {
		case k.n == 1:
			came = append(came, "1 "+k.noun)
		case k.n > 1:
			came = append(came, fmt.Sprintf("%d %ss", k.n, k.noun))
		}
	}
	out.Body = "[garam] In your Inbox: " + strings.Join(came, " and ") + " on the task " + h.Task + "."
	return out
}
