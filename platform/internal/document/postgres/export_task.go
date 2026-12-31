package postgres

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// exportTask writes the page n, which is or was a task, as the task it
// is: what happened to it, what was asked with it and what bots did of
// it. n is empty where the page does not open.
func (s *Store) exportTask(ctx context.Context, org grn.GRN, p exportedPlace, n document.Node, w orgexport.Writer) error {
	of := document.TaskOf(n)
	out := orgexport.Task{
		ID: p.id, Document: p.id, Title: n.Title, Status: string(of.Status), Due: n.Built()[cowork.PropertyDue].String(),
		Assignee: of.Assignee, Accountable: of.Accountable, Next: of.Next, RequestedBy: of.RequestedBy,
		Origin: n.Built()[cowork.PropertyOrigin].String(), MadeAt: n.CreatedAt, MovedAt: n.ChangedAt, Text: n.Body,
	}
	err := w.Read(ctx, func(ctx context.Context) error {
		row, err := s.reads().ExportTask(ctx, mustID(p.id))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return pgxerr.Classify(err, "read a task for the organization's file", nil, nil)
		}
		out.MovedAt, out.DoneAt, out.People = row.MovedAt.Time, nil, row.People
		if row.DoneAt.Valid {
			out.DoneAt = &row.DoneAt.Time
		}
		return nil
	})
	if err != nil {
		return err
	}
	if out.Moves, err = s.exportedMoves(ctx, org, p.id, w); err != nil {
		return err
	}
	if out.Questions, err = s.exportedQuestions(ctx, org, p.id, w); err != nil {
		return err
	}
	if out.Runs, err = s.exportedRuns(ctx, org, p.id, w); err != nil {
		return err
	}
	return orgexport.WriteTask(w, out)
}

// passed collects what a read leaves out, from the start again where the
// read is run again.
type passed []orgexport.Item

func (p *passed) add(kind string, id pgtype.UUID) {
	*p = append(*p, orgexport.Item{Kind: kind, ID: uuidString(id)})
}

func (p passed) to(w orgexport.Writer) {
	for _, item := range p {
		w.Pass(item)
	}
}

func (s *Store) exportedMoves(ctx context.Context, org grn.GRN, id string, w orgexport.Writer) ([]orgexport.TaskMove, error) {
	pid := mustID(id)
	var out []orgexport.TaskMove
	for after := (pgtype.UUID{Valid: true}); ; {
		var some []orgexport.TaskMove
		var left passed
		var rows []db.ListTaskMovesRow
		err := w.Read(ctx, func(ctx context.Context) (err error) {
			some, left = nil, nil
			q := s.reads()
			rows, err = q.ListTaskMoves(ctx, db.ListTaskMovesParams{NodeID: pid, AfterID: after, Max: orgexport.PageSize})
			if err != nil {
				return pgxerr.Classify(err, "read a task's moves for the organization's file", nil, nil)
			}
			for _, r := range rows {
				var said moveSaid
				if err := q.openSaid(ctx, org, pid, colMoveSaid, r.ID, r.KeyVersion, r.Said, &said); shut(err) {
					left.add(orgexport.KindTaskMove, r.ID)
					continue
				} else if err != nil {
					return err
				}
				some = append(some, orgexport.TaskMove{
					ID: uuidString(r.ID), Move: string(said.Move), By: r.ByGrn, At: r.At.Time, Status: string(said.Status),
					To: said.To, Note: said.Note, Question: said.Question,
				})
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		left.to(w)
		out = append(out, some...)
		if len(rows) < orgexport.PageSize {
			// They are read the latest first.
			slices.Reverse(out)
			return out, nil
		}
		after = rows[len(rows)-1].ID
	}
}

func (s *Store) exportedQuestions(ctx context.Context, org grn.GRN, id string, w orgexport.Writer) ([]orgexport.TaskQuestion, error) {
	pid := mustID(id)
	var out []orgexport.TaskQuestion
	var left passed
	err := w.Read(ctx, func(ctx context.Context) error {
		out, left = nil, nil
		q := s.reads()
		rows, err := q.ListQuestions(ctx, []pgtype.UUID{pid})
		if err != nil {
			return pgxerr.Classify(err, "read a task's questions for the organization's file", nil, nil)
		}
		for _, r := range rows {
			var said questionSaid
			asked := orgexport.TaskQuestion{ID: uuidString(r.ID), By: r.ByGrn, At: r.At.Time}
			switch err := q.openSaid(ctx, org, pid, colQuestionSaid, r.ID, r.KeyVersion, r.Said, &said); {
			case shut(err):
				left.add(orgexport.KindTaskQuestion, r.ID)
				continue
			case err != nil:
				return err
			}
			asked.Text = said.Text
			for _, b := range said.Buttons {
				asked.Buttons = append(asked.Buttons, orgexport.TaskButton{Label: b.Label, Kind: string(b.Kind), Note: b.Note})
			}
			if r.WithdrawnAt.Valid {
				asked.WithdrawnAt = &r.WithdrawnAt.Time
			}
			if r.AnswerBy.Valid {
				var answer answerSaid
				switch err := q.openSaid(ctx, org, pid, colAnswerSaid, r.ID, r.AnswerKeyVersion.Int32, r.AnswerSaid, &answer); {
				case shut(err):
					left.add(orgexport.KindTaskAnswer, r.ID)
				case err != nil:
					return err
				default:
					asked.Answer = &orgexport.TaskAnswer{By: r.AnswerBy.String, At: r.AnswerAt.Time, Words: answer.Words}
					if b := answer.Button; b != nil && *b >= 0 && *b < len(asked.Buttons) {
						asked.Answer.Button = asked.Buttons[*b].Label
					}
				}
			}
			out = append(out, asked)
		}
		return nil
	})
	left.to(w)
	return out, err
}

func (s *Store) exportedRuns(ctx context.Context, org grn.GRN, id string, w orgexport.Writer) ([]orgexport.TaskRun, error) {
	pid := mustID(id)
	var out []orgexport.TaskRun
	var left passed
	err := w.Read(ctx, func(ctx context.Context) error {
		out, left = nil, nil
		q := s.reads()
		rows, err := q.ListRuns(ctx, db.ListRunsParams{OrgGrn: org.String(), NodeID: pid})
		if err != nil {
			return pgxerr.Classify(err, "read a task's runs for the organization's file", nil, nil)
		}
		for _, r := range rows {
			note, err := q.openText(ctx, ofOrg(org), id, r.KeyVersion, seal.Place{Column: colRunNote, Row: uuidString(r.ID)}, r.Note, r.NoteSealed)
			if shut(err) {
				left.add(orgexport.KindTaskRun, r.ID)
				continue
			}
			if err != nil {
				return err
			}
			out = append(out, orgexport.TaskRun{Bot: r.Bot, At: r.At.Time, Outcome: r.Outcome, Note: note})
		}
		return nil
	})
	left.to(w)
	return out, err
}
