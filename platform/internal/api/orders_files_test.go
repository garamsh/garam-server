package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/product"
)

func TestStore_AKindAndADurationAreWrittenFilteredAndRead(t *testing.T) {
	f := newProductFixture(t)
	p := f.make(t)
	f.process(t, p, "Build", userGRNOf("member-sub").String())
	rec := f.do(t, "PUT", f.path("/products/"+p.Id+"/promotion"), `{"title":"Release","summary":"We ship it","introduction":"x","kind":"code","durationHours":72}`, f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.Product](t, rec)
	assert.Equal(t, apigen.Code, got.Promotion.Kind)
	assert.Equal(t, 72, got.Promotion.DurationHours)
	require.Equal(t, http.StatusOK, f.do(t, "PUT", f.path("/products/"+p.Id+"/publication"), `{"published":true}`, f.admin).Code)

	one := decodeBody[apigen.StoreProduct](t, f.do(t, "GET", "/store/products/"+p.Id, "", f.nobody))
	assert.Equal(t, apigen.Code, one.Kind)
	assert.Equal(t, 72, one.DurationHours)

	list := func(q string) int {
		rec := f.do(t, "GET", "/store/products"+q, "", f.nobody)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return len(decodeBody[apigen.StoreProductList](t, rec).Products)
	}
	assert.Equal(t, 1, list("?kind=code"))
	assert.Equal(t, 0, list("?kind=design"))
	assert.Equal(t, 1, list(""))
	assert.Equal(t, http.StatusBadRequest, f.do(t, "GET", "/store/products?kind=food", "", f.nobody).Code, "a kind that is none of them")
}

func TestStore_APromotionRefusesAnUnknownKindAndAnImpossibleDuration(t *testing.T) {
	f := newProductFixture(t)
	p := f.make(t)
	put := func(extra string) int {
		return f.do(t, "PUT", f.path("/products/"+p.Id+"/promotion"), `{"title":"T","summary":"S","introduction":"x"`+extra+`}`, f.admin).Code
	}
	assert.Equal(t, http.StatusBadRequest, put(`,"kind":"food"`))
	assert.Equal(t, http.StatusBadRequest, put(`,"durationHours":-1`))
	assert.Equal(t, http.StatusBadRequest, put(`,"durationHours":8761`))
	assert.Equal(t, http.StatusOK, put(``), "neither is required: other and none stated")
	assert.Equal(t, http.StatusForbidden, f.do(t, "PUT", f.path("/products/"+p.Id+"/promotion"), `{"title":"T","summary":"S","introduction":"x","kind":"code"}`, f.nobody).Code, "a person outside the organization writes none")
}

func TestStore_AProductPageReadHoldsHowItIsMadeAndWhoMakesIt(t *testing.T) {
	f := newProductFixture(t)
	p := f.publish(t)
	one := decodeBody[apigen.StoreProduct](t, f.do(t, "GET", "/store/products/"+p.Id, "", f.nobody))
	require.NotNil(t, one.Chain)
	require.Len(t, *one.Chain, 1)
	assert.Equal(t, "Build", (*one.Chain)[0].Name)
	require.NotNil(t, one.Maker)
	assert.Equal(t, apigen.StoreMaker{Products: 1, People: 3, Bots: 2}, *one.Maker)

	list := decodeBody[apigen.StoreProductList](t, f.do(t, "GET", "/store/products", "", f.nobody))
	require.Len(t, list.Products, 1)
	assert.Nil(t, list.Products[0].Chain, "a listing leaves the chain to the product's own read")
	assert.Nil(t, list.Products[0].Maker)
}

