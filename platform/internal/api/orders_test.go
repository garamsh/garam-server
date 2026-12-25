package api_test

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/product"
	"github.com/garamsh/garam/lib/grn"
)

// The Store half of memoryProducts: it keeps orders as the Postgres
// store does and delivers one when its item is finished.

func (m *memoryProducts) offer(p *product.Product) product.Offer {
	return product.Offer{Product: *p, OrganizationName: "Acme"}
}

// offered is an offer as one product's read has it, with how it is
// made and the maker's counts.
func (m *memoryProducts) offered(p *product.Product) product.Offer {
	o := m.offer(p)
	o.Chain = []product.Link{}
	for _, x := range m.processes {
		if x.Product == p.ID {
			o.Chain = append(o.Chain, product.Link{ID: x.ID, Name: x.Name, Next: x.Next})
		}
	}
	o.Maker = product.MakerCounts{Products: 1, People: 3, Bots: 2}
	return o
}

func (m *memoryProducts) Catalogue(_ context.Context, query, kind string, _ int) ([]product.Offer, error) {
	out := []product.Offer{}
	for _, p := range m.products {
		hay := strings.ToLower(p.Promotion.Title + " " + p.Promotion.Summary)
		if p.Published && strings.Contains(hay, strings.ToLower(query)) && (kind == "" || p.Promotion.Kind == kind) {
			out = append(out, m.offer(p))
		}
	}
	return out, nil
}

func (m *memoryProducts) published(id string) (*product.Product, error) {
	for _, p := range m.products {
		if p.ID == id && p.Published {
			return p, nil
		}
	}
	return nil, product.ErrNotFound
}

func (m *memoryProducts) Offered(_ context.Context, id string) (product.Offer, error) {
	p, err := m.published(id)
	if err != nil {
		return product.Offer{}, err
	}
	return m.offered(p), nil
}

func (m *memoryProducts) OfferedImage(_ context.Context, id string) (string, []byte, error) {
	p, err := m.published(id)
	if err != nil || len(p.Promotion.Image) == 0 {
		return "", nil, product.ErrNotFound
	}
	return p.Promotion.ImageType, p.Promotion.Image, nil
}

func (m *memoryProducts) OwnsBot(_ context.Context, user, bot string) (bool, error) {
	return m.bots[bot] == user, nil
}

func (m *memoryProducts) Place(ctx context.Context, pid, by string, d product.OrderDraft, forGRN string) (product.Order, error) {
	p, err := m.published(pid)
	if err != nil {
		return product.Order{}, err
	}
	placed, received := 0, 0
	for _, o := range m.orders {
		if o.PlacedBy == by && o.Maker == p.Organization {
			placed++
		}
		if o.Maker == p.Organization {
			received++
		}
	}
	if err := product.Admit(m.limits, placed, received, m.botMinutes); err != nil {
		return product.Order{}, err
	}
	var mine []product.Process
	for _, x := range m.processes {
		if x.Product == pid {
			mine = append(mine, *x)
		}
	}
	first, ok := product.First(mine)
	if !ok {
		return product.Order{}, product.ErrNoProcess
	}
	item, err := m.AddItem(ctx, p.Organization, by, product.ItemDraft{Process: first.ID, Title: d.Title, Content: d.Request})
	if err != nil {
		return product.Order{}, err
	}
	o := &product.Order{
		ID: "o-" + strconv.Itoa(len(m.orders)+1), Product: pid, ProductName: p.Name, Maker: p.Organization,
		PlacedBy: by, ForKind: d.For, For: forGRN, Title: d.Title, Request: d.Request, State: product.OrderOpen,
		Turn: product.TurnMaker, PlacedAt: time.Unix(0, 0).UTC(),
	}
	for _, f := range d.Files {
		waitingFile, ok := m.waitingFile[f]
		if !ok || waitingFile.owner != by {
			return product.Order{}, product.ErrFileNotFound
		}
		delete(m.waitingFile, f)
		m.files[o.ID] = append(m.files[o.ID], keptFile{file: waitingFile.file, data: waitingFile.data})
	}
	m.orders = append(m.orders, o)
	m.itemOf[o.ID] = item.ID
	return *o, nil
}

func (m *memoryProducts) order(id string) (*product.Order, error) {
	for _, o := range m.orders {
		if o.ID == id {
			return o, nil
		}
	}
	return nil, product.ErrOrderNotFound
}

