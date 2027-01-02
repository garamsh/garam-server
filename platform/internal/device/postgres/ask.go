package postgres

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam-server/platform/internal/device/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// OpenAskStream implements device.Store.
func (s *Store) OpenAskStream(ctx context.Context, owner grn.GRN, session string) (string, error) {
	var id pgtype.UUID
	if err := id.Scan(session); err != nil {
		return "", errorx.Wrap(err, "read a session's ID")
	}
	stream, err := db.New(s.pool).OpenAskStream(ctx, db.OpenAskStreamParams{OwnerGrn: owner.String(), SessionID: id})
	if err != nil {
		return "", pgxerr.Classify(err, "open a request stream", nil, nil)
	}
	return stream, nil
}

// BeatAskStream implements device.Store.
func (s *Store) BeatAskStream(ctx context.Context, owner grn.GRN, session, stream string) (bool, error) {
	rows, err := db.New(s.pool).BeatAskStream(ctx, db.BeatAskStreamParams{
		OwnerGrn: owner.String(), Target: session, StreamID: stream})
	if err != nil {
		return false, pgxerr.Classify(err, "beat a request stream", nil, nil)
	}
	return rows == 1, nil
}

// CloseAskStream implements device.Store.
func (s *Store) CloseAskStream(ctx context.Context, owner grn.GRN, session, stream string) error {
	err := db.New(s.pool).CloseAskStream(ctx, db.CloseAskStreamParams{
		OwnerGrn: owner.String(), Target: session, StreamID: stream})
	return pgxerr.Classify(err, "close a request stream", nil, nil)
}

// AskStreams implements device.Store.
func (s *Store) AskStreams(ctx context.Context, owner grn.GRN) ([]device.Askable, error) {
	rows, err := db.New(s.pool).ListAskStreams(ctx, owner.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "list request streams", nil, nil)
	}
	open := make([]device.Askable, len(rows))
	for i, row := range rows {
		open[i] = device.Askable{Session: row.Target}
		if row.DeviceID != nil {
			id := remote.Hash(row.DeviceID)
			open[i].Device = &id
		}
	}
	return open, nil
}

// CountAsk implements device.Store.
func (s *Store) CountAsk(ctx context.Context, owner grn.GRN, target string, most int32) (bool, error) {
	rows, err := db.New(s.pool).CountAsk(ctx, db.CountAskParams{OwnerGrn: owner.String(), Target: target, Most: most})
	if err != nil {
		return false, pgxerr.Classify(err, "count a request", nil, nil)
	}
	return rows == 1, nil
}

// NotifyAsk implements device.Store.
func (s *Store) NotifyAsk(ctx context.Context, note device.AskNote) error {
	payload, err := json.Marshal(note)
	if err != nil {
		return errorx.Wrap(err, "write a request")
	}
	err = db.New(s.pool).NotifyAsk(ctx, db.NotifyAskParams{Channel: AskChannel, Payload: string(payload)})
	return pgxerr.Classify(err, "hand on a request", nil, nil)
}
