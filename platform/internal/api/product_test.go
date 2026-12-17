package api_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/product"
	"github.com/garamsh/garam/lib/grn"
)

// memoryProducts holds what the Postgres store holds, in the same
// terms, and moves items by the same rules (product.HandOn and
// product.Finish), so the routes are held against the store's contract.
// The store's own tests hold the contract against Postgres.
type memoryProducts struct {
	products    []*product.Product
	processes   []*product.Process
	items       []*product.Item
	known       map[string]bool
	orders      []*product.Order
	messages    map[string][]product.Message
	bots        map[string]string
	itemOf      map[string]string
	waitingFile map[string]waitingFile
	files       map[string][]keptFile
	// limits are the limits every organization set; the zero value is none.
	limits product.Limits
	// botMinutes is the time the bots of every organization have spent.
	botMinutes int
}

func (m *memoryProducts) id(kind string, n int) string { return kind + "-" + strconv.Itoa(n) }

func (m *memoryProducts) product(o grn.GRN, id string) (*product.Product, error) {
	for _, p := range m.products {
		if p.ID == id && p.Organization == o {
			return p, nil
		}
	}
	return nil, product.ErrNotFound
}

func (m *memoryProducts) process(id string) (*product.Process, error) {
	for _, p := range m.processes {
		if p.ID == id {
			return p, nil
		}
	}
	return nil, product.ErrProcessNotFound
}

func (m *memoryProducts) item(id string) (*product.Item, error) {
	for _, i := range m.items {
		if i.ID == id {
			return i, nil
		}
	}
	return nil, product.ErrItemNotFound
}

func (m *memoryProducts) Create(_ context.Context, o grn.GRN, d product.Draft) (product.Product, error) {
	p := &product.Product{ID: m.id("p", len(m.products)+1), Organization: o, Name: d.Name, Manager: d.Manager, CreatedAt: time.Unix(0, 0).UTC()}
	m.products = append(m.products, p)
	return *p, nil
}

func (m *memoryProducts) List(_ context.Context, o grn.GRN) ([]product.Product, error) {
	var out []product.Product
	for _, p := range m.products {
		if p.Organization == o {
			out = append(out, *p)
		}
	}
	return out, nil
}

func (m *memoryProducts) Get(_ context.Context, o grn.GRN, id string) (product.Product, error) {
	p, err := m.product(o, id)
	if err != nil {
		return product.Product{}, err
	}
	return *p, nil
}

func (m *memoryProducts) Change(_ context.Context, o grn.GRN, id string, d product.Draft) (product.Product, error) {
	p, err := m.product(o, id)
	if err != nil {
		return product.Product{}, err
	}
	p.Name, p.Manager = d.Name, d.Manager
	return *p, nil
}

func (m *memoryProducts) Promote(_ context.Context, o grn.GRN, id string, pr product.Promotion) (product.Product, error) {
	p, err := m.product(o, id)
	if err != nil {
		return product.Product{}, err
	}
	pr.HasImage = len(pr.Image) > 0
	p.Promotion = pr
	if p.Published && (pr.Title == "" || pr.Summary == "") {
		p.Published = false
	}
	return *p, nil
}

func (m *memoryProducts) Publish(_ context.Context, o grn.GRN, id string, on bool) (product.Product, error) {
	p, err := m.product(o, id)
	if err != nil {
		return product.Product{}, err
	}
	n := 0
	for _, x := range m.processes {
		if x.Product == id {
			n++
		}
	}
	if on && !product.Publishable(p.Promotion, n) {
		return product.Product{}, product.ErrNotPublishable
	}
	p.Published = on
	return *p, nil
}

func (m *memoryProducts) Remove(_ context.Context, o grn.GRN, id string) error {
	for i, p := range m.products {
		if p.ID == id && p.Organization == o {
			m.products = append(m.products[:i], m.products[i+1:]...)
			return nil
		}
	}
	return product.ErrNotFound
}

