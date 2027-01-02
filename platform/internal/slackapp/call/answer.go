package call

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ColumnAnswer names the sealed column of what a bot said last in the run
// of a call, until it is posted.
const ColumnAnswer = "slack_answers.said"

// Said is what a bot said last in the run of a call, which that run ended
// by itself with.
type Said struct {
	Call, Run  uuid.UUID
	Org, Bot   grn.GRN
	Connection string
	// Channel is garam's ID of the channel, and Thread the thread to answer
	// in.
	Channel uuid.UUID
	Thread  string
	// Text is empty where it does not open any more.
	Text string
	At   time.Time
}

// AnswerStore keeps the answers that wait to be posted.
type AnswerStore interface {
	Turns
	// NextAnswer answers one of the turn t, or false where there is none or
	// t was taken by another since.
	NextAnswer(ctx context.Context, t Turn) (Said, bool, error)
	// EndAnswer forgets a's words, which are a call of the connection now,
	// or, refused, are not posted.
	EndAnswer(ctx context.Context, a Said, refused bool) error
}

// Maker makes a bot's call of a connection, which is the one way a bot's
// words go out (ADR-0477 decision 6).
type Maker interface {
	Make(ctx context.Context, r connection.Request) (connection.Call, error)
}

// Answers hands the bots' last words over to be posted in the threads they
// were called in (ADR-0478 decision 10).
type Answers struct {
	store  AnswerStore
	maker  Maker
	tool   string
	logger *slog.Logger
}

// NewAnswers makes Answers, which posts by the connection's tool.
func NewAnswers(store AnswerStore, maker Maker, tool string, logger *slog.Logger) *Answers {
	return &Answers{store: store, maker: maker, tool: tool, logger: logger}
}

const (
	// AnswersEvery is how often a replica looks for an answer.
	AnswersEvery = time.Second
	// answerTried is how long an answer that could not be handed over is
	// tried again.
	answerTried = time.Hour
)

// Run hands over what there is every every until ctx is done. A failure is
// handed to warn.
func (a *Answers) Run(ctx context.Context, every time.Duration, warn func(error)) {
	repeat(ctx, every, a.Post, warn)
}

// Post hands over the answers there are, each once whatever fails: the run
// is the key of its call.
func (a *Answers) Post(ctx context.Context) error {
	return inTurns(ctx, a.store, SortAnswers, func(ctx context.Context, t Turn) error {
		var failed []error
		for {
			said, found, err := a.store.NextAnswer(ctx, t)
			if err != nil || !found {
				return errors.Join(append(failed, err)...)
			}
			failed = append(failed, a.post(ctx, said))
		}
	})
}

func (a *Answers) post(ctx context.Context, said Said) error {
	if said.Text == "" {
		return a.store.EndAnswer(ctx, said, true)
	}
	arguments, err := argumentsOf(said)
	if err != nil {
		return err
	}
	_, err = a.maker.Make(ctx, connection.Request{Org: said.Org, Bot: said.Bot, Run: said.Run, Connection: said.Connection,
		Tool: a.tool, Arguments: arguments, ID: said.Run})
	if err == nil {
		return a.store.EndAnswer(ctx, said, false)
	}
	if !refusal(err) && time.Since(said.At) < answerTried {
		// It stays, and is taken again once it is left.
		return err
	}
	a.logger.InfoContext(ctx, "a bot's answer to a Slack call was not posted", slog.String("org", said.Org.String()),
		slog.String("call", said.Call.String()), slog.String("reason", err.Error()))
	return a.store.EndAnswer(ctx, said, true)
}

// refusal reports whether err says that the call may not be made, which
// asking again does not change.
func refusal(err error) bool {
	switch errorx.KindOf(err) {
	case errorx.KindPermissionDenied, errorx.KindFailedPrecondition, errorx.KindInvalidArgument, errorx.KindNotFound, errorx.KindAlreadyExists:
		return true
	default:
		return false
	}
}

// argumentsOf are those of the call that posts said. A text whose writing as
// JSON is past what a call takes loses its end, which is past what is posted
// of it.
func argumentsOf(said Said) (json.RawMessage, error) {
	for text := []rune(said.Text); ; text = text[:len(text)*3/4] {
		var out bytes.Buffer
		e := json.NewEncoder(&out)
		e.SetEscapeHTML(false)
		err := e.Encode(map[string]string{"channel": said.Channel.String(), "thread": said.Thread, "text": string(text)})
		if err != nil || out.Len() <= connection.MaxArguments {
			return bytes.TrimSpace(out.Bytes()), err
		}
	}
}
