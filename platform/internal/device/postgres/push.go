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
		phone, err := q.GetPresentDevice(ctx, db.GetPresentDeviceParams{OwnerGrn: owner.String(), DeviceID: id[:]})
		if err != nil {
			return pgxerr.Classify(err, op, device.ErrUnknownDevice, nil)
		}
		if remote.Kind(phone.Kind) != remote.KindPhone {
			return device.ErrPushRefused
		}
		err = q.PutPushToken(ctx, db.PutPushTokenParams{OwnerGrn: owner.String(), DeviceID: id[:],
			Platform: string(to.Platform), Token: to.Token, Language: to.Language})
		return pgxerr.Classify(err, op, nil, nil)
	})
}

// DeletePush implements device.Store.
func (s *Store) DeletePush(ctx context.Context, owner grn.GRN, session string, id remote.Hash) error {
	const op = "delete a push token"
	return s.transact(ctx, op, func(q *db.Queries) error {
		if err := heldAs(ctx, q, owner, session, id); err != nil {
			return err
		}
		err := q.DeletePushToken(ctx, db.DeletePushTokenParams{OwnerGrn: owner.String(), DeviceID: id[:]})
		return pgxerr.Classify(err, op, nil, nil)
	})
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
	return device.PushToken{Platform: device.Platform(row.Platform), Token: row.Token,
		Language: row.Language, Registration: row.Registration}, true, nil
}

// ForgetPush implements device.Store.
func (s *Store) ForgetPush(ctx context.Context, owner grn.GRN, id remote.Hash, registration string) error {
	err := db.New(s.pool).ForgetPushToken(ctx, db.ForgetPushTokenParams{
		OwnerGrn: owner.String(), DeviceID: id[:], Registration: registration})
	return pgxerr.Classify(err, "forget a push token", nil, nil)
}
