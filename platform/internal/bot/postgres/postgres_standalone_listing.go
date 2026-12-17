package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

func (s *ExecutionStore) ListEnrollments(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]bot.EnrollmentSummary, error) {
	at, err := pgxtype.AfterTime(f.After)
	if err != nil {
		return nil, err
	}
	id, err := pgxtype.AfterUUID(f.After)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListEnrollments(ctx, db.ListEnrollmentsParams{
		OrgGrn: org.String(), AfterAt: at, AfterID: id, RowLimit: rowLimit(f.Limit),
	})
	if err != nil {
		return nil, storageError(err, "list enrollments", nil, nil)
	}
	out := make([]bot.EnrollmentSummary, 0, len(rows))
	for _, row := range rows {
		e, err := enrollmentSummaryOf(row)
		if err != nil {
			return nil, errorx.Wrap(err, "stored enrollment", errorx.KindInternal)
		}
		out = append(out, e)
	}
	return out, nil
}

func (s *ExecutionStore) ListSupervisors(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]bot.SupervisorSummary, error) {
	at, err := pgxtype.AfterTime(f.After)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListSupervisors(ctx, db.ListSupervisorsParams{
		OrgGrn: org.String(), AfterAt: at, AfterGrn: f.After.ID, RowLimit: rowLimit(f.Limit),
	})
	if err != nil {
		return nil, storageError(err, "list supervisors", nil, nil)
	}
	out := make([]bot.SupervisorSummary, 0, len(rows))
	for _, row := range rows {
		sv, err := supervisorSummaryOf(row)
		if err != nil {
			return nil, errorx.Wrap(err, "stored supervisor", errorx.KindInternal)
		}
		out = append(out, sv)
	}
	return out, nil
}

func enrollmentSummaryOf(row db.ListEnrollmentsRow) (bot.EnrollmentSummary, error) {
	botGRN, err := grn.Parse(row.BotGrn)
	if err != nil {
		return bot.EnrollmentSummary{}, err
	}
	supervisor, err := grn.Parse(row.SupervisorGrn)
	if err != nil {
		return bot.EnrollmentSummary{}, err
	}
	approver, err := grn.Parse(row.ApprovedBy)
	if err != nil {
		return bot.EnrollmentSummary{}, err
	}
	placement, err := bot.ParsePlacement(row.Placement)
	if err != nil {
		return bot.EnrollmentSummary{}, err
	}
	e := bot.EnrollmentSummary{
		ID: bot.EnrollmentID(row.ID.Bytes), Placement: placement, Bot: botGRN, Supervisor: supervisor,
		HostName: bot.Name(row.HostName), ApprovedBy: approver,
		ExpiresAt: row.ExpiresAt.Time, CreatedAt: row.CreatedAt.Time,
		WithdrawnAt: optionalTime(row.WithdrawnAt), SpentAt: optionalTime(row.ConsumedAt),
		Epoch: int(row.Epoch.Int32),
	}
	if row.ExpectedAssigneeGrn.Valid {
		assignee, err := grn.Parse(row.ExpectedAssigneeGrn.String)
		if err != nil {
			return bot.EnrollmentSummary{}, err
		}
		e.Replaces = &bot.Replacement{Bot: botGRN, Assignee: assignee, Epoch: int(row.ExpectedEpoch.Int32)}
	}
	return e, nil
}

func supervisorSummaryOf(row db.ListSupervisorsRow) (bot.SupervisorSummary, error) {
	g, err := grn.Parse(row.Grn)
	if err != nil {
		return bot.SupervisorSummary{}, err
	}
	botGRN, err := grn.Parse(row.BotGrn)
	if err != nil {
		return bot.SupervisorSummary{}, err
	}
	placement, err := bot.ParsePlacement(row.Placement)
	if err != nil {
		return bot.SupervisorSummary{}, err
	}
	sv := bot.SupervisorSummary{
		GRN: g, Bot: botGRN, Enrollment: bot.EnrollmentID(row.EnrollmentID.Bytes), Placement: placement,
		HostName: bot.Name(row.HostName), Epoch: int(row.Epoch.Int32), RegisteredAt: row.RegisteredAt.Time,
		EndedAt: optionalTime(row.EndedAt), LastActivatedAt: optionalTime(row.LastActivatedAt),
		Isolation: bot.Isolation(row.Isolation), HostedByName: row.HostedByName,
	}
	if row.HostedBy != "" {
		if sv.HostedBy, err = grn.Parse(row.HostedBy); err != nil {
			return bot.SupervisorSummary{}, err
		}
	}
	return sv, nil
}

// rowLimit is a listing's LIMIT: none for a filter's 0.
func rowLimit(n int) pgtype.Int4 {
	if n <= 0 {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(n), Valid: true}
}

// optionalTime is a nullable timestamp as an optional time.
func optionalTime(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}
