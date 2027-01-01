package integration_test

import (
	"context"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/product"
	productpg "github.com/garamsh/garam-server/platform/internal/product/postgres"
)

// TestProductStore_AnItemFlowsAndSplitsAgainstTheSchema holds ADR-0266
// against the schema: a product keeps its processes in order, an item
// moves along them and splits into sub-items that join, a process that
// holds an item or is named as next is kept, and removing the product
// takes everything of it.
func TestProductStore_AnItemFlowsAndSplitsAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "prodflow")
	store := productpg.New(w.pool, keySpace(t, w.pool))
	owner := w.owner.String()

	ok, err := store.Resolves(ctx, w.org, owner)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = store.Resolves(ctx, w.org, grnOf("user", "stranger").String())
	require.NoError(t, err)
	assert.False(t, ok, "a stranger is none of the organization's")

	p, err := store.Create(ctx, w.org, product.Draft{Name: "garam release", Manager: owner})
	require.NoError(t, err)
	_, err = store.Get(ctx, grnOf("org", "someone-else"), p.ID)
	assert.ErrorIs(t, err, product.ErrNotFound, "another organization reads none")
	_, err = store.Get(ctx, w.org, "not-an-id")
	assert.ErrorIs(t, err, product.ErrNotFound)

	_, err = store.Publish(ctx, w.org, p.ID, true)
	assert.ErrorIs(t, err, product.ErrNotPublishable)

	deliver, err := store.AddProcess(ctx, w.org, p.ID, product.ProcessDraft{Name: "Deliver", Owner: owner})
	require.NoError(t, err)
	_, err = store.AddProcess(ctx, w.org, p.ID, product.ProcessDraft{Name: "Bad", Owner: owner, Next: []string{grnOf("x", "y").String()}})
	assert.ErrorIs(t, err, product.ErrNext)
	build, err := store.AddProcess(ctx, w.org, p.ID, product.ProcessDraft{Name: "Build", Owner: owner, Next: []string{deliver.ID}})
	require.NoError(t, err)
	test, err := store.AddProcess(ctx, w.org, p.ID, product.ProcessDraft{Name: "Test", Owner: owner, Next: []string{deliver.ID}})
	require.NoError(t, err)
	plan, err := store.AddProcess(ctx, w.org, p.ID, product.ProcessDraft{Name: "Plan", Owner: owner, Next: []string{build.ID, test.ID}})
	require.NoError(t, err)
	_, err = store.ChangeProcess(ctx, w.org, plan.ID, product.ProcessDraft{Name: "Plan", Owner: owner, Next: []string{plan.ID}})
	assert.ErrorIs(t, err, product.ErrNext, "a process is not its own next")

	_, err = store.Promote(ctx, w.org, p.ID, product.Promotion{Title: "Release", Summary: "We ship it"})
	require.NoError(t, err)
	p, err = store.Publish(ctx, w.org, p.ID, true)
	require.NoError(t, err)
	assert.True(t, p.Published)
	assert.Equal(t, 4, p.Processes)

	item, err := store.AddItem(ctx, w.org, owner, product.ItemDraft{Process: plan.ID, Title: "0.1", Content: "scope"})
	require.NoError(t, err)
	_, err = store.Finish(ctx, w.org, owner, item.ID)
	assert.ErrorIs(t, err, product.ErrNotFinal)
	_, err = store.HandOn(ctx, w.org, owner, item.ID, []string{deliver.ID})
	assert.ErrorIs(t, err, product.ErrNotNext)
	parent, err := store.HandOn(ctx, w.org, owner, item.ID, []string{build.ID, test.ID})
	require.NoError(t, err)
	assert.Equal(t, product.StateWaiting, parent.State)
	_, err = store.HandOn(ctx, w.org, owner, item.ID, []string{build.ID})
	assert.ErrorIs(t, err, product.ErrWaiting)

	board, err := store.Board(ctx, w.org, p.ID)
	require.NoError(t, err)
	require.Len(t, board.Items, 3)
	var subs []product.Item
	for _, i := range board.Items {
		if i.Parent == item.ID {
			subs = append(subs, i)
		}
	}
	require.Len(t, subs, 2)
	assert.Len(t, board.Items[0].SubItems, 2)

	for _, s := range subs {
		_, err = store.HandOn(ctx, w.org, owner, s.ID, []string{deliver.ID})
		require.NoError(t, err)
	}
	for k, s := range subs {
		done, err := store.Finish(ctx, w.org, owner, s.ID)
		require.NoError(t, err)
		assert.Equal(t, product.StateDone, done.State)
		joined, err := store.Board(ctx, w.org, p.ID)
		require.NoError(t, err)
		want := product.StateWaiting
		if k == 1 {
			want = product.StateOpen
		}
		assert.Equal(t, want, joined.Items[0].State, "the parent opens again with the last sub-item")
	}

	assert.ErrorIs(t, store.RemoveProcess(ctx, w.org, deliver.ID), product.ErrInUse, "it is next of others and holds items")
	assert.ErrorIs(t, store.RemoveProcess(ctx, w.org, plan.ID), product.ErrInUse, "it holds the parent")

	// another organization reaches nothing of this one through any of the
	// store's operations, whatever identifier it holds.
	elsewhere := grnOf("org", "someone-else")
	_, err = store.Board(ctx, elsewhere, p.ID)
	assert.ErrorIs(t, err, product.ErrNotFound)
	_, err = store.Change(ctx, elsewhere, p.ID, product.Draft{Name: "x", Manager: owner})
	assert.ErrorIs(t, err, product.ErrNotFound)
	_, err = store.Promote(ctx, elsewhere, p.ID, product.Promotion{})
	assert.ErrorIs(t, err, product.ErrNotFound)
	_, err = store.Publish(ctx, elsewhere, p.ID, false)
	assert.ErrorIs(t, err, product.ErrNotFound)
	_, _, err = store.Image(ctx, elsewhere, p.ID)
	assert.ErrorIs(t, err, product.ErrNotFound)
	_, _, err = store.ProcessParties(ctx, elsewhere, plan.ID)
	assert.ErrorIs(t, err, product.ErrProcessNotFound)
	_, _, err = store.ItemParties(ctx, elsewhere, item.ID)
	assert.ErrorIs(t, err, product.ErrItemNotFound)
	_, err = store.ChangeProcess(ctx, elsewhere, plan.ID, product.ProcessDraft{Name: "Plan", Owner: owner})
	assert.ErrorIs(t, err, product.ErrProcessNotFound)
	assert.ErrorIs(t, store.RemoveProcess(ctx, elsewhere, plan.ID), product.ErrProcessNotFound)
	_, err = store.AddProcess(ctx, elsewhere, p.ID, product.ProcessDraft{Name: "Mine", Owner: owner})
	assert.ErrorIs(t, err, product.ErrNotFound)
	_, err = store.AddItem(ctx, elsewhere, owner, product.ItemDraft{Process: plan.ID, Title: "x"})
	assert.ErrorIs(t, err, product.ErrProcessNotFound)
	_, err = store.ChangeItem(ctx, elsewhere, item.ID, "x", "y")
	assert.ErrorIs(t, err, product.ErrItemNotFound)
	_, err = store.HandOn(ctx, elsewhere, owner, item.ID, []string{deliver.ID})
	assert.ErrorIs(t, err, product.ErrItemNotFound)
	_, err = store.Finish(ctx, elsewhere, owner, subs[0].ID)
	assert.ErrorIs(t, err, product.ErrItemNotFound)
	assert.ErrorIs(t, store.Remove(ctx, elsewhere, p.ID), product.ErrNotFound)
	_, err = store.Get(ctx, w.org, p.ID)
	require.NoError(t, err, "and nothing of it was taken")

	require.NoError(t, store.Remove(ctx, w.org, p.ID))
	_, err = store.Board(ctx, w.org, p.ID)
	assert.ErrorIs(t, err, product.ErrNotFound)
	var n int
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT count(*) FROM product_items WHERE product_id = $1::uuid`, p.ID).Scan(&n))
	assert.Zero(t, n, "its items went with it")
}

func TestProductStore_ACoverIsKeptAsItsBytes(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "prodcover")
	store := productpg.New(w.pool, keySpace(t, w.pool))
	p, err := store.Create(ctx, w.org, product.Draft{Name: "Weekly report", Manager: w.owner.String()})
	require.NoError(t, err)
	_, _, err = store.Image(ctx, w.org, p.ID)
	assert.ErrorIs(t, err, product.ErrNotFound)
	kind, data, err := product.ImageFromDataURL("data:image/png;base64,iVBORw0KGgo=")
	require.NoError(t, err)
	p, err = store.Promote(ctx, w.org, p.ID, product.Promotion{Title: "Report", Summary: "One page", ImageType: kind, Image: data})
	require.NoError(t, err)
	assert.True(t, p.Promotion.HasImage)
	gotKind, got, err := store.Image(ctx, w.org, p.ID)
	require.NoError(t, err)
	assert.Equal(t, "image/png", gotKind)
	assert.Equal(t, data, got)
	p, err = store.Promote(ctx, w.org, p.ID, product.Promotion{})
	require.NoError(t, err)
	assert.False(t, p.Promotion.HasImage)
}

// peopleWhoOrder gives each an account, under whose key an order's words
// are.
func peopleWhoOrder(t *testing.T, p *pgxpool.Pool, people ...string) {
	t.Helper()
	for _, who := range people {
		execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, 'orderer', now(), now())`, who)
	}
}

