package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/platform/internal/pgxerr"
	"github.com/garamsh/garam/platform/internal/product"
	"github.com/garamsh/garam/platform/internal/product/postgres/db"
)

var _ product.Market = (*Store)(nil)

func offerOf(r db.CatalogueRow) (product.Offer, error) {
	p, err := productOf(productRow{
		ID: r.ID, OrgGrn: r.OrgGrn, Name: r.Name, ManagerGrn: r.ManagerGrn,
		PromotionTitle: r.PromotionTitle, PromotionSummary: r.PromotionSummary, PromotionIntro: r.PromotionIntro,
		ImageType: r.ImageType, HasImage: r.HasImage, Published: r.Published, CreatedAt: r.CreatedAt,
		Processes: r.Processes, OpenItems: r.OpenItems,
	})
	if err != nil {
		return product.Offer{}, err
	}
	return product.Offer{Product: withMarker(p, r.HasImage), OrganizationName: r.OrgName}, nil
}

// Catalogue lists the published products, newest first.
func (s *Store) Catalogue(ctx context.Context, query string, limit int) ([]product.Offer, error) {
	rows, err := s.q.Catalogue(ctx, db.CatalogueParams{Query: query, Max: int32(min(limit, product.MaxListed))})
	if err != nil {
		return nil, pgxerr.Classify(err, "list catalogue", nil, nil)
	}
	out := make([]product.Offer, 0, len(rows))
	for _, r := range rows {
		o, err := offerOf(r)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, nil
}

// Offered answers one published product.
func (s *Store) Offered(ctx context.Context, pid string) (product.Offer, error) {
	u, err := id(pid, product.ErrNotFound)
	if err != nil {
		return product.Offer{}, err
	}
	r, err := s.q.Offered(ctx, u)
	if err != nil {
		return product.Offer{}, notFound(err, product.ErrNotFound)
	}
	return offerOf(db.CatalogueRow(r))
}

// OfferedImage answers the cover of a published product.
func (s *Store) OfferedImage(ctx context.Context, pid string) (string, []byte, error) {
	u, err := id(pid, product.ErrNotFound)
	if err != nil {
		return "", nil, err
	}
	r, err := s.q.OfferedImage(ctx, u)
	if err != nil {
		return "", nil, notFound(err, product.ErrNotFound)
	}
	return r.ImageType, r.Image, nil
}

// OwnsBot answers whether bot is an active registered bot of user.
func (s *Store) OwnsBot(ctx context.Context, user, bot string) (bool, error) {
	ok, err := s.q.OwnsBot(ctx, db.OwnsBotParams{Bot: bot, Owner: user})
	if err != nil {
		return false, pgxerr.Classify(err, "resolve bot", nil, nil)
	}
	return ok, nil
}

func orderOf(o db.StoreOrder) (product.Order, error) {
	maker, err := grn.Parse(o.MakerOrgGrn)
	if err != nil {
		return product.Order{}, errorx.Wrap(err, "stored organization", errorx.KindInternal)
	}
	out := product.Order{
		ID: str(o.ID), Product: str(o.ProductID), ProductName: o.ProductName, Maker: maker,
		PlacedBy: o.PlacedByGrn, ForKind: product.ForKind(o.ForKind), For: o.ForGrn,
		Title: o.Title, Request: o.Request, State: product.OrderState(o.State), Result: o.Result,
		PlacedAt: o.PlacedAt.Time,
	}
	if o.DeliveredAt.Valid {
		out.DeliveredAt = o.DeliveredAt.Time
	}
	return out, nil
}

func orders(rows []db.StoreOrder) ([]product.Order, error) {
	out := make([]product.Order, 0, len(rows))
	for _, r := range rows {
		o, err := orderOf(r)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, nil
}

// Place records an order and the item that carries it at the product's
// first process.
func (s *Store) Place(ctx context.Context, pid, by string, d product.OrderDraft, forGRN string) (product.Order, error) {
	var out product.Order
	err := s.tx(ctx, func(q *db.Queries) error {
		pu, err := id(pid, product.ErrNotFound)
		if err != nil {
			return err
		}
		p, err := q.LockPublished(ctx, pu)
		if err != nil {
			return notFound(err, product.ErrNotFound)
		}
		list, err := s.processes(ctx, q, pu)
		if err != nil {
			return err
		}
		first, ok := product.First(list)
		if !ok {
			return product.ErrNoProcess
		}
		fu, _ := id(first.ID, product.ErrProcessNotFound)
		item, err := s.createItem(ctx, q, by, pu, fu, d.Title, d.Request)
		if err != nil {
			return err
		}
		iu, _ := id(item.ID, product.ErrItemNotFound)
		r, err := q.InsertOrder(ctx, db.InsertOrderParams{
			ProductID: pu, ItemID: iu, MakerOrgGrn: p.OrgGrn, ProductName: p.Name, PlacedByGrn: by,
			ForKind: string(d.For), ForGrn: forGRN, Title: d.Title, Request: d.Request,
		})
		if err != nil {
			return pgxerr.Classify(err, "insert order", nil, nil)
		}
		got, err := q.GetOrder(ctx, r.ID)
		if err != nil {
			return notFound(err, product.ErrOrderNotFound)
		}
		out, err = orderOf(got)
		return err
	})
	return out, err
}

// Placed lists the orders by one person, newest first.
func (s *Store) Placed(ctx context.Context, by string) ([]product.Order, error) {
	rows, err := s.q.PlacedOrders(ctx, db.PlacedOrdersParams{PlacedBy: by, Max: product.MaxListed})
	if err != nil {
		return nil, pgxerr.Classify(err, "list orders", nil, nil)
	}
	return orders(rows)
}

// Received lists the orders of the organization's products.
func (s *Store) Received(ctx context.Context, org grn.GRN, pid string) ([]product.Order, error) {
	var pu pgtype.UUID
	if pid != "" {
		u, err := id(pid, product.ErrNotFound)
		if err != nil {
			return nil, err
		}
		if _, err := s.q.GetProduct(ctx, db.GetProductParams{OrgGrn: org.String(), ID: u}); err != nil {
			return nil, notFound(err, product.ErrNotFound)
		}
		pu = u
	}
	rows, err := s.q.ReceivedOrders(ctx, db.ReceivedOrdersParams{OrgGrn: org.String(), ProductID: pu, Max: product.MaxListed})
	if err != nil {
		return nil, pgxerr.Classify(err, "list received orders", nil, nil)
	}
	return orders(rows)
}

// Order answers one order.
func (s *Store) Order(ctx context.Context, oid string) (product.Order, error) {
	u, err := id(oid, product.ErrOrderNotFound)
	if err != nil {
		return product.Order{}, err
	}
	r, err := s.q.GetOrder(ctx, u)
	if err != nil {
		return product.Order{}, notFound(err, product.ErrOrderNotFound)
	}
	return orderOf(r)
}

// Steps lists where the order's item has been.
func (s *Store) Steps(ctx context.Context, oid string) ([]product.Step, error) {
	u, err := id(oid, product.ErrOrderNotFound)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.OrderSteps(ctx, u)
	if err != nil {
		return nil, pgxerr.Classify(err, "list steps", nil, nil)
	}
	out := []product.Step{}
	for _, r := range rows {
		for _, name := range r.Names {
			out = append(out, product.Step{Process: name, At: r.MovedAt.Time})
		}
	}
	return out, nil
}

// Messages lists the order's conversation, oldest first.
func (s *Store) Messages(ctx context.Context, oid string) ([]product.Message, error) {
	u, err := id(oid, product.ErrOrderNotFound)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.OrderMessages(ctx, db.OrderMessagesParams{OrderID: u, Max: product.MaxListed})
	if err != nil {
		return nil, pgxerr.Classify(err, "list messages", nil, nil)
	}
	out := make([]product.Message, 0, len(rows))
	for _, r := range rows {
		out = append(out, product.Message{
			ID: str(r.ID), Author: r.AuthorGrn, Side: product.Side(r.Side),
			Kind: product.MessageKind(r.Kind), Body: r.Body, At: r.At.Time,
		})
	}
	return out, nil
}

// say writes one line of an order's conversation.
func say(ctx context.Context, q *db.Queries, ou pgtype.UUID, m product.Message) (product.Message, error) {
	r, err := q.InsertOrderMessage(ctx, db.InsertOrderMessageParams{
		OrderID: ou, AuthorGrn: m.Author, Side: string(m.Side), Kind: string(m.Kind), Body: m.Body,
	})
	if err != nil {
		return product.Message{}, pgxerr.Classify(err, "insert message", nil, nil)
	}
	m.ID, m.At = str(r.ID), r.At.Time
	return m, nil
}

// Say adds a line to a conversation that is not closed.
func (s *Store) Say(ctx context.Context, oid string, m product.Message) (product.Message, error) {
	var out product.Message
	err := s.tx(ctx, func(q *db.Queries) error {
		u, err := id(oid, product.ErrOrderNotFound)
		if err != nil {
			return err
		}
		o, err := q.LockOrder(ctx, u)
		if err != nil {
			return notFound(err, product.ErrOrderNotFound)
		}
		if product.OrderState(o.State) == product.OrderWithdrawn {
			return product.ErrOrderClosed
		}
		out, err = say(ctx, q, u, m)
		return err
	})
	return out, err
}

// AskChanges reopens a delivered order and its item, and records the ask.
func (s *Store) AskChanges(ctx context.Context, oid, by, body string) (product.Order, error) {
	var out product.Order
	err := s.tx(ctx, func(q *db.Queries) error {
		u, err := id(oid, product.ErrOrderNotFound)
		if err != nil {
			return err
		}
		o, err := q.LockOrder(ctx, u)
		if err != nil {
			return notFound(err, product.ErrOrderNotFound)
		}
		switch product.OrderState(o.State) {
		case product.OrderWithdrawn:
			return product.ErrOrderClosed
		case product.OrderOpen:
			return product.ErrOrderOpen
		}
		if !o.ItemID.Valid {
			return product.ErrOrderGone
		}
		it, err := q.LockItem(ctx, o.ItemID)
		if err != nil {
			return notFound(err, product.ErrOrderGone)
		}
		now := time.Now().UTC()
		if err := q.ReopenItem(ctx, o.ItemID); err != nil {
			return pgxerr.Classify(err, "reopen item", nil, nil)
		}
		if err := q.InsertMove(ctx, db.InsertMoveParams{
			ID: pgtype.UUID{Bytes: uuid.New(), Valid: true}, ItemID: o.ItemID, FromProcess: it.ProcessID,
			ToProcesses: []pgtype.UUID{it.ProcessID}, ActorGrn: by, MovedAt: stamp(now),
		}); err != nil {
			return pgxerr.Classify(err, "insert move", nil, nil)
		}
		if _, err := say(ctx, q, u, product.Message{Author: by, Side: product.Orderer, Kind: product.KindChange, Body: body}); err != nil {
			return err
		}
		if err := q.ReopenOrder(ctx, u); err != nil {
			return pgxerr.Classify(err, "reopen order", nil, nil)
		}
		got, err := q.GetOrder(ctx, u)
		if err != nil {
			return notFound(err, product.ErrOrderNotFound)
		}
		out, err = orderOf(got)
		return err
	})
	return out, err
}

// Withdraw closes an order the maker has not delivered.
func (s *Store) Withdraw(ctx context.Context, oid string) (product.Order, error) {
	var out product.Order
	err := s.tx(ctx, func(q *db.Queries) error {
		u, err := id(oid, product.ErrOrderNotFound)
		if err != nil {
			return err
		}
		o, err := q.LockOrder(ctx, u)
		if err != nil {
			return notFound(err, product.ErrOrderNotFound)
		}
		switch product.OrderState(o.State) {
		case product.OrderDelivered:
			return product.ErrOrderDone
		case product.OrderOpen:
			if err := q.WithdrawOrder(ctx, u); err != nil {
				return pgxerr.Classify(err, "withdraw order", nil, nil)
			}
			o.State = string(product.OrderWithdrawn)
		}
		out, err = orderOf(o)
		return err
	})
	return out, err
}
