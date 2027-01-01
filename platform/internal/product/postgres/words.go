package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/product"
	"github.com/garamsh/garam-server/platform/internal/product/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// talking runs f in one transaction with the space keys, and again where
// a key had to be fetched, so f sets what it leaves outside it anew.
func (s *Store) talking(ctx context.Context, f func(q *db.Queries, keys seal.Keys) error) error {
	return s.keys.WithSpaceKeys(ctx, "read or write what an order says", func(tx pgx.Tx, keys seal.Keys) error {
		return f(s.q.WithTx(tx), keys)
	})
}

// orderKey is whose space key the words of an order are under, which the
// database's order_key_owner says too.
type orderKey struct {
	owner  string
	person bool
}

func makersKey(maker pgtype.Text) orderKey { return orderKey{owner: maker.String} }

// keyOf is the key of o's words: who placed it has them, as it stays with
// them (ADR-0422), or its maker once they are gone (ADR-0480). A bot has
// no key of its own, and its organization's is used.
func keyOf(o db.StoreOrder) (orderKey, error) {
	if o.WithMaker {
		return makersKey(o.MakerOrgGrn), nil
	}
	by, err := grn.Parse(o.PlacedByGrn)
	if err != nil {
		return orderKey{}, errorx.Wrap(err, "stored orderer", errorx.KindInternal)
	}
	if by.ServiceType == "user" {
		return orderKey{owner: o.PlacedByGrn, person: true}, nil
	}
	return orderKey{owner: grn.Org(by.Organization).String()}, nil
}

// ordering answers the key that an order of by's is written under, whose
// owner the transaction holds from here on: their deleting waits for the
// order and finds it, or is over and the order is refused.
func ordering(ctx context.Context, q *db.Queries, by string) (orderKey, error) {
	k, err := keyOf(db.StoreOrder{PlacedByGrn: by})
	if err != nil {
		return orderKey{}, err
	}
	hold := q.HoldOrderingOrg
	if k.person {
		hold = q.HoldOrderer
	}
	n, err := hold(ctx, k.owner)
	if err != nil {
		return orderKey{}, pgxerr.Classify(err, "hold who orders", nil, nil)
	}
	if n == 0 {
		return orderKey{}, product.ErrOrdererGone
	}
	return k, nil
}

func (k orderKey) at(column string, id pgtype.UUID, row string) sealedtext.Place {
	return sealedtext.Place{Org: k.owner, Person: k.person, Scope: seal.Words, ID: uuid.UUID(id.Bytes), Column: column, Row: row}
}

func (k orderKey) request(order pgtype.UUID) sealedtext.Place {
	return k.at(product.ColumnRequest, order, "")
}

func (k orderKey) result(order pgtype.UUID) sealedtext.Place {
	return k.at(product.ColumnResult, order, "")
}

func (k orderKey) message(id, order pgtype.UUID) sealedtext.Place {
	return k.at(product.ColumnMessage, id, str(order))
}

// asked are the two texts of o as they are kept.
func (k orderKey) asked(o db.StoreOrder) []sealedtext.Kept {
	return []sealedtext.Kept{
		{Place: k.request(o.ID), Text: sealedtext.Text{Plain: o.Request, Sealed: o.RequestSealed, Version: o.KeyVersion}},
		{Place: k.result(o.ID), Text: sealedtext.Text{Plain: o.Result, Sealed: o.ResultSealed, Version: o.KeyVersion}},
	}
}

// sealer writes a text as a row keeps it.
type sealer func(ctx context.Context, keys seal.Keys, at sealedtext.Place, s string) (sealedtext.Text, error)

// keep answers the two texts of an order as a row keeps them, both in the
// form that write gives.
func (k orderKey) keep(ctx context.Context, keys seal.Keys, write sealer, order pgtype.UUID, request, result string) (asked, answered sealedtext.Text, err error) {
	if asked, err = write(ctx, keys, k.request(order), request); err != nil {
		return asked, answered, err
	}
	answered, err = write(ctx, keys, k.result(order), result)
	return asked, answered, err
}

// said answers the orders with what each asks and its result. One that
// does not open is empty, as a message is, and the key of one who placed
// an order keeps back none of another's.
func said(ctx context.Context, keys seal.Keys, rows ...db.StoreOrder) ([]product.Order, error) {
	kept := make([]sealedtext.Kept, 0, 2*len(rows))
	for _, r := range rows {
		k, err := keyOf(r)
		if err != nil {
			return nil, err
		}
		kept = append(kept, k.asked(r)...)
	}
	opened, err := sealedtext.OpenApart(ctx, keys, kept...)
	if err != nil {
		return nil, err
	}
	out := make([]product.Order, len(rows))
	for i, r := range rows {
		if out[i], err = orderOf(r); err != nil {
			return nil, err
		}
		out[i].Request, out[i].Result = opened[2*i].Text, opened[2*i+1].Text
	}
	return out, nil
}

