package givenwork

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/garamsh/garam-server/platform/internal/automation"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Automations are the turns of automations that came due, as they are
// kept. Each is a turn of its maker's chat.
type Automations interface {
	// ClaimAutomation answers chat.ErrNoTurn where none waits that long,
	// and where a switch or a limit holds it.
	ClaimAutomation(ctx context.Context, bot grn.GRN, holder string, waited time.Duration, l botrun.Limits) (chat.Turn, error)
	// Allow answers what an automation allows as it stands now.
	Allow(ctx context.Context, org, bot grn.GRN, id string) (automation.Allow, error)
}

// Chats end the turn of an automation that is not given to its bot.
type Chats interface {
	RefuseTurn(ctx context.Context, bot grn.GRN, turn string) error
	UnclaimTurn(ctx context.Context, bot grn.GRN, cursor string) error
}

// WithAutomations has the service hand out the turns of automations. A
// service without them hands out none.
func (s *Service) WithAutomations(a Automations, chats Chats) *Service {
	s.automations, s.chats = a, chats
	return s
}

// AutomationsOf is what automations began for one bot's poll, as
// [chat.PollTurn] takes it after the given work.
func (s *Service) AutomationsOf(org, bot grn.GRN, holder string, may May) chat.Given {
	return &automations{s: s, org: org, bot: bot, holder: holder, may: may}
}

type automations struct {
	s        *Service
	org, bot grn.GRN
	holder   string
	may      May
}

// Left implements chat.Given. One that was cut off is ended with the
// turns of the chat it is in.
func (a *automations) Left(context.Context) error { return nil }

// Next implements chat.Given.
func (a *automations) Next(ctx context.Context, waited time.Duration) (chat.Turn, error) {
	if a.s.automations == nil {
		return chat.Turn{}, chat.ErrNoTurn
	}
	if named, err := a.s.turns.Placed(ctx, a.bot); err != nil {
		return chat.Turn{}, err
	} else if !named {
		return chat.Turn{}, chat.ErrNoTurn
	}
	for {
		t, err := a.s.automations.ClaimAutomation(ctx, a.bot, a.holder, waited, a.s.limits)
		if errorx.IsKind(err, errorx.KindNotFound) {
			return chat.Turn{}, chat.ErrNoTurn
		}
		if err != nil {
			if ctx.Err() != nil {
				return chat.Turn{}, err
			}
			// The bot's poll goes on to what people typed.
			slog.WarnContext(ctx, "hand out an automation", "bot", a.bot.String(), "error", err)
			return chat.Turn{}, chat.ErrNoTurn
		}
		allowed, err := a.s.allowed(ctx, a.org, a.bot, []string{t.Sender}, a.may)
		if err == nil && allowed {
			var allow automation.Allow
			allow, err = a.s.automations.Allow(ctx, a.org, a.bot, t.Automation)
			t.Allow = chat.Allow{Tools: allow.Tools, Outputs: allow.Outputs}
		}
		if err != nil {
			// What was not answered costs the turn no attempt.
			return chat.Turn{}, errors.Join(err, a.s.chats.UnclaimTurn(context.WithoutCancel(ctx), a.bot, t.Cursor))
		}
		if allowed {
			return t, nil
		}
		if err := a.s.chats.RefuseTurn(ctx, a.bot, t.ID); err != nil {
			return chat.Turn{}, err
		}
	}
}
