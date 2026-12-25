package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/product"
	"github.com/garamsh/garam-server/platform/internal/product/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ product.Market = (*Store)(nil)

func offerOf(r db.CatalogueRow) (product.Offer, error) {
	p, err := productOf(productRow{
		ID: r.ID, OrgGrn: r.OrgGrn, Name: r.Name, ManagerGrn: r.ManagerGrn,
		PromotionTitle: r.PromotionTitle, PromotionSummary: r.PromotionSummary, PromotionIntro: r.PromotionIntro,
		ImageType: r.ImageType, Kind: r.Kind, DurationHours: r.DurationHours, HasImage: r.HasImage, Published: r.Published, CreatedAt: r.CreatedAt,
		Processes: r.Processes, OpenItems: r.OpenItems,
	})
	if err != nil {
		return product.Offer{}, err
	}
	return product.Offer{Product: withMarker(p, r.HasImage), OrganizationName: r.OrgName}, nil
}

// withTurns settles whose move each open order waits for: the
// orderer's when the maker spoke last, the maker's otherwise.
func (s *Store) withTurns(ctx context.Context, list []product.Order) error {
	ids := make([]pgtype.UUID, 0, len(list))
	for _, o := range list {
		if o.Turn == product.TurnMaker {
			u, _ := id(o.ID, product.ErrOrderNotFound)
			ids = append(ids, u)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.q.LastSides(ctx, ids)
	if err != nil {
		return pgxerr.Classify(err, "read turns", nil, nil)
	}
	last := make(map[string]string, len(rows))
	for _, r := range rows {
		last[str(r.OrderID)] = r.Side
	}
	for i := range list {
		if list[i].Turn == product.TurnMaker && last[list[i].ID] == string(product.Maker) {
			list[i].Turn = product.TurnOrderer
		}
	}
	return nil
}

// Catalogue lists the published products, newest first.
func (s *Store) Catalogue(ctx context.Context, query, kind string, limit int) ([]product.Offer, error) {
	rows, err := s.q.Catalogue(ctx, db.CatalogueParams{Query: query, Kind: kind, Max: int32(min(limit, product.MaxListed))})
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
	o, err := offerOf(db.CatalogueRow(r))
	if err != nil {
		return product.Offer{}, err
	}
	list, err := s.processes(ctx, s.q, u)
	if err != nil {
		return product.Offer{}, err
	}
	o.Chain = make([]product.Link, 0, len(list))
	for _, x := range list {
		o.Chain = append(o.Chain, product.Link{ID: x.ID, Name: x.Name, Next: x.Next})
	}
	c, err := s.q.MakerCounts(ctx, r.OrgGrn)
	if err != nil {
		return product.Offer{}, pgxerr.Classify(err, "count maker", nil, nil)
	}
	o.Maker = product.MakerCounts{Products: int(c.Products), People: int(c.People), Bots: int(c.Bots)}
	return o, nil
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
	maker := grn.Org(o.DeletedMaker.String)
	if o.MakerOrgGrn.Valid {
		var err error
		if maker, err = grn.Parse(o.MakerOrgGrn.String); err != nil {
			return product.Order{}, errorx.Wrap(err, "stored organization", errorx.KindInternal)
		}
	}
	out := product.Order{
		ID: str(o.ID), Product: str(o.ProductID), ProductName: o.ProductName, Maker: maker, MakerDeleted: !o.MakerOrgGrn.Valid,
		PlacedBy: o.PlacedByGrn, ForKind: product.ForKind(o.ForKind), For: o.ForGrn,
		Title: o.Title, Request: o.Request, State: product.OrderState(o.State), Result: o.Result,
		PlacedAt: o.PlacedAt.Time, Turn: product.TurnNone,
	}
	if out.State == product.OrderOpen && !out.MakerDeleted {
		out.Turn = product.TurnMaker
	}
	if o.DeliveredAt.Valid {
		out.DeliveredAt = o.DeliveredAt.Time
	}
	return out, nil
}

func (s *Store) orders(ctx context.Context, rows []db.StoreOrder) ([]product.Order, error) {
	out := make([]product.Order, 0, len(rows))
	for _, r := range rows {
		o, err := orderOf(r)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, s.withTurns(ctx, out)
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
		if err := s.withinLimits(ctx, q, by, p.OrgGrn); err != nil {
			return err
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
			ProductID: pu, ItemID: iu, MakerOrgGrn: pgtype.Text{String: p.OrgGrn, Valid: true}, ProductName: p.Name, PlacedByGrn: by,
			ForKind: string(d.For), ForGrn: forGRN, Title: d.Title, Request: d.Request,
		})
		if err != nil {
			return pgxerr.Classify(err, "insert order", nil, nil)
		}
		for _, f := range d.Files {
			fu, err := id(f, product.ErrFileNotFound)
			if err != nil {
				return err
			}
			n, err := q.AttachStagedFile(ctx, db.AttachStagedFileParams{OrderID: r.ID, ID: fu, Owner: by})
			if err != nil {
				return pgxerr.Classify(err, "attach file", nil, nil)
			}
			if n != 1 {
				return product.ErrFileNotFound
			}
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

// withinLimits refuses an order the maker's limits do not take: the
// orders it takes from one person in a day, and the orders it takes in a
// month. It holds each count's lock until the order is in, so two
// placements cannot both pass. A maker that set no limit takes the order
// without counting.
func (s *Store) withinLimits(ctx context.Context, q *db.Queries, by, maker string) error {
	now := time.Now().UTC()
	l, err := s.limits(ctx, q, maker)
	if err != nil {
		return err
	}
	// A maker that set no limit counts nothing and holds no lock.
	if l.PerMonth == nil && l.PerPersonPerDay == nil && l.BotHoursPerMonth == nil {
		return nil
	}
	if err := q.LockOrderPlacing(ctx, maker+"/"+by); err != nil {
		return pgxerr.Classify(err, "lock placing", nil, nil)
	}
	placed, err := q.CountPlacedSince(ctx, db.CountPlacedSinceParams{PlacedBy: by, MakerOrg: maker, Since: pgtype.Timestamptz{Time: now.Add(-24 * time.Hour), Valid: true}})
	if err != nil {
		return pgxerr.Classify(err, "count placed orders", nil, nil)
	}
	// The person's limit is checked before the maker's lock is taken, so a
	// person at their limit holds nothing of the maker's.
	if err := product.Admit(product.Limits{PerPersonPerDay: l.PerPersonPerDay}, int(placed), 0, 0); err != nil {
		return err
	}
	if err := q.LockOrderPlacing(ctx, maker); err != nil {
		return pgxerr.Classify(err, "lock placing", nil, nil)
	}
	since, until := product.Period(now)
	received, err := q.CountReceivedSince(ctx, db.CountReceivedSinceParams{OrgGrn: maker, Since: pgtype.Timestamptz{Time: since, Valid: true}})
	if err != nil {
		return pgxerr.Classify(err, "count received orders", nil, nil)
	}
	var botMinutes int
	if l.BotHoursPerMonth != nil {
		botMinutes, err = s.botMinutes(ctx, q, maker, since, until)
		if err != nil {
			return err
		}
	}
	return product.Admit(l, int(placed), int(received), botMinutes)
}

// limits reads the limits the organization set.
func (s *Store) limits(ctx context.Context, q *db.Queries, org string) (product.Limits, error) {
	row, err := q.OrderLimits(ctx, org)
	if err != nil {
		return product.Limits{}, notFound(err, product.ErrNotFound)
	}
	return product.Limits{PerMonth: intPtr(row.OrdersPerMonth), PerPersonPerDay: intPtr(row.OrdersPerPersonDay), BotHoursPerMonth: intPtr(row.BotHoursPerMonth)}, nil
}

// botMinutes counts the whole minutes the maker's bots spent on orders in
// [since, until).
func (s *Store) botMinutes(ctx context.Context, q *db.Queries, maker string, since, until time.Time) (int, error) {
	seconds, err := q.BotSecondsBetween(ctx, db.BotSecondsBetweenParams{
		OrgGrn: maker, Since: pgtype.Timestamptz{Time: since, Valid: true}, Until: pgtype.Timestamptz{Time: until, Valid: true},
	})
	if err != nil {
		return 0, pgxerr.Classify(err, "count bot time", nil, nil)
	}
	return int(seconds / 60), nil
}

func intPtr(v pgtype.Int4) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int32)
	return &n
}

func int4(v *int) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(*v), Valid: true}
}

