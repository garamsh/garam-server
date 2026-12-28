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

// hold keeps session from ending until the transaction does, or answers
// gone where it is not a session of owner's.
func hold(ctx context.Context, q *db.Queries, owner grn.GRN, session string, gone error) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(session); err != nil {
		return id, gone
	}
	_, err := q.HoldSession(ctx, db.HoldSessionParams{SessionID: id, UserGrn: owner.String()})
	if err != nil {
		return id, pgxerr.Classify(err, "hold a session", gone, nil)
	}
	return id, nil
}

// heldAs holds session and reads again that it is that of the device id,
// which it was when the request was let in. An empty session is asked
// nothing.
func heldAs(ctx context.Context, q *db.Queries, owner grn.GRN, session string, id remote.Hash) error {
	if session == "" {
		return nil
	}
	sessionID, err := hold(ctx, q, owner, session, device.ErrOtherDevice)
	if err != nil {
		return err
	}
	claimed, err := q.SessionDevice(ctx, db.SessionDeviceParams{OwnerGrn: owner.String(), SessionID: sessionID})
	if err != nil {
		return pgxerr.Classify(err, "read a session's device", device.ErrOtherDevice, nil)
	}
	if remote.Hash(claimed) != id {
		return device.ErrOtherDevice
	}
	return nil
}

// claim makes session that of owner's device id. A session that is not
// owner's is remote.ErrClaim, and one that claimed another device is
// device.ErrOtherDevice.
func claim(ctx context.Context, q *db.Queries, owner grn.GRN, id remote.Hash, session string) error {
	const op = "claim a device"
	sessionID, err := hold(ctx, q, owner, session, remote.ErrClaim)
	if err != nil {
		return err
	}
	claimed, err := q.KeepClaim(ctx, db.KeepClaimParams{OwnerGrn: owner.String(), DeviceID: id[:], SessionID: sessionID})
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	if remote.Hash(claimed) != id {
		return device.ErrOtherDevice
	}
	_, err = q.ClaimDevice(ctx, db.ClaimDeviceParams{OwnerGrn: owner.String(), DeviceID: id[:], SessionID: sessionID})
	return pgxerr.Classify(err, op, nil, nil)
}

// ClaimedDevice answers the device of owner's that session claimed, and
// false where it claimed none.
func (s *Store) ClaimedDevice(ctx context.Context, owner grn.GRN, session string) (remote.Hash, bool, error) {
	var sessionID pgtype.UUID
	if err := sessionID.Scan(session); err != nil {
		return remote.Hash{}, false, nil
	}
	id, err := db.New(s.pool).ClaimedDevice(ctx,
		db.ClaimedDeviceParams{OwnerGrn: owner.String(), SessionID: sessionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return remote.Hash{}, false, nil
	}
	if err != nil {
		return remote.Hash{}, false, pgxerr.Classify(err, "read a session's claim", nil, nil)
	}
	return remote.Hash(id), true, nil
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
