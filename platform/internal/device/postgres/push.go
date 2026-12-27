package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam-server/platform/internal/device/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// PutPush implements device.Store. It holds the list, so that the phone
// is not removed and does not leave meanwhile.
func (s *Store) PutPush(
	ctx context.Context, owner grn.GRN, session string, id remote.Hash, to device.PushToken,
) error {
	const op = "keep a push token"
	return s.transact(ctx, op, func(q *db.Queries) error {
		if _, err := lockList(ctx, q, owner); err != nil {
			return err
		}
		if err := heldAs(ctx, q, owner, session, id); err != nil {
			return err
		}
		if err := isPhone(ctx, q, owner, id, op, device.ErrPushRefused); err != nil {
			return err
		}
		// Registrations of one token go one at a time, and every row one
		// of them writes is locked in the key's order.
		if err := q.LockPushToken(ctx, to.Token); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		held := db.LockPushRowsParams{OwnerGrn: owner.String(), DeviceID: id[:],
			Platform: string(to.Platform), Token: to.Token}
		if _, err := q.LockPushRows(ctx, held); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if err := q.TakePushToken(ctx, db.TakePushTokenParams(held)); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		err := q.PutPushToken(ctx, db.PutPushTokenParams{OwnerGrn: owner.String(), DeviceID: id[:],
			Platform: string(to.Platform), Token: to.Token, Language: to.Language})
		return pgxerr.Classify(err, op, nil, nil)
	})
}

// DeletePush implements device.Store.
func (s *Store) DeletePush(ctx context.Context, owner grn.GRN, session string, id remote.Hash) error {
	const op = "delete a push token"
	return s.transact(ctx, op, func(q *db.Queries) error {
		if _, err := lockList(ctx, q, owner); err != nil {
			return err
		}
		if err := heldAs(ctx, q, owner, session, id); err != nil {
			return err
		}
		if err := isPhone(ctx, q, owner, id, op, device.ErrPushRefused); err != nil {
			return err
		}
		err := q.DeletePushToken(ctx, db.DeletePushTokenParams{OwnerGrn: owner.String(), DeviceID: id[:]})
		return pgxerr.Classify(err, op, nil, nil)
	})
}

// isPhone answers otherwise where owner's device id is no phone.
func isPhone(ctx context.Context, q *db.Queries, owner grn.GRN, id remote.Hash, op string, otherwise error) error {
	row, err := q.GetPresentDevice(ctx, db.GetPresentDeviceParams{OwnerGrn: owner.String(), DeviceID: id[:]})
	if err != nil {
		return pgxerr.Classify(err, op, device.ErrUnknownDevice, nil)
	}
	if remote.Kind(row.Kind) != remote.KindPhone {
		return otherwise
	}
	return nil
}

// PushWait implements device.Store.
func (s *Store) PushWait(
	ctx context.Context, owner grn.GRN, id remote.Hash, apart time.Duration,
) (time.Duration, error) {
	left, err := db.New(s.pool).PushWait(ctx, db.PushWaitParams{OwnerGrn: owner.String(), DeviceID: id[:],
		ApartSeconds: int32(apart / time.Second)})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, pgxerr.Classify(err, "read a push's bound", nil, nil)
	}
	return time.Duration(left) * time.Millisecond, nil
}

// StillWaits implements device.Store.
func (s *Store) StillWaits(
	ctx context.Context, owner grn.GRN, from []remote.Hash, to remote.Hash,
) (bool, error) {
	senders := make([][]byte, len(from))
	for i := range from {
		senders[i] = from[i][:]
	}
	waits, err := db.New(s.pool).StillWaits(ctx, db.StillWaitsParams{
		OwnerGrn: owner.String(), DeviceID: to[:], Senders: senders})
	if err != nil {
		return false, pgxerr.Classify(err, "look for what waits", nil, nil)
	}
	return waits, nil
}

// ClaimPush implements device.Store.
func (s *Store) ClaimPush(
	ctx context.Context, owner grn.GRN, from, to remote.Hash, platforms []device.Platform,
	apart time.Duration, mostADay int32,
) (device.PushToken, bool, error) {
	names := make([]string, len(platforms))
	for i, platform := range platforms {
		names[i] = string(platform)
	}
	row, err := db.New(s.pool).ClaimPush(ctx, db.ClaimPushParams{OwnerGrn: owner.String(), DeviceID: to[:],
		FromID: from[:], Platforms: names, ApartSeconds: int32(apart / time.Second), MostADay: mostADay})
	if errors.Is(err, pgx.ErrNoRows) {
		return device.PushToken{}, false, nil
	}
	if err != nil {
		return device.PushToken{}, false, pgxerr.Classify(err, "claim a push", nil, nil)
	}
	return device.PushToken{Platform: device.Platform(row.Platform), Token: row.Token.String,
		Language: row.Language, Registration: row.Registration}, true, nil
}

// ForgetPush implements device.Store.
func (s *Store) ForgetPush(ctx context.Context, owner grn.GRN, id remote.Hash, registration string) error {
	err := db.New(s.pool).ForgetPushToken(ctx, db.ForgetPushTokenParams{
		OwnerGrn: owner.String(), DeviceID: id[:], Registration: registration})
	return pgxerr.Classify(err, "forget a push token", nil, nil)
}
