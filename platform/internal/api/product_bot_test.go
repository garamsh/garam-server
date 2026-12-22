package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
)

// permitBot makes the policy service allow the bot the actions, as the
// system policy does until an organization forbids one (ADR-0275).
func (f *productFixture) permitBot(t *testing.T, bot apigen.RegisteredBot, actions ...string) grn.GRN {
	t.Helper()
	g, err := grn.Parse(bot.Grn)
	require.NoError(t, err)
	for _, a := range actions {
		f.allowed[permission{g, a}] = true
	}
	f.store.known[bot.Grn] = true
	return g
}

func TestProducts_ARegisteredBotReadsAndWorksTheBoardAsItselfUnderThePolicy(t *testing.T) {
	f := newProductFixture(t)
	bot, token := f.activeBot(t)
	f.permitBot(t, bot)
	p := f.make(t)
	build := f.process(t, p, "Build", bot.Grn)

	assert.Equal(t, http.StatusForbidden, f.botDo(t, "GET", f.path("/products/"+p.Id+"/board"), "", token).Code,
		"the policy service decides, and where it allows the bot nothing it is refused")

	botGRN := f.permitBot(t, bot, org.ActionProductRead, org.ActionProductWork)
	board := f.botDo(t, "GET", f.path("/products/"+p.Id+"/board"), "", token)
	require.Equal(t, http.StatusOK, board.Code, board.Body.String())
	assert.Len(t, decodeBody[apigen.ProductBoard](t, board).Processes, 1)
	assert.Equal(t, http.StatusOK, f.botDo(t, "GET", f.path("/products"), "", token).Code)

	made := f.botDo(t, "POST", f.path("/product-items"), `{"process":"`+build.Id+`","title":"Notes","content":"x"}`, token)
	require.Equal(t, http.StatusCreated, made.Code, made.Body.String())
	item := decodeBody[apigen.ProductItem](t, made)
	assert.Equal(t, http.StatusOK, f.botDo(t, "PATCH", f.path("/product-items/"+item.Id), `{"title":"Notes 2","content":"y"}`, token).Code,
		"the owner of the process changes its item")

	delete(f.allowed, permission{botGRN, org.ActionProductRead})
	assert.Equal(t, http.StatusForbidden, f.botDo(t, "GET", f.path("/products/"+p.Id+"/board"), "", token).Code,
		"an organization that forbids the bot the read is obeyed at the next call")
}

func TestProducts_ARegisteredBotMakesNoProductAndActsOnNoOthersItem(t *testing.T) {
	f := newProductFixture(t)
	bot, token := f.activeBot(t)
	p := f.make(t)
	other := f.process(t, p, "Review", userGRNOf("member-sub").String())
	f.permitBot(t, bot, org.ActionProductRead, org.ActionProductWork)

	assert.Equal(t, http.StatusForbidden,
		f.botDo(t, "POST", f.path("/products"), `{"name":"mine","manager":"`+bot.Grn+`"}`, token).Code,
		"making a product is no action the policy gives a bot")
	assert.Equal(t, http.StatusForbidden,
		f.botDo(t, "POST", f.path("/product-items"), `{"process":"`+other.Id+`","title":"T","content":"x"}`, token).Code,
		"an item in a process another owns is not the bot's to make")

	assert.Equal(t, http.StatusUnauthorized, f.botDo(t, "GET", f.path("/products"), "", "not-a-credential").Code)
	assert.Equal(t, http.StatusForbidden, f.botDo(t, "GET", "/orgs/another/products", "", token).Code,
		"a bot reaches its own organization alone")
}

func TestProducts_AnItemHandedToARegisteredBotWakesItWithMailAndItsOwnMoveWakesNobody(t *testing.T) {
	f := newProductFixture(t)
	bot, token := f.activeBot(t)
	f.permitBot(t, bot)
	p := f.make(t)
	review := f.process(t, p, "Review", bot.Grn)
	build := f.process(t, p, "Build", userGRNOf("member-sub").String(), review.Id)
	f.permitBot(t, bot, org.ActionProductRead, org.ActionProductWork)

	made := f.do(t, "POST", f.path("/product-items"), `{"process":"`+build.Id+`","title":"Notes","content":"x"}`, f.member)
	require.Equal(t, http.StatusCreated, made.Code, made.Body.String())
	item := decodeBody[apigen.ProductItem](t, made)
	mail := func() []apigen.BotMail {
		return decodeBody[apigen.BotMailList](t, f.botDo(t, "GET", f.botPath(bot, "/mail"), "", token)).Mail
	}
	assert.Empty(t, mail(), "an item made for a person wakes no bot")

	require.Equal(t, http.StatusOK, f.do(t, "POST", f.path("/product-items/"+item.Id+"/hand-on"), `{"next":["`+review.Id+`"]}`, f.member).Code)
	got := mail()
	require.Len(t, got, 1)
	assert.Contains(t, got[0].Body, "Notes")
	assert.True(t, strings.Contains(got[0].Body, item.Id))

	made = f.botDo(t, "POST", f.path("/product-items"), `{"process":"`+review.Id+`","title":"Mine","content":"x"}`, token)
	require.Equal(t, http.StatusCreated, made.Code, made.Body.String())
	assert.Len(t, mail(), 1, "the bot is not woken for what it made at its own process")
}
