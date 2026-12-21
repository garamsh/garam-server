package chat

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// How a bot's chat turns are handed out (ADR-0360). They are the
// mailbox's (ADR-0018, ADR-0194): a turn is one person's instruction
// and a repeated one costs a second run, so it is handed out at most
// three times.
const (
	// TurnLease is how long a hand-out holds a turn before it is handed
	// on.
	TurnLease = 30 * time.Second
	// TurnAttempts is how many times one turn is handed out in total.
	TurnAttempts = 3
	// TurnWait is how long a poll waits for a turn before answering that
	// there is none.
	TurnWait = 30 * time.Second
	// TurnPollInterval is how often a waiting poll reads the turns again.
	TurnPollInterval = 250 * time.Millisecond
)

// Sentinel errors of a bot's chat turns.
var (
	// ErrStaleTurn is a cursor whose turn was handed out again since.
	ErrStaleTurn = errorx.New(errorx.KindFailedPrecondition, "chat turn claim is stale")
	// ErrNoTurn is a poll that waited its time and found no turn, and a
	// reply to a turn the bot was never handed.
	ErrNoTurn = errorx.New(errorx.KindNotFound, "chat turn not found")
)

// The notices garam leaves in a turn's conversation, in the bot's name,
// where the bot gives no answer, so a person's message is never lost
// without a word.
const (
	// NoticeUnanswered answers a turn that was acknowledged with no
	// answer, or spent its attempts.
	NoticeUnanswered = "The bot could not answer this message."
	// NoticeNotAllowed answers a turn whose sender may no longer chat
	// with the bot when it is handed out, which the bot is not given.
	NoticeNotAllowed = "This message was not given to the bot: you may no longer chat with it."
)

// Turn is a message a person posted to a bot placed on a cluster, as
// the bot is handed it: the person's instruction (ADR-0360).
type Turn struct {
	ID string
	// Cursor is what the bot's next poll names to acknowledge the turn.
	Cursor  string
	Attempt int
	// Sender is the person who posted it, and the conversation the
	// bot's answer goes to.
	Sender string
	// Message is the chat message the turn is, which the answer replies
	// to.
	Message     string
	Body        string
	SentAt      time.Time
	Traceparent string
}

// Reply is the chat message a bot's answer to a turn is.
type Reply struct {
	ID     string
	SentAt time.Time
}

// Turns is a bot's side of the chat turns: what it is handed and how it
// answers. Every call names the bot, which the caller has proved is the
// caller.
type Turns interface {
	// CompleteTurn acknowledges the turn handed out under cursor, or
	// answers ErrStaleTurn where it was handed out again since. One
	// acknowledged before is not refused. A turn acknowledged with no
	// answer is answered with NoticeUnanswered.
	CompleteTurn(ctx context.Context, bot grn.GRN, cursor string) error
	// EndSpentTurns completes the bot's turns that spent their attempts
	// with none acknowledged, each answered with NoticeUnanswered.
	EndSpentTurns(ctx context.Context, bot grn.GRN) error
	// RefuseTurn completes the turn without giving it to the bot,
	// answered with NoticeNotAllowed.
	RefuseTurn(ctx context.Context, bot grn.GRN, turn string) error
	// ReleaseTurns hands on the turns holder holds and did not
	// acknowledge.
	ReleaseTurns(ctx context.Context, bot grn.GRN, holder string) error
	// ClaimTurn hands holder the bot's oldest ready turn, or answers
	// ErrNoTurn.
	ClaimTurn(ctx context.Context, bot grn.GRN, holder string) (Turn, error)
	// ReplyTurn keeps body, checked by Body, as the bot's answer to the
	// turn in its conversation, and answers it and true; a turn answered
	// before keeps its answer, answered with false. A turn the bot was
	// not handed is ErrNoTurn.
	ReplyTurn(ctx context.Context, bot grn.GRN, turn, body string) (Reply, bool, error)
}

// Admit answers whether a turn's sender may still chat with the bot as
// it is handed out.
type Admit func(ctx context.Context, t Turn) (bool, error)

// PollTurn is a bot's long poll of its chat: it acknowledges cursor's
// turn where one is named, ends the turns that spent their attempts,
// hands on what holder was handed and did not acknowledge, and claims
// the oldest ready turn whose sender admit still allows, waiting up to
// wait for one, reading again every interval, and answering ErrNoTurn
// when none arrives. A turn admit refuses is refused rather than given.
func PollTurn(ctx context.Context, turns Turns, bot grn.GRN, holder, cursor string, wait, interval time.Duration, admit Admit) (Turn, error) {
	if cursor != "" {
		if err := turns.CompleteTurn(ctx, bot, cursor); err != nil {
			return Turn{}, err
		}
	}
	if err := turns.EndSpentTurns(ctx, bot); err != nil {
		return Turn{}, err
	}
	if err := turns.ReleaseTurns(ctx, bot, holder); err != nil {
		return Turn{}, err
	}
	deadline := time.Now().Add(wait)
	for {
		t, err := turns.ClaimTurn(ctx, bot, holder)
		if err == nil {
			allowed, err := admit(ctx, t)
			if err != nil {
				return Turn{}, err
			}
			if allowed {
				return t, nil
			}
			if err := turns.RefuseTurn(ctx, bot, t.ID); err != nil {
				return Turn{}, err
			}
			continue
		}
		if !errorx.IsKind(err, errorx.KindNotFound) {
			return Turn{}, err
		}
		if !time.Now().Before(deadline) {
			return Turn{}, ErrNoTurn
		}
		select {
		case <-ctx.Done():
			return Turn{}, ErrNoTurn
		case <-time.After(interval):
		}
	}
}
