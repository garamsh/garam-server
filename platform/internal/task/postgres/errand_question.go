package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// What the column said of an errand's question and its answer holds.
type (
	errandQuestionSaid struct {
		Kind       task.ErrandAsk  `json:"kind"`
		Text       string          `json:"text,omitempty"`
		Context    string          `json:"context,omitempty"`
		Buttons    []buttonSaid    `json:"buttons,omitempty"`
		HandedBack *handedBackSaid `json:"handed_back,omitempty"`
		Pages      []pageSaid      `json:"pages,omitempty"`
		Many       bool            `json:"many,omitempty"`
		Stuck      bool            `json:"no_start_over,omitempty"`
		Skill      string          `json:"skill,omitempty"`
		Length     int             `json:"length,omitempty"`
	}
	pageSaid struct {
		Page    string   `json:"page"`
		Readers []string `json:"readers,omitempty"`
		Task    bool     `json:"task,omitempty"`
	}
	handedBackSaid struct {
		Done string `json:"done,omitempty"`
		Left string `json:"left"`
		Why  string `json:"why"`
	}
	errandAnswerSaid struct {
		Press  string `json:"press,omitempty"`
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
		ID: uuid.UUID(r.ID.Bytes).String(), Kind: s.Kind, Asks: rules.Question{Text: s.Text, Context: s.Context},
		HandedBack: (*task.ErrandHandBack)(s.HandedBack), At: r.At.Time,
		Many: s.Many, NoStartOver: s.Stuck, Skill: s.Skill, Length: s.Length, Conversation: int(r.Conversation),
	}
	for _, p := range s.Pages {
		out.Pages = append(out.Pages, task.ErrandPage(p))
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
	out.Answer = &task.ErrandAnswer{Press: a.Press, Button: a.Button, Words: a.Words, At: r.AnswerAt.Time}
	return out, nil
}

// AskOwner implements task.ErrandQuestions.
func (s *Store) AskOwner(ctx context.Context, e task.OwnErrand, w task.ErrandWord, asked task.ErrandQuestion) error {
	err := s.ofErrand(ctx, e, "ask the bot's owner", func(t onTask) error {
		if err := t.hold(ctx, false); err != nil {
			return err
		}
		if err := t.lockTaskOf(ctx); err != nil {
			return err
		}
		// The bot's words are read by whoever is in the task, as any
		// other write's are.
		var now task.State
		if err := t.people(ctx, &now); err != nil {
			return err
		}
		if err := t.underRun(ctx, task.Actor{ID: w.Owner, Under: &w}, now.People); err != nil {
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
		said := errandQuestionSaid{Kind: asked.Kind, Text: asked.Asks.Text, Context: asked.Asks.Context, HandedBack: (*handedBackSaid)(asked.HandedBack), Many: asked.Many, Stuck: asked.NoStartOver, Skill: asked.Skill, Length: asked.Length}
		for _, p := range asked.Pages {
			said.Pages = append(said.Pages, pageSaid(p))
		}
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
	if err != nil {
		return s.askedReaders(ctx, e.Org, task.Actor{ID: w.Owner, Under: &w}, e.Task, err)
	}
	return nil
}

// askedReaders has the errand of a write that was refused for its
// readers wait on its owner, who is told of the pages and those
// readers, and answers the refusal. It is asked after the write's
// transaction is over. A run that is no longer at work asks nothing.
func (s *Store) askedReaders(ctx context.Context, org grn.GRN, by task.Actor, id string, refusal error) error {
	var past *task.ReadersError
	if by.Under == nil || !errors.As(refusal, &past) {
		return refusal
	}
	w := *by.Under
	w.May = nil
	err := s.AskOwner(ctx, task.OwnErrand{Errand: task.Errand{ID: w.ID}, Org: org, Task: id}, w,
		task.ErrandQuestion{Kind: task.ErrandAsksReaders, Pages: past.Pages, Many: past.Many})
	if err != nil && !errors.Is(err, task.ErrErrandState) && !errors.Is(err, task.ErrErrandOver) {
		return err
	}
	return refusal
}

// AnswerOwner implements task.ErrandQuestions.
func (s *Store) AnswerOwner(ctx context.Context, e task.OwnErrand, question, session string, a task.ErrandAnswer,
	let task.ErrandLetting,
) error {
	id, err := uuid.Parse(e.ID)
	if err != nil {
		return task.ErrUnknownErrand
	}
	qid, err := uuid.Parse(question)
	if err != nil {
		return task.ErrUnknownErrandQuestion
	}
	sid, err := uuid.Parse(session)
	if err != nil {
		return task.ErrErrandSession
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
		version, held, err := t.key.seal(ctx, task.ColumnErrandAnswer, qid, errandAnswerSaid{Press: a.Press, Button: a.Button, Words: a.Words})
		if err != nil {
			return err
		}
		if err := t.q.InsertTaskErrandAnswer(ctx, db.InsertTaskErrandAnswerParams{
			QuestionID: uid(qid), OrgGrn: t.org(), TaskID: t.id(), Said: held, KeyVersion: version,
		}); err != nil {
			return pgxerr.Classify(err, "keep the answer", nil, task.ErrAnswered)
		}
		if a.Press == task.ErrandLet {
			if err := t.letPages(ctx, e, asked, uid(sid), let); err != nil {
				return err
			}
		}
		return pgxerr.Classify(t.q.AwaitTaskErrand(ctx, db.AwaitTaskErrandParams{
			OwnerGrn: e.Owner, ID: uid(id), StartOver: a.Press == task.ErrandStartOver,
		}), "have the bot go on", nil, nil)
	})
}

// letPages has the pages of asked kept as let, and records the press of
// each. session is the owner's.
func (t onTask) letPages(ctx context.Context, e task.OwnErrand, asked task.ErrandQuestion, session pgtype.UUID,
	let task.ErrandLetting,
) error {
	if err := let(ctx, t.tx, asked); err != nil {
		return err
	}
	for _, p := range asked.Pages {
		page, err := uuid.Parse(p.Page)
		if err != nil {
			return task.ErrUnknownErrandQuestion
		}
		if err := t.q.RecordTaskErrandLet(ctx, db.RecordTaskErrandLetParams{
			OwnerGrn: e.Owner, ID: uid(uuid.MustParse(e.ID)), SessionID: session,
			LetPage: uid(page), LetOpens: asked.Kind == task.ErrandAsksRead, LetReaders: append([]string{}, p.Readers...),
		}); err != nil {
			return pgxerr.Classify(err, "record what the bot was let", nil, nil)
		}
	}
	return nil
}