// OrdersOfOthers implements product.Market.
func (s *Store) OrdersOfOthers(ctx context.Context, org grn.GRN) (int, error) {
	n, err := s.q.CountOrdersOfOthers(ctx, org.String())
	return int(n), pgxerr.Classify(err, "count orders of others", nil, nil)
}

// Usage answers what the organization's products received this month
// against the limits it set.
func (s *Store) Usage(ctx context.Context, org grn.GRN) (product.Usage, error) {
	l, err := s.limits(ctx, s.q, org.String())
	if err != nil {
		return product.Usage{}, err
	}
	since, until := product.Period(time.Now())
	received, err := s.q.CountReceivedSince(ctx, db.CountReceivedSinceParams{OrgGrn: org.String(), Since: pgtype.Timestamptz{Time: since, Valid: true}})
	if err != nil {
		return product.Usage{}, pgxerr.Classify(err, "count received orders", nil, nil)
	}
	botMinutes, err := s.botMinutes(ctx, s.q, org.String(), since, until)
	if err != nil {
		return product.Usage{}, err
	}
	return product.Usage{Limits: l, Since: since, Until: until, Received: int(received), BotMinutes: botMinutes}, nil
}

// SetLimits replaces the limits the organization set.
func (s *Store) SetLimits(ctx context.Context, org grn.GRN, l product.Limits) error {
	if err := l.Valid(); err != nil {
		return err
	}
	n, err := s.q.SetOrderLimits(ctx, db.SetOrderLimitsParams{OrdersPerMonth: int4(l.PerMonth), OrdersPerPersonDay: int4(l.PerPersonPerDay), BotHoursPerMonth: int4(l.BotHoursPerMonth), OrgGrn: org.String()})
	if err != nil {
		return pgxerr.Classify(err, "set order limits", nil, nil)
	}
	if n == 0 {
		return product.ErrNotFound
	}
	return nil
}

