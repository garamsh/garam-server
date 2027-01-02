package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam-server/platform/internal/device/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// BeginApproval opens owner's approval under id, which ends 2 minutes
// from now. The one before goes with its parts. One open under the same
// ID is answered as it is.
func (s *Store) BeginApproval(
	ctx context.Context, owner grn.GRN, id remote.RandomID, way remote.Way, adds remote.Kind, asker string,
) (device.Approval, error) {
	var forSession pgtype.UUID
	if asker != "" {
		if err := forSession.Scan(asker); err != nil {
			return device.Approval{}, device.ErrAskForm
		}
	}
	q := db.New(s.pool)
	row, err := q.BeginApproval(ctx, db.BeginApprovalParams{
		OwnerGrn: owner.String(), ApprovalID: id[:], Way: string(way),
		Adds: pgtype.Text{String: string(adds), Valid: adds != ""}, ForSession: forSession,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		row, err = q.GetOpenApproval(ctx, owner.String())
		if err != nil {
			return device.Approval{}, pgxerr.Classify(err, "begin an approval", device.ErrApprovalOver, nil)
		}
		if remote.RandomID(row.ApprovalID) != id {
			return device.Approval{}, device.ErrApprovalOver
		}
	}
	if err != nil {
		return device.Approval{}, pgxerr.Classify(err, "begin an approval", nil, nil)
	}
	return approval(row), nil
}

// OpenApproval answers owner's approval that has not ended, or
// device.ErrNoApproval.
func (s *Store) OpenApproval(ctx context.Context, owner grn.GRN) (device.Approval, error) {
	row, err := db.New(s.pool).GetOpenApproval(ctx, owner.String())
	if err != nil {
		return device.Approval{}, pgxerr.Classify(err, "read an approval", device.ErrNoApproval, nil)
	}
	return approval(row), nil
}

// EndApproval removes owner's approval id with its parts. One that is
// gone already is no error.
func (s *Store) EndApproval(ctx context.Context, owner grn.GRN, id remote.RandomID) error {
	err := db.New(s.pool).EndApproval(ctx, db.EndApprovalParams{OwnerGrn: owner.String(), ApprovalID: id[:]})
	if err != nil {
		return pgxerr.Classify(err, "end an approval", nil, nil)
	}
	return nil
}

// GivePart keeps what judge makes of owner's open approval id, which no
// other write changes from before judge reads it.
func (s *Store) GivePart(
	ctx context.Context, owner grn.GRN, id remote.RandomID,
	judge func(held device.Approval) (device.Approval, error),
) (device.Approval, error) {
	const op = "give a part of an approval"
	var next device.Approval
	err := s.transact(ctx, op, func(q *db.Queries) error {
		row, err := q.LockOpenApproval(ctx, db.LockOpenApprovalParams{OwnerGrn: owner.String(), ApprovalID: id[:]})
		if err != nil {
			return pgxerr.Classify(err, op, device.ErrApprovalOver, nil)
		}
		next, err = judge(approval(row))
		if err != nil {
			return err
		}
		parts := db.SetApprovalPartsParams{OwnerGrn: owner.String(), NewCommitment: next.Commitment, Proof: next.Proof}
		if offer := next.ListedOffer; offer != nil {
			parts.ListedOffer, parts.ListedSignature = offer.Document, offer.Signature
		}
		if offer := next.NewOffer; offer != nil {
			parts.NewOffer, parts.NewSignature = offer.Document, offer.Signature
		}
		if err := q.SetApprovalParts(ctx, parts); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		return nil
	})
	if err != nil {
		return device.Approval{}, err
	}
	return next, nil
}

func approval(row db.RemoteApproval) device.Approval {
	held := device.Approval{
		ID: remote.RandomID(row.ApprovalID), Way: remote.Way(row.Way), Adds: remote.Kind(row.Adds.String), Ends: row.ExpiresAt.Time,
		Commitment: row.NewCommitment, Proof: row.Proof,
	}
	if row.ForSession.Valid {
		held.For = row.ForSession.String()
	}
	if row.ListedOffer != nil {
		held.ListedOffer = &remote.Signed{Document: row.ListedOffer, Signature: row.ListedSignature}
	}
	if row.NewOffer != nil {
		held.NewOffer = &remote.Signed{Document: row.NewOffer, Signature: row.NewSignature}
	}
	return held
}
