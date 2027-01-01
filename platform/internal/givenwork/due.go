package givenwork

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Automations are the turns of automations that came due and of waits
// that are over, as they are kept. That of an automation is a turn of its
// maker's chat.
type Automations interface {
	// ClaimAutomation answers chat.ErrNoTurn where none waits that long,
	// and where a switch or a limit holds it.
	ClaimAutomation(ctx context.Context, bot grn.GRN, holder string, waited time.Duration, l botrun.Limits) (chat.Turn, error)
	// ClaimWait is the same of a wait, with who asked in the run that
	// made it.
	ClaimWait(ctx context.Context, bot grn.GRN, holder string, waited time.Duration, l botrun.Limits) (chat.Turn, []string, error)
}

// Chats end the turn of one that is not given to its bot.
type Chats interface {
	RefuseTurn(ctx context.Context, bot grn.GRN, turn string) error
	UnclaimTurn(ctx context.Context, bot grn.GRN, cursor string) error
}

// WithAutomations has the service hand out the turns of automations and
// waits. A service without them hands out none.
func (s *Service) WithAutomations(a Automations, chats Chats) *Service {
	s.automations, s.chats = a, chats
	return s
}

// AutomationsOf is what automations began for one bot's poll, as
// [chat.PollTurn] takes it after the given work.
func (s *Service) AutomationsOf(org, bot grn.GRN, holder string, may May) chat.Given {
	return &own{s: s, org: org, bot: bot, may: may,
		left: func(context.Context) error { return nil }, // It is ended with the turns of the chat it is in.
		claim: func(ctx context.Context, waited time.Duration) (chat.Turn, []string, error) {
			t, err := s.automations.ClaimAutomation(ctx, bot, holder, waited, s.limits)
			return t, []string{t.Sender}, err
		}}
}

// WaitsOf is what the bot waited for, for its poll.
func (s *Service) WaitsOf(org, bot grn.GRN, holder string, may May) chat.Given {
	return &own{s: s, org: org, bot: bot, may: may,
		left: func(ctx context.Context) error { return s.turns.EndLeft(ctx, bot, botrun.KindWait) },
		claim: func(ctx context.Context, waited time.Duration) (chat.Turn, []string, error) {
			return s.automations.ClaimWait(ctx, bot, holder, waited, s.limits)
		}}
}

// own is what came due for one bot's poll, which has its turn already.
type own struct {
	s        *Service
	org, bot grn.GRN
	may      May
	left     func(ctx context.Context) error
	// claim answers a turn, and who asked for it.
	claim func(ctx context.Context, waited time.Duration) (chat.Turn, []string, error)
}

// Left implements chat.Given.
func (o *own) Left(ctx context.Context) error { return o.left(ctx) }

// Next implements chat.Given.
func (o *own) Next(ctx context.Context, waited time.Duration) (chat.Turn, error) {
	if o.s.automations == nil {
		return chat.Turn{}, chat.ErrNoTurn
	}
	if named, err := o.s.turns.Placed(ctx, o.bot); err != nil {
		return chat.Turn{}, err
	} else if !named {
		return chat.Turn{}, chat.ErrNoTurn
	}
	for {
		t, askers, err := o.claim(ctx, waited)
		if errorx.IsKind(err, errorx.KindNotFound) {
			return chat.Turn{}, chat.ErrNoTurn
		}
		if err != nil {
			if ctx.Err() != nil {
				return chat.Turn{}, err
			}
			// The bot's poll goes on to what people typed.
			slog.WarnContext(ctx, "hand out what came due", "bot", o.bot.String(), "error", err)
			return chat.Turn{}, chat.ErrNoTurn
		}
		allowed := false
		if len(askers) > 0 {
			allowed, err = o.s.allowed(ctx, o.org, o.bot, askers, o.may)
		}
		if err != nil {
			// What was not answered costs the turn no attempt.
			return chat.Turn{}, errors.Join(err, o.s.chats.UnclaimTurn(context.WithoutCancel(ctx), o.bot, t.Cursor))
		}
		if allowed {
			return t, nil
		}
		if err := o.s.chats.RefuseTurn(ctx, o.bot, t.ID); err != nil {
			return chat.Turn{}, err
		}
	}
}