// TestStoreOrders_AnOrderIsPlacedDeliveredAndReopenedAgainstTheSchema
// holds ADR-0267 against the schema: only a published product is
// offered and ordered, an order enters the product's first process as
// an item, finishing the item delivers the order with the item's
// content, asking for changes reopens both, and the orderer keeps the
// order after the maker removes the product.
func TestStoreOrders_AnOrderIsPlacedDeliveredAndReopenedAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "storeorders")
	store := productpg.New(w.pool, keySpace(t, w.pool))
	maker := w.owner.String()
	orderer := grnOf("user", "orderer").String()
	peopleWhoOrder(t, w.pool, orderer)

	p, err := store.Create(ctx, w.org, product.Draft{Name: "mugs", Manager: maker})
	require.NoError(t, err)
	_, err = store.Offered(ctx, p.ID)
	assert.ErrorIs(t, err, product.ErrNotFound, "an unpublished product is not offered")
	_, err = store.Place(ctx, p.ID, orderer, product.OrderDraft{Title: "A mug", For: product.ForMe}, orderer)
	assert.ErrorIs(t, err, product.ErrNotFound, "nor ordered")

	last, err := store.AddProcess(ctx, w.org, p.ID, product.ProcessDraft{Name: "Ship", Owner: maker})
	require.NoError(t, err)
	first, err := store.AddProcess(ctx, w.org, p.ID, product.ProcessDraft{Name: "Make", Owner: maker, Next: []string{last.ID}})
	require.NoError(t, err)
	_, err = store.Promote(ctx, w.org, p.ID, product.Promotion{Title: "Blue mugs", Summary: "Made to order"})
	require.NoError(t, err)
	_, err = store.Publish(ctx, w.org, p.ID, true)
	require.NoError(t, err)

	found, err := store.Catalogue(ctx, "blue", "", 10)
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, w.org, found[0].Organization)
	none, err := store.Catalogue(ctx, "zebra", "", 10)
	require.NoError(t, err)
	assert.Empty(t, none)

	o, err := store.Place(ctx, p.ID, orderer, product.OrderDraft{Title: "A mug", Request: "Blue", For: product.ForMe}, orderer)
	require.NoError(t, err)
	assert.Equal(t, product.OrderOpen, o.State)
	assert.Equal(t, w.org, o.Maker)
	received, err := store.Received(ctx, w.org, p.ID)
	require.NoError(t, err)
	require.Len(t, received, 1)

	board, err := store.Board(ctx, w.org, p.ID)
	require.NoError(t, err)
	require.Len(t, board.Items, 1)
	item := board.Items[0]
	assert.Equal(t, first.ID, item.Process, "the order enters the first process, which no other names")
	assert.Equal(t, "Blue", item.Content)

	_, err = store.AskChanges(ctx, o.ID, orderer, "Red")
	assert.ErrorIs(t, err, product.ErrOrderOpen)
	_, err = store.ChangeItem(ctx, w.org, item.ID, "A mug", "A blue mug.")
	require.NoError(t, err)
	_, err = store.HandOn(ctx, w.org, maker, item.ID, []string{last.ID})
	require.NoError(t, err)
	_, err = store.Finish(ctx, w.org, maker, item.ID)
	require.NoError(t, err)

	o, err = store.Order(ctx, o.ID)
	require.NoError(t, err)
	assert.Equal(t, product.OrderDelivered, o.State)
	assert.Equal(t, "A blue mug.", o.Result)
	assert.False(t, o.DeliveredAt.IsZero())
	steps, err := store.Steps(ctx, o.ID)
	require.NoError(t, err)
	names := []string{}
	for _, s := range steps {
		names = append(names, s.Process)
	}
	assert.Equal(t, []string{"Make", "Ship"}, names)
	_, err = store.Withdraw(ctx, o.ID)
	assert.ErrorIs(t, err, product.ErrOrderDone)

	_, err = store.Say(ctx, o.ID, product.Message{Author: maker, Side: product.Maker, Kind: product.KindMessage, Body: "Here it is."})
	require.NoError(t, err)
	o, err = store.AskChanges(ctx, o.ID, orderer, "Make it red.")
	require.NoError(t, err)
	assert.Equal(t, product.OrderOpen, o.State)
	board, err = store.Board(ctx, w.org, p.ID)
	require.NoError(t, err)
	assert.Equal(t, product.StateOpen, board.Items[0].State, "the item is open again, where it was done")
	messages, err := store.Messages(ctx, o.ID)
	require.NoError(t, err)
	require.Len(t, messages, 2)
	assert.Equal(t, product.KindChange, messages[1].Kind)

	w2, err := store.Withdraw(ctx, o.ID)
	require.NoError(t, err)
	assert.Equal(t, product.OrderWithdrawn, w2.State)
	_, err = store.Say(ctx, o.ID, product.Message{Author: orderer, Side: product.Orderer, Kind: product.KindMessage, Body: "Never mind."})
	assert.ErrorIs(t, err, product.ErrOrderClosed)

	require.NoError(t, store.Remove(ctx, w.org, p.ID))
	kept, err := store.Placed(ctx, orderer)
	require.NoError(t, err)
	require.Len(t, kept, 1)
	assert.Empty(t, kept[0].Product, "the order outlives the product")
	assert.Equal(t, "mugs", kept[0].ProductName)
}

