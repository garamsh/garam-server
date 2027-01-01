package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgfencepg "github.com/garamsh/garam-server/platform/internal/orgfence/postgres"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Compile-time check that Store keeps trusted signers.
var _ bot.TrustPolicyStore = (*Store)(nil)

// TrustPolicy reads orgGRN's trusted signers.
func (s *Store) TrustPolicy(ctx context.Context, orgGRN grn.GRN) (*bot.TrustPolicy, error) {
	policy, err := s.q.GetTrustPolicy(ctx, orgGRN.String())
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, pgxerr.Classify(err, "get trust policy", nil, nil)
	}
	return decodeTrustPolicy(policy)
}

// InstanceTrustPolicy reads the trusted signers of instance's
// organization.
func (s *Store) InstanceTrustPolicy(ctx context.Context, instance grn.GRN) (*bot.TrustPolicy, error) {
	policy, err := s.q.GetInstanceTrustPolicy(ctx, instance.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "get instance trust policy", app.ErrInstanceNotFound, nil)
	}
	if policy == nil {
		return nil, nil
	}
	return decodeTrustPolicy(policy)
}

// PutTrustPolicy keeps p as orgGRN's and wakes its instances' polls.
func (s *Store) PutTrustPolicy(ctx context.Context, orgGRN grn.GRN, p bot.TrustPolicy) error {
	policy, err := json.Marshal(p)
	if err != nil {
		return errorx.Wrap(err, "encode trust policy", errorx.KindInternal)
	}
	return s.inOrgTx(ctx, orgGRN, func(q *db.Queries) error {
		err := q.PutTrustPolicy(ctx, db.PutTrustPolicyParams{OrgGrn: orgGRN.String(), Policy: policy})
		return pgxerr.Classify(err, "put trust policy", org.ErrOrgNotFound, nil)
	})
}

// DeleteTrustPolicy keeps none for orgGRN and wakes its instances' polls.
func (s *Store) DeleteTrustPolicy(ctx context.Context, orgGRN grn.GRN) error {
	return s.inOrgTx(ctx, orgGRN, func(q *db.Queries) error {
		return pgxerr.Classify(q.DeleteTrustPolicy(ctx, orgGRN.String()), "delete trust policy", nil, nil)
	})
}

// inOrgTx runs write and the notice to orgGRN's instances in one
// transaction, which holds the organization, so a poll is woken only by a
// change committed.
func (s *Store) inOrgTx(ctx context.Context, orgGRN grn.GRN, write func(q *db.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return errorx.Wrap(err, "begin", errorx.KindUnavailable)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := orgfencepg.Hold(ctx, tx, orgGRN); err != nil {
		return err
	}
	q := s.q.WithTx(tx)
	if err := write(q); err != nil {
		return err
	}
	if err := q.NotifyOrgDeclarations(ctx, orgGRN.String()); err != nil {
		return pgxerr.Classify(err, "notify declarations", nil, nil)
	}
	if err := tx.Commit(ctx); err != nil {
		return errorx.Wrap(err, "commit", errorx.KindUnavailable)
	}
	return nil
}

// InstanceTrustPolicies reads what orgGRN's instances last reported of
// their clusters' policies.
func (s *Store) InstanceTrustPolicies(ctx context.Context, orgGRN grn.GRN) ([]bot.InstanceTrustPolicy, error) {
	rows, err := s.q.ListInstanceTrustPolicies(ctx, orgGRN.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "list instance trust policies", nil, nil)
	}
	out := make([]bot.InstanceTrustPolicy, 0, len(rows))
	for _, row := range rows {
		g, err := grn.Parse(row.Grn)
		if err != nil {
			return nil, errorx.Wrap(err, "parse instance grn", errorx.KindDataLoss)
		}
		connector := bot.ReportConnector{TrustPolicyAccess: row.Access, TrustPolicy: row.Policy}
		out = append(out, bot.InstanceTrustPolicy{Instance: g, Name: row.Name, Access: connector.Access(),
			Policy: connector.TrustPolicy})
	}
	return out, nil
}

func decodeTrustPolicy(raw []byte) (*bot.TrustPolicy, error) {
	var p bot.TrustPolicy
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, errorx.Wrap(err, "decode trust policy", errorx.KindDataLoss)
	}
	return &p, nil
}
