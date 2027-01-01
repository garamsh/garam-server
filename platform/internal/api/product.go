package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/product"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithProducts gives the server the store of the organizations'
// products (ADR-0266). A server without it answers those routes
// unavailable.
func (s *Server) WithProducts(store product.Store) *Server {
	s.products = store
	return s
}

// productCall is what a product route reads before it acts: the
// signed-in person or the registered bot acting as itself, who holds
// action in the organization.
func (s *Server) productCall(r *http.Request, orgSlug apigen.Org, action string) (*caller, error) {
	if s.products == nil {
		return nil, errorx.New(errorx.KindUnavailable, "products are not configured")
	}
	u, err := s.actor(r)
	if err != nil {
		return nil, err
	}
	c, err := s.callerIn(r, orgGRN(orgSlug), u)
	if err != nil {
		return nil, err
	}
	if err := s.authorize(r, c.org, c.user, action); err != nil {
		return nil, err
	}
	return c, nil
}

// worksOn answers nil where the caller may act on an item or a process
// whose product is managed by manager and whose process is owned by
// owner: the product's manager, the owner, a member of either's group,
// or whoever holds iam:product.manage.
func (s *Server) worksOn(r *http.Request, c *caller, manager, owner string) error {
	for _, party := range []string{manager, owner} {
		ok, err := s.products.Acts(r.Context(), c.user.GRN.String(), party, c.org)
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
	}
	return s.authorize(r, c.org, c.user, org.ActionProductManage)
}

// party checks that who names a member, a group or a bot of the
// organization, and answers bad where it does not.
func (s *Server) party(r *http.Request, c *caller, who string, bad error) error {
	if _, err := grn.Parse(who); err != nil {
		return bad
	}
	ok, err := s.products.Resolves(r.Context(), c.org, who)
	if err != nil {
		return err
	}
	if !ok {
		return bad
	}
	return nil
}

func productToAPI(p product.Product) apigen.Product {
	return apigen.Product{
		Id: p.ID, Org: p.Organization.Identifier, Name: p.Name, Manager: p.Manager,
		Promotion: apigen.ProductPromotionView{
			Title: p.Promotion.Title, Summary: p.Promotion.Summary,
			Introduction: p.Promotion.Introduction, HasImage: p.Promotion.HasImage,
			Kind: apigen.ProductKind(p.Promotion.Kind), DurationHours: p.Promotion.DurationHours,
		},
		Published: p.Published, Processes: p.Processes, OpenItems: p.Open, CreatedAt: p.CreatedAt,
	}
}

func processToAPI(p product.Process) apigen.ProductProcess {
	return apigen.ProductProcess{Id: p.ID, Product: p.Product, Name: p.Name, Owner: p.Owner, Next: p.Next}
}

func itemToAPI(i product.Item) apigen.ProductItem {
	out := apigen.ProductItem{
		Id: i.ID, Product: i.Product, Process: i.Process, Title: i.Title, Content: i.Content,
		State: apigen.ProductItemState(i.State), SubItems: i.SubItems, ChangedAt: i.ChangedAt,
	}
	if i.Parent != "" {
		out.Parent = &i.Parent
	}
	return out
}

// ListProducts lists the organization's products.
func (s *Server) ListProducts(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.productCall(r, orgSlug, org.ActionProductRead)
	if err != nil {
		writeError(w, err)
		return
	}
	list, err := s.products.List(r.Context(), c.org)
	if err == nil {
		list, err = asGiven(s, r, list, unkept)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.ProductList{Products: make([]apigen.Product, 0, len(list))}
	for _, p := range list {
		out.Products = append(out.Products, productToAPI(p))
	}
	writeJSON(w, http.StatusOK, out)
}

// productDraft validates what an administrator gives of a product.
func (s *Server) productDraft(r *http.Request, c *caller, d apigen.ProductDraft) (product.Draft, error) {
	name, err := product.Name(d.Name)
	if err != nil {
		return product.Draft{}, err
	}
	if err := s.party(r, c, d.Manager, product.ErrManager); err != nil {
		return product.Draft{}, err
	}
	return product.Draft{Name: name, Manager: d.Manager}, nil
}

// CreateProduct makes a product.
func (s *Server) CreateProduct(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.productCall(r, orgSlug, org.ActionProductManage)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.ProductDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	d, err := s.productDraft(r, c, body)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := s.products.Create(r.Context(), c.org, d)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, productToAPI(p))
}

// GetProduct reads a product.
func (s *Server) GetProduct(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.ProductID) {
	c, err := s.productCall(r, orgSlug, org.ActionProductRead)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := s.products.Get(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, productToAPI(p))
}

// ChangeProduct renames a product and names its manager again.
func (s *Server) ChangeProduct(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.ProductID) {
	c, err := s.productCall(r, orgSlug, org.ActionProductManage)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.ProductDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	d, err := s.productDraft(r, c, body)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := s.products.Change(r.Context(), c.org, id, d)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, productToAPI(p))
}

