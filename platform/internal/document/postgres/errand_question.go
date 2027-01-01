package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// What the column said of an errand's question and its answer holds.
type (
	errandQuestionSaid struct {
		Kind       document.ErrandAsk `json:"kind"`
		Text       string             `json:"text,omitempty"`
		Buttons    []buttonSaid       `json:"buttons,omitempty"`
		Pages      []errandPageSaid   `json:"pages,omitempty"`
		Skill      string             `json:"skill,omitempty"`
		Length     int                `json:"length,omitempty"`
		HandedBack *handedBackSaid    `json:"handed_back,omitempty"`
		Many       bool               `json:"many,omitempty"`
	}
	errandPageSaid struct {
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
		Press  document.ErrandPress `json:"press,omitempty"`
		Button *int                 `json:"button,omitempty"`
		Words  string               `json:"words,omitempty"`
	}
)

func (q *queries) openErrandQuestion(ctx context.Context, org grn.GRN, r db.GetErrandQuestionRow) (document.ErrandQuestion, error) {
	var s errandQuestionSaid
	if err := q.openSaid(ctx, org, r.NodeID, colErrandQuestionSaid, r.ID, r.KeyVersion, r.Said, &s); err != nil {
		return document.ErrandQuestion{}, err
	}
	out := document.ErrandQuestion{
		ID: uuidString(r.ID), Kind: s.Kind, Asks: cowork.Question{Text: s.Text}, Skill: s.Skill, Length: s.Length, Many: s.Many,
		HandedBack: (*document.ErrandHandBack)(s.HandedBack), Conversation: int(r.Conversation), At: r.At.Time,
	}
	for _, b := range s.Buttons {
		out.Asks.Buttons = append(out.Asks.Buttons, cowork.Button(b))
	}
	for _, p := range s.Pages {
		out.Pages = append(out.Pages, document.ErrandPage(p))
	}
	if !r.AnswerAt.Valid {
		return out, nil
	}
	var a errandAnswerSaid
	if err := q.openSaid(ctx, org, r.NodeID, colErrandAnswerSaid, r.ID, r.AnswerKeyVersion.Int32, r.AnswerSaid, &a); err != nil {
		return document.ErrandQuestion{}, err
	}
	out.Answer = &document.ErrandAnswer{Press: a.Press, Button: a.Button, Words: a.Words, At: r.AnswerAt.Time}
	return out, nil
}

// ReadErrandQuestions implements document.ErrandStore.
func (s *Store) ReadErrandQuestions(ctx context.Context, org grn.GRN, tasks []document.TaskPage) error {
	errands := map[string]*document.Errand{}
	var pages []pgtype.UUID
	for _, p := range tasks {
		if p.Errand != nil {
			errands[p.Errand.Owner+" "+p.Errand.ID] = p.Errand
			pages = append(pages, mustID(p.Errand.Page))
		}
	}
	if len(pages) == 0 {
		return nil
	}
	q := s.reads()
	rows, err := q.LastErrandQuestions(ctx, pages)
	if err != nil {
		return pgxerr.Classify(err, "read what the errands' owners are asked", nil, nil)
	}
	for _, r := range rows {
		// The page may be on another errand by now.
		e, same := errands[r.OwnerGrn+" "+uuidString(r.ErrandID)]
		if !same {
			continue
		}
		asked, err := q.openErrandQuestion(ctx, org, db.GetErrandQuestionRow(r))
		if err != nil {
			return err
		}
		e.Question = &asked
	}
	return nil
}

func (q *queries) errandQuestion(ctx context.Context, e document.Errand, id string) (document.ErrandQuestion, error) {
	uid, err := nodeID(id)
	if err != nil {
		return document.ErrandQuestion{}, document.ErrUnknownErrandQuestion
	}
	row, err := q.GetErrandQuestion(ctx, db.GetErrandQuestionParams{OwnerGrn: e.Owner, ErrandID: mustID(e.ID), ID: uid})
	if err != nil {
		return document.ErrandQuestion{}, pgxerr.Classify(err, "read the question", document.ErrUnknownErrandQuestion, nil)
	}
	return q.openErrandQuestion(ctx, e.Org, row)
}

// ErrandQuestion implements document.ErrandStore.
func (s *Store) ErrandQuestion(ctx context.Context, e document.Errand, id string) (document.ErrandQuestion, error) {
	return s.reads().errandQuestion(ctx, e, id)
}

