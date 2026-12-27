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

// PutReader implements device.Store. It holds the list, so that the
// phone is not removed meanwhile.
func (s *Store) PutReader(
	ctx context.Context, owner grn.GRN, session string, id remote.Hash, hash string, lasts time.Duration,
) (time.Time, error) {
	const op = "keep a reader token"
	var ends time.Time
	err := s.transact(ctx, op, func(q *db.Queries) error {
		if _, err := lockList(ctx, q, owner); err != nil {
			return err
		}
		if err := heldAs(ctx, q, owner, session, id); err != nil {
			return err
		}
		if err := isPhone(ctx, q, owner, id, op, device.ErrReaderRefused); err != nil {
			return err
		}
		kept, err := q.PutReaderToken(ctx, db.PutReaderTokenParams{OwnerGrn: owner.String(), DeviceID: id[:],
			TokenHash: hash, LastsSeconds: int32(lasts / time.Second)})
		ends = kept.Time
		return pgxerr.Classify(err, op, nil, nil)
	})
	return ends, err
}

// CountRead implements device.Store.
func (s *Store) CountRead(ctx context.Context, hash string, most int32) (device.Reader, error) {
	const op = "count a read with a reader token"
	row, err := db.New(s.pool).CountRead(ctx, db.CountReadParams{TokenHash: hash, Most: most})
	if errors.Is(err, pgx.ErrNoRows) {
		return device.Reader{}, device.ErrReaderOver
	}
	if err != nil {
		return device.Reader{}, pgxerr.Classify(err, op, nil, nil)
	}
	owner, err := grn.Parse(row.OwnerGrn)
	if err != nil {
		return device.Reader{}, err
	}
	return device.Reader{Owner: owner, Device: remote.Hash(row.DeviceID), Reads: row.Reads}, nil
}

// Woken implements device.Store.
func (s *Store) Woken(
	ctx context.Context, owner grn.GRN, id remote.Hash, most int32,
) ([]remote.Envelope, error) {
	rows, err := db.New(s.pool).ListWoken(ctx, db.ListWokenParams{
		OwnerGrn: owner.String(), DeviceID: id[:], Most: most})
	if err != nil {
		return nil, pgxerr.Classify(err, "list what a phone was woken for", nil, nil)
	}
	woken := make([]remote.Envelope, len(rows))
	for i, row := range rows {
		woken[i] = remote.Envelope{Head: row.Head, Signature: row.Signature, Ciphertext: row.Ciphertext}
	}
	return woken, nil
}
