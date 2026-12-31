package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/app/postgres/db"
	orgfencepg "github.com/garamsh/garam-server/platform/internal/orgfence/postgres"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// CreateApp inserts an organization's app. The slug's trigger refuses
// one any app has held.
func (s *Store) CreateApp(ctx context.Context, a *app.App) (*app.App, error) {
	owner := grn.Org(a.GRN.Organization)
	tx, err := orgfencepg.BeginHeld(ctx, s.pool, owner)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	row, err := s.q.WithTx(tx).CreateApp(ctx, db.CreateAppParams{
		Grn: a.GRN.String(), Slug: a.Slug,
		OrgGrn: pgtype.Text{String: owner.String(), Valid: true},
		Name:   a.Name, Description: a.Description, Visibility: string(a.Visibility),
		RequestedActions:   append([]string{}, a.RequestedActions...),
		RequestsBotHosting: a.RequestsBotHosting, Instances: string(a.Instances),
		Delivery: string(a.Delivery),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "create app", nil, app.ErrSlugTaken)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, errorx.Wrap(err, "commit", errorx.KindUnavailable)
	}
	return rowToApp(row)
}

// ChangeApp applies change to the app while its row is held.
func (s *Store) ChangeApp(ctx context.Context, g grn.GRN, force bool, change func(*app.App) error) (*app.App, error) {
	tx, err := orgfencepg.BeginHeld(ctx, s.pool, grn.Org(g.Organization))
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	held, err := q.LockApp(ctx, g.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "lock app", app.ErrAppNotFound, nil)
	}
	a, err := rowToApp(held)
	if err != nil {
		return nil, err
	}
	was := a.Visibility
	if err := change(a); err != nil {
		return nil, err
	}
	if !force && was == app.VisibilityPublic && a.Visibility == app.VisibilityPrivate {
		n, err := q.CountForeignInstallations(ctx, g.String())
		if err != nil {
			return nil, pgxerr.Classify(err, "count installations", nil, nil)
		}
		if n > 0 {
			return nil, app.ErrInstalledElsewhere
		}
	}
	params := db.UpdateAppParams{
		Grn: g.String(), Name: a.Name, Description: a.Description, Visibility: string(a.Visibility),
		RequestedActions:   append([]string{}, a.RequestedActions...),
		RequestsBotHosting: a.RequestsBotHosting, Instances: string(a.Instances),
		ReviewNumber: int32(a.ReviewNumber), ApprovedNumber: int32(a.ApprovedNumber),
		RejectionReason: a.RejectionReason, Retiring: a.Retiring,
	}
	if r := a.Review; r != nil {
		params.ReviewActions = append([]string{}, r.RequestedActions...)
		params.ReviewBotHosting = pgtype.Bool{Bool: r.RequestsBotHosting, Valid: true}
	}
	row, err := q.UpdateApp(ctx, params)
	if err != nil {
		return nil, pgxerr.Classify(err, "update app", app.ErrAppNotFound, nil)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, errorx.Wrap(err, "commit", errorx.KindUnavailable)
	}
	return rowToApp(row)
}

// DeleteApp removes the app and, by cascade, all of it.
func (s *Store) DeleteApp(ctx context.Context, g grn.GRN) error {
	tx, err := orgfencepg.BeginHeld(ctx, s.pool, grn.Org(g.Organization))
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	n, err := s.q.WithTx(tx).DeleteApp(ctx, g.String())
	if err != nil {
		return pgxerr.Classify(err, "delete app", nil, nil)
	}
	if n == 0 {
		return app.ErrAppNotFound
	}
	return pgxerr.Classify(tx.Commit(ctx), "commit", nil, nil)
}

// ListAppInstallations reads every installation of the app.
func (s *Store) ListAppInstallations(ctx context.Context, g grn.GRN) ([]*app.Installation, error) {
	rows, err := s.q.ListAppInstallations(ctx, g.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "list app installations", nil, nil)
	}
	return each(rows, rowToInstallation)
}

// SetAcceptedActions replaces what the installation accepted.
func (s *Store) SetAcceptedActions(ctx context.Context, installation grn.GRN, actions []string) error {
	tx, err := orgfencepg.BeginHeld(ctx, s.pool, grn.Org(installation.Organization))
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	n, err := s.q.WithTx(tx).SetAcceptedActions(ctx, db.SetAcceptedActionsParams{
		Grn: installation.String(), AcceptedActions: append([]string{}, actions...),
	})
	if err != nil {
		return pgxerr.Classify(err, "set accepted actions", nil, nil)
	}
	if n == 0 {
		return app.ErrInstallationNotFound
	}
	return pgxerr.Classify(tx.Commit(ctx), "commit", nil, nil)
}

// AddAppKey counts and inserts while the app's row is held, so two
// additions cannot both be the second.
func (s *Store) AddAppKey(ctx context.Context, g grn.GRN, key app.PublicKey) (app.AppKey, error) {
	jwk, err := key.JWK()
	if err != nil {
		return app.AppKey{}, err
	}
	tx, err := orgfencepg.BeginHeld(ctx, s.pool, grn.Org(g.Organization))
	if err != nil {
		return app.AppKey{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	if _, err := q.LockApp(ctx, g.String()); err != nil {
		return app.AppKey{}, pgxerr.Classify(err, "lock app", app.ErrAppNotFound, nil)
	}
	n, err := q.CountAppKeys(ctx, g.String())
	if err != nil {
		return app.AppKey{}, pgxerr.Classify(err, "count app keys", nil, nil)
	}
	row, err := q.CreateAppKey(ctx, db.CreateAppKeyParams{AppGrn: g.String(), Kid: key.KID(), PublicJwk: jwk})
	if err != nil {
		return app.AppKey{}, pgxerr.Classify(err, "create app key", nil, app.ErrAppKeyHeld)
	}
	if n >= app.MaxAppKeys {
		return app.AppKey{}, app.ErrTooManyAppKeys
	}
	if err := tx.Commit(ctx); err != nil {
		return app.AppKey{}, errorx.Wrap(err, "commit", errorx.KindUnavailable)
	}
	return app.AppKey{KID: row.Kid, CreatedAt: row.CreatedAt.Time.UTC()}, nil
}

// ListAppKeys reads the app's keys.
func (s *Store) ListAppKeys(ctx context.Context, g grn.GRN) ([]app.AppKey, error) {
	rows, err := s.q.ListAppKeys(ctx, g.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "list app keys", nil, nil)
	}
	keys := make([]app.AppKey, 0, len(rows))
	for _, row := range rows {
		keys = append(keys, app.AppKey{KID: row.Kid, CreatedAt: row.CreatedAt.Time.UTC()})
	}
	return keys, nil
}

// DeleteAppKey removes the key and, by cascade, its tokens.
func (s *Store) DeleteAppKey(ctx context.Context, g grn.GRN, kid string) error {
	tx, err := orgfencepg.BeginHeld(ctx, s.pool, grn.Org(g.Organization))
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	n, err := s.q.WithTx(tx).DeleteAppKey(ctx, db.DeleteAppKeyParams{AppGrn: g.String(), Kid: kid})
	if err != nil {
		return pgxerr.Classify(err, "delete app key", nil, nil)
	}
	if n == 0 {
		return app.ErrAppKeyNotFound
	}
	return pgxerr.Classify(tx.Commit(ctx), "commit", nil, nil)
}
