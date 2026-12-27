package postgres

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam-server/platform/internal/device/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// PutEnvelope keeps an envelope where judge takes it and both its
// devices are listed and did not leave. It holds the list, so that
// neither is removed and the limits are counted once. A latest one with
// a lower number than the one held is passed over. Of one that ended
// already, the head of a kept one alone is kept.
func (s *Store) PutEnvelope(
	ctx context.Context, owner grn.GRN, session string, sealed device.Sealed, judge func(device.Box) error,
) error {
	const op = "keep an envelope"
	return s.transact(ctx, op, func(q *db.Queries) error {
		if _, err := lockList(ctx, q, owner); err != nil {
			return err
		}
		if err := heldAs(ctx, q, owner, session, sealed.From); err != nil {
			return err
		}
		who := owner.String()
		var box device.Box
		var err error
		if box.Sender, err = present(ctx, q, owner, sealed.From); err != nil {
			return err
		}
		if box.Recipient, err = present(ctx, q, owner, sealed.To); err != nil {
			return err
		}
		if err := q.DeleteEndedOf(ctx, who); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if err := q.DropEndedBodiesOf(ctx, who); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		held, err := q.CountWaiting(ctx, db.CountWaitingParams{OwnerGrn: who, Class: string(sealed.Class),
			RecipientID: sealed.To[:], SenderID: sealed.From[:], Number: sealed.Number, Host: box.Recipient.Role.Hosts()})
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		box.Count, box.Bytes = held.InBox, held.AccountBytes
		if sealed.Class == remote.ClassKept {
			ended, err := q.EndedHeadBytes(ctx, db.EndedHeadBytesParams{OwnerGrn: who, SenderID: sealed.From[:]})
			if err != nil {
				return pgxerr.Classify(err, op, nil, nil)
			}
			box.EndedHeads, box.SenderEndedHeads = ended.AccountBytes, ended.SenderBytes
		}
		if err := judge(box); err != nil {
			return err
		}
		if sealed.Class == remote.ClassLatest {
			pair := db.LatestNumberParams{OwnerGrn: who, RecipientID: sealed.To[:], SenderID: sealed.From[:]}
			held, err := q.LatestNumber(ctx, pair)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return pgxerr.Classify(err, op, nil, nil)
			}
			if held > sealed.Number {
				return nil
			}
			if err := q.DeleteLatest(ctx, db.DeleteLatestParams(pair)); err != nil {
				return pgxerr.Classify(err, op, nil, nil)
			}
		}
		ciphertext := []byte(sealed.Ciphertext)
		if sealed.Ended {
			if sealed.Class != remote.ClassKept {
				return nil
			}
			ciphertext = nil
		}
		var ends pgtype.Timestamptz
		if sealed.Ends != nil {
			ends = pgtype.Timestamptz{Time: *sealed.Ends, Valid: true}
		}
		err = q.PutEnvelope(ctx, db.PutEnvelopeParams{OwnerGrn: who, RecipientID: sealed.To[:], SenderID: sealed.From[:],
			Class: string(sealed.Class), Number: sealed.Number, EndsAt: ends,
			Head: sealed.Head, Signature: sealed.Signature, Ciphertext: ciphertext, Wake: sealed.Wake && box.Wakes()})
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		return nil
	})
}

// Waiting answers up to most of what waits for owner's device id, from
// after a place on.
func (s *Store) Waiting(
	ctx context.Context, owner grn.GRN, id remote.Hash, after device.Place, most int32,
) ([]device.Waiting, error) {
	rows, err := db.New(s.pool).ListEnvelopes(ctx, db.ListEnvelopesParams{OwnerGrn: owner.String(),
		RecipientID: id[:], AfterSender: after.From[:], AfterClass: string(after.Class), AfterNumber: after.Number,
		Most: most})
	if err != nil {
		return nil, pgxerr.Classify(err, "list envelopes", nil, nil)
	}
	waiting := make([]device.Waiting, len(rows))
	for i, row := range rows {
		waiting[i] = device.Waiting{
			Place:    device.Place{From: remote.Hash(row.SenderID), Class: remote.Class(row.Class), Number: row.Number},
			Envelope: remote.Envelope{Head: row.Head, Signature: row.Signature, Ciphertext: row.Ciphertext}}
	}
	return waiting, nil
}

// Take deletes each envelope named that is waiting for owner's device
// id and whose held head match takes for the named one.
func (s *Store) Take(
	ctx context.Context, owner grn.GRN, id remote.Hash, taken []device.Taken,
	match func(head remote.Bytes, named device.Taken) bool,
) error {
	const op = "delete taken envelopes"
	return s.transact(ctx, op, func(q *db.Queries) error {
		if _, err := lockList(ctx, q, owner); err != nil {
			return err
		}
		// In the order of the key, which is the order ending a session
		// locks them in.
		ordered := slices.Clone(taken)
		slices.SortFunc(ordered, func(a, b device.Taken) int {
			return cmp.Or(bytes.Compare(a.From[:], b.From[:]), cmp.Compare(a.Class, b.Class), cmp.Compare(a.Number, b.Number))
		})
		for _, named := range ordered {
			key := db.GetEnvelopeHeadParams{OwnerGrn: owner.String(), RecipientID: id[:], SenderID: named.From[:],
				Class: string(named.Class), Number: named.Number}
			head, err := q.GetEnvelopeHead(ctx, key)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return pgxerr.Classify(err, op, nil, nil)
			}
			if !match(head, named) {
				continue
			}
			if err := q.DeleteEnvelope(ctx, db.DeleteEnvelopeParams(key)); err != nil {
				return pgxerr.Classify(err, op, nil, nil)
			}
		}
		return nil
	})
}

// Sweep deletes what has ended.
func (s *Store) Sweep(ctx context.Context) error {
	const op = "sweep what ended of the devices"
	return s.transact(ctx, op, func(q *db.Queries) error {
		for _, sweep := range []func(context.Context) error{q.SweepEnvelopes, q.DropEndedBodies, q.SweepApprovals} {
			if err := sweep(ctx); err != nil {
				return pgxerr.Classify(err, op, nil, nil)
			}
		}
		return nil
	})
}

func present(ctx context.Context, q *db.Queries, owner grn.GRN, id remote.Hash) (device.Device, error) {
	row, err := q.GetPresentDevice(ctx, db.GetPresentDeviceParams{OwnerGrn: owner.String(), DeviceID: id[:]})
	if err != nil {
		return device.Device{}, pgxerr.Classify(err, "read a device", device.ErrUnknownDevice, nil)
	}
	return device.Device{ID: remote.Hash(row.DeviceID), Kind: remote.Kind(row.Kind), Role: remote.Role(row.Role),
		IdentityKey: row.IdentityKey, ApprovalKey: row.ApprovalKey}, nil
}