// AskOwner implements document.ErrandStore.
func (s *Store) AskOwner(ctx context.Context, org grn.GRN, asked document.ErrandQuestion, readers *document.ErrandAsked) error {
	if s.under == nil {
		return document.ErrErrandState
	}
	return s.tx(ctx, org, "ask the bot's owner", func(q *queries) error {
		if asked.Kind == document.ErrandAsksRead {
			about := &asked.Pages[0]
			about.Readers, asked.Many = nil, true
			if readers != nil {
				counted, err := comeToRead(ctx, q, org, s.under.Target, about, *readers)
				if err != nil {
					return err
				}
				asked.Many = !counted
			}
		}
		return askOwner(ctx, q, org, s.under.Word, asked)
	})
}

// comeToRead names who of the task's page would come to read what is
// copied from the page about, and reports whether it did: of one that is
// not there it is not known, and the page may come back. That
// the policy service has yet to be told who reads it is the owner's to
// see and not the bot's, which would learn that the page is there.
func comeToRead(ctx context.Context, q *queries, org grn.GRN, task string, about *document.ErrandPage, asked document.ErrandAsked) (bool, error) {
	page, err := nodeID(about.Page)
	if err != nil {
		return false, nil
	}
	pages := []pgtype.UUID{page, mustID(task)}
	switch err := settled(ctx, q, org, pages, asked); {
	case errors.Is(err, document.ErrErrandReadMore):
		asked = document.ErrandAsked{}
	case err != nil:
		return false, err
	}
	held, err := errandPages(ctx, q, org, []pgtype.UUID{mustID(task)}, pages)
	if err != nil {
		return false, err
	}
	about.Page = uuidString(page)
	_, there := held[about.Page]
	if there && about.Page != task {
		about.Readers = document.ErrandMisses(about.Page, held, held[task], asked, nil)
	}
	return there, nil
}

// askOwner has the errand of the run w wait on its owner, who is asked
// asked. The caller holds the task's page.
func askOwner(ctx context.Context, q *queries, org grn.GRN, w document.ErrandWord, asked document.ErrandQuestion) error {
	row, err := q.AskErrand(ctx, db.AskErrandParams{OwnerGrn: w.Owner, ID: mustID(w.ID), Run: int32(w.Run)})
	if err != nil {
		return pgxerr.Classify(err, "ask the bot's owner", document.ErrErrandState, nil)
	}
	asked = asked.Bound()
	said := errandQuestionSaid{Many: asked.Many, Kind: asked.Kind, Text: asked.Asks.Text, Skill: asked.Skill, Length: asked.Length, HandedBack: (*handedBackSaid)(asked.HandedBack)}
	for _, b := range asked.Asks.Buttons {
		said.Buttons = append(said.Buttons, buttonSaid(b))
	}
	for _, p := range asked.Pages {
		said.Pages = append(said.Pages, errandPageSaid(p))
	}
	id := newID()
	version, held, err := q.sealSaid(ctx, org, row.NodeID, colErrandQuestionSaid, id, said)
	if err != nil {
		return err
	}
	if err := q.InsertErrandQuestion(ctx, db.InsertErrandQuestionParams{
		ID: id, NodeID: row.NodeID, OwnerGrn: w.Owner, ErrandID: row.ID, Conversation: row.Conversation.Int32, Said: held, KeyVersion: version,
	}); err != nil {
		return pgxerr.Classify(err, "keep the question", nil, nil)
	}
	page := uuidString(row.NodeID)
	n, err := lockTask(ctx, q, org, page)
	if err != nil {
		return err
	}
	return errandChanged(ctx, q, n)
}