// TestProductStore_APromotionClearedWhilePublishingLeavesNoPublishedProductUntitled
// holds the lock Publish takes: a title cleared at the same time either
// lands first and refuses the publication, or lands after it and hides
// the product, so a published product is never left without a title.
func TestProductStore_APromotionClearedWhilePublishingLeavesNoPublishedProductUntitled(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "prodrace")
	store := productpg.New(w.pool, keySpace(t, w.pool))
	owner := w.owner.String()
	p, err := store.Create(ctx, w.org, product.Draft{Name: "garam release", Manager: owner})
	require.NoError(t, err)
	_, err = store.AddProcess(ctx, w.org, p.ID, product.ProcessDraft{Name: "Build", Owner: owner})
	require.NoError(t, err)

	for range 25 {
		_, err = store.Promote(ctx, w.org, p.ID, product.Promotion{Title: "Release", Summary: "We ship it"})
		require.NoError(t, err)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = store.Publish(ctx, w.org, p.ID, true)
		}()
		go func() {
			defer wg.Done()
			_, _ = store.Promote(ctx, w.org, p.ID, product.Promotion{})
		}()
		wg.Wait()
		got, err := store.Get(ctx, w.org, p.ID)
		require.NoError(t, err)
		require.False(t, got.Published, "a product without a title is not published")
	}
}