func TestStore_AnOrdersTurnFollowsWhoSpokeLastAndEndsWhenItIsDone(t *testing.T) {
	f := newProductFixture(t)
	p := f.publish(t)
	rec := f.do(t, "POST", "/store/products/"+p.Id+"/orders", `{"title":"A mug","for":"me"}`, f.nobody)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	o := decodeBody[apigen.Order](t, rec)
	assert.Equal(t, apigen.OrderTurnMaker, o.Turn, "a new order waits for the maker")

	turn := func() apigen.OrderTurn {
		return decodeBody[apigen.OrderDetail](t, f.do(t, "GET", "/store/orders/"+o.Id, "", f.nobody)).Order.Turn
	}
	require.Equal(t, http.StatusCreated, f.do(t, "POST", f.path("/product-orders/"+o.Id+"/messages"), `{"body":"Which blue?"}`, f.admin).Code)
	assert.Equal(t, apigen.OrderTurnOrderer, turn(), "the maker spoke last")
	require.Equal(t, http.StatusCreated, f.do(t, "POST", "/store/orders/"+o.Id+"/messages", `{"body":"Navy"}`, f.nobody).Code)
	assert.Equal(t, apigen.OrderTurnMaker, turn(), "the orderer answered")
	require.Equal(t, http.StatusOK, f.do(t, "POST", "/store/orders/"+o.Id+"/withdrawal", "", f.nobody).Code)
	assert.Equal(t, apigen.OrderTurnNone, turn(), "a withdrawn order waits for nobody")
}

func TestStore_DocumentsAreAttachedWhenAnOrderIsPlacedAndKeptForBothSides(t *testing.T) {
	f := newProductFixture(t)
	p := f.publish(t)
	up := f.do(t, "POST", "/store/files?name=brief.pdf", "%PDF-1.7 brief", f.nobody)
	require.Equal(t, http.StatusCreated, up.Code, up.Body.String())
	file := decodeBody[apigen.OrderFile](t, up)
	assert.Equal(t, "brief.pdf", file.Name)
	assert.Equal(t, "application/pdf", file.MediaType)
	assert.Equal(t, len("%PDF-1.7 brief"), file.Size)

	rec := f.do(t, "POST", "/store/products/"+p.Id+"/orders", `{"title":"A mug","for":"me","files":["`+file.Id+`"]}`, f.nobody)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	o := decodeBody[apigen.Order](t, rec)

	detail := decodeBody[apigen.OrderDetail](t, f.do(t, "GET", "/store/orders/"+o.Id, "", f.nobody))
	require.Len(t, detail.Files, 1)
	assert.Equal(t, apigen.Attachment, detail.Files[0].Role)

	down := f.do(t, "GET", "/store/orders/"+o.Id+"/files/"+file.Id, "", f.nobody)
	require.Equal(t, http.StatusOK, down.Code)
	assert.Equal(t, "%PDF-1.7 brief", down.Body.String())
	assert.Equal(t, "application/octet-stream", down.Header().Get("Content-Type"), "a file is never served as the type it claims")
	assert.Contains(t, down.Header().Get("Content-Disposition"), "attachment")
	assert.Equal(t, "nosniff", down.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, http.StatusOK, f.do(t, "GET", f.path("/product-orders/"+o.Id+"/files/"+file.Id), "", f.admin).Code, "the maker reads what was attached")

	again := f.do(t, "POST", "/store/products/"+p.Id+"/orders", `{"title":"Again","for":"me","files":["`+file.Id+`"]}`, f.nobody)
	assert.Equal(t, http.StatusNotFound, again.Code, "a file is attached to one order only")
}

func TestStore_AnUploadIsRefusedEmptyOversizeOrNamedWithAPath(t *testing.T) {
	f := newProductFixture(t)
	f.publish(t)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", "/store/files?name=a.txt", "", f.nobody).Code, "an empty file")
	assert.Equal(t, http.StatusRequestEntityTooLarge, f.do(t, "POST", "/store/files?name=a.txt", strings.Repeat("x", product.MaxFileBytes+1), f.nobody).Code, "over 8 MiB")
	assert.Equal(t, http.StatusUnsupportedMediaType, f.do(t, "POST", "/store/files?name=run.exe", "x", f.nobody).Code, "an extension the Store does not take")
	assert.Equal(t, http.StatusUnsupportedMediaType, f.do(t, "POST", "/store/files?name=noextension", "x", f.nobody).Code, "no extension")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", "/store/files?name=..%2Fa.txt", "x", f.nobody).Code, "a path in the name")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", "/store/files?name="+strings.Repeat("n", 201), "x", f.nobody).Code, "a name over 200 characters")
	assert.Equal(t, http.StatusCreated, f.do(t, "POST", "/store/files?name=ok.txt", strings.Repeat("x", product.MaxFileBytes), f.nobody).Code, "exactly 8 MiB")
	for range product.MaxAttachments - 1 {
		require.Equal(t, http.StatusCreated, f.do(t, "POST", "/store/files?name=a.txt", "x", f.nobody).Code)
	}
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", "/store/files?name=a.txt", "x", f.nobody).Code, "more than ten waiting files")
}