func (m *memoryProducts) Image(_ context.Context, o grn.GRN, id string) (string, []byte, error) {
	p, err := m.product(o, id)
	if err != nil || len(p.Promotion.Image) == 0 {
		return "", nil, product.ErrNotFound
	}
	return p.Promotion.ImageType, p.Promotion.Image, nil
}

func (m *memoryProducts) Resolves(_ context.Context, _ grn.GRN, who string) (bool, error) {
	return m.known[who], nil
}

func (m *memoryProducts) Acts(_ context.Context, who, party string, _ grn.GRN) (bool, error) {
	return who == party, nil
}

func (m *memoryProducts) ProcessParties(_ context.Context, o grn.GRN, id string) (string, string, error) {
	pr, err := m.process(id)
	if err != nil {
		return "", "", err
	}
	p, err := m.product(o, pr.Product)
	if err != nil {
		return "", "", product.ErrProcessNotFound
	}
	return p.Manager, pr.Owner, nil
}

func (m *memoryProducts) ItemParties(ctx context.Context, o grn.GRN, id string) (string, string, error) {
	i, err := m.item(id)
	if err != nil {
		return "", "", err
	}
	return m.ProcessParties(ctx, o, i.Process)
}

func (m *memoryProducts) Board(_ context.Context, o grn.GRN, id string) (product.Board, error) {
	p, err := m.product(o, id)
	if err != nil {
		return product.Board{}, err
	}
	b := product.Board{Product: *p}
	for _, x := range m.processes {
		if x.Product == id {
			b.Processes = append(b.Processes, *x)
		}
	}
	for _, i := range m.items {
		if i.Product == id {
			b.Items = append(b.Items, *i)
		}
	}
	return b, nil
}

func (m *memoryProducts) AddProcess(_ context.Context, o grn.GRN, pid string, d product.ProcessDraft) (product.Process, error) {
	if _, err := m.product(o, pid); err != nil {
		return product.Process{}, err
	}
	for _, n := range d.Next {
		if x, err := m.process(n); err != nil || x.Product != pid {
			return product.Process{}, product.ErrNext
		}
	}
	p := &product.Process{ID: m.id("x", len(m.processes)+1), Product: pid, Name: d.Name, Owner: d.Owner, Next: d.Next}
	m.processes = append(m.processes, p)
	return *p, nil
}

func (m *memoryProducts) ChangeProcess(_ context.Context, _ grn.GRN, id string, d product.ProcessDraft) (product.Process, error) {
	p, err := m.process(id)
	if err != nil {
		return product.Process{}, err
	}
	p.Name, p.Owner, p.Next = d.Name, d.Owner, d.Next
	return *p, nil
}

func (m *memoryProducts) RemoveProcess(_ context.Context, _ grn.GRN, id string) error {
	for _, i := range m.items {
		if i.Process == id {
			return product.ErrInUse
		}
	}
	for k, p := range m.processes {
		if p.ID == id {
			m.processes = append(m.processes[:k], m.processes[k+1:]...)
			return nil
		}
	}
	return product.ErrProcessNotFound
}

func (m *memoryProducts) AddItem(_ context.Context, _ grn.GRN, _ string, d product.ItemDraft) (product.Item, error) {
	pr, err := m.process(d.Process)
	if err != nil {
		return product.Item{}, err
	}
	i := &product.Item{
		ID: m.id("i", len(m.items)+1), Product: pr.Product, Process: d.Process, Title: d.Title, Content: d.Content,
		State: product.StateOpen, SubItems: []string{}, ChangedAt: time.Unix(0, 0).UTC(),
	}
	m.items = append(m.items, i)
	return *i, nil
}