func (m *memoryProducts) Usage(_ context.Context, org grn.GRN) (product.Usage, error) {
	received := 0
	for _, o := range m.orders {
		if o.Maker == org {
			received++
		}
	}
	since, until := product.Period(time.Now())
	return product.Usage{Limits: m.limits, Since: since, Until: until, Received: received, BotMinutes: m.botMinutes}, nil
}

func (m *memoryProducts) OrdersOfOthers(_ context.Context, org grn.GRN) (int, error) {
	n := 0
	for _, o := range m.orders {
		if o.Maker == org && o.For != org.String() {
			n++
		}
	}
	return n, nil
}

func (m *memoryProducts) SetLimits(_ context.Context, _ grn.GRN, l product.Limits) error {
	if err := l.Valid(); err != nil {
		return err
	}
	m.limits = l
	return nil
}

func (m *memoryProducts) Placed(_ context.Context, by string) ([]product.Order, error) {
	out := []product.Order{}
	for _, o := range m.orders {
		if o.PlacedBy == by {
			out = append(out, *o)
		}
	}
	return out, nil
}

func (m *memoryProducts) Received(_ context.Context, org grn.GRN, pid string) ([]product.Order, error) {
	if pid != "" {
		if _, err := m.product(org, pid); err != nil {
			return nil, err
		}
	}
	out := []product.Order{}
	for _, o := range m.orders {
		if o.Maker == org && (pid == "" || o.Product == pid) {
			out = append(out, *o)
		}
	}
	return out, nil
}

func (m *memoryProducts) Order(_ context.Context, id string) (product.Order, error) {
	o, err := m.order(id)
	if err != nil {
		return product.Order{}, err
	}
	out := *o
	if out.State != product.OrderOpen {
		out.Turn = product.TurnNone
	} else if msgs := m.messages[id]; len(msgs) > 0 && msgs[len(msgs)-1].Side == product.Maker {
		out.Turn = product.TurnOrderer
	} else {
		out.Turn = product.TurnMaker
	}
	return out, nil
}

type keptFile struct {
	file product.File
	data []byte
}

type waitingFile struct {
	keptFile
	owner string
}

func (m *memoryProducts) Upload(_ context.Context, by string, u product.Upload) (product.File, error) {
	n := 0
	for _, s := range m.waitingFile {
		if s.owner == by {
			n++
		}
	}
	if n >= product.MaxAttachments {
		return product.File{}, product.ErrFileCount
	}
	f := product.File{ID: "f-" + strconv.Itoa(len(m.waitingFile)+1+len(m.files)), Role: product.Attachment, Name: u.Name, MediaType: u.MediaType, Size: len(u.Data)}
	m.waitingFile[f.ID] = waitingFile{keptFile: keptFile{file: f, data: u.Data}, owner: by}
	return f, nil
}

func (m *memoryProducts) Files(_ context.Context, id string) ([]product.File, error) {
	out := []product.File{}
	for _, s := range m.files[id] {
		out = append(out, s.file)
	}
	return out, nil
}

func (m *memoryProducts) File(_ context.Context, id, file string) (product.File, []byte, error) {
	for _, s := range m.files[id] {
		if s.file.ID == file {
			return s.file, s.data, nil
		}
	}
	return product.File{}, nil, product.ErrFileNotFound
}

func (m *memoryProducts) AddResult(_ context.Context, id string, u product.Upload) (product.File, error) {
	o, err := m.order(id)
	if err != nil {
		return product.File{}, err
	}
	if o.State == product.OrderWithdrawn {
		return product.File{}, product.ErrOrderClosed
	}
	n := 0
	for _, s := range m.files[id] {
		if s.file.Role == product.Result {
			n++
		}
	}
	if n >= product.MaxResultFiles {
		return product.File{}, product.ErrFileCount
	}
	f := product.File{ID: "r-" + strconv.Itoa(len(m.files[id])+1), Role: product.Result, Name: u.Name, MediaType: u.MediaType, Size: len(u.Data)}
	m.files[id] = append(m.files[id], keptFile{file: f, data: u.Data})
	return f, nil
}

