package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	rules "github.com/garamsh/garam/lib/task"
)

// What the column said of an errand's question and its answer holds.
type (
	errandQuestionSaid struct {
		Kind       task.ErrandAsk  `json:"kind"`
		Text       string          `json:"text,omitempty"`
		Buttons    []buttonSaid    `json:"buttons,omitempty"`
		HandedBack *handedBackSaid `json:"handed_back,omitempty"`
	}
	handedBackSaid struct {
		Done string `json:"done,omitempty"`
		Left string `json:"left"`
		Why  string `json:"why"`
	}
	errandAnswerSaid struct {
		Button *int   `json:"button,omitempty"`
		Words  string `json:"words,omitempty"`
	}
)

// errandQuestion opens a question and its answer. One whose words do not
// open has no kind, and is answered by nothing.
func (t onTask) errandQuestion(ctx context.Context, r db.GetTaskErrandQuestionRow) (task.ErrandQuestion, error) {
	var s errandQuestionSaid
	if err := t.key.open(ctx, task.ColumnErrandQuestion, r.ID.Bytes, r.KeyVersion, r.Said, &s); err != nil {
		return task.ErrandQuestion{}, err
	}
	out := task.ErrandQuestion{
		ID: uuid.UUID(r.ID.Bytes).String(), Kind: s.Kind, Asks: rules.Question{Text: s.Text},
		HandedBack: (*task.ErrandHandBack)(s.HandedBack), At: r.At.Time,
	}
	for _, b := range s.Buttons {
		out.Asks.Buttons = append(out.Asks.Buttons, rules.Button(b))
	}
	if !r.AnswerAt.Valid {
		return out, nil
	}
	var a errandAnswerSaid
	if err := t.key.open(ctx, task.ColumnErrandAnswer, r.ID.Bytes, r.AnswerKeyVersion.Int32, r.AnswerSaid, &a); err != nil {
		return task.ErrandQuestion{}, err
	}
	out.Answer = &task.ErrandAnswer{Button: a.Button, Words: a.Words, At: r.AnswerAt.Time}
	return out, nil
}

// AskOwner implements task.ErrandQuestions.
func (s *Store) AskOwner(ctx context.Context, e task.OwnErrand, w task.ErrandWord, asked task.ErrandQuestion) error {
	return s.ofErrand(ctx, e, "ask the bot's owner", func(t onTask) error {
		if err := t.hold(ctx, false); err != nil {
			return err
		}
		if err := t.lockTaskOf(ctx); err != nil {
			return err
		}
		if err := t.underRun(ctx, task.Actor{ID: w.Owner, Under: &w}); err != nil {
			return err
		}
		id, err := uuid.Parse(w.ID)
		if err != nil {
			return task.ErrUnknownErrand
		}
		row, err := t.q.AskTaskErrand(ctx, db.AskTaskErrandParams{OwnerGrn: w.Owner, ID: uid(id), Run: int32(w.Run)})
		if err != nil {
			return pgxerr.Classify(err, "ask the bot's owner", task.ErrErrandState, nil)
		}
		said := errandQuestionSaid{Kind: asked.Kind, Text: asked.Asks.Text, HandedBack: (*handedBackSaid)(asked.HandedBack)}
		for _, b := range asked.Asks.Buttons {
			said.Buttons = append(said.Buttons, buttonSaid(b))
		}
		qid := uuid.New()
		version, held, err := t.key.seal(ctx, task.ColumnErrandQuestion, qid, said)
		if err != nil {
			return err
		}
		return pgxerr.Classify(t.q.InsertTaskErrandQuestion(ctx, db.InsertTaskErrandQuestionParams{
			ID: uid(qid), OrgGrn: t.org(), TaskID: t.id(), OwnerGrn: w.Owner, ErrandID: row.ID,
			Conversation: row.Conversation.Int32, Said: held, KeyVersion: version,
		}), "keep the question", nil, nil)
	})
}

// AnswerOwner implements task.ErrandQuestions.
func (s *Store) AnswerOwner(ctx context.Context, e task.OwnErrand, question string, a task.ErrandAnswer) error {
	id, err := uuid.Parse(e.ID)
	if err != nil {
		return task.ErrUnknownErrand
	}
	qid, err := uuid.Parse(question)
	if err != nil {
		return task.ErrUnknownErrandQuestion
	}
	return s.ofErrand(ctx, e, "answer the bot", func(t onTask) error {
		if err := t.hold(ctx, true); err != nil {
			return err
		}
		_, botErr, err := t.mayRunOn(ctx, e.Owner, e.Bot)
		if err != nil {
			return err
		}
		if err := t.lockTaskOf(ctx); err != nil {
			return err
		}
		row, err := t.heldErrand(ctx, e.Owner, uid(id))
		if err != nil {
			return err
		}
		r, err := t.q.GetTaskErrandQuestion(ctx, db.GetTaskErrandQuestionParams{OwnerGrn: e.Owner, ErrandID: uid(id), ID: uid(qid)})
		if errors.Is(err, pgx.ErrNoRows) {
			return task.ErrUnknownErrandQuestion
		}
		if err != nil {
			return pgxerr.Classify(err, "read the question", nil, nil)
		}
		asked, err := t.errandQuestion(ctx, r)
		if err != nil {
			return err
		}
		switch {
		case row.State == string(rules.ErrandOver):
			return task.ErrErrandOver
		case asked.Answer != nil:
			return task.ErrAnswered
		case row.State != string(rules.ErrandAsking):
			return task.ErrErrandState
		case botErr != nil:
			return botErr
		}
		if err := asked.Takes(a); err != nil {
			return err
		}
		version, held, err := t.key.seal(ctx, task.ColumnErrandAnswer, qid, errandAnswerSaid{Button: a.Button, Words: a.Words})
		if err != nil {
			return err
		}
		if err := t.q.InsertTaskErrandAnswer(ctx, db.InsertTaskErrandAnswerParams{
			QuestionID: uid(qid), OrgGrn: t.org(), TaskID: t.id(), Said: held, KeyVersion: version,
		}); err != nil {
			return pgxerr.Classify(err, "keep the answer", nil, task.ErrAnswered)
		}
		return pgxerr.Classify(t.q.AwaitTaskErrand(ctx, db.AwaitTaskErrandParams{
			OwnerGrn: e.Owner, ID: uid(id),
		}), "have the bot go on", nil, nil)
	})
}
