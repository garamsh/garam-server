package api

import (
	"net/http"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	apigen "github.com/garamsh/garam/platform/api"
	"github.com/garamsh/garam/platform/internal/org"
	"github.com/garamsh/garam/platform/internal/product"
	"github.com/garamsh/garam/platform/internal/user"
)

// maxCatalogue bounds one page of the Store's catalogue.
const maxCatalogue = 200

// WithMarket gives the server the Store: the published products and the
// orders placed against them (ADR-0267). A server without it answers
// those routes unavailable.
func (s *Server) WithMarket(m product.Market) *Server {
	s.market = m
	return s
}

// storeCall is what a Store route reads before it acts: the signed-in
// person. The Store is open to any signed-in person; what an order may
// be placed in the name of is checked where it is placed.
func (s *Server) storeCall(r *http.Request) (*user.User, error) {
	if s.market == nil {
		return nil, errorx.New(errorx.KindUnavailable, "the Store is not configured")
	}
	return s.currentUser(r)
}

func storeProductToAPI(o product.Offer, withIntro bool) apigen.StoreProduct {
	out := apigen.StoreProduct{
		Id: o.ID, Org: o.Organization.Identifier, OrgName: o.OrganizationName, Name: o.Name,
		Title: o.Promotion.Title, Summary: o.Promotion.Summary, HasImage: o.Promotion.HasImage,
		CreatedAt: o.CreatedAt,
	}
	if withIntro {
		out.Introduction = o.Promotion.Introduction
	}
	return out
}

func orderToAPI(o product.Order) apigen.Order {
	out := apigen.Order{
		Id: o.ID, ProductName: o.ProductName, Maker: o.Maker.Identifier, PlacedBy: o.PlacedBy,
		For: apigen.OrderFor(o.ForKind), ForSubject: o.For, Title: o.Title, Request: o.Request,
		State: apigen.OrderState(o.State), Result: o.Result, PlacedAt: o.PlacedAt,
	}
	if o.Product != "" {
		out.Product = &o.Product
	}
	if !o.DeliveredAt.IsZero() {
		out.DeliveredAt = &o.DeliveredAt
	}
	return out
}

func orderListToAPI(list []product.Order) apigen.OrderList {
	out := apigen.OrderList{Orders: make([]apigen.Order, 0, len(list))}
	for _, o := range list {
		out.Orders = append(out.Orders, orderToAPI(o))
	}
	return out
}

func messageToAPI(m product.Message) apigen.OrderMessage {
	return apigen.OrderMessage{
		Id: m.ID, Author: m.Author, Side: apigen.OrderMessageSide(m.Side),
		Kind: apigen.OrderMessageKind(m.Kind), Body: m.Body, At: m.At,
	}
}

// orderDetail reads an order's steps and conversation beside it.
func (s *Server) orderDetail(r *http.Request, o product.Order) (apigen.OrderDetail, error) {
	steps, err := s.market.Steps(r.Context(), o.ID)
	if err != nil {
		return apigen.OrderDetail{}, err
	}
	messages, err := s.market.Messages(r.Context(), o.ID)
	if err != nil {
		return apigen.OrderDetail{}, err
	}
	out := apigen.OrderDetail{
		Order:    orderToAPI(o),
		Steps:    make([]apigen.OrderStep, 0, len(steps)),
		Messages: make([]apigen.OrderMessage, 0, len(messages)),
	}
	for _, st := range steps {
		out.Steps = append(out.Steps, apigen.OrderStep{Process: st.Process, At: st.At})
	}
	for _, m := range messages {
		out.Messages = append(out.Messages, messageToAPI(m))
	}
	return out, nil
}

// ownOrder reads an order the caller placed; another person's is none.
func (s *Server) ownOrder(r *http.Request, id string) (*user.User, product.Order, error) {
	u, err := s.storeCall(r)
	if err != nil {
		return nil, product.Order{}, err
	}
	o, err := s.market.Order(r.Context(), id)
	if err != nil {
		return nil, product.Order{}, err
	}
	if o.PlacedBy != u.GRN.String() {
		return nil, product.Order{}, product.ErrOrderNotFound
	}
	return u, o, nil
}