// TestProductStore_FilesTurnsKindAndMakerCountsHoldAgainstTheSchema holds
// ADR-0275 against the schema: a kind filters the catalogue, a staged
// file is attached to the order it is placed with and to no other, a
// result file is kept and removed while a document is not, an order's
// turn follows the last line, and the files go with the order.
func TestProductStore_FilesTurnsKindAndMakerCountsHoldAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "prodfiles")
	store := productpg.New(w.pool, keySpace(t, w.pool))
	maker := w.owner.String()
	orderer := "grn:root/iam/user/orderer"
	peopleWhoOrder(t, w.pool, orderer, "grn:root/iam/user/other")

	p, err := store.Create(ctx, w.org, product.Draft{Name: "mugs", Manager: maker})
	require.NoError(t, err)
	_, err = store.AddProcess(ctx, w.org, p.ID, product.ProcessDraft{Name: "Make", Owner: maker})
	require.NoError(t, err)
	_, err = store.Promote(ctx, w.org, p.ID, product.Promotion{Title: "Blue mugs", Summary: "Made to order", Kind: product.KindDesign, DurationHours: 72})
	require.NoError(t, err)
	_, err = store.Publish(ctx, w.org, p.ID, true)
	require.NoError(t, err)

	design, err := store.Catalogue(ctx, "", product.KindDesign, 10)
	require.NoError(t, err)
	require.Len(t, design, 1)
	assert.Equal(t, 72, design[0].Promotion.DurationHours)
	code, err := store.Catalogue(ctx, "", product.KindCode, 10)
	require.NoError(t, err)
	assert.Empty(t, code)

	offered, err := store.Offered(ctx, p.ID)
	require.NoError(t, err)
	require.Len(t, offered.Chain, 1)
	assert.Equal(t, "Make", offered.Chain[0].Name)
	assert.Equal(t, 1, offered.Maker.Products)
	assert.GreaterOrEqual(t, offered.Maker.People, 1)

	up, err := store.Upload(ctx, orderer, product.Upload{Name: "brief.txt", MediaType: "text/plain", Data: []byte("blue")})
	require.NoError(t, err)
	_, err = store.Place(ctx, p.ID, "grn:root/iam/user/other", product.OrderDraft{Title: "x", For: product.ForMe, Files: []string{up.ID}}, "grn:root/iam/user/other")
	assert.ErrorIs(t, err, product.ErrFileNotFound, "another person's waiting file is not attached")
	o, err := store.Place(ctx, p.ID, orderer, product.OrderDraft{Title: "A mug", For: product.ForMe, Files: []string{up.ID}}, orderer)
	require.NoError(t, err)
	assert.Equal(t, product.TurnMaker, o.Turn)
	files, err := store.Files(ctx, o.ID)
	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.Equal(t, product.Attachment, files[0].Role)
	_, data, err := store.File(ctx, o.ID, up.ID)
	require.NoError(t, err)
	assert.Equal(t, []byte("blue"), data)
	_, err = store.Place(ctx, p.ID, orderer, product.OrderDraft{Title: "Again", For: product.ForMe, Files: []string{up.ID}}, orderer)
	assert.ErrorIs(t, err, product.ErrFileNotFound, "a file is attached to one order only")

	res, err := store.AddResult(ctx, o.ID, product.Upload{Name: "a.png", MediaType: "image/png", Data: []byte("png")})
	require.NoError(t, err)
	assert.ErrorIs(t, store.RemoveResult(ctx, o.ID, up.ID), product.ErrFileKept)
	require.NoError(t, store.RemoveResult(ctx, o.ID, res.ID))
	assert.ErrorIs(t, store.RemoveResult(ctx, o.ID, res.ID), product.ErrFileNotFound)

	_, err = store.Say(ctx, o.ID, product.Message{Author: maker, Side: product.Maker, Kind: product.KindMessage, Body: "Which blue?"})
	require.NoError(t, err)
	o, err = store.Order(ctx, o.ID)
	require.NoError(t, err)
	assert.Equal(t, product.TurnOrderer, o.Turn)
	o, err = store.Withdraw(ctx, o.ID)
	require.NoError(t, err)
	assert.Equal(t, product.TurnNone, o.Turn)
	_, err = store.AddResult(ctx, o.ID, product.Upload{Name: "late.png", MediaType: "image/png", Data: []byte("x")})
	assert.ErrorIs(t, err, product.ErrOrderClosed)

	require.NoError(t, store.Remove(ctx, w.org, p.ID))
	kept, err := store.Files(ctx, o.ID)
	require.NoError(t, err)
	assert.Len(t, kept, 1, "the order outlives the product and keeps its documents")
}

