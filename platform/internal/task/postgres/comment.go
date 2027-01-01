package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// The unique constraints a comment's ID can meet: a comment of the task
// that has it, and one that had it.
const (
	takenByComment     = "task_comments_pkey"
	takenByGoneComment = "task_gone_comments_pkey"
)

// errNoComment is a comment the task does not have.
var errNoComment = errorx.NewWithCode(errorx.KindNotFound, "task.unknown_comment", "the task has no such comment", nil)

func (t onTask) comment(ctx context.Context, r db.GetCommentRow) (task.Comment, error) {
	var said commentSaid
	if err := t.key.open(ctx, task.ColumnComment, r.ID.Bytes, r.KeyVersion, r.Said, &said); err != nil {
		return task.Comment{}, err
	}
	// A body is never empty, so one that is did not open.
	out := task.Comment{
		ID: uuid.UUID(r.ID.Bytes).String(), By: r.ByGrn, At: r.At.Time, Seq: r.Seq.Int64,
		Body: said.Body, For: said.For, Draft: said.Draft, Unreadable: said.Body == "", Outside: r.Outside,
	}
	if r.EditedAt.Valid {
		out.EditedAt = &r.EditedAt.Time
	}
	return out, nil
}

// find answers the comment id of the task.
func (t onTask) find(ctx context.Context, id pgtype.UUID) (task.Comment, error) {
	row, err := t.q.GetComment(ctx, db.GetCommentParams{OrgGrn: t.org(), TaskID: t.id(), ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return task.Comment{}, errNoComment
	}
	if err != nil {
		return task.Comment{}, pgxerr.Classify(err, "read a comment", nil, nil)
	}
	return t.comment(ctx, row)
}

// commentKept is what the comment id holds, field by field.
func (t onTask) commentKept(ctx context.Context, id uuid.UUID) (map[string]json.RawMessage, error) {
	r, err := t.q.GetComment(ctx, db.GetCommentParams{OrgGrn: t.org(), TaskID: t.id(), ID: uid(id)})
	if err != nil {
		return nil, pgxerr.Classify(err, "read a comment", errNoComment, nil)
	}
	var kept map[string]json.RawMessage
	return kept, t.key.open(ctx, task.ColumnComment, id, r.KeyVersion, r.Said, &kept)
}

// Comment implements task.Repository.
func (s *Store) Comment(ctx context.Context, org grn.GRN, by task.Actor, id, comment, body string) (task.Comment, error) {
	cid, err := uuid.Parse(comment)
	if err != nil {
		return task.Comment{}, task.ErrID
	}
	var out task.Comment
	err = s.on(ctx, org, id, "comment on a task", func(t onTask) error {
		if err := t.hold(ctx, false); err != nil {
			return err
		}
		cur, err := t.in(ctx, by.ID, true)
		if err != nil {
			return err
		}
		if err := t.underRun(ctx, by, cur.People); err != nil {
			return err
		}
		there, err := t.find(ctx, uid(cid))
		switch {
		case err == nil:
			// A comment changed since no longer says what was sent.
			if there.By != by.Writer() || there.Draft != task.CommentDigest(body) {
				return task.ErrID
			}
			out = there
			return nil
		case !errors.Is(err, errNoComment):
			return err
		}
		if err := cur.CheckComment(by, body); err != nil {
			return err
		}
		if cur.Comments >= rules.MaxComments {
			return rules.ErrComments
		}
		version, held, err := t.key.seal(ctx, task.ColumnComment, cid, commentSaid{Body: body, Draft: task.CommentDigest(body), For: by.For()})
		if err != nil {
			return err
		}
		if err := t.q.InsertComment(ctx, db.InsertCommentParams{
			OrgGrn: t.org(), TaskID: t.id(), ID: uid(cid), ByGrn: by.Writer(), ErrandID: errandID(by), Said: held, KeyVersion: version,
		}); err != nil {
			return errorx.Wrap(err, "keep a comment")
		}
		if err := t.tell(ctx, "comment", cid, cur.ToldOfComment(by, body)); err != nil {
			return err
		}
		out, err = t.find(ctx, uid(cid))
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.ConstraintName == takenByComment || pgErr.ConstraintName == takenByGoneComment) {
		return task.Comment{}, task.ErrID
	}
	if err != nil {
		return out, s.askedReaders(ctx, org, by, id, err)
	}
	return out, nil
}

// Comments implements task.Repository.
func (s *Store) Comments(ctx context.Context, org grn.GRN, viewer, id, after string, max int) ([]task.Comment, error) {
	var out []task.Comment
	err := s.on(ctx, org, id, "read a task's comments", func(t onTask) error {
		if _, err := t.in(ctx, viewer, false); err != nil {
			return err
		}
		var from int64
		var err error
		if after != "" {
			if from, err = t.key.placeOf(ctx, after); err != nil {
				return err
			}
		}
		out, err = t.commentsAfter(ctx, from, int32(max))
		return err
	})
	return out, err
}

// commentsAfter answers at most most comments, the first first, after
// the place after.
func (t onTask) commentsAfter(ctx context.Context, after int64, most int32) ([]task.Comment, error) {
	rows, err := t.q.ListComments(ctx, db.ListCommentsParams{OrgGrn: t.org(), TaskID: t.id(), After: after, Most: most})
	if err != nil {
		return nil, pgxerr.Classify(err, "read a task's comments", nil, nil)
	}
	out := make([]task.Comment, 0, len(rows))
	for _, r := range rows {
		c, err := t.comment(ctx, db.GetCommentRow(r))
		if err != nil {
			return nil, err
		}
		if c.Next, err = t.key.pageAfter(ctx, r.KeyVersion, c.Seq); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// onComment is one transaction on a comment of a task who is in, under
// the task's lock.
func (s *Store) onComment(ctx context.Context, org grn.GRN, who, id, comment, what string,
	fn func(onTask, task.State, task.Comment, uuid.UUID) error,
) error {
	cid, err := uuid.Parse(comment)
	return s.on(ctx, org, id, what, func(t onTask) error {
		if err := t.hold(ctx, false); err != nil {
			return err
		}
		cur, inErr := t.in(ctx, who, true)
		if inErr != nil {
			return inErr
		}
		if err != nil {
			return errNoComment
		}
		there, err := t.find(ctx, uid(cid))
		if err != nil {
			return err
		}
		return fn(t, cur, there, cid)
	})
}

// ChangeComment implements task.Repository.
func (s *Store) ChangeComment(ctx context.Context, org grn.GRN, by task.Actor, id, comment, body string) (task.Comment, error) {
	var out task.Comment
	err := s.onComment(ctx, org, by.ID, id, comment, "change a comment",
		func(t onTask, cur task.State, there task.Comment, cid uuid.UUID) error {
			if err := cur.CheckChange(by, there, body); err != nil {
				return err
			}
			if there.Body == body {
				out = there
				return nil
			}
			kept, err := t.commentKept(ctx, cid)
			if err != nil {
				return err
			}
			said, err := keeping(commentSaid{Body: body, Draft: there.Draft}, kept)
			if err != nil {
				return err
			}
			version, held, err := t.key.seal(ctx, task.ColumnComment, cid, said)
			if err != nil {
				return err
			}
			if err := t.q.UpdateComment(ctx, db.UpdateCommentParams{
				OrgGrn: t.org(), TaskID: t.id(), ID: uid(cid), Said: held, KeyVersion: version,
			}); err != nil {
				return pgxerr.Classify(err, "change a comment", nil, nil)
			}
			if err := t.tell(ctx, "comment", cid, task.ToldOfChange(by, body)); err != nil {
				return err
			}
			out, err = t.find(ctx, uid(cid))
			return err
		})
	return out, err
}

// DeleteComment implements task.Repository.
func (s *Store) DeleteComment(ctx context.Context, org grn.GRN, by task.Actor, id, comment string) error {
	return s.onComment(ctx, org, by.ID, id, comment, "delete a comment",
		func(t onTask, cur task.State, there task.Comment, cid uuid.UUID) error {
			if !cur.Head.DeletesComment(by.ID, there.By) {
				return rules.ErrCommentAuthor
			}
			return pgxerr.Classify(t.q.DeleteComment(ctx, db.DeleteCommentParams{OrgGrn: t.org(), TaskID: t.id(), ID: uid(cid)}),
				"delete a comment", nil, nil)
		})
}
