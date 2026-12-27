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

// PutLeaving keeps the leaving judge makes of the list's entries as
// that of the listed device id. It holds the list, so that the device
// is not removed meanwhile. A released one loses what waits for the
// device and what it sent, and ends the session that claimed it.
func (s *Store) PutLeaving(
	ctx context.Context, owner grn.GRN, session string, id remote.Hash, released bool,
	judge func(entries []remote.Signed) (remote.Signed, error),
) error {
	const op = "keep a leaving"
	return s.transact(ctx, op, func(q *db.Queries) error {
		if _, err := lockList(ctx, q, owner); err != nil {
			return err
		}
		if err := heldAs(ctx, q, owner, session, id); err != nil {
			return err
		}
		entries, err := entries(ctx, q, owner, 0, pgtype.Int4{})
		if err != nil {
			return err
		}
		leaving, err := judge(entries)
		if err != nil {
			return err
		}
		// The session goes first: ending one takes its own row and then
		// the leaving's.
		if released {
			err = q.EndDeviceSession(ctx, db.EndDeviceSessionParams{OwnerGrn: owner.String(), DeviceID: id[:]})
			if err != nil {
				return pgxerr.Classify(err, op, nil, nil)
			}
		}
		err = q.PutLeaving(ctx, db.PutLeavingParams{OwnerGrn: owner.String(), DeviceID: id[:],
			Document: leaving.Document, Signature: leaving.Signature, Released: released})
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if !released {
			return nil
		}
		if err := q.DeleteWaiting(ctx, db.DeleteWaitingParams{OwnerGrn: owner.String(), DeviceID: id[:]}); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		return nil
	})
}

// Leavings answers the released leavings of owner's listed devices.
func (s *Store) Leavings(ctx context.Context, owner grn.GRN) ([]remote.Signed, error) {
	rows, err := db.New(s.pool).ListReleasedLeavings(ctx, owner.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "list leavings", nil, nil)
	}
	return signed(rows), nil
}

// signed is the documents of rows as they were signed.
func signed(rows []db.ListReleasedLeavingsRow) []remote.Signed {
	leavings := make([]remote.Signed, len(rows))
	for i, row := range rows {
		leavings[i] = remote.Signed{Document: row.Document, Signature: row.Signature}
	}
	return leavings
}

// ListedDevice answers owner's listed device id, or
// device.ErrUnknownDevice.
func (s *Store) ListedDevice(ctx context.Context, owner grn.GRN, id remote.Hash) (device.Device, error) {
	row, err := db.New(s.pool).GetListedDevice(ctx, db.GetListedDeviceParams{OwnerGrn: owner.String(), DeviceID: id[:]})
	if err != nil {
		return device.Device{}, pgxerr.Classify(err, "read a device", device.ErrUnknownDevice, nil)
	}
	return device.Device{ID: remote.Hash(row.DeviceID), Kind: remote.Kind(row.Kind), Role: remote.Role(row.Role),
		IdentityKey: row.IdentityKey, ApprovalKey: row.ApprovalKey}, nil
}