func (m *memoryProducts) RemoveResult(_ context.Context, id, file string) error {
	for i, s := range m.files[id] {
		if s.file.ID == file {
			if s.file.Role != product.Result {
				return product.ErrFileKept
			}
			m.files[id] = append(m.files[id][:i], m.files[id][i+1:]...)
			return nil
		}
	}
	return product.ErrFileNotFound
}

func (m *memoryProducts) Steps(_ context.Context, id string) ([]product.Step, error) {
	item, err := m.item(m.itemOf[id])
	if err != nil {
		return []product.Step{}, nil
	}
	pr, _ := m.process(item.Process)
	return []product.Step{{Process: pr.Name, At: time.Unix(0, 0).UTC()}}, nil
}

func (m *memoryProducts) Messages(_ context.Context, id string) ([]product.Message, error) {
	return append([]product.Message{}, m.messages[id]...), nil
}

func (m *memoryProducts) Say(_ context.Context, id string, msg product.Message) (product.Message, error) {
	o, err := m.order(id)
	if err != nil {
		return product.Message{}, err
	}
	if o.State == product.OrderWithdrawn {
		return product.Message{}, product.ErrOrderClosed
	}
	msg.ID = "m-" + strconv.Itoa(len(m.messages[id])+1)
	m.messages[id] = append(m.messages[id], msg)
	return msg, nil
}

func (m *memoryProducts) AskChanges(_ context.Context, id, by, body string) (product.Order, error) {
	o, err := m.order(id)
	if err != nil {
		return product.Order{}, err
	}
	switch o.State {
	case product.OrderWithdrawn:
		return product.Order{}, product.ErrOrderClosed
	case product.OrderOpen:
		return product.Order{}, product.ErrOrderOpen
	}
	item, _ := m.item(m.itemOf[id])
	item.State = product.StateOpen
	o.State, o.DeliveredAt = product.OrderOpen, time.Time{}
	m.messages[id] = append(m.messages[id], product.Message{Author: by, Side: product.Orderer, Kind: product.KindChange, Body: body})
	return *o, nil
}

func (m *memoryProducts) Withdraw(_ context.Context, id string) (product.Order, error) {
	o, err := m.order(id)
	if err != nil {
		return product.Order{}, err
	}
	if o.State == product.OrderDelivered {
		return product.Order{}, product.ErrOrderDone
	}
	o.State = product.OrderWithdrawn
	return *o, nil
}

// deliver hands over the order an item carries once it is done.
func (m *memoryProducts) deliver(i product.Item) {
	for _, o := range m.orders {
		if m.itemOf[o.ID] == i.ID && o.State == product.OrderOpen && i.State == product.StateDone {
			o.State, o.Result, o.DeliveredAt = product.OrderDelivered, i.Content, time.Unix(5, 0).UTC()
		}
	}
}