// TestProductStore_AnOrderIsRefusedPastTheLimitsTheMakerSet holds
// ADR-0284 against the schema: a maker that set no limit takes every
// order, the orders its products received this month are counted on the
// limit it sets, and one person's orders of the last day against it are
// counted on the other.
func TestProductStore_AnOrderIsRefusedPastTheLimitsTheMakerSet(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "prodlimit")
	store := productpg.New(w.pool, keySpace(t, w.pool))
	maker := w.owner.String()
	one, three := 1, 3

	p, err := store.Create(ctx, w.org, product.Draft{Name: "mugs", Manager: maker})
	require.NoError(t, err)
	_, err = store.AddProcess(ctx, w.org, p.ID, product.ProcessDraft{Name: "Make", Owner: maker})
	require.NoError(t, err)
	_, err = store.Promote(ctx, w.org, p.ID, product.Promotion{Title: "Blue mugs", Summary: "Made to order"})
	require.NoError(t, err)
	_, err = store.Publish(ctx, w.org, p.ID, true)
	require.NoError(t, err)
	place := func(by string) error {
		_, err := store.Place(ctx, p.ID, by, product.OrderDraft{Title: "A mug", For: product.ForMe}, by)
		return err
	}

	use, err := store.Usage(ctx, w.org)
	require.NoError(t, err)
	assert.Equal(t, product.Limits{}, use.Limits, "an organization starts with no limit")
	late := "grn:root/iam/user/late"
	peopleWhoOrder(t, w.pool, late, "grn:root/iam/user/next", "grn:root/iam/user/fresh")
	for i := 0; i < 40; i++ {
		require.NoError(t, place(late), "no limit takes every order, one person's included")
	}

	require.NoError(t, store.SetLimits(ctx, w.org, product.Limits{PerMonth: &three}))
	assert.ErrorIs(t, place("grn:root/iam/user/next"), product.ErrReceiveLimit, "the month already holds 40")
	use, err = store.Usage(ctx, w.org)
	require.NoError(t, err)
	assert.Equal(t, 3, *use.Limits.PerMonth)
	assert.Equal(t, 40, use.Received)

	require.NoError(t, store.SetLimits(ctx, w.org, product.Limits{PerPersonPerDay: &one}))
	assert.ErrorIs(t, place(late), product.ErrPlaceLimit, "the person placed more than one today")
	require.NoError(t, place("grn:root/iam/user/fresh"), "the person's limit is the person's")
	assert.ErrorIs(t, place("grn:root/iam/user/fresh"), product.ErrPlaceLimit)

	bad := 0
	assert.ErrorIs(t, store.SetLimits(ctx, w.org, product.Limits{PerMonth: &bad}), product.ErrLimitValue)
	require.NoError(t, store.SetLimits(ctx, w.org, product.Limits{}))
	require.NoError(t, place(late), "removing the limits takes orders again")
}