// AnswerOwner implements document.ErrandStore.
func (s *Store) AnswerOwner(ctx context.Context, e document.Errand, question, session string, a document.ErrandAnswer) error {
	by, err := nodeID(session)
	if err != nil {
		return errorx.New(errorx.KindUnauthenticated, "no session")
	}
	return s.tx(ctx, e.Org, "answer the bot", func(q *queries) error {
		if err := errandsOn(ctx, q, e.Org); err != nil {
			return err
		}
		if _, err := holdParty(ctx, q, e.Org, e.Owner, e.Bot); err != nil {
			return err
		}
		cur, err := lockTask(ctx, q, e.Org, e.Page)
		if err != nil {
			return err
		}
		id := mustID(e.ID)
		row, err := q.HoldErrand(ctx, db.HoldErrandParams{OwnerGrn: e.Owner, ID: id})
		if err != nil {
			return pgxerr.Classify(err, "read the errand", document.ErrUnknownErrand, nil)
		}
		asked, err := q.errandQuestion(ctx, e, question)
		if err != nil {
			return err
		}
		switch {
		case row.State == string(cowork.ErrandOver):
			return document.ErrErrandOver
		case asked.Answer != nil:
			return document.ErrAnswered
		case row.State != string(cowork.ErrandAsking):
			return document.ErrErrandState
		case document.TaskOf(cur).Assignee != e.Owner:
			return document.ErrErrandOver
		}
		if err := asked.Takes(a); err != nil {
			return err
		}
		qid := mustID(asked.ID)
		version, held, err := q.sealSaid(ctx, e.Org, row.NodeID, colErrandAnswerSaid, qid, errandAnswerSaid{Press: a.Press, Button: a.Button, Words: a.Words})
		if err != nil {
			return err
		}
		if err := q.InsertErrandAnswer(ctx, db.InsertErrandAnswerParams{NodeID: row.NodeID, QuestionID: qid, Said: held, KeyVersion: version}); err != nil {
			return pgxerr.Classify(err, "keep the answer", nil, document.ErrAnswered)
		}
		if a.Press == document.ErrandLet {
			if err := letPages(ctx, q, e, asked, by); err != nil {
				return err
			}
		}
		if err := q.AwaitErrand(ctx, db.AwaitErrandParams{OwnerGrn: e.Owner, ID: id, StartOver: a.Press == document.ErrandStartOver}); err != nil {
			return pgxerr.Classify(err, "have the bot go on", nil, nil)
		}
		return errandChanged(ctx, q, cur)
	})
}

// letPages lets the errand have the pages asked named, for the readers
// it named, where each is there still. session is the owner's.
func letPages(ctx context.Context, q *queries, e document.Errand, asked document.ErrandQuestion, session pgtype.UUID) error {
	pages := make([]pgtype.UUID, 0, len(asked.Pages))
	for _, p := range asked.Pages {
		page, err := nodeID(p.Page)
		if err != nil {
			return document.ErrUnknownNode
		}
		pages = append(pages, page)
	}
	held, err := errandPages(ctx, q, e.Org, []pgtype.UUID{mustID(e.Page)}, pages)
	if err != nil {
		return err
	}
	for i, p := range asked.Pages {
		if _, there := held[uuidString(pages[i])]; !there {
			return document.ErrUnknownNode
		}
		if err := q.LetErrandPage(ctx, db.LetErrandPageParams{
			OrgGrn: e.Org.String(), OwnerGrn: e.Owner, ErrandID: mustID(e.ID), QuestionID: mustID(asked.ID), PageID: pages[i], SessionID: session,
			Conversation: int32(asked.Conversation), Opens: asked.Kind == document.ErrandAsksRead, Readers: append([]string{}, p.Readers...),
		}); err != nil {
			return pgxerr.Classify(err, "let the bot have a page", nil, nil)
		}
	}
	return nil
}

// errandLets is what an errand's owner let it have: of each page whom
// it may be told to, and which pages the bot may read by it.
type errandLets struct {
	to    map[string]map[string]bool
	opens map[string]bool
}

func (q *queries) errandLets(ctx context.Context, owner string, errand pgtype.UUID, conversation int32) (errandLets, error) {
	rows, err := q.ErrandLets(ctx, db.ErrandLetsParams{OwnerGrn: owner, ErrandID: errand, Conversation: conversation})
	if err != nil {
		return errandLets{}, pgxerr.Classify(err, "read what the owner let the bot have", nil, nil)
	}
	out := errandLets{to: map[string]map[string]bool{}, opens: map[string]bool{}}
	for _, r := range rows {
		page := uuidString(r.PageID)
		if out.to[page] == nil {
			out.to[page] = map[string]bool{}
		}
		for _, who := range r.Readers {
			out.to[page][who] = true
		}
		out.opens[page] = out.opens[page] || r.Opens
	}
	return out, nil
}
