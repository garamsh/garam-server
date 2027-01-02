package chat

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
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
	// TurnPollInterval is how long a waiting poll goes at most without
	// reading the turns again where no arrival comes: how late one learns
	// of a lease that ran out, which nobody announces, and of a turn
	// whose announcement was lost (ADR-0491).
	TurnPollInterval = 5 * time.Second
	// OrphanSweep is how often a process ends the turns of bots whose
	// declaration went (ADR-0364).
	OrphanSweep = 30 * time.Second
	// OrphanBatch is how many such turns one sweep ends at most.
	OrphanBatch = 100
)

// Sentinel errors of a bot's chat turns.
var (
	// ErrStaleTurn is a cursor whose turn was handed out again since.
	ErrStaleTurn = errorx.New(errorx.KindFailedPrecondition, "chat turn claim is stale")
	// ErrNoTurn is a poll that waited its time and found no turn, and a
	// reply to a turn the bot was never handed.
	ErrNoTurn = errorx.New(errorx.KindNotFound, "chat turn not found")
	// ErrStopped is a report or a reply of a turn the person stopped,
	// after the time it is given to end.
	ErrStopped = errorx.New(errorx.KindFailedPrecondition, "chat turn was stopped")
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
	// Kind is empty for a person's turn, and On the link of what given
	// work, or a call from Slack, is on.
	Kind, On string
	// Cursor is what the bot's next poll names to acknowledge the turn.
	Cursor  string
	Attempt int
	// Sender is the person who posted it, and the conversation the
	// bot's answer goes to.
	Sender string
	// Message is the chat message the turn is, which the answer replies
	// to.
	Message string
	Body    string
	// Quoted is the earlier message Body quotes, nil where it quotes
	// none.
	Quoted      *Quote
	SentAt      time.Time
	Traceparent string
	// Run is the run garam made for this hand-out (ADR-0475), which ends
	// with the turn or as it is handed out again.
	Run string
	// Outside is that the run began with the mark of outside words.
	Outside bool
	// Context is garam's name of the conversation the sender has with
	// the bot, which the bot's process continues (ADR-0403), and
	// Continued whether the bot answered a turn of it before.
	Context   string
	Continued bool
	// Suggest asks the bot's process for what the sender might say next
	// (ADR-0423).
	Suggest bool
}

// The kinds of a turn nobody typed: given work, a call from Slack, an automation that came
// due, and the end of a wait.
const (
	KindGiven          = "given"
	KindSlack          = "slack"
	KindAutomationTurn = "automation"
	KindWait           = "wait"
)

// Waited is the turn of a wait that came due.
type Waited struct {
	Turn
	// Askers are who asked in the run that made it.
	Askers []string
	// Task is the one that run was on, empty for one of a chat, and Since
	// when that run began.
	Task  string
	Since time.Time
}

// Given hands a bot's poll what starts by itself, which nobody typed.
type Given interface {
	// Left ends, as the bot polls, what began and was cut off.
	Left(ctx context.Context) error
	// Next hands out the next such turn that waited at least waited, or
	// answers ErrNoTurn. With no wait it may start one.
	Next(ctx context.Context, waited time.Duration) (Turn, error)
}

// Reply is the chat message a bot's answer to a turn is.
type Reply struct {
	ID     string
	SentAt time.Time
	// Suggests is the conversation a suggestion that came with the
	// answer is shown in, nil where none is to be: the person turned it
	// off, or the turn was answered before.
	Suggests *Dialogue
}

// Answer is what a bot answers a turn.
type Answer struct {
	Body string
	// Failure is what its task failed for, nil where it did not or the bot
	// did not say.
	Failure *Failure
}

