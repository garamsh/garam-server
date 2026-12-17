package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/app/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// EnsurePersonalDefaultInstance writes the person's default-cluster
// installation and instance in one statement where they are missing,
// and reads the instance.
func (s *Store) EnsurePersonalDefaultInstance(ctx context.Context, user grn.GRN) (*app.Instance, error) {
	if err := s.q.EnsurePersonalDefaultCluster(ctx, db.EnsurePersonalDefaultClusterParams{
		UserGrn: user.String(), CreatedAt: pgxtype.Timestamptz(time.Now().UTC())}); err != nil {
		return nil, pgxerr.Classify(err, "ensure personal default cluster", nil, nil)
	}
	return s.PersonalDefaultInstance(ctx, user)
}

// PersonalDefaultInstance reads the person's default-cluster instance.
func (s *Store) PersonalDefaultInstance(ctx context.Context, user grn.GRN) (*app.Instance, error) {
	row, err := s.q.GetPersonalDefaultInstance(ctx, pgtype.Text{String: user.String(), Valid: true})
	if err != nil {
		return nil, pgxerr.Classify(err, "get personal default instance", app.ErrInstanceNotFound, nil)
	}
	return rowToInstance(row)
}

// ListUserInstallations reads the person's installations.
func (s *Store) ListUserInstallations(ctx context.Context, user grn.GRN) ([]*app.Installation, error) {
	rows, err := s.q.ListUserInstallations(ctx, pgtype.Text{String: user.String(), Valid: true})
	if err != nil {
		return nil, pgxerr.Classify(err, "list user installations", nil, nil)
	}
	return each(rows, rowToInstallation)
}

// rowToPersonalInstallation reads a person's own installation.
func rowToPersonalInstallation(row db.Installation) (*app.Installation, error) {
	g, err := storedGRNs("installation", row.Grn, row.UserGrn.String, row.AppGrn, row.CreatedBy)
	if err != nil {
		return nil, err
	}
	return &app.Installation{
		GRN:         g[0],
		User:        g[1],
		App:         g[2],
		Incarnation: row.Incarnation.String(),
		CreatedBy:   g[3],
		CreatedAt:   row.CreatedAt.Time.UTC(),

		AcceptedActions: row.AcceptedActions,
	}, nil
}

// rowToPersonalInstance reads a person's own instance.
func rowToPersonalInstance(row db.Instance) (*app.Instance, error) {
	g, err := storedGRNs("instance", row.Grn, row.UserGrn.String, row.InstallationGrn, row.CreatedBy)
	if err != nil {
		return nil, err
	}
	segment, err := grn.OwnerSegment(g[1].String())
	if err != nil || g[0].Organization != segment || !app.IsInstanceGRN(g[0]) {
		return nil, errorx.New(errorx.KindInternal, "stored instance: grn "+row.Grn+" is not an instance of "+row.UserGrn.String)
	}
	return &app.Instance{
		GRN:          g[0],
		User:         g[1],
		Installation: g[2],
		CreatedBy:    g[3],
		CreatedAt:    row.CreatedAt.Time.UTC(),
		Name:         row.Name,
		Description:  row.Description,
		Kind:         row.Kind,
	}, nil
}

var _ app.PersonalStore = (*Store)(nil)
