package api_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/automation"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botplugin"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/botwait"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgevent"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam-server/platform/internal/product"
	"github.com/garamsh/garam-server/platform/internal/spectest"
	"github.com/garamsh/garam-server/platform/internal/staffaccess"
	"github.com/garamsh/garam-server/platform/internal/teammail"
	"github.com/garamsh/garam-server/platform/internal/webhook"
	garamapi "github.com/garamsh/garam/api"
)

// scopeOfNoRoute is an action no route of garam does, so a token asked
// for it alone may do nothing here.
const scopeOfNoRoute = "codehub:repo.read"

// TestDelegatedToken_NoOperationServesOneItsScopeDoesNotName calls
// every operation of openapi.yaml with a bot's delegated token asked for an
// action no route does, where the policy service would allow anything:
// each refuses it, as a token it does not take or as one whose scope
// does not name its action (ADR-0374 decision 2). A route added later
// that takes the token and reads no scope answers something else and
// fails here, and so does one whose store this fixture lacks, since it
// answers before it asks who calls.
func TestDelegatedToken_NoOperationServesOneItsScopeDoesNotName(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	allowEverything := func(policydecision.Question) bool { return true }
	d.f.probe, d.f.grants = allowEverything, allowEverything
	d.f.withEveryStore()

	// The one operation that reads its body before it asks who calls.
	bodies := map[string]string{"setOperatorControlEndpoint": `{"url":"https://control.example"}`}
	// An owner does these in a browser alone.
	inPerson := []string{"prepareOrgExport", "downloadOrgExport", "allowStaffAccess", "changeStaffAccess"}
	taken := 0
	unbuilt := unbuiltOperations(t)
	for _, op := range spectest.Operations(t, garamapi.OpenAPI, map[string]string{
		"org": d.f.slug, "bot": d.slug, "Garam-Contract-Version": operator.ContractVersion,
	}) {
		if op.Open || slices.Contains(unbuilt, op.ID) {
			continue
		}
		body := bodies[op.ID]
		if body == "" {
			body = "{}"
		}
		rec := d.sendWith(t, op.Method, op.Path, body, d.issueFor(t, d.bot, scopeOfNoRoute), d.proving, op.Header)
		switch {
		case slices.Contains(inPerson, op.ID):
			assert.Equal(t, http.StatusForbidden, rec.Code, "%s takes no bearer at all", op.ID)
		case rec.Code == http.StatusUnauthorized:
		case rec.Code == http.StatusForbidden && refusedForScope(rec.Body.Bytes()):
			taken++
		default:
			assert.Failf(t, "the token was not refused for its scope",
				"%s (%s %s) answered %d: %s", op.ID, op.Method, op.Path, rec.Code, rec.Body.String())
		}
	}
	assert.NotZero(t, taken, "control: some operation takes a delegated token")
}

// withEveryStore gives the server a store for each of its routes, so
// that a route is refused for its caller and not for what is missing.
func (f *fixture) withEveryStore() {
	store := &memoryProducts{}
	f.server.WithProducts(store).WithMarket(store).
		WithLive(&liveStub{}, feedStub{events: make(chan document.LiveEvent)}).
		WithChat(struct{ chat.Store }{}).WithChatCards(struct{ chat.Cards }{}).
		WithContacts(contact.NewService(struct{ contact.Store }{}), nil).
		WithTeamMail(teammail.NewService(struct{ teammail.Store }{})).WithPresence(struct{ presence.Store }{}).
		WithOrgEvents(struct{ orgevent.Store }{}).WithBotUsage(struct{ bot.UsageStore }{}).
		WithTrustPolicies(struct{ bot.TrustPolicyStore }{}).
		WithBotRecords(struct{ botrecord.Store }{}, memoryPlaces{}).
		WithWebhooks(api.Webhooks{Store: struct{ webhook.Store }{}}).
		WithConnections(connection.NewService(newMemConnections(), connection.Config{})).
		WithPlugins(botplugin.NewService(memPluginReferences{}, anyOrganization(onePluginRegistry{}), botplugin.Config{})).
		WithAccounts(&fakeAccounts{f: f}).WithSkills(&madeSkills{}).
		WithBotRuns(&heldRuns{}).WithStaffGrants(struct{ staffaccess.Grants }{}).
		WithAutomations(struct{ automation.Store }{}).WithWaits(struct{ botwait.Store }{})
}

// refusedForScope says whether body is the refusal of a token whose
// scope does not name the route's action.
func refusedForScope(body []byte) bool {
	var refusal struct {
		Detail string `json:"detail"`
	}
	return json.Unmarshal(body, &refusal) == nil && strings.Contains(refusal.Detail, "the token's scope does not name the action")
}

// TestStore_ADelegatedTokenReachesNoOrder holds that a bot's delegated
// token neither places an order nor reads one, whatever it was asked
// for: no action names a bot's own orders, so no scope can. The bot's
// own credential still does both (ADR-0275).
func TestStore_ADelegatedTokenReachesNoOrder(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	f := &productFixture{registrationFixture: d.f, store: &memoryProducts{
		messages: map[string][]product.Message{}, itemOf: map[string]string{}, files: map[string][]keptFile{}, known: map[string]bool{userGRNOf("admin-sub").String(): true, userGRNOf("member-sub").String(): true},
	}}
	d.f.server.WithProducts(f.store).WithMarket(f.store)
	d.f.grants = func(policydecision.Question) bool { return true }
	p := f.publish(t)
	place, draft := "/store/products/"+p.Id+"/orders", `{"title":"A review","for":"me"}`

	_, credential := d.f.activeBotCredential(t, d.registered)
	rec := d.f.bearerDo(t, http.MethodPost, place, draft, credential)
	require.Equal(t, http.StatusCreated, rec.Code, "control: "+rec.Body.String())
	require.Len(t, f.store.orders, 1)
	order := "/store/orders/" + f.store.orders[0].ID
	require.Equal(t, http.StatusOK, d.f.bearerDo(t, http.MethodGet, order, "", credential).Code, "control: the bot's own order")

	for _, scope := range []string{"iam:document.read", "iam:product.read", "iam:product.order"} {
		for _, call := range []struct{ method, path, body string }{
			{http.MethodPost, place, draft}, {http.MethodGet, "/store/orders", ""}, {http.MethodGet, order, ""},
		} {
			rec := d.send(t, call.method, call.path, call.body, d.issueFor(t, d.bot, scope), d.proving)
			assert.Equal(t, http.StatusForbidden, rec.Code, "%s %s with %s: %s", call.method, call.path, scope, rec.Body.String())
			assert.True(t, refusedForScope(rec.Body.Bytes()), rec.Body.String())
		}
	}
	assert.Len(t, f.store.orders, 1, "and none was placed")
}

// TestChat_ADelegatedTokenReadsNoSuggestion holds that a suggestion is
// the person's alone: a bot's delegated token is refused their chat even
// where its scope names reading one (ADR-0423).
func TestChat_ADelegatedTokenReadsNoSuggestion(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	d.f.grants = func(policydecision.Question) bool { return true }
	d.f.server.WithChat(struct{ chat.Store }{}).WithSuggestions(&chat.Suggestions{}, nil)
	with := d.f.path("/chat/messages?with=grn:" + d.f.slug + "/iam/bot/ops")

	rec := d.send(t, http.MethodGet, with, "", d.issueFor(t, d.bot, "iam:"+org.ActionChatRead), d.proving)

	assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, rec.Code, rec.Body.String())
}