// RemoveProduct removes a product.
func (s *Server) RemoveProduct(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.ProductID) {
	c, err := s.productCall(r, orgSlug, org.ActionProductManage)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.products.Remove(r.Context(), c.org, id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PromoteProduct writes what the Store shows of a product.
func (s *Server) PromoteProduct(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.ProductID) {
	c, err := s.productCall(r, orgSlug, org.ActionProductManage)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.ProductPromotion
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	var url string
	if body.Image != nil {
		url = *body.Image
	}
	kind, data, err := product.ImageFromDataURL(url)
	if err != nil {
		writeError(w, err)
		return
	}
	draft := product.Promotion{
		Title: body.Title, Summary: body.Summary, Introduction: body.Introduction, ImageType: kind, Image: data,
	}
	if body.Kind != nil {
		draft.Kind = string(*body.Kind)
	}
	if body.DurationHours != nil {
		draft.DurationHours = *body.DurationHours
	}
	promo, err := draft.Valid()
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := s.products.Promote(r.Context(), c.org, id, promo)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, productToAPI(p))
}

// PublishProduct shows a product in the Store, or hides it.
func (s *Server) PublishProduct(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.ProductID) {
	c, err := s.productCall(r, orgSlug, org.ActionProductManage)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.ProductPublication
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	p, err := s.products.Publish(r.Context(), c.org, id, body.Published)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, productToAPI(p))
}