func TestStore_AFileOfAnotherPersonIsNotAttachedOrRead(t *testing.T) {
	f := newProductFixture(t)
	p := f.publish(t)
	up := decodeBody[apigen.OrderFile](t, f.do(t, "POST", "/store/files?name=a.txt", "secret", f.nobody))
	other := f.sessionCookieFor(t, "other-sub", "Other")
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", "/store/products/"+p.Id+"/orders", `{"title":"x","for":"me","files":["`+up.Id+`"]}`, other).Code, "another person's waiting file is not attached")

	rec := f.do(t, "POST", "/store/products/"+p.Id+"/orders", `{"title":"x","for":"me","files":["`+up.Id+`"]}`, f.nobody)
	o := decodeBody[apigen.Order](t, rec)
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", "/store/orders/"+o.Id+"/files/"+up.Id, "", other).Code, "another person reads no file of the order")
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", "/store/orders/"+o.Id+"/files/missing", "", f.nobody).Code)

	theirs := createOrg(t, f.fixture, other, "globex")
	for _, action := range []string{org.ActionProductRead, org.ActionProductWork} {
		f.allowed[permission{userGRNOf("other-sub"), action}] = true
	}
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", "/orgs/"+theirs+"/product-orders/"+o.Id+"/files/"+up.Id, "", other).Code, "another maker reads none")
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", "/orgs/"+theirs+"/product-orders/"+o.Id+"/files?name=r.png", "x", other).Code, "another maker hands over none")
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/product-orders/"+o.Id+"/files/"+up.Id), "", other).Code, "a non-member reads none here")
}

func TestStore_TheMakerHandsOverAndRemovesResultFilesButNotTheOrderersDocuments(t *testing.T) {
	f := newProductFixture(t)
	p := f.publish(t)
	up := decodeBody[apigen.OrderFile](t, f.do(t, "POST", "/store/files?name=brief.txt", "brief", f.nobody))
	o := decodeBody[apigen.Order](t, f.do(t, "POST", "/store/products/"+p.Id+"/orders", `{"title":"A mug","for":"me","files":["`+up.Id+`"]}`, f.nobody))
	results := f.path("/product-orders/" + o.Id + "/files")

	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", results+"?name=a.png", "png", f.nobody).Code, "the orderer hands over no result")
	rec := f.do(t, "POST", results+"?name=sheet-a.png", "png-bytes", f.admin)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	res := decodeBody[apigen.OrderFile](t, rec)
	assert.Equal(t, apigen.Result, res.Role)
	assert.Equal(t, "image/png", res.MediaType)

	down := f.do(t, "GET", "/store/orders/"+o.Id+"/files/"+res.Id, "", f.nobody)
	require.Equal(t, http.StatusOK, down.Code)
	assert.Equal(t, "png-bytes", down.Body.String())

	assert.Equal(t, http.StatusConflict, f.do(t, "DELETE", results+"/"+up.Id, "", f.admin).Code, "an attached document stays")
	assert.Equal(t, http.StatusForbidden, f.do(t, "DELETE", results+"/"+res.Id, "", f.nobody).Code)
	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", results+"/"+res.Id, "", f.admin).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "DELETE", results+"/"+res.Id, "", f.admin).Code)

	require.Equal(t, http.StatusOK, f.do(t, "POST", "/store/orders/"+o.Id+"/withdrawal", "", f.nobody).Code)
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", results+"?name=late.png", "x", f.admin).Code, "a withdrawn order takes no result")
}

func TestStore_AnOrderHoldsAtMostTwentyResultFiles(t *testing.T) {
	f := newProductFixture(t)
	p := f.publish(t)
	o := decodeBody[apigen.Order](t, f.do(t, "POST", "/store/products/"+p.Id+"/orders", `{"title":"A mug","for":"me"}`, f.nobody))
	results := f.path("/product-orders/" + o.Id + "/files?name=r.txt")
	for range product.MaxResultFiles {
		require.Equal(t, http.StatusCreated, f.do(t, "POST", results, "x", f.admin).Code)
	}
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", results, "x", f.admin).Code)
}