// TestProductStore_ABotsTimeOnAnOrderIsCountedAndLimited holds ADR-0284
// against the schema: the time an order's item spends at a process a bot
// of the maker owns is counted inside the calendar month, once for each
// stay, and a maker that set a limit of hours refuses orders at it.
func TestProductStore_ABotsTimeOnAnOrderIsCountedAndLimited(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "prodbottime")
	store := productpg.New(w.pool, keySpace(t, w.pool))
	maker := w.owner.String()
	bot := grnOf("bot", "maker-bot").String()
	_, err := w.pool.Exec(ctx, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version) VALUES ($1, $2, $3, 'Bot', 'active', 'on_this_pc', 'Makes.', 1)`, bot, w.org.String(), maker)
	require.NoError(t, err)

	p, err := store.Create(ctx, w.org, product.Draft{Name: "mugs", Manager: maker})
	require.NoError(t, err)
	botProc, err := store.AddProcess(ctx, w.org, p.ID, product.ProcessDraft{Name: "Make", Owner: bot})
	require.NoError(t, err)
	humanProc, err := store.AddProcess(ctx, w.org, p.ID, product.ProcessDraft{Name: "Check", Owner: maker})
	require.NoError(t, err)
	_, err = store.Promote(ctx, w.org, p.ID, product.Promotion{Title: "Blue mugs", Summary: "Made to order"})
	require.NoError(t, err)
	_, err = store.Publish(ctx, w.org, p.ID, true)
	require.NoError(t, err)
	by := "grn:root/iam/user/orderer"
	peopleWhoOrder(t, w.pool, by)
	place := func() error {
		_, err := store.Place(ctx, p.ID, by, product.OrderDraft{Title: "A mug", For: product.ForMe}, by)
		return err
	}
	require.NoError(t, place())

	// The item reached the bot's process two hours before the month began,
	// left it an hour into the month, came back two hours in and left at
	// four: 60 + 120 minutes inside the month, the rest not counted.
	_, err = w.pool.Exec(ctx, `
