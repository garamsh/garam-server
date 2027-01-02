package postgres

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/grn"
)

var _ orgexport.Part = (*Store)(nil)

// WriteExport implements orgexport.Part: each task with what was said
// of it.
func (s *Store) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	page := func(ctx context.Context, after string) (ids []uuid.UUID, err error) {
		from := uuid.Nil
		if after != "" {
			if from, err = uuid.Parse(after); err != nil {
				return nil, err
			}
		}
		err = s.keys.WithPages(ctx, "list an organization's tasks for its file", func(tx pgx.Tx, _ seal.PageKeys) error {
			rows, err := db.New(tx).ExportTasks(ctx, db.ExportTasksParams{OrgGrn: org.String(), After: uid(from), Most: orgexport.PageSize})
			ids = make([]uuid.UUID, len(rows))
			for i, id := range rows {
				ids[i] = id.Bytes
			}
			return pgxerr.Classify(err, "list an organization's tasks for its file", nil, nil)
		})
		return ids, err
	}
	return orgexport.EachRow(ctx, w, page, uuid.UUID.String, func(id uuid.UUID) error {
		err := s.exportTask(ctx, org, id, w)
		// One deleted since it was listed is not in the file.
		if errors.Is(err, task.ErrNotFound) {
			return nil
		}
		return err
	})
}

// WriteTask writes the task id to w as a company's file has it, and
// answers task.ErrNotFound where org has none of it.
func (s *Store) WriteTask(ctx context.Context, org grn.GRN, id string, w orgexport.Writer) error {
	tid, err := uuid.Parse(id)
	if err != nil {
		return task.ErrNotFound
	}
	return s.exportTask(ctx, org, tid, w)
}

func (s *Store) exportTask(ctx context.Context, org grn.GRN, id uuid.UUID, w orgexport.Writer) error {
	const op = "read a task as its organization's file has it"
	read := func(fn func(ctx context.Context, t onTask) error) error {
		return w.Read(ctx, func(ctx context.Context) error {
			return s.keys.SnapshotPages(ctx, op, func(tx pgx.Tx, keys seal.PageKeys) error { return fn(ctx, on(tx, keys, org, id)) })
		})
	}
	var state task.State
	if err := read(func(ctx context.Context, t onTask) error {
		row, err := t.q.SeeTask(ctx, db.SeeTaskParams{OrgGrn: t.org(), ID: t.id()})
		if err != nil {
			return pgxerr.Classify(err, "read a task", task.ErrNotFound, nil)
		}
		state, err = t.read(ctx, db.LockTaskRow(row), "")
		return err
	}); err != nil {
		return err
	}
	if state.Unreadable {
		w.Pass(orgexport.Item{Kind: orgexport.KindTask, ID: id.String()})
		return nil
	}

	var moves []task.Moved
	for after := (pgtype.UUID{}); ; {
		var some []task.Moved
		if err := read(func(ctx context.Context, t onTask) (err error) {
			some, err = t.moves(ctx, after, orgexport.PageSize)
			return err
		}); err != nil {
			return err
		}
		moves = append(moves, some...)
		if len(some) < orgexport.PageSize {
			break
		}
		last, err := uuid.Parse(some[len(some)-1].ID)
		if err != nil {
			return err
		}
		after = uid(last)
	}
	// They were read the latest first.
	slices.Reverse(moves)

	var comments []task.Comment
	for after := int64(0); ; {
		var some []task.Comment
		if err := read(func(ctx context.Context, t onTask) (err error) {
			some, err = t.commentsAfter(ctx, after, orgexport.PageSize)
			return err
		}); err != nil {
			return err
		}
		comments = append(comments, some...)
		if len(some) < orgexport.PageSize {
			break
		}
		after = some[len(some)-1].Seq
	}
	return orgexport.WriteTask(w, exported(org, w, state, moves, comments))
}

// exported is a task as the file has it. What of it does not open is
// passed.
func exported(org grn.GRN, w orgexport.Writer, s task.State, moves []task.Moved, comments []task.Comment) orgexport.Task {
	itself := orgexport.Item{Kind: orgexport.KindTask, ID: s.ID}
	moves = orgexport.PassWhere(w, moves,
		func(m task.Moved) bool { return m.Kind == "" }, func(task.Moved) orgexport.Item { return itself })
	questions := orgexport.PassWhere(w, s.Questions,
		func(q task.Asked) bool { return q.Question.Text == "" }, func(task.Asked) orgexport.Item { return itself })
	comments = orgexport.PassWhere(w, comments,
		func(c task.Comment) bool { return c.Unreadable }, func(c task.Comment) orgexport.Item {
			return orgexport.Item{Kind: orgexport.KindComment, ID: c.ID, On: grn.New(org.Identifier, "task", s.ID)}
		})
	out := orgexport.Task{
		ID: s.ID, Title: s.Head.Title, Status: string(s.Head.Status), Due: s.Head.Due, Assignee: s.Head.Assignee,
		Accountable: s.Head.Accountable, Next: s.Head.Next, RequestedBy: s.Head.RequestedBy, Origin: s.Head.Origin,
		MadeAt: s.MadeAt, MovedAt: s.MovedAt, DoneAt: s.DoneAt, Text: s.Text, People: s.People, Readers: s.Readers,
	}
	for _, l := range s.Links {
		out.Links = append(out.Links, l.String())
	}
	for _, m := range moves {
		out.Moves = append(out.Moves, orgexport.TaskMove{
			ID: m.ID, Move: string(m.Kind), By: m.By, At: m.At, Status: string(m.Status), To: m.To, Note: m.Note, Question: m.Question,
		})
	}
	for _, q := range questions {
		asked := orgexport.TaskQuestion{ID: q.ID, By: q.By, At: q.At, Text: q.Question.Text, Context: q.Question.Context, WithdrawnAt: q.WithdrawnAt}
		for _, b := range q.Question.Buttons {
			asked.Buttons = append(asked.Buttons, orgexport.TaskButton{Label: b.Label, Kind: string(b.Kind), Note: b.Note})
		}
		if a := q.Answer; a != nil && a.Button == nil && len(a.Picks) == 0 && a.Words == "" {
			w.Pass(itself)
		} else if a != nil {
			asked.Answer = &orgexport.TaskAnswer{By: a.By, At: a.At, Words: a.Words}
			places := a.Picks
			if a.Button != nil {
				places = []int{*a.Button}
			}
			var labels []string
			for _, b := range places {
				if b >= 0 && b < len(asked.Buttons) {
					labels = append(labels, asked.Buttons[b].Label)
				}
			}
			asked.Answer.Button = strings.Join(labels, ", ")
		}
		out.Questions = append(out.Questions, asked)
	}
	for _, c := range comments {
		out.Comments = append(out.Comments, orgexport.TaskComment{ID: c.ID, By: c.By, At: c.At, EditedAt: c.EditedAt, Body: c.Body})
	}
	return out
}