// orderSaid is said of one order.
func orderSaid(ctx context.Context, keys seal.Keys, o db.StoreOrder) (product.Order, error) {
	list, err := said(ctx, keys, o)
	if err != nil {
		return product.Order{}, err
	}
	return list[0], nil
}

// writing answers the key that o's words are written under, which the
// transaction holds. An order from before whose orderer is gone is its
// maker's from now on.
func writing(ctx context.Context, q *db.Queries, o *db.StoreOrder) (orderKey, error) {
	n, err := q.LeaveToMakerWhereGone(ctx, o.ID)
	if err != nil {
		return orderKey{}, pgxerr.Classify(err, "read who placed the order", nil, nil)
	}
	o.WithMaker = o.WithMaker || n > 0
	return keyOf(*o)
}

// Messages lists the order's conversation, oldest first. A message that
// does not open is empty, and so is each whose key does not.
func (s *Store) Messages(ctx context.Context, oid string) ([]product.Message, error) {
	u, err := id(oid, product.ErrOrderNotFound)
	if err != nil {
		return nil, err
	}
	out := []product.Message{}
	err = s.talking(ctx, func(q *db.Queries, keys seal.Keys) error {
		out = out[:0]
		rows, err := q.OrderMessages(ctx, db.OrderMessagesParams{OrderID: u, Max: product.MaxListed})
		if err != nil {
			return pgxerr.Classify(err, "list messages", nil, nil)
		}
		kept := make([]sealedtext.Kept, len(rows))
		for i, r := range rows {
			k, err := keyOf(db.StoreOrder{PlacedByGrn: r.PlacedByGrn, MakerOrgGrn: r.MakerOrgGrn, WithMaker: r.WithMaker})
			if err != nil {
				return err
			}
			kept[i] = sealedtext.Kept{Place: k.message(r.ID, u), Text: sealedtext.Text{Plain: r.Body, Sealed: r.BodySealed, Version: r.KeyVersion}}
		}
		opened, err := sealedtext.OpenApart(ctx, keys, kept...)
		if err != nil {
			return err
		}
		for i, r := range rows {
			out = append(out, product.Message{
				ID: str(r.ID), Author: r.AuthorGrn, Side: product.Side(r.Side),
				Kind: product.MessageKind(r.Kind), Body: opened[i].Text, At: r.At.Time,
			})
		}
		return nil
	})
	return out, err
}

// say writes one line of the conversation of o, which the transaction
// holds, as the erasing of an account does.
func say(ctx context.Context, q *db.Queries, keys seal.Keys, o db.StoreOrder, m product.Message) (product.Message, error) {
	k, err := writing(ctx, q, &o)
	if err != nil {
		return product.Message{}, err
	}
	own := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	body, err := sealedtext.Word(ctx, keys, k.message(own, o.ID), m.Body)
	if err != nil {
		return product.Message{}, err
	}
	at, err := q.InsertOrderMessage(ctx, db.InsertOrderMessageParams{
		ID: own, OrderID: o.ID, AuthorGrn: m.Author, Side: string(m.Side), Kind: string(m.Kind),
		Body: body.Plain, BodySealed: body.Sealed, KeyVersion: body.Version,
	})
	if err != nil {
		return product.Message{}, pgxerr.Classify(err, "insert message", nil, nil)
	}
	m.ID, m.At = str(own), at.Time
	return m, nil
}

// deliver keeps result as what the open order of item answers, where an
// order carries it. What was asked and does not open holds no delivery
// up: it is left as it is where the result is sealed beside it under the
// same key, and is empty where it is not.
func deliver(ctx context.Context, q *db.Queries, keys seal.Keys, item pgtype.UUID, result string) error {
	o, err := q.LockOpenOrderOfItem(ctx, item)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return pgxerr.Classify(err, "read the order of an item", nil, nil)
	}
	was, err := keyOf(o)
	if err != nil {
		return err
	}
	texts, err := sealedtext.OpenApart(ctx, keys, was.asked(o)...)
	if err != nil {
		return err
	}
	k, err := writing(ctx, q, &o)
	if err != nil {
		return err
	}
	asked, answered, err := k.keep(ctx, keys, sealedtext.Word, o.ID, texts[0].Text, result)
	if err != nil {
		return err
	}
	if texts[0].Unreadable && k == was && asked.Version == o.KeyVersion {
		asked.Sealed = o.RequestSealed
	}
	return pgxerr.Classify(q.DeliverOrder(ctx, db.DeliverOrderParams{
		ID: o.ID, Request: asked.Plain, RequestSealed: asked.Sealed, Result: answered.Plain, ResultSealed: answered.Sealed, KeyVersion: asked.Version,
	}), "deliver order", nil, nil)
}