WITH ms AS (SELECT date_trunc('month', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC' AS t),
     it AS (SELECT item_id AS id FROM store_orders WHERE maker_org_grn = $1 LIMIT 1),
     first AS (UPDATE product_moves SET moved_at = (SELECT t FROM ms) - interval '2 hours' WHERE item_id = (SELECT id FROM it))
INSERT INTO product_moves (item_id, from_process, to_processes, actor_grn, moved_at)
SELECT (SELECT id FROM it), $2::uuid, ARRAY[$3::uuid], $4, (SELECT t FROM ms) + interval '1 hour'
UNION ALL SELECT (SELECT id FROM it), $3::uuid, ARRAY[$2::uuid], $4, (SELECT t FROM ms) + interval '2 hours'
UNION ALL SELECT (SELECT id FROM it), $2::uuid, ARRAY[$3::uuid], $4, (SELECT t FROM ms) + interval '4 hours'`,
		w.org.String(), botProc.ID, humanProc.ID, maker)
	require.NoError(t, err)

	use, err := store.Usage(ctx, w.org)
	require.NoError(t, err)
	assert.Equal(t, 180, use.BotMinutes)

	three, four := 3, 4
	require.NoError(t, store.SetLimits(ctx, w.org, product.Limits{BotHoursPerMonth: &three}))
	assert.ErrorIs(t, place(), product.ErrBotTimeLimit, "three hours are spent")
	require.NoError(t, store.SetLimits(ctx, w.org, product.Limits{BotHoursPerMonth: &four}))
	require.NoError(t, place(), "a fourth hour is left")
	require.NoError(t, store.SetLimits(ctx, w.org, product.Limits{}))
}

// TestProductStore_ABotsStayEndsAtAMoveAtTheSameInstantAndAtADoneItem holds
// the reading of a stay against two records the moves can hold: a move at
// the very instant that reached the bot's process leaves it, and a move
// that leaves another process does not, so only a done item's last change
// ends that stay. Neither runs to now().
func TestProductStore_ABotsStayEndsAtAMoveAtTheSameInstantAndAtADoneItem(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "prodbotties")
	store := productpg.New(w.pool, keySpace(t, w.pool))
	maker := w.owner.String()
	bot := grnOf("bot", "maker-bot").String()
	_, err := w.pool.Exec(ctx, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version) VALUES ($1, $2, $3, 'Bot', 'active', 'on_this_pc', 'Makes.', 1)`, bot, w.org.String(), maker)
	require.NoError(t, err)
	p, err := store.Create(ctx, w.org, product.Draft{Name: "mugs", Manager: maker})
	require.NoError(t, err)
	botProc, err := store.AddProcess(ctx, w.org, p.ID, product.ProcessDraft{Name: "Make", Owner: bot})
	require.NoError(t, err)
	humanProc, err := store.AddProcess(ctx, w.org, p.ID, product.ProcessDraft{Name: "Check", Owner: maker})
	require.NoError(t, err)
	_, err = store.Promote(ctx, w.org, p.ID, product.Promotion{Title: "Blue mugs", Summary: "Made to order"})
	require.NoError(t, err)
	_, err = store.Publish(ctx, w.org, p.ID, true)
	require.NoError(t, err)
	by := "grn:root/iam/user/orderer"
	peopleWhoOrder(t, w.pool, by)
	_, err = store.Place(ctx, p.ID, by, product.OrderDraft{Title: "A mug", For: product.ForMe}, by)
	require.NoError(t, err)

	// Reached the bot's process at one hour and left it at the same
	// instant: no time. Reached it again at two hours, then a move out of
	// the human's process, which the item was never at, at three; the item
	// is done and last changed at five hours: 180 minutes.
	_, err = w.pool.Exec(ctx, `
WITH ms AS (SELECT date_trunc('month', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC' AS t),
     it AS (SELECT item_id AS id FROM store_orders WHERE maker_org_grn = $1 LIMIT 1),
     first AS (UPDATE product_moves SET moved_at = (SELECT t FROM ms) + interval '1 hour' WHERE item_id = (SELECT id FROM it)),
     done AS (UPDATE product_items SET state = 'done', changed_at = (SELECT t FROM ms) + interval '5 hours' WHERE id = (SELECT id FROM it))
INSERT INTO product_moves (item_id, from_process, to_processes, actor_grn, moved_at)
SELECT (SELECT id FROM it), $2::uuid, ARRAY[$3::uuid], $4, (SELECT t FROM ms) + interval '1 hour'
UNION ALL SELECT (SELECT id FROM it), $3::uuid, ARRAY[$2::uuid], $4, (SELECT t FROM ms) + interval '2 hours'
UNION ALL SELECT (SELECT id FROM it), $3::uuid, ARRAY[$3::uuid], $4, (SELECT t FROM ms) + interval '3 hours'`,
		w.org.String(), botProc.ID, humanProc.ID, maker)
	require.NoError(t, err)

	use, err := store.Usage(ctx, w.org)
	require.NoError(t, err)
	assert.Equal(t, 180, use.BotMinutes)
}