// GetProductImage reads a product's cover.
func (s *Server) GetProductImage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.ProductID) {
	c, err := s.productCall(r, orgSlug, org.ActionProductRead)
	if err != nil {
		writeError(w, err)
		return
	}
	kind, data, err := s.products.Image(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeImage(w, kind, data)
}

// writeImage answers a cover's bytes as the type they were checked
// for, which no page may reinterpret.
func writeImage(w http.ResponseWriter, kind string, data []byte) {
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// GetProductBoard reads a product's processes and the items in them.
func (s *Server) GetProductBoard(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.ProductID) {
	c, err := s.productCall(r, orgSlug, org.ActionProductRead)
	if err != nil {
		writeError(w, err)
		return
	}
	b, err := s.products.Board(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.ProductBoard{
		Product:   productToAPI(b.Product),
		Processes: make([]apigen.ProductProcess, 0, len(b.Processes)),
		Items:     make([]apigen.ProductItem, 0, len(b.Items)),
	}
	for _, p := range b.Processes {
		out.Processes = append(out.Processes, processToAPI(p))
	}
	for _, i := range b.Items {
		out.Items = append(out.Items, itemToAPI(i))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) processDraft(r *http.Request, c *caller, d apigen.ProductProcessDraft) (product.ProcessDraft, error) {
	name, err := product.Name(d.Name)
	if err != nil {
		return product.ProcessDraft{}, err
	}
	if err := s.party(r, c, d.Owner, product.ErrOwner); err != nil {
		return product.ProcessDraft{}, err
	}
	var next []string
	if d.Next != nil {
		next = *d.Next
	}
	return product.ProcessDraft{Name: name, Owner: d.Owner, Next: product.Once(next)}, nil
}

// AddProductProcess adds a process to a product.
func (s *Server) AddProductProcess(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.ProductID) {
	c, err := s.productCall(r, orgSlug, org.ActionProductManage)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.ProductProcessDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	d, err := s.processDraft(r, c, body)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := s.products.AddProcess(r.Context(), c.org, id, d)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, processToAPI(p))
}

// ChangeProductProcess changes a process.
func (s *Server) ChangeProductProcess(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.ProductProcessID) {
	c, err := s.productCall(r, orgSlug, org.ActionProductManage)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.ProductProcessDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	d, err := s.processDraft(r, c, body)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := s.products.ChangeProcess(r.Context(), c.org, id, d)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, processToAPI(p))
}

// RemoveProductProcess removes a process.
func (s *Server) RemoveProductProcess(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.ProductProcessID) {
	c, err := s.productCall(r, orgSlug, org.ActionProductManage)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.products.RemoveProcess(r.Context(), c.org, id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// AddProductItem adds an item to a process.
func (s *Server) AddProductItem(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.productCall(r, orgSlug, org.ActionProductWork)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.ProductItemDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	title, err := product.Title(body.Title)
	if err != nil {
		writeError(w, err)
		return
	}
	var content string
	if body.Content != nil {
		content = *body.Content
	}
	if content, err = product.Content(content); err != nil {
		writeError(w, err)
		return
	}
	manager, owner, err := s.products.ProcessParties(r.Context(), c.org, body.Process)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.worksOn(r, c, manager, owner); err != nil {
		writeError(w, err)
		return
	}
	i, err := s.products.AddItem(r.Context(), c.org, c.user.GRN.String(),
		product.ItemDraft{Process: body.Process, Title: title, Content: content})
	if err != nil {
		writeError(w, err)
		return
	}
	s.wakeAfterMove(r.Context(), c, i, 0)
	writeJSON(w, http.StatusCreated, itemToAPI(i))
}

// itemCall is what an item's route reads before it acts: the person,
// who may work the product board and may act on the item.
func (s *Server) itemCall(r *http.Request, orgSlug apigen.Org, id string) (*caller, error) {
	c, err := s.productCall(r, orgSlug, org.ActionProductWork)
	if err != nil {
		return nil, err
	}
	manager, owner, err := s.products.ItemParties(r.Context(), c.org, id)
	if err != nil {
		return nil, err
	}
	if err := s.worksOn(r, c, manager, owner); err != nil {
		return nil, err
	}
	return c, nil
}

// ChangeProductItem rewrites an item's title and content.
func (s *Server) ChangeProductItem(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.ProductItemID) {
	c, err := s.itemCall(r, orgSlug, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.ProductItemText
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	title, err := product.Title(body.Title)
	if err != nil {
		writeError(w, err)
		return
	}
	var content string
	if body.Content != nil {
		content = *body.Content
	}
	if content, err = product.Content(content); err != nil {
		writeError(w, err)
		return
	}
	i, err := s.products.ChangeItem(r.Context(), c.org, id, title, content)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, itemToAPI(i))
}

// HandOnProductItem hands an item on, or splits it.
func (s *Server) HandOnProductItem(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.ProductItemID) {
	c, err := s.itemCall(r, orgSlug, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.ProductHandOn
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	i, err := s.products.HandOn(r.Context(), c.org, c.user.GRN.String(), id, body.Next)
	if err != nil {
		writeError(w, err)
		return
	}
	split := 0
	if len(body.Next) > 1 {
		split = len(body.Next)
	}
	s.wakeAfterMove(r.Context(), c, i, split)
	writeJSON(w, http.StatusOK, itemToAPI(i))
}

// FinishProductItem finishes an item at a final process.
func (s *Server) FinishProductItem(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.ProductItemID) {
	c, err := s.itemCall(r, orgSlug, id)
	if err != nil {
		writeError(w, err)
		return
	}
	i, err := s.products.Finish(r.Context(), c.org, c.user.GRN.String(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	s.wakeAfterMove(r.Context(), c, i, 0)
	writeJSON(w, http.StatusOK, itemToAPI(i))
}

// wakeOwnerOf tells the owner of the process an item is in, where the
// owner is a registered bot of the organization other than the one that
// moved it, that the item waits, as mail from whoever moved it. The
// bot's own tools read the board with its credential, so the mail only
// wakes it (ADR-0275). The move stands whether the mail is sent or
// not: a mailbox that is full or a bot that has ended is a bot with
// nothing to wake, and the item stays on the board for whoever does
// the process.
func (s *Server) wakeOwnerOf(ctx context.Context, c *caller, i product.Item) {
	if s.registrations == nil {
		return
	}
	_, owner, err := s.products.ItemParties(ctx, c.org, i.ID)
	if err != nil {
		slog.WarnContext(ctx, "the owner of a moved item is unread", slog.String("item", i.ID), slog.String("error", err.Error()))
		return
	}
	bot, err := grn.Parse(owner)
	if err != nil || bot.ServiceType != registration.ServiceType || bot == c.user.GRN {
		return
	}
	text := fmt.Sprintf("The item %q (%s) of the product %s waits for you.", i.Title, i.ID, i.Product)
	if _, err := s.registrations.Send(ctx, bot, c.user.GRN, text); err != nil {
		slog.WarnContext(ctx, "the owner of a moved item was not woken",
			slog.String("item", i.ID), slog.String("bot", bot.String()), slog.String("error", err.Error()))
	}
}

// wakeAfterMove wakes the owners an item's move reached: the item
// where it moved on whole, each sub-item where it was split, and the
// parent of a sub-item whose finishing opened the parent again.
func (s *Server) wakeAfterMove(ctx context.Context, c *caller, moved product.Item, split int) {
	if split > 0 {
		subs := moved.SubItems
		for _, id := range subs[max(len(subs)-split, 0):] {
			s.wakeOwnerOf(ctx, c, product.Item{ID: id, Product: moved.Product, Title: moved.Title})
		}
		return
	}
	if moved.State == product.StateDone && moved.Parent != "" {
		board, err := s.products.Board(ctx, c.org, moved.Product)
		if err != nil {
			return
		}
		for _, parent := range board.Items {
			if parent.ID == moved.Parent && parent.State == product.StateOpen {
				s.wakeOwnerOf(ctx, c, parent)
			}
		}
		return
	}
	if moved.State == product.StateOpen {
		s.wakeOwnerOf(ctx, c, moved)
	}
}