// publish makes a product with one final process and shows it.
func (f *productFixture) publish(t *testing.T) apigen.Product {
	t.Helper()
	p := f.make(t)
	f.process(t, p, "Build", userGRNOf("member-sub").String())
	rec := f.do(t, "PUT", f.path("/products/"+p.Id+"/promotion"), `{"title":"Release","summary":"We ship it","introduction":"From notes to deploy."}`, f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = f.do(t, "PUT", f.path("/products/"+p.Id+"/publication"), `{"published":true}`, f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return decodeBody[apigen.Product](t, rec)
}

func TestStore_OnlyPublishedProductsAreListedAndRead(t *testing.T) {
	f := newProductFixture(t)
	hidden := f.make(t)
	shown := f.publish(t)

	rec := f.do(t, "GET", "/store/products", "", f.nobody)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	list := decodeBody[apigen.StoreProductList](t, rec).Products
	require.Len(t, list, 1)
	assert.Equal(t, shown.Id, list[0].Id)
	assert.Equal(t, "Release", list[0].Title)
	assert.Empty(t, list[0].Introduction, "the listing leaves the introduction out")

	rec = f.do(t, "GET", "/store/products?q=ship", "", f.nobody)
	assert.Len(t, decodeBody[apigen.StoreProductList](t, rec).Products, 1)
	rec = f.do(t, "GET", "/store/products?q=zebra", "", f.nobody)
	assert.Empty(t, decodeBody[apigen.StoreProductList](t, rec).Products)

	rec = f.do(t, "GET", "/store/products/"+shown.Id, "", f.nobody)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "From notes to deploy.", decodeBody[apigen.StoreProduct](t, rec).Introduction)
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", "/store/products/"+hidden.Id, "", f.nobody).Code, "an unpublished product is not there")
}

func TestStore_AnOrderIsPlacedForOneselfAnOrganizationOrABotAndNoOther(t *testing.T) {
	f := newProductFixture(t)
	p := f.publish(t)
	order := "/store/products/" + p.Id + "/orders"
	bot := "grn:acme/iam/bot/reviewer"
	f.store.bots[bot] = userGRNOf("member-sub").String()

	rec := f.do(t, "POST", order, `{"title":"A mug","request":"Blue","for":"me"}`, f.nobody)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	o := decodeBody[apigen.Order](t, rec)
	assert.Equal(t, apigen.OrderStateOpen, o.State)
	assert.Equal(t, apigen.OrderForMe, o.For)
	assert.Equal(t, f.slug, o.Maker)

	assert.Equal(t, http.StatusCreated, f.do(t, "POST", order, `{"title":"Mugs","for":"organization","subject":"`+f.slug+`"}`, f.admin).Code, "an administrator orders in the organization's name")
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", order, `{"title":"Mugs","for":"organization","subject":"`+f.slug+`"}`, f.member).Code, "a member holds no right to order for it")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", order, `{"title":"Mugs","for":"organization"}`, f.admin).Code, "an organization is named")

	assert.Equal(t, http.StatusCreated, f.do(t, "POST", order, `{"title":"Review","for":"bot","subject":"`+bot+`"}`, f.member).Code, "a bot of the caller")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", order, `{"title":"Review","for":"bot","subject":"`+bot+`"}`, f.admin).Code, "another person's bot")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", order, `{"title":" ","for":"me"}`, f.nobody).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", "/store/products/missing/orders", `{"title":"x","for":"me"}`, f.nobody).Code)
}

func TestStore_AnOrderIsDeliveredWhenItsItemIsDoneAndChangesReopenIt(t *testing.T) {
	f := newProductFixture(t)
	p := f.publish(t)
	rec := f.do(t, "POST", "/store/products/"+p.Id+"/orders", `{"title":"A mug","request":"Blue","for":"me"}`, f.nobody)
	o := decodeBody[apigen.Order](t, rec)

	// only the one who placed it reads it, and the maker's side reads it as received.
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", "/store/orders/"+o.Id, "", f.reader).Code)
	rec = f.do(t, "GET", "/store/orders/"+o.Id, "", f.nobody)
	require.Equal(t, http.StatusOK, rec.Code)
	detail := decodeBody[apigen.OrderDetail](t, rec)
	require.Len(t, detail.Steps, 1)
	assert.Equal(t, "Build", detail.Steps[0].Process)
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/products/"+p.Id+"/orders"), "", f.nobody).Code, "a stranger reads no received orders")
	rec = f.do(t, "GET", f.path("/products/"+p.Id+"/orders"), "", f.reader)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Len(t, decodeBody[apigen.OrderList](t, rec).Orders, 1)

	assert.Equal(t, http.StatusConflict, f.do(t, "POST", "/store/orders/"+o.Id+"/changes", `{"body":"Red"}`, f.nobody).Code, "nothing delivered to change yet")
	rec = f.do(t, "POST", "/store/orders/"+o.Id+"/messages", `{"body":"When?"}`, f.nobody)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/product-orders/"+o.Id+"/messages"), `{"body":"x"}`, f.reader).Code, "a reader does not write")
	rec = f.do(t, "POST", f.path("/product-orders/"+o.Id+"/messages"), `{"body":"Tomorrow"}`, f.member)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, apigen.OrderMessageSideMaker, decodeBody[apigen.OrderMessage](t, rec).Side)

	itemID := f.store.itemOf[o.Id]
	assert.Equal(t, http.StatusOK, f.do(t, "PATCH", f.path("/product-items/"+itemID), `{"title":"A mug","content":"A blue mug."}`, f.member).Code)
	require.Equal(t, http.StatusOK, f.do(t, "POST", f.path("/product-items/"+itemID+"/finish"), "", f.member).Code)

	rec = f.do(t, "GET", "/store/orders/"+o.Id, "", f.nobody)
	detail = decodeBody[apigen.OrderDetail](t, rec)
	assert.Equal(t, apigen.OrderStateDelivered, detail.Order.State)
	assert.Equal(t, "A blue mug.", detail.Order.Result)
	assert.Len(t, detail.Messages, 2)
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", "/store/orders/"+o.Id+"/withdrawal", "", f.nobody).Code, "a delivered order is not withdrawn")

	rec = f.do(t, "POST", "/store/orders/"+o.Id+"/changes", `{"body":"Make it red."}`, f.nobody)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, apigen.OrderStateOpen, decodeBody[apigen.Order](t, rec).State)
	board := decodeBody[apigen.ProductBoard](t, f.do(t, "GET", f.path("/products/"+p.Id+"/board"), "", f.reader))
	assert.Equal(t, apigen.ProductItemStateOpen, board.Items[0].State, "the item is open again")
}

