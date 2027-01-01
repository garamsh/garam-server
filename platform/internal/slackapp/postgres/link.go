package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	"github.com/garamsh/garam-server/platform/internal/slackapp/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ slackapp.LinkStore = (*Store)(nil)

// WorkspaceOf implements slackapp.LinkStore.
func (s *Store) WorkspaceOf(ctx context.Context, org grn.GRN) (slackapp.Workspace, error) {
	row, err := db.New(s.pool).GetWorkspaceOfOrg(ctx, org.String())
	if err != nil {
		return slackapp.Workspace{}, pgxerr.Classify(err, "read an organization's slack workspace", slackapp.ErrNotConnected, nil)
	}
	return workspaceOf(row)
}

// LinkOf implements slackapp.LinkStore.
func (s *Store) LinkOf(ctx context.Context, org, user grn.GRN) (slackapp.Link, bool, error) {
	row, err := db.New(s.pool).GetLink(ctx, db.GetLinkParams{OrgGrn: org.String(), UserGrn: user.String()})
	if errors.Is(err, pgx.ErrNoRows) {
		return slackapp.Link{}, false, nil
	}
	if err != nil {
		return slackapp.Link{}, false, pgxerr.Classify(err, "read a slack link", nil, nil)
	}
	return slackapp.Link{SlackUser: row.SlackUser, At: row.LinkedAt.Time, Name: row.Name.String, NamedAt: row.NamedAt.Time}, true, nil
}

// KeepName implements slackapp.LinkStore.
func (s *Store) KeepName(ctx context.Context, w slackapp.Workspace, slackUser, name string, at time.Time) error {
	q := db.New(s.pool)
	err := q.KeepName(ctx, db.KeepNameParams{TeamID: w.Team, SlackUser: slackUser, Name: name, At: stamp(at)})
	if err == nil {
		err = q.ForgetNames(ctx, stamp(at.Add(-slackapp.AnswerKept)))
	}
	return pgxerr.Classify(err, "keep a slack name", nil, nil)
}

// LastTry implements slackapp.LinkStore.
func (s *Store) LastTry(ctx context.Context, org, user grn.GRN, since time.Time) (slackapp.Try, bool, error) {
	row, err := db.New(s.pool).GetLastTry(ctx, db.GetLastTryParams{OrgGrn: org.String(), UserGrn: user.String(), Since: stamp(since)})
	if errors.Is(err, pgx.ErrNoRows) {
		return slackapp.Try{}, false, nil
	}
	if err != nil {
		return slackapp.Try{}, false, pgxerr.Classify(err, "read a try of linking slack", nil, nil)
	}
	return slackapp.Try{ID: uuid.UUID(row.ID.Bytes).String(), Org: org, User: user, StartedAt: row.StartedAt.Time, Ended: row.Ended.String}, true, nil
}

// Begin implements slackapp.LinkStore. It forgets every try that is told of
// no more.
func (s *Store) Begin(ctx context.Context, b slackapp.Start) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if err := q.BeginTry(ctx, db.BeginTryParams{OrgGrn: b.Org.String(), UserGrn: b.User.String(), SessionID: b.Session,
			StartedAt: stamp(b.At), StateHash: b.State, NonceHash: b.Nonce}); err != nil {
			return err
		}
		return q.ForgetTries(ctx, stamp(b.At.Add(-slackapp.TryKept)))
	})
	return pgxerr.Classify(err, "begin to link slack", nil, nil)
}

// Spend implements slackapp.LinkStore.
func (s *Store) Spend(ctx context.Context, state []byte, session string, since time.Time) (slackapp.Try, []byte, error) {
	const op = "take a try of linking slack"
	row, err := db.New(s.pool).SpendTry(ctx, db.SpendTryParams{StateHash: state, SessionID: session, Since: stamp(since)})
	if err != nil {
		return slackapp.Try{}, nil, pgxerr.Classify(err, op, slackapp.ErrLinkExpired, nil)
	}
	t := slackapp.Try{ID: uuid.UUID(row.ID.Bytes).String(), StartedAt: row.StartedAt.Time}
	if t.Org, err = grn.Parse(row.OrgGrn); err == nil {
		t.User, err = grn.Parse(row.UserGrn)
	}
	if err != nil {
		return slackapp.Try{}, nil, errorx.Wrap(err, op, errorx.KindInternal)
	}
	return t, row.NonceHash, nil
}

// Link implements slackapp.LinkStore.
func (s *Store) Link(ctx context.Context, t slackapp.Try, w slackapp.Workspace, slackUser string, at time.Time) error {
	const op = "link a slack account"
	id, err := tryID(t)
	if err != nil {
		return err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if _, err := q.HoldMember(ctx, db.HoldMemberParams{OrgGrn: t.Org.String(), UserGrn: t.User.String()}); err != nil {
			return pgxerr.Classify(err, op, slackapp.ErrLinkExpired, nil)
		}
		if _, err := q.HoldWorkspace(ctx, db.HoldWorkspaceParams{TeamID: w.Team, OrgGrn: t.Org.String()}); err != nil {
			return pgxerr.Classify(err, op, slackapp.ErrLinkExpired, nil)
		}
		n, err := q.LinkPerson(ctx, db.LinkPersonParams{TeamID: w.Team, SlackUser: slackUser, OrgGrn: t.Org.String(),
			UserGrn: t.User.String(), LinkedAt: stamp(at)})
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if n == 0 {
			if err := standing(ctx, q, t, w, slackUser); err != nil {
				return err
			}
		}
		return pgxerr.Classify(q.EndTry(ctx, db.EndTryParams{ID: id, Ended: text(slackapp.ReasonLinked)}), op, nil, nil)
	})
	if err != nil {
		return classified(err, op)
	}
	return nil
}

// standing is why no row was written: nil where the account is the
// member's already.
func standing(ctx context.Context, q *db.Queries, t slackapp.Try, w slackapp.Workspace, slackUser string) error {
	has, err := q.GetPerson(ctx, db.GetPersonParams{TeamID: w.Team, SlackUser: slackUser})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// The member has another account by now.
		return slackapp.ErrLinkExpired
	case err != nil:
		return pgxerr.Classify(err, "read whose a slack account is", nil, nil)
	case has != t.User.String():
		return slackapp.ErrAccountTaken
	}
	return nil
}

// Fail implements slackapp.LinkStore.
func (s *Store) Fail(ctx context.Context, t slackapp.Try, reason string) error {
	id, err := tryID(t)
	if err != nil {
		return err
	}
	return pgxerr.Classify(db.New(s.pool).EndTry(ctx, db.EndTryParams{ID: id, Ended: text(reason)}), "end a try of linking slack", nil, nil)
}

// Unlink implements slackapp.LinkStore.
func (s *Store) Unlink(ctx context.Context, org, user grn.GRN) error {
	return pgxerr.Classify(db.New(s.pool).Unlink(ctx, db.UnlinkParams{OrgGrn: org.String(), UserGrn: user.String()}), "end a slack link", nil, nil)
}

func tryID(t slackapp.Try) (pgtype.UUID, error) {
	id, err := uuid.Parse(t.ID)
	if err != nil {
		return pgtype.UUID{}, errorx.Wrap(err, "a try of linking slack", errorx.KindInternal)
	}
	return pgtype.UUID{Bytes: id, Valid: true}, nil
}

func stamp(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }
