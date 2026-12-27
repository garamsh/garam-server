package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam-server/platform/internal/device/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// ClaimDevice makes session that of the device judge answers. It holds
// the list, so that the device is not removed meanwhile.
func (s *Store) ClaimDevice(
	ctx context.Context, owner grn.GRN, session string,
	judge func(entries, leavings []remote.Signed) (remote.Hash, error),
) (remote.Hash, error) {
	const op = "claim a device"
	var id remote.Hash
	err := s.transact(ctx, op, func(q *db.Queries) error {
		if _, err := lockList(ctx, q, owner); err != nil {
			return err
		}
		entries, err := entries(ctx, q, owner, 0, pgtype.Int4{})
		if err != nil {
			return err
		}
		rows, err := q.ListReleasedLeavings(ctx, owner.String())
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if id, err = judge(entries, signed(rows)); err != nil {
			return err
		}
		return claim(ctx, q, owner, id, session)
	})
	if err != nil {
		return remote.Hash{}, err
	}
	return id, nil
}

// claim makes session that of owner's device id, and of no other. A
// session that is not owner's is remote.ErrClaim.
func claim(ctx context.Context, q *db.Queries, owner grn.GRN, id remote.Hash, session string) error {
	const op = "claim a device"
	var sessionID pgtype.UUID
	if err := sessionID.Scan(session); err != nil {
		return remote.ErrClaim
	}
	err := q.UnclaimSession(ctx, db.UnclaimSessionParams{OwnerGrn: owner.String(), SessionID: sessionID})
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	claimed, err := q.ClaimDevice(ctx, db.ClaimDeviceParams{
		OwnerGrn: owner.String(), DeviceID: id[:], SessionID: sessionID})
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	if claimed == 0 {
		return remote.ErrClaim
	}
	return nil
}

// SessionDevice answers the device of owner's that session claimed, or
// device.ErrOtherDevice.
func (s *Store) SessionDevice(ctx context.Context, owner grn.GRN, session string) (remote.Hash, error) {
	var sessionID pgtype.UUID
	if err := sessionID.Scan(session); err != nil {
		return remote.Hash{}, device.ErrOtherDevice
	}
	id, err := db.New(s.pool).SessionDevice(ctx, db.SessionDeviceParams{OwnerGrn: owner.String(), SessionID: sessionID})
	if err != nil {
		return remote.Hash{}, pgxerr.Classify(err, "read a session's device", device.ErrOtherDevice, nil)
	}
	return remote.Hash(id), nil
}