func (m *memoryProducts) ChangeItem(_ context.Context, _ grn.GRN, id, title, content string) (product.Item, error) {
	i, err := m.item(id)
	if err != nil {
		return product.Item{}, err
	}
	if i.State == product.StateDone {
		return product.Item{}, product.ErrDone
	}
	i.Title, i.Content = title, content
	return *i, nil
}

func (m *memoryProducts) apply(c product.Change, id string) product.Item {
	for _, w := range c.Items {
		if kept, err := m.item(w.ID); err == nil {
			*kept = w
		} else {
			w := w
			m.items = append(m.items, &w)
		}
	}
	kept, _ := m.item(id)
	return *kept
}

func (m *memoryProducts) family(id string) (product.Family, error) {
	i, err := m.item(id)
	if err != nil {
		return product.Family{}, err
	}
	f := product.Family{Item: *i}
	if i.Parent != "" {
		parent, _ := m.item(i.Parent)
		f.Parent = *parent
		for _, s := range m.items {
			if s.Parent == i.Parent {
				f.Siblings = append(f.Siblings, *s)
			}
		}
	}
	return f, nil
}

func (m *memoryProducts) HandOn(_ context.Context, _ grn.GRN, by, id string, next []string) (product.Item, error) {
	f, err := m.family(id)
	if err != nil {
		return product.Item{}, err
	}
	from, _ := m.process(f.Item.Process)
	c, err := product.HandOn(f, by, *from, next, time.Unix(1, 0).UTC())
	if err != nil {
		return product.Item{}, err
	}
	return m.apply(c, id), nil
}

func (m *memoryProducts) Finish(_ context.Context, _ grn.GRN, by, id string) (product.Item, error) {
	f, err := m.family(id)
	if err != nil {
		return product.Item{}, err
	}
	at, _ := m.process(f.Item.Process)
	c, err := product.Finish(f, by, *at, time.Unix(1, 0).UTC())
	if err != nil {
		return product.Item{}, err
	}
	done := m.apply(c, id)
	m.deliver(done)
	return done, nil
}

type productFixture struct {
	*registrationFixture
	store *memoryProducts
}

func newProductFixture(t *testing.T) *productFixture {
	t.Helper()
	f := newRegistrationFixture(t)
	store := &memoryProducts{messages: map[string][]product.Message{}, bots: map[string]string{}, itemOf: map[string]string{}, waitingFile: map[string]waitingFile{}, files: map[string][]keptFile{}, known: map[string]bool{
		userGRNOf("member-sub").String(): true, userGRNOf("reader-sub").String(): true, userGRNOf("admin-sub").String(): true,
	}}
	f.server.WithProducts(store).WithMarket(store)
	for _, sub := range []string{"admin-sub", "member-sub", "reader-sub"} {
		f.allowed[permission{userGRNOf(sub), org.ActionProductRead}] = true
	}
	for _, sub := range []string{"admin-sub", "member-sub"} {
		f.allowed[permission{userGRNOf(sub), org.ActionProductWork}] = true
	}
	f.allowed[permission{userGRNOf("admin-sub"), org.ActionProductManage}] = true
	f.allowed[permission{userGRNOf("admin-sub"), org.ActionProductOrder}] = true
	f.answers(func(q policydecision.Question) (bool, error) { return f.allowed[permission{q.Subject, q.Action}], nil })
	return &productFixture{registrationFixture: f, store: store}
}

func (f *productFixture) make(t *testing.T) apigen.Product {
	t.Helper()
	rec := f.do(t, "POST", f.path("/products"), `{"name":"garam release","manager":"`+userGRNOf("member-sub").String()+`"}`, f.admin)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	return decodeBody[apigen.Product](t, rec)
}

func (f *productFixture) process(t *testing.T, p apigen.Product, name, owner string, next ...string) apigen.ProductProcess {
	t.Helper()
	body := `{"name":"` + name + `","owner":"` + owner + `","next":[`
	for i, n := range next {
		if i > 0 {
			body += ","
		}
		body += `"` + n + `"`
	}
	rec := f.do(t, "POST", f.path("/products/"+p.Id+"/processes"), body+`]}`, f.admin)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	return decodeBody[apigen.ProductProcess](t, rec)
}