// Turns is a bot's side of the chat turns: what it is handed and how it
// answers. Every call names the bot, which the caller has proved is the
// caller.
type Turns interface {
	// Arrivals answers a channel that receives once a turn of the bot may
	// be ready, whichever process wrote it, and the func that stops it.
	// One while nothing receives is kept.
	Arrivals(bot grn.GRN) (<-chan struct{}, func())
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
	// UnclaimTurn gives back the hand-out under cursor with the attempt
	// it spent, for a turn that was not given to the bot.
	UnclaimTurn(ctx context.Context, bot grn.GRN, cursor string) error
	// ReleaseTurns hands on the turns holder holds and did not
	// acknowledge.
	ReleaseTurns(ctx context.Context, bot grn.GRN, holder string) error
	// ClaimTurn hands holder the bot's oldest ready turn, or answers
	// ErrNoTurn.
	ClaimTurn(ctx context.Context, bot grn.GRN, holder string) (Turn, error)
	// ReplyTurn keeps answer, its body checked by Body, as the bot's to the
	// turn in its conversation, and answers it and true; a turn the bot
	// answered before keeps its answer, answered with false. A turn
	// garam answered with a notice takes the bot's answer after it. A
	// turn the bot was not handed is ErrNoTurn. claim, where not empty,
	// is the hand-out the reply is of, and another than the turn's is
	// ErrStaleTurn. Once the time a stopped turn is given has passed it
	// is ErrStopped.
	// Its answer completes the turn, which is not handed out again.
	ReplyTurn(ctx context.Context, bot grn.GRN, turn, claim string, answer Answer) (Reply, bool, error)
	// Forgets answers a page of the names of the bot's deleted
	// conversations it has not acknowledged, the oldest first, and the
	// token of the next page, nil on the last (ADR-0413). p's cursor is
	// one a page of this list answered; another is listfilter.ErrToken.
	Forgets(ctx context.Context, bot grn.GRN, p listfilter.Page) ([]string, *string, error)
	// Forgot takes the name conversation off the bot's list; one not on
	// it is no error.
	Forgot(ctx context.Context, bot grn.GRN, conversation string) error
}

// Admit answers whether a turn's sender may still chat with the bot as
// it is handed out.
type Admit func(ctx context.Context, t Turn) (bool, error)

// Orphans ends the turns of bots no longer placed on a cluster.
type Orphans interface {
	// EndOrphanedTurns completes open turns whose bot has no live
	// declaration in the turn's organization, each answered with
	// NoticeUnanswered, and drops the names kept to be forgotten by a
	// bot that asks no more.
	EndOrphanedTurns(ctx context.Context) error
}

// SweepOrphanedTurns ends orphaned turns every until ctx is done, since
// a bot whose declaration went polls no more and so ends none of its
// own (ADR-0364). A failure is handed to warn and the sweep goes on.
func SweepOrphanedTurns(ctx context.Context, o Orphans, every time.Duration, warn func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := o.EndOrphanedTurns(ctx); err != nil && ctx.Err() == nil {
			warn(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// PollTurn is a bot's long poll of its chat: it acknowledges cursor's
// turn where one is named, ends the turns that spent their attempts,
// hands on what holder was handed and did not acknowledge, and claims
// the oldest ready turn whose sender admit still allows, waiting up to
// wait for one, reading again on an arrival and every interval, and
// answering ErrNoTurn when none arrives. A turn admit refuses is refused rather than given,
// and one admit cannot decide is given back with its attempt.
func PollTurn(ctx context.Context, turns Turns, bot grn.GRN, holder, cursor string, wait, interval time.Duration, admit Admit, given ...Given) (Turn, error) {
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
	for _, g := range given {
		if err := g.Left(ctx); err != nil {
			return Turn{}, err
		}
	}
	// It waits before it reads, so a turn written between the two is not
	// lost.
	arrived, stop := turns.Arrivals(bot)
	defer stop()
	deadline := time.Now().Add(wait)
	for {
		// A person's turn goes first, unless given work waited long.
		if t, ok, err := nextGiven(ctx, given, botrun.WaitedLong); err != nil || ok {
			return t, err
		}
		t, err := turns.ClaimTurn(ctx, bot, holder)
		if err == nil {
			allowed, err := admit(ctx, t)
			if err != nil {
				// A decision that could not be had is no failure of
				// the turn's, so it costs the turn no attempt.
				return Turn{}, errors.Join(err, turns.UnclaimTurn(context.WithoutCancel(ctx), bot, t.Cursor))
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
		if t, ok, err := nextGiven(ctx, given, 0); err != nil || ok {
			return t, err
		}
		left := time.Until(deadline)
		if left <= 0 {
			return Turn{}, ErrNoTurn
		}
		select {
		case <-ctx.Done():
			return Turn{}, ErrNoTurn
		case <-arrived:
		case <-time.After(min(left, spread(interval))):
		}
	}
}

// nextGiven is the next given turn of given, where there is one.
func nextGiven(ctx context.Context, given []Given, waited time.Duration) (Turn, bool, error) {
	for _, g := range given {
		t, err := g.Next(ctx, waited)
		if errorx.IsKind(err, errorx.KindNotFound) {
			continue
		}
		return t, err == nil, err
	}
	return Turn{}, false, nil
}

// spread is up to a fifth less than interval, so that polls woken
// together do not go on reading together.
func spread(interval time.Duration) time.Duration {
	return interval - rand.N(interval/5+1) //nolint:gosec // When to read again is no secret.
}