// Placed lists the orders by one person, newest first.
func (s *Store) Placed(ctx context.Context, by string) ([]product.Order, error) {
	rows, err := s.q.PlacedOrders(ctx, db.PlacedOrdersParams{PlacedBy: by, Max: product.MaxListed})
	if err != nil {
		return nil, pgxerr.Classify(err, "list orders", nil, nil)
	}
	return s.orders(ctx, rows)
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
	return s.orders(ctx, rows)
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
	o, err := orderOf(r)
	if err != nil {
		return product.Order{}, err
	}
	list := []product.Order{o}
	if err := s.withTurns(ctx, list); err != nil {
		return product.Order{}, err
	}
	return list[0], nil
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
		if !o.MakerOrgGrn.Valid {
			return product.ErrMakerDeleted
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
		if !o.MakerOrgGrn.Valid {
			return product.ErrMakerDeleted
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

func fileOf(id pgtype.UUID, role string, name, media string, size int32, at pgtype.Timestamptz) product.File {
	return product.File{ID: str(id), Role: product.FileRole(role), Name: name, MediaType: media, Size: int(size), CreatedAt: at.Time}
}

// Upload keeps a file the person will attach to an order, and takes
// the files that were uploaded and never attached.
func (s *Store) Upload(ctx context.Context, by string, u product.Upload) (product.File, error) {
	var out product.File
	err := s.tx(ctx, func(q *db.Queries) error {
		if err := q.LockStagedFiles(ctx, by); err != nil {
			return pgxerr.Classify(err, "lock staged files", nil, nil)
		}
		if err := q.DeleteStagedFiles(ctx, int32(product.StagedTTL.Seconds())); err != nil {
			return pgxerr.Classify(err, "clean staged files", nil, nil)
		}
		n, err := q.CountStagedFiles(ctx, by)
		if err != nil {
			return pgxerr.Classify(err, "count staged files", nil, nil)
		}
		if int(n) >= product.MaxAttachments {
			return product.ErrFileCount
		}
		r, err := q.InsertStagedFile(ctx, db.InsertStagedFileParams{
			Owner: by, Name: u.Name, MediaType: u.MediaType, Size: int32(len(u.Data)), Data: u.Data,
		})
		if err != nil {
			return pgxerr.Classify(err, "insert file", nil, nil)
		}
		out = fileOf(r.ID, string(product.Attachment), u.Name, u.MediaType, int32(len(u.Data)), r.CreatedAt)
		return nil
	})
	return out, err
}

// Files lists the files an order carries, the orderer's documents
// before the maker's results by the time each was kept.
func (s *Store) Files(ctx context.Context, oid string) ([]product.File, error) {
	u, err := id(oid, product.ErrOrderNotFound)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.OrderFiles(ctx, u)
	if err != nil {
		return nil, pgxerr.Classify(err, "list files", nil, nil)
	}
	out := make([]product.File, 0, len(rows))
	for _, r := range rows {
		out = append(out, fileOf(r.ID, r.Role, r.Name, r.MediaType, r.Size, r.CreatedAt))
	}
	return out, nil
}

// File answers one file of the order with its bytes.
func (s *Store) File(ctx context.Context, oid, fid string) (product.File, []byte, error) {
	ou, err := id(oid, product.ErrOrderNotFound)
	if err != nil {
		return product.File{}, nil, err
	}
	fu, err := id(fid, product.ErrFileNotFound)
	if err != nil {
		return product.File{}, nil, err
	}
	r, err := s.q.OrderFile(ctx, db.OrderFileParams{OrderID: ou, ID: fu})
	if err != nil {
		return product.File{}, nil, notFound(err, product.ErrFileNotFound)
	}
	return fileOf(r.ID, r.Role, r.Name, r.MediaType, r.Size, r.CreatedAt), r.Data, nil
}

// AddResult keeps a result file on an order that is not withdrawn.
func (s *Store) AddResult(ctx context.Context, oid string, u product.Upload) (product.File, error) {
	var out product.File
	err := s.tx(ctx, func(q *db.Queries) error {
		ou, err := id(oid, product.ErrOrderNotFound)
		if err != nil {
			return err
		}
		o, err := q.LockOrder(ctx, ou)
		if err != nil {
			return notFound(err, product.ErrOrderNotFound)
		}
		if product.OrderState(o.State) == product.OrderWithdrawn {
			return product.ErrOrderClosed
		}
		if !o.MakerOrgGrn.Valid {
			return product.ErrMakerDeleted
		}
		n, err := q.CountOrderFiles(ctx, db.CountOrderFilesParams{OrderID: ou, Role: string(product.Result)})
		if err != nil {
			return pgxerr.Classify(err, "count files", nil, nil)
		}
		if int(n) >= product.MaxResultFiles {
			return product.ErrFileCount
		}
		r, err := q.InsertResultFile(ctx, db.InsertResultFileParams{
			OrderID: ou, Owner: o.MakerOrgGrn.String, Name: u.Name, MediaType: u.MediaType,
			Size: int32(len(u.Data)), Data: u.Data,
		})
		if err != nil {
			return pgxerr.Classify(err, "insert file", nil, nil)
		}
		out = fileOf(r.ID, string(product.Result), u.Name, u.MediaType, int32(len(u.Data)), r.CreatedAt)
		return nil
	})
	return out, err
}

// RemoveResult removes a result file; an attached document stays.
func (s *Store) RemoveResult(ctx context.Context, oid, fid string) error {
	ou, err := id(oid, product.ErrOrderNotFound)
	if err != nil {
		return err
	}
	fu, err := id(fid, product.ErrFileNotFound)
	if err != nil {
		return err
	}
	n, err := s.q.DeleteResultFile(ctx, db.DeleteResultFileParams{OrderID: ou, ID: fu})
	if err != nil {
		return pgxerr.Classify(err, "delete file", nil, nil)
	}
	if n == 0 {
		if _, err := s.q.OrderFile(ctx, db.OrderFileParams{OrderID: ou, ID: fu}); err == nil {
			return product.ErrFileKept
		}
		return product.ErrFileNotFound
	}
	return nil
}