// leaveBatch is how many messages LeaveOrders reads at once.
const leaveBatch = 100

// LeaveOrders leaves the orders that who placed, a person or an
// organization whose bots did, to their makers, in the transaction that
// deletes who: the space key they are under goes with it. One whose maker
// is deleted already nobody could read, and it goes too. The keys of every
// maker are asked for before anything is written.
func LeaveOrders(ctx context.Context, tx pgx.Tx, keys seal.Keys, who grn.GRN) error {
	const op = "leave orders to their makers"
	q := db.New(tx)
	held, err := q.HoldOrdersOf(ctx, who.String())
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	var nobodys, left []pgtype.UUID
	var makers []sealedtext.Place
	for _, h := range held {
		switch h.MakerOrgGrn.String {
		case "":
			nobodys = append(nobodys, h.ID)
		case who.String():
			// It goes with its maker, which is the one being deleted.
		default:
			left = append(left, h.ID)
			if h.Sealed || keys.SealsWords() {
				makers = append(makers, makersKey(h.MakerOrgGrn).request(h.ID))
			}
		}
	}
	if err := sealedtext.Ready(ctx, keys, makers...); err != nil {
		return err
	}
	for _, order := range left {
		if err := leave(ctx, q, keys, order); err != nil {
			return err
		}
	}
	if len(nobodys) == 0 {
		return nil
	}
	return pgxerr.Classify(q.DeleteOrders(ctx, nobodys), op, nil, nil)
}

// leave seals the words of one held order again under its maker's key.
// What is in plaintext stays so, unless words are written sealed by now.
// What does not open, or is under a key that does not, nobody could read,
// so none of it is left and it holds no deletion up.
func leave(ctx context.Context, q *db.Queries, keys seal.Keys, order pgtype.UUID) error {
	const op = "leave an order to its maker"
	o, err := q.GetOrder(ctx, order)
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	was, err := keyOf(o)
	if err != nil {
		return err
	}
	now := makersKey(o.MakerOrgGrn)
	opened, err := sealedtext.OpenApart(ctx, keys, was.asked(o)...)
	if err != nil {
		return err
	}
	asked, answered, err := now.keep(ctx, keys, asKept(o.KeyVersion), o.ID, opened[0].Text, opened[1].Text)
	if err != nil {
		return err
	}
	if err := q.LeaveOrder(ctx, db.LeaveOrderParams{
		ID: o.ID, Request: asked.Plain, RequestSealed: asked.Sealed, Result: answered.Plain, ResultSealed: answered.Sealed, KeyVersion: asked.Version,
	}); err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	for after := (pgtype.UUID{Valid: true}); ; {
		rows, err := q.MessagesToLeave(ctx, db.MessagesToLeaveParams{OrderID: o.ID, After: after, Max: leaveBatch})
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		kept := make([]sealedtext.Kept, len(rows))
		for i, r := range rows {
			kept[i] = sealedtext.Kept{Place: was.message(r.ID, o.ID), Text: sealedtext.Text{Plain: r.Body, Sealed: r.BodySealed, Version: r.KeyVersion}}
		}
		opened, err := sealedtext.OpenApart(ctx, keys, kept...)
		if err != nil {
			return err
		}
		for i, r := range rows {
			after = r.ID
			if opened[i].Unreadable {
				if err := q.DeleteOrderMessage(ctx, r.ID); err != nil {
					return pgxerr.Classify(err, op, nil, nil)
				}
				continue
			}
			body, err := asKept(r.KeyVersion)(ctx, keys, now.message(r.ID, o.ID), opened[i].Text)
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

// asKept is how what was kept under version is written again: one that
// was sealed is not written back in plaintext.
func asKept(version int32) sealer {
	if version > 0 {
		return sealedtext.Seal
	}
	return sealedtext.Word
}

// contentAt is where the text of an item of org's board is kept.
func contentAt(org string, item pgtype.UUID) sealedtext.Place {
	return sealedtext.Place{Org: org, Scope: seal.Words, ID: uuid.UUID(item.Bytes), Column: product.ColumnContent}
}

func keptContent(org grn.GRN, r db.GetItemRow) sealedtext.Kept {
	return sealedtext.Kept{Place: contentAt(org.String(), r.ID), Text: sealedtext.Text{Plain: r.Content, Sealed: r.ContentSealed, Version: r.KeyVersion}}
}

// itemRead answers an item that is to be written again, whose text has to
// open for that.
func itemRead(ctx context.Context, keys seal.Keys, org grn.GRN, r db.GetItemRow) (product.Item, error) {
	text, err := sealedtext.Read(ctx, keys, keptContent(org, r))
	if err != nil {
		return product.Item{}, err
	}
	return itemOf(r, text[0]), nil
}
