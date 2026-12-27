package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam-server/platform/internal/device/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// OpenStream implements device.Store.
func (s *Store) OpenStream(ctx context.Context, owner grn.GRN, id remote.Hash) (string, error) {
	stream, err := db.New(s.pool).OpenStream(ctx, db.OpenStreamParams{OwnerGrn: owner.String(), DeviceID: id[:]})
	if err != nil {
		return "", pgxerr.Classify(err, "open device stream", nil, nil)
	}
	return stream, nil
}

// BeatStream implements device.Store.
func (s *Store) BeatStream(ctx context.Context, owner grn.GRN, id remote.Hash, stream string) (bool, error) {
	rows, err := db.New(s.pool).BeatStream(ctx, db.BeatStreamParams{
		OwnerGrn: owner.String(), DeviceID: id[:], StreamID: stream})
	if err != nil {
		return false, pgxerr.Classify(err, "beat device stream", nil, nil)
	}
	return rows == 1, nil
}

// CloseStream implements device.Store.
func (s *Store) CloseStream(ctx context.Context, owner grn.GRN, id remote.Hash, stream string) error {
	err := db.New(s.pool).CloseStream(ctx, db.CloseStreamParams{
		OwnerGrn: owner.String(), DeviceID: id[:], StreamID: stream})
	return pgxerr.Classify(err, "close device stream", nil, nil)
}

// Presences implements device.Store.
func (s *Store) Presences(ctx context.Context, owner grn.GRN) ([]device.Presence, error) {
	rows, err := db.New(s.pool).ListStreams(ctx, owner.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "list device streams", nil, nil)
	}
	held := make([]device.Presence, len(rows))
	for i, row := range rows {
		held[i] = device.Presence{Device: remote.Hash(row.DeviceID), Connected: row.Connected, Heard: row.HeardAt.Time}
	}
	return held, nil
}

// KeptNumbers implements device.Store.
func (s *Store) KeptNumbers(ctx context.Context, owner grn.GRN, id remote.Hash) ([]device.Kept, error) {
	rows, err := db.New(s.pool).ListKeptNumbers(ctx, db.ListKeptNumbersParams{
		OwnerGrn: owner.String(), RecipientID: id[:]})
	if err != nil {
		return nil, pgxerr.Classify(err, "list kept numbers", nil, nil)
	}
	kept := make([]device.Kept, len(rows))
	for i, row := range rows {
		kept[i] = device.Kept{From: remote.Hash(row.SenderID), Number: row.Number}
	}
	return kept, nil
}

// Names implements device.Store.
func (s *Store) Names(ctx context.Context, owner grn.GRN, id remote.Hash) ([]device.Named, error) {
	rows, err := db.New(s.pool).ListEnvelopeNames(ctx, db.ListEnvelopeNamesParams{
		OwnerGrn: owner.String(), RecipientID: id[:]})
	if err != nil {
		return nil, pgxerr.Classify(err, "list envelope names", nil, nil)
	}
	named := make([]device.Named, len(rows))
	for i, row := range rows {
		named[i] = device.Named{
			Place: device.Place{From: remote.Hash(row.SenderID), Class: remote.Class(row.Class), Number: row.Number},
			Head:  remote.Hash(row.HeadHash)}
		if len(row.Body) > 0 {
			named[i].Body = remote.Hash(row.Body)
		}
	}
	return named, nil
}

// Read implements device.Store.
func (s *Store) Read(
	ctx context.Context, owner grn.GRN, id remote.Hash, at device.Place,
) (remote.Envelope, bool, error) {
	row, err := db.New(s.pool).ReadEnvelope(ctx, db.ReadEnvelopeParams{OwnerGrn: owner.String(),
		RecipientID: id[:], SenderID: at.From[:], Class: string(at.Class), Number: at.Number})
	if errors.Is(err, pgx.ErrNoRows) {
		return remote.Envelope{}, false, nil
	}
	if err != nil {
		return remote.Envelope{}, false, pgxerr.Classify(err, "read envelope", nil, nil)
	}
	return remote.Envelope{Head: row.Head, Signature: row.Signature, Ciphertext: row.Ciphertext}, true, nil
}