// receivedOrder reads an order the organization's product received,
// for a caller who holds action in it; another organization's is none.
func (s *Server) receivedOrder(r *http.Request, orgSlug apigen.Org, id, action string) (*caller, product.Order, error) {
	if s.market == nil {
		return nil, product.Order{}, errorx.New(errorx.KindUnavailable, "the Store is not configured")
	}
	u, err := s.currentUser(r)
	if err != nil {
		return nil, product.Order{}, err
	}
	c, err := s.callerIn(r, orgGRN(orgSlug), u)
	if err != nil {
		return nil, product.Order{}, err
	}
	if err := s.authorize(r, c.org, c.user, action); err != nil {
		return nil, product.Order{}, err
	}
	o, err := s.market.Order(r.Context(), id)
	if err != nil {
		return nil, product.Order{}, err
	}
	if o.Maker.String() != c.org.String() {
		return nil, product.Order{}, product.ErrOrderNotFound
	}
	return c, o, nil
}

// ListStoreProducts lists the published products.
func (s *Server) ListStoreProducts(w http.ResponseWriter, r *http.Request, params apigen.ListStoreProductsParams) {
	if _, err := s.storeCall(r); err != nil {
		writeError(w, err)
		return
	}
	var q string
	if params.Q != nil {
		q = *params.Q
	}
	q, err := product.Query(q)
	if err != nil {
		writeError(w, err)
		return
	}
	list, err := s.market.Catalogue(r.Context(), q, maxCatalogue)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.StoreProductList{Products: make([]apigen.StoreProduct, 0, len(list))}
	for _, o := range list {
		out.Products = append(out.Products, storeProductToAPI(o, false))
	}
	writeJSON(w, http.StatusOK, out)
}

// GetStoreProduct reads one published product.
func (s *Server) GetStoreProduct(w http.ResponseWriter, r *http.Request, id apigen.ProductID) {
	if _, err := s.storeCall(r); err != nil {
		writeError(w, err)
		return
	}
	o, err := s.market.Offered(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, storeProductToAPI(o, true))
}

// GetStoreProductImage reads a published product's cover.
func (s *Server) GetStoreProductImage(w http.ResponseWriter, r *http.Request, id apigen.ProductID) {
	if _, err := s.storeCall(r); err != nil {
		writeError(w, err)
		return
	}
	kind, data, err := s.market.OfferedImage(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeImage(w, kind, data)
}

// orderedFor answers the GRN an order is placed in the name of, once
// the caller is known to be allowed to speak for it: themselves, an
// organization they belong to and hold iam:product.order in, or an
// active registered bot of theirs.
func (s *Server) orderedFor(r *http.Request, u *user.User, d apigen.OrderDraft) (product.ForKind, string, error) {
	switch d.For {
	case apigen.OrderDraftForMe:
		return product.ForMe, u.GRN.String(), nil
	case apigen.OrderDraftForOrganization:
		if d.Subject == nil || *d.Subject == "" {
			return "", "", product.ErrOrderFor
		}
		c, err := s.callerIn(r, orgGRN(*d.Subject), u)
		if err != nil {
			return "", "", product.ErrOrderFor
		}
		if err := s.authorize(r, c.org, c.user, org.ActionProductOrder); err != nil {
			return "", "", err
		}
		return product.ForOrganization, c.org.String(), nil
	case apigen.OrderDraftForBot:
		if d.Subject == nil {
			return "", "", product.ErrOrderFor
		}
		if _, err := grn.Parse(*d.Subject); err != nil {
			return "", "", product.ErrOrderFor
		}
		ok, err := s.market.OwnsBot(r.Context(), u.GRN.String(), *d.Subject)
		if err != nil {
			return "", "", err
		}
		if !ok {
			return "", "", product.ErrOrderFor
		}
		return product.ForBot, *d.Subject, nil
	}
	return "", "", product.ErrOrderFor
}

// PlaceOrder orders a published product in the name of the caller, an
// organization they order for, or a bot of theirs.
func (s *Server) PlaceOrder(w http.ResponseWriter, r *http.Request, id apigen.ProductID) {
	u, err := s.storeCall(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.OrderDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	title, err := product.Title(body.Title)
	if err != nil {
		writeError(w, err)
		return
	}
	var request string
	if body.Request != nil {
		request = *body.Request
	}
	if request, err = product.Content(request); err != nil {
		writeError(w, err)
		return
	}
	kind, forGRN, err := s.orderedFor(r, u, body)
	if err != nil {
		writeError(w, err)
		return
	}
	var subject string
	if body.Subject != nil {
		subject = *body.Subject
	}
	o, err := s.market.Place(r.Context(), id, u.GRN.String(),
		product.OrderDraft{Title: title, Request: request, For: kind, Subject: subject}, forGRN)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, orderToAPI(o))
}

// ListMyOrders lists the orders the caller placed.
func (s *Server) ListMyOrders(w http.ResponseWriter, r *http.Request) {
	u, err := s.storeCall(r)
	if err != nil {
		writeError(w, err)
		return
	}
	list, err := s.market.Placed(r.Context(), u.GRN.String())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, orderListToAPI(list))
}