func TestProducts_OnlyAnAdministratorMakesAndAMemberReads(t *testing.T) {
	f := newProductFixture(t)
	p := f.make(t)
	assert.Equal(t, "garam release", p.Name)
	assert.False(t, p.Published)

	body := `{"name":"Other","manager":"` + userGRNOf("member-sub").String() + `"}`
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/products"), body, f.member).Code, "a member makes none")
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/products"), body, f.nobody).Code, "a stranger makes none")
	rec := f.do(t, "POST", f.path("/products"), `{"name":"X","manager":"grn:acme/iam/user/stranger"}`, f.admin)
	assert.Equal(t, http.StatusBadRequest, rec.Code, "a manager the organization does not hold")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", f.path("/products"), `{"name":" ","manager":"`+userGRNOf("member-sub").String()+`"}`, f.admin).Code)

	rec = f.do(t, "GET", f.path("/products"), "", f.reader)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Len(t, decodeBody[apigen.ProductList](t, rec).Products, 1)
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/products"), "", f.nobody).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", f.path("/products/missing"), "", f.member).Code)

	rec = f.do(t, "PATCH", f.path("/products/"+p.Id), `{"name":"release","manager":"`+userGRNOf("admin-sub").String()+`"}`, f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "release", decodeBody[apigen.Product](t, rec).Name)
	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", f.path("/products/"+p.Id), "", f.admin).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", f.path("/products/"+p.Id), "", f.admin).Code)
}