func TestStore_AFileOfAnotherOrderIsReadThroughNoOrderItIsNotOn(t *testing.T) {
	f := newProductFixture(t)
	p := f.publish(t)
	place := func(name string) (apigen.Order, apigen.OrderFile) {
		up := decodeBody[apigen.OrderFile](t, f.do(t, "POST", "/store/files?name="+name, "secret "+name, f.nobody))
		rec := f.do(t, "POST", "/store/products/"+p.Id+"/orders", `{"title":"x","for":"me","files":["`+up.Id+`"]}`, f.nobody)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		return decodeBody[apigen.Order](t, rec), up
	}
	first, firstFile := place("first.txt")
	second, secondFile := place("second.txt")

	assert.Equal(t, http.StatusOK, f.do(t, "GET", "/store/orders/"+first.Id+"/files/"+firstFile.Id, "", f.nobody).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", "/store/orders/"+first.Id+"/files/"+secondFile.Id, "", f.nobody).Code,
		"the orderer reads a file through the order it is not on: none")
	assert.Equal(t, http.StatusOK, f.do(t, "GET", f.path("/product-orders/"+second.Id+"/files/"+secondFile.Id), "", f.admin).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", f.path("/product-orders/"+second.Id+"/files/"+firstFile.Id), "", f.admin).Code,
		"the maker reads a file through the order it is not on: none")
}

func TestStore_AMemberWithoutIamProductReadDownloadsNoFileOfAReceivedOrder(t *testing.T) {
	f := newProductFixture(t)
	p := f.publish(t)
	up := decodeBody[apigen.OrderFile](t, f.do(t, "POST", "/store/files?name=brief.txt", "brief", f.nobody))
	o := decodeBody[apigen.Order](t, f.do(t, "POST", "/store/products/"+p.Id+"/orders", `{"title":"x","for":"me","files":["`+up.Id+`"]}`, f.nobody))
	file := f.path("/product-orders/" + o.Id + "/files/" + up.Id)

	assert.Equal(t, http.StatusOK, f.do(t, "GET", file, "", f.reader).Code, "a member who reads the organization's products downloads it")
	delete(f.allowed, permission{userGRNOf("reader-sub"), org.ActionProductRead})
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", file, "", f.reader).Code, "a member the policy does not allow iam:product.read downloads none")
}

func intp(n int) *int { return &n }

func TestStore_AnOrderPastTheLimitTheMakerSetIsRefusedWith429AndTheUsageIsRead(t *testing.T) {
	f := newProductFixture(t)
	p := f.publish(t)
	limits := f.path("/product-limits")
	assert.Equal(t, http.StatusOK, f.do(t, "PUT", limits, `{"ordersPerMonth":2}`, f.admin).Code)
	order := "/store/products/" + p.Id + "/orders"
	for i := 0; i < 2; i++ {
		require.Equal(t, http.StatusCreated, f.do(t, "POST", order, `{"title":"A mug","for":"me"}`, f.nobody).Code)
	}

	rec := f.do(t, "POST", order, `{"title":"A mug","for":"me"}`, f.nobody)

	require.Equal(t, http.StatusTooManyRequests, rec.Code, rec.Body.String())
	assert.Equal(t, "resource_exhausted", decodeBody[apigen.Error](t, rec).Kind)
	use := decodeBody[apigen.ProductLimits](t, f.do(t, "GET", limits, "", f.member))
	assert.Equal(t, apigen.ProductLimits{OrdersPerMonth: intp(2), Received: 2, Since: use.Since, Until: use.Until}, use)
	assert.True(t, use.Until.After(use.Since))
}

func TestStore_AMakerThatSetNoLimitTakesEveryOrder(t *testing.T) {
	f := newProductFixture(t)
	p := f.publish(t)
	order := "/store/products/" + p.Id + "/orders"

	for i := 0; i < 150; i++ {
		require.Equal(t, http.StatusCreated, f.do(t, "POST", order, `{"title":"A mug","for":"me"}`, f.nobody).Code, i)
	}

	use := decodeBody[apigen.ProductLimits](t, f.do(t, "GET", f.path("/product-limits"), "", f.member))
	assert.Nil(t, use.OrdersPerMonth)
	assert.Nil(t, use.OrdersPerPersonPerDay)
	assert.Equal(t, 150, use.Received)
}

