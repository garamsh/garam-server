package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Compile-time check that ExecutionStore satisfies bot.StandaloneStore.
var _ bot.StandaloneStore = (*ExecutionStore)(nil)

func (s *ExecutionStore) GetEnrollment(ctx context.Context, org grn.GRN, id bot.EnrollmentID) (*bot.Enrollment, error) {
	row, err := s.q.GetEnrollment(ctx, db.GetEnrollmentParams{OrgGrn: org.String(), ID: pgUUID(uuid.UUID(id))})
	if err != nil {
		return nil, storageError(err, "read enrollment", bot.ErrEnrollmentNotFound, nil)
	}
	return enrollmentOf(row)
}

func (s *ExecutionStore) Withdraw(ctx context.Context, org grn.GRN, id bot.EnrollmentID) error {
	return s.inExecutionTx(ctx, "withdraw enrollment", func(q *db.Queries) error {
		row, err := q.LockEnrollment(ctx, pgUUID(uuid.UUID(id)))
		if err != nil || row.OrgGrn != org.String() {
			return storageError(orNoRows(err), "lock enrollment", bot.ErrEnrollmentNotFound, nil)
		}
		if row.ConsumedAt.Valid {
			return bot.ErrEnrollmentConflict
		}
		now, err := q.Now(ctx)
		if err != nil {
			return storageError(err, "read clock", nil, nil)
		}
		return storageError(q.WithdrawEnrollment(ctx, db.WithdrawEnrollmentParams{ID: row.ID, WithdrawnAt: now}),
			"withdraw enrollment", nil, nil)
	})
}

func (s *ExecutionStore) GetSupervisor(ctx context.Context, g grn.GRN) (*bot.Supervisor, error) {
	row, err := s.q.GetSupervisor(ctx, g.String())
	if err != nil {
		return nil, storageError(err, "read supervisor", bot.ErrSupervisorNotFound, nil)
	}
	if row.EndedAt.Valid {
		return nil, bot.ErrSupervisorNotFound
	}
	return supervisorOf(row)
}

func (s *ExecutionStore) Revoke(ctx context.Context, org, g grn.GRN) error {
	return s.inExecutionTx(ctx, "revoke supervisor", func(q *db.Queries) error {
		unlocked, err := q.GetSupervisor(ctx, g.String())
		if err != nil {
			return storageError(err, "read supervisor", bot.ErrSupervisorNotFound, nil)
		}
		botGRN, err := grn.Parse(unlocked.BotGrn)
		if err != nil {
			return errorx.Wrap(err, "stored supervisor bot", errorx.KindInternal)
		}
		if botGRN.Organization != org.Identifier {
			return bot.ErrSupervisorNotFound
		}
		exec, err := lockExecution(ctx, q, botGRN)
		if err != nil {
			return err
		}
		row, err := q.LockSupervisor(ctx, g.String())
		if err != nil {
			return storageError(err, "lock supervisor", bot.ErrSupervisorNotFound, nil)
		}
		if row.EndedAt.Valid {
			return bot.ErrSupervisorNotFound
		}
		now, err := q.Now(ctx)
		if err != nil {
			return storageError(err, "read clock", nil, nil)
		}
		if err := q.EndSupervisor(ctx, db.EndSupervisorParams{Grn: row.Grn, EndedAt: now}); err != nil {
			return storageError(err, "end supervisor", nil, nil)
		}
		// Only the registration holding the bot ends its activation;
		// one a replacement already ended holds nothing to end.
		assignment, err := q.ShareAssignment(ctx, row.BotGrn)
		if err != nil {
			return storageError(err, "read assignment", nil, nil)
		}
		if assignment.AssigneeGrn == row.Grn && exec.ActivationID.Valid {
			if err := end(ctx, q, exec.ActivationID, bot.EndDeactivated, now.Time); err != nil {
				return err
			}
			if err := q.ClearActivation(ctx, db.ClearActivationParams{BotGrn: row.BotGrn, UpdatedAt: now}); err != nil {
				return storageError(err, "clear activation", nil, nil)
			}
		}
		return storageError(q.WithdrawPendingEnrollments(ctx, db.WithdrawPendingEnrollmentsParams{BotGrn: row.BotGrn, WithdrawnAt: now}),
			"withdraw pending enrollments", nil, nil)
	})
}

// orNoRows reports a row read but not this caller's as absent.
func orNoRows(err error) error {
	if err == nil {
		return pgx.ErrNoRows
	}
	return err
}

// enrollmentOf reads a stored approval back. A value that no longer
// parses is data corruption, hence internal.
func enrollmentOf(row db.BotEnrollment) (*bot.Enrollment, error) {
	corrupt := func(err error) error { return errorx.Wrap(err, "stored enrollment", errorx.KindInternal) }
	org, err := grn.Parse(row.OrgGrn)
	if err != nil {
		return nil, corrupt(err)
	}
	botGRN, err := grn.Parse(row.BotGrn)
	if err != nil {
		return nil, corrupt(err)
	}
	supervisor, err := grn.Parse(row.SupervisorGrn)
	if err != nil {
		return nil, corrupt(err)
	}
	approver, err := grn.Parse(row.ApprovedBy)
	if err != nil {
		return nil, corrupt(err)
	}
	placement, err := bot.ParsePlacement(row.Placement)
	if err != nil {
		return nil, corrupt(err)
	}
	e := &bot.Enrollment{
		ID: bot.EnrollmentID(row.ID.Bytes), Org: org, Placement: placement, Bot: botGRN, Supervisor: supervisor,
		HostName: bot.Name(row.HostName), RequestID: bot.RequestID(row.RequestID),
		SecretSHA256: [32]byte(row.SecretSha256), ApprovedBy: approver,
		ExpiresAt: row.ExpiresAt.Time, CreatedAt: row.CreatedAt.Time, Withdrawn: row.WithdrawnAt.Valid,
	}
	if row.ExpectedAssigneeGrn.Valid {
		assignee, err := grn.Parse(row.ExpectedAssigneeGrn.String)
		if err != nil {
			return nil, corrupt(err)
		}
		e.Replaces = &bot.Replacement{Bot: botGRN, Assignee: assignee, Epoch: int(row.ExpectedEpoch.Int32)}
	}
	return e, nil
}

func supervisorOf(row db.BotSupervisor) (*bot.Supervisor, error) {
	g, err := grn.Parse(row.Grn)
	if err != nil {
		return nil, errorx.Wrap(err, "stored supervisor", errorx.KindInternal)
	}
	botGRN, err := grn.Parse(row.BotGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "stored supervisor bot", errorx.KindInternal)
	}
	return &bot.Supervisor{
		GRN: g, Bot: botGRN, Enrollment: bot.EnrollmentID(row.EnrollmentID.Bytes),
		HostName: bot.Name(row.HostName),
	}, nil
}