// GetMyOrder reads an order the caller placed, with its steps and
// conversation.
func (s *Server) GetMyOrder(w http.ResponseWriter, r *http.Request, id apigen.OrderID) {
	_, o, err := s.ownOrder(r, id)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.orderDetail(r, o)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// SayToMaker adds the orderer's line to an order's conversation.
func (s *Server) SayToMaker(w http.ResponseWriter, r *http.Request, id apigen.OrderID) {
	u, _, err := s.ownOrder(r, id)
	if err != nil {
		writeError(w, err)
		return
	}
	s.say(w, r, id, u.GRN.String(), product.Orderer)
}

// AskOrderChanges asks for changes to a delivered order.
func (s *Server) AskOrderChanges(w http.ResponseWriter, r *http.Request, id apigen.OrderID) {
	u, _, err := s.ownOrder(r, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.OrderMessageDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	text, err := product.Body(body.Body)
	if err != nil {
		writeError(w, err)
		return
	}
	o, err := s.market.AskChanges(r.Context(), id, u.GRN.String(), text)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, orderToAPI(o))
}

// WithdrawOrder closes an order the maker has not delivered.
func (s *Server) WithdrawOrder(w http.ResponseWriter, r *http.Request, id apigen.OrderID) {
	if _, _, err := s.ownOrder(r, id); err != nil {
		writeError(w, err)
		return
	}
	o, err := s.market.Withdraw(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, orderToAPI(o))
}

// say reads a line from the request and adds it as side's.
func (s *Server) say(w http.ResponseWriter, r *http.Request, id, author string, side product.Side) {
	var body apigen.OrderMessageDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	text, err := product.Body(body.Body)
	if err != nil {
		writeError(w, err)
		return
	}
	m, err := s.market.Say(r.Context(), id, product.Message{Author: author, Side: side, Kind: product.KindMessage, Body: text})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, messageToAPI(m))
}

// ListReceivedOrders lists the orders a product of the organization
// received.
func (s *Server) ListReceivedOrders(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.ProductID) {
	c, err := s.productCall(r, orgSlug, org.ActionProductRead)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.market == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "the Store is not configured"))
		return
	}
	list, err := s.market.Received(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, orderListToAPI(list))
}

// GetReceivedOrder reads an order the organization received.
func (s *Server) GetReceivedOrder(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.OrderID) {
	_, o, err := s.receivedOrder(r, orgSlug, id, org.ActionProductRead)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.orderDetail(r, o)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// SayToOrderer adds the maker's line to an order's conversation.
func (s *Server) SayToOrderer(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.OrderID) {
	c, _, err := s.receivedOrder(r, orgSlug, id, org.ActionProductWork)
	if err != nil {
		writeError(w, err)
		return
	}
	s.say(w, r, id, c.user.GRN.String(), product.Maker)
}