func TestProducts_AnItemFlowsAlongTheBoardForItsOwnerAndTheManager(t *testing.T) {
	f := newProductFixture(t)
	p := f.make(t)
	admin, member := userGRNOf("admin-sub").String(), userGRNOf("member-sub").String()
	review := f.process(t, p, "Review", admin)
	plan := f.process(t, p, "Plan", member, review.Id)
	rec := f.do(t, "POST", f.path("/products/"+p.Id+"/processes"), `{"name":"X","owner":"`+member+`","next":["x-99"]}`, f.admin)
	assert.Equal(t, http.StatusBadRequest, rec.Code, "a next process of no product")

	rec = f.do(t, "POST", f.path("/product-items"), `{"process":"`+plan.Id+`","title":"0.1 scope"}`, f.member)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	item := decodeBody[apigen.ProductItem](t, rec)
	assert.Equal(t, apigen.ProductItemStateOpen, item.State)
	// a reader holds no permission to work the board, whoever owns the process.
	rec = f.do(t, "POST", f.path("/product-items"), `{"process":"`+review.Id+`","title":"x"}`, f.reader)
	assert.Equal(t, http.StatusForbidden, rec.Code)

	rec = f.do(t, "POST", f.path("/product-items/"+item.Id+"/hand-on"), `{"next":["`+plan.Id+`"]}`, f.member)
	assert.Equal(t, http.StatusBadRequest, rec.Code, "not a next process")
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.path("/product-items/"+item.Id+"/finish"), "", f.member).Code, "Plan is not final")
	rec = f.do(t, "POST", f.path("/product-items/"+item.Id+"/hand-on"), `{"next":["`+review.Id+`"]}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, review.Id, decodeBody[apigen.ProductItem](t, rec).Process)

	// the reader holds no work permission.
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/product-items/"+item.Id+"/finish"), "", f.reader).Code)
	rec = f.do(t, "POST", f.path("/product-items/"+item.Id+"/finish"), "", f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, apigen.ProductItemStateDone, decodeBody[apigen.ProductItem](t, rec).State)
	assert.Equal(t, http.StatusConflict, f.do(t, "PATCH", f.path("/product-items/"+item.Id), `{"title":"again"}`, f.admin).Code, "a done item is not changed")

	rec = f.do(t, "GET", f.path("/products/"+p.Id+"/board"), "", f.reader)
	require.Equal(t, http.StatusOK, rec.Code)
	board := decodeBody[apigen.ProductBoard](t, rec)
	assert.Len(t, board.Processes, 2)
	assert.Len(t, board.Items, 1)
	assert.Equal(t, http.StatusConflict, f.do(t, "DELETE", f.path("/product-processes/"+review.Id), "", f.admin).Code, "Review holds an item")
}

func TestProducts_PublishingNeedsAPromotionAndAProcess(t *testing.T) {
	f := newProductFixture(t)
	p := f.make(t)
	rec := f.do(t, "PUT", f.path("/products/"+p.Id+"/publication"), `{"published":true}`, f.admin)
	assert.Equal(t, http.StatusConflict, rec.Code, "nothing to show yet")

	rec = f.do(t, "PUT", f.path("/products/"+p.Id+"/promotion"), `{"title":"Release","summary":"We ship it","introduction":"From notes to deploy.","image":"data:image/svg+xml;base64,PHN2Zz4="}`, f.admin)
	assert.Equal(t, http.StatusBadRequest, rec.Code, "SVG is no cover")
	rec = f.do(t, "PUT", f.path("/products/"+p.Id+"/promotion"), `{"title":"Release","summary":"We ship it","introduction":"From notes to deploy.","image":"data:image/png;base64,iVBORw0KGgo="}`, f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.True(t, decodeBody[apigen.Product](t, rec).Promotion.HasImage)
	assert.Equal(t, http.StatusConflict, f.do(t, "PUT", f.path("/products/"+p.Id+"/publication"), `{"published":true}`, f.admin).Code, "no process yet")

	f.process(t, p, "Plan", userGRNOf("member-sub").String())
	rec = f.do(t, "PUT", f.path("/products/"+p.Id+"/publication"), `{"published":true}`, f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.True(t, decodeBody[apigen.Product](t, rec).Published)
	assert.Equal(t, http.StatusForbidden, f.do(t, "PUT", f.path("/products/"+p.Id+"/publication"), `{"published":false}`, f.member).Code)

	rec = f.do(t, "PUT", f.path("/products/"+p.Id+"/promotion"), `{"title":"","summary":"","introduction":""}`, f.admin)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.False(t, decodeBody[apigen.Product](t, rec).Published, "an emptied promotion unpublishes")

	rec = f.do(t, "GET", f.path("/products/"+p.Id+"/image"), "", f.member)
	assert.Equal(t, http.StatusNotFound, rec.Code, "the image went with the promotion")
}

// TestProducts_AMemberWhoNeitherManagesNorOwnsWorksNoItem holds the
// board's rule beside the permission: `iam:product.work` lets a member
// in, and only the manager, the process's owner and a manager of
// products work an item.
func TestProducts_AMemberWhoNeitherManagesNorOwnsWorksNoItem(t *testing.T) {
	f := newProductFixture(t)
	p := f.make(t)
	admin := userGRNOf("admin-sub").String()
	review := f.process(t, p, "Review", admin)
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRNOf(f.slug), userGRNOf("peer-sub"), org.RoleMember)))
	f.allowed[permission{userGRNOf("peer-sub"), org.ActionProductWork}] = true
	f.store.known[userGRNOf("peer-sub").String()] = true
	peer := f.sessionCookieFor(t, "peer-sub", "Peer")

	rec := f.do(t, "POST", f.path("/product-items"), `{"process":"`+review.Id+`","title":"x"}`, f.admin)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	item := decodeBody[apigen.ProductItem](t, rec)

	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/product-items"), `{"process":"`+review.Id+`","title":"y"}`, peer).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "PATCH", f.path("/product-items/"+item.Id), `{"title":"z"}`, peer).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/product-items/"+item.Id+"/finish"), "", peer).Code)
}
