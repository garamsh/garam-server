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
	// acknowledged before is not refused.
	CompleteTurn(ctx context.Context, bot grn.GRN, cursor string) error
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

// PollTurn is a bot's long poll of its chat: it acknowledges cursor's
// turn where one is named, hands on what holder was handed and did not
// acknowledge, and claims the oldest ready turn, waiting up to wait for
// one, reading again every interval, and answering ErrNoTurn when none
// arrives.
func PollTurn(ctx context.Context, turns Turns, bot grn.GRN, holder, cursor string, wait, interval time.Duration) (Turn, error) {
	if cursor != "" {
		if err := turns.CompleteTurn(ctx, bot, cursor); err != nil {
			return Turn{}, err
		}
	}
	if err := turns.ReleaseTurns(ctx, bot, holder); err != nil {
		return Turn{}, err
	}
	deadline := time.Now().Add(wait)
	for {
		t, err := turns.ClaimTurn(ctx, bot, holder)
		if !errorx.IsKind(err, errorx.KindNotFound) {
			return t, err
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
