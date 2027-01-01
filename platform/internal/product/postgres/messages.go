package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/product"
	"github.com/garamsh/garam-server/platform/internal/product/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/grn"
)

// messageAt is where the message id of an order is kept: under the space
// key of who placed the order, with whom it stays (ADR-0422), or of its
// maker once that person's account is gone.
func messageAt(id, order pgtype.UUID, orderer string, maker pgtype.Text, withMaker bool) sealedtext.Place {
	at := sealedtext.Place{
		Org: orderer, Person: true, Scope: seal.Words, ID: uuid.UUID(id.Bytes), Column: product.ColumnMessage, Row: str(order),
	}
	if withMaker {
		at.Org, at.Person = maker.String, false
	}
	return at
}

// talking runs f in one transaction with the space keys, and again where
// a key had to be fetched, so f sets what it leaves outside it anew.
func (s *Store) talking(ctx context.Context, f func(q *db.Queries, keys seal.Keys) error) error {
	return s.keys.WithSpaceKeys(ctx, "read or write an order's messages", func(tx pgx.Tx, keys seal.Keys) error {
		return f(s.q.WithTx(tx), keys)
	})
}

// Messages lists the order's conversation, oldest first. A message that
// does not open is empty.
func (s *Store) Messages(ctx context.Context, oid string) ([]product.Message, error) {
	u, err := id(oid, product.ErrOrderNotFound)
	if err != nil {
		return nil, err
	}
	var out []product.Message
	err = s.talking(ctx, func(q *db.Queries, keys seal.Keys) error {
		rows, err := q.OrderMessages(ctx, db.OrderMessagesParams{OrderID: u, Max: product.MaxListed})
		if err != nil {
			return pgxerr.Classify(err, "list messages", nil, nil)
		}
		kept := make([]sealedtext.Kept, len(rows))
		for i, r := range rows {
			kept[i] = sealedtext.Kept{
				Place: messageAt(r.ID, u, r.PlacedByGrn, r.MakerOrgGrn, r.WithMaker),
				Text:  sealedtext.Text{Plain: r.Body, Sealed: r.BodySealed, Version: r.KeyVersion},
			}
		}
		said, err := sealedtext.Open(ctx, keys, kept...)
		if err != nil {
			return err
		}
		out = make([]product.Message, len(rows))
		for i, r := range rows {
			out[i] = product.Message{
				ID: str(r.ID), Author: r.AuthorGrn, Side: product.Side(r.Side),
				Kind: product.MessageKind(r.Kind), Body: said[i].Text, At: r.At.Time,
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// say writes one line of the conversation of o, which the transaction
// holds, as the erasing of an account does.
func say(ctx context.Context, q *db.Queries, keys seal.Keys, o db.StoreOrder, m product.Message) (product.Message, error) {
	gone, err := q.OrdererGone(ctx, o.PlacedByGrn)
	if err != nil {
		return product.Message{}, pgxerr.Classify(err, "read who placed the order", nil, nil)
	}
	own := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	body, err := sealedtext.Word(ctx, keys, messageAt(own, o.ID, o.PlacedByGrn, o.MakerOrgGrn, gone), m.Body)
	if err != nil {
		return product.Message{}, err
	}
	at, err := q.InsertOrderMessage(ctx, db.InsertOrderMessageParams{
		ID: own, OrderID: o.ID, AuthorGrn: m.Author, Side: string(m.Side), Kind: string(m.Kind),
		Body: body.Plain, BodySealed: body.Sealed, KeyVersion: body.Version, WithMaker: gone,
	})
	if err != nil {
		return product.Message{}, pgxerr.Classify(err, "insert message", nil, nil)
	}
	m.ID, m.At = str(own), at.Time
	return m, nil
}

// leaveBatch is how many messages LeaveMessages reads at once.
const leaveBatch = 100

// LeaveMessages leaves the messages of the orders who placed to the
// orders' makers, in the transaction that erases who's account: the
// space key they are under goes with it. Those of a maker that is
// deleted, and one that does not open, nobody could read, and they go.
func LeaveMessages(ctx context.Context, tx pgx.Tx, keys seal.Keys, who grn.GRN) error {
	const op = "leave an order's messages to its maker"
	q := db.New(tx)
	if err := q.LockOrdersOf(ctx, who.String()); err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	if err := q.DeleteMessagesOfNobody(ctx, who.String()); err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	for {
		rows, err := q.MessagesToLeave(ctx, db.MessagesToLeaveParams{PlacedByGrn: who.String(), Max: leaveBatch})
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		kept := make([]sealedtext.Kept, len(rows))
		for i, r := range rows {
			kept[i] = sealedtext.Kept{
				Place: messageAt(r.ID, r.OrderID, who.String(), r.MakerOrgGrn, false),
				Text:  sealedtext.Text{Plain: r.Body, Sealed: r.BodySealed, Version: r.KeyVersion},
			}
		}
		said, err := sealedtext.Open(ctx, keys, kept...)
		if err != nil {
			return err
		}
		for i, r := range rows {
			if said[i].Unreadable {
				if err := q.DeleteOrderMessage(ctx, r.ID); err != nil {
					return pgxerr.Classify(err, op, nil, nil)
				}
				continue
			}
			// One that was sealed is not written back in plaintext.
			write := sealedtext.Word
			if r.KeyVersion > 0 {
				write = sealedtext.Seal
			}
			body, err := write(ctx, keys, messageAt(r.ID, r.OrderID, who.String(), r.MakerOrgGrn, true), said[i].Text)
			if err != nil {
				return err
			}
			if err := q.LeaveMessage(ctx, db.LeaveMessageParams{ID: r.ID, Body: body.Plain, BodySealed: body.Sealed, KeyVersion: body.Version}); err != nil {
				return pgxerr.Classify(err, op, nil, nil)
			}
		}
		if len(rows) < leaveBatch {
			return nil
		}
	}
}