func TestStore_AMakerLimitsOnePersonsOrdersADayAndTheLimitIsThePersons(t *testing.T) {
	f := newProductFixture(t)
	p := f.publish(t)
	require.Equal(t, http.StatusOK, f.do(t, "PUT", f.path("/product-limits"), `{"ordersPerPersonPerDay":3}`, f.admin).Code)
	order := "/store/products/" + p.Id + "/orders"
	for i := 0; i < 3; i++ {
		require.Equal(t, http.StatusCreated, f.do(t, "POST", order, `{"title":"A mug","for":"me"}`, f.nobody).Code, i)
	}

	assert.Equal(t, http.StatusTooManyRequests, f.do(t, "POST", order, `{"title":"One more","for":"me"}`, f.nobody).Code)
	assert.Equal(t, http.StatusCreated, f.do(t, "POST", order, `{"title":"Another person","for":"me"}`, f.admin).Code)
}

func TestStore_ALimitIsSetOnlyWithIamProductManageAndOmittingOneRemovesIt(t *testing.T) {
	f := newProductFixture(t)
	limits := f.path("/product-limits")

	assert.Equal(t, http.StatusForbidden, f.do(t, "PUT", limits, `{"ordersPerMonth":5}`, f.member).Code, "work is not manage")
	require.Equal(t, http.StatusOK, f.do(t, "PUT", limits, `{"ordersPerMonth":5,"ordersPerPersonPerDay":2}`, f.admin).Code)
	use := decodeBody[apigen.ProductLimits](t, f.do(t, "PUT", limits, `{"ordersPerMonth":7}`, f.admin))
	assert.Equal(t, intp(7), use.OrdersPerMonth)
	assert.Nil(t, use.OrdersPerPersonPerDay, "a limit left out is removed")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "PUT", limits, `{"ordersPerMonth":0}`, f.admin).Code)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "PUT", limits, `{"ordersPerMonth":1000001}`, f.admin).Code)
}

func TestStore_TheLimitsAreReadOnlyWithIamProductRead(t *testing.T) {
	f := newProductFixture(t)

	assert.Equal(t, http.StatusOK, f.do(t, "GET", f.path("/product-limits"), "", f.reader).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/product-limits"), "", f.nobody).Code)
}

func TestStore_TheLimitsAreRefusedToAMemberWithoutManageAndToAStranger(t *testing.T) {
	f := newProductFixture(t)
	limits := f.path("/product-limits")
	// The stranger holds every product permission and is no member.
	for _, action := range []string{org.ActionProductRead, org.ActionProductManage} {
		f.allowed[permission{userGRNOf("nobody-sub"), action}] = true
	}

	assert.Equal(t, http.StatusForbidden, f.do(t, "PUT", limits, `{"ordersPerMonth":5}`, f.member).Code, "a member who works products but may not manage them")
	assert.Equal(t, http.StatusForbidden, f.do(t, "PUT", limits, `{"ordersPerMonth":5}`, f.reader).Code, "a member who only reads")
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", limits, "", f.nobody).Code, "a stranger reads no limit")
	assert.Equal(t, http.StatusForbidden, f.do(t, "PUT", limits, `{"ordersPerMonth":5}`, f.nobody).Code, "a stranger sets no limit")
	use := decodeBody[apigen.ProductLimits](t, f.do(t, "GET", limits, "", f.admin))
	assert.Nil(t, use.OrdersPerMonth, "none of the refused writes took")
}

func TestStore_AMakerWhoseBotsSpentTheirHoursRefusesOrdersWith429AndTheUsageSaysSo(t *testing.T) {
	f := newProductFixture(t)
	p := f.publish(t)
	limits := f.path("/product-limits")
	require.Equal(t, http.StatusOK, f.do(t, "PUT", limits, `{"botHoursPerMonth":2}`, f.admin).Code)
	order := "/store/products/" + p.Id + "/orders"
	f.store.botMinutes = 119
	require.Equal(t, http.StatusCreated, f.do(t, "POST", order, `{"title":"A mug","for":"me"}`, f.nobody).Code)

	f.store.botMinutes = 120
	rec := f.do(t, "POST", order, `{"title":"A mug","for":"me"}`, f.nobody)

	require.Equal(t, http.StatusTooManyRequests, rec.Code, rec.Body.String())
	use := decodeBody[apigen.ProductLimits](t, f.do(t, "GET", limits, "", f.member))
	assert.Equal(t, intp(2), use.BotHoursPerMonth)
	assert.Equal(t, 120, use.BotMinutes)
}