func TestStore_AWithdrawnOrderTakesNoMoreWords(t *testing.T) {
	f := newProductFixture(t)
	p := f.publish(t)
	o := decodeBody[apigen.Order](t, f.do(t, "POST", "/store/products/"+p.Id+"/orders", `{"title":"A mug","for":"me"}`, f.nobody))

	rec := f.do(t, "POST", "/store/orders/"+o.Id+"/withdrawal", "", f.nobody)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, apigen.OrderStateWithdrawn, decodeBody[apigen.Order](t, rec).State)
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", "/store/orders/"+o.Id+"/messages", `{"body":"hi"}`, f.nobody).Code)

	rec = f.do(t, "GET", "/store/orders", "", f.nobody)
	assert.Len(t, decodeBody[apigen.OrderList](t, rec).Orders, 1)
	assert.Empty(t, decodeBody[apigen.OrderList](t, f.do(t, "GET", "/store/orders", "", f.reader)).Orders, "orders are the one who placed them's")
}

// TestStore_AnotherOrganizationReadsAndAnswersNoOrderOfThisOne holds the
// refusals between two organizations: a member of another organization
// holds every product action there and still reads, answers or lists
// nothing of this one, whether it asks through this organization's slug
// or through its own.
func TestStore_AnotherOrganizationReadsAndAnswersNoOrderOfThisOne(t *testing.T) {
	f := newProductFixture(t)
	p := f.publish(t)
	rec := f.do(t, "POST", "/store/products/"+p.Id+"/orders", `{"title":"A mug","request":"Blue","for":"me"}`, f.nobody)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	o := decodeBody[apigen.Order](t, rec)

	other := f.sessionCookieFor(t, "other-sub", "Other")
	theirs := createOrg(t, f.fixture, other, "globex")
	for _, action := range []string{org.ActionProductRead, org.ActionProductWork, org.ActionProductManage, org.ActionProductOrder} {
		f.allowed[permission{userGRNOf("other-sub"), action}] = true
	}
	own := "/orgs/" + theirs

	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", own+"/product-orders/"+o.Id, "", other).Code, "an order of another maker is not found")
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", own+"/product-orders/"+o.Id+"/messages", `{"body":"x"}`, other).Code, "nor answered")
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", own+"/products/"+p.Id+"/orders", "", other).Code, "nor listed through the product")
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/product-orders/"+o.Id), "", other).Code, "a non-member reads nothing here")
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/product-orders/"+o.Id+"/messages"), `{"body":"x"}`, other).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/products/"+p.Id+"/orders"), "", other).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", "/store/orders/"+o.Id, "", other).Code, "the orderer's own list is theirs alone")
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", "/store/orders/"+o.Id+"/withdrawal", "", other).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", "/store/orders/"+o.Id+"/messages", `{"body":"x"}`, other).Code)

	rec = f.do(t, "POST", "/store/products/"+p.Id+"/orders", `{"title":"Mugs","for":"organization","subject":"`+f.slug+`"}`, other)
	assert.NotEqual(t, http.StatusCreated, rec.Code, "no order in the name of an organization the caller is not in")
	assert.Equal(t, http.StatusCreated, f.do(t, "POST", "/store/products/"+p.Id+"/orders", `{"title":"Mugs","for":"organization","subject":"`+theirs+`"}`, other).Code, "an order in the caller's own organization's name")
}

func TestStore_AnUnpublishedProductTakesNoOrder(t *testing.T) {
	f := newProductFixture(t)
	p := f.make(t)
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", "/store/products/"+p.Id+"/orders", `{"title":"A mug","for":"me"}`, f.nobody).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", "/store/products/"+p.Id, "", f.nobody).Code)
}
