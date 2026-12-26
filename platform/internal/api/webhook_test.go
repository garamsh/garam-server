package api_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam-server/platform/internal/webhook"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// memoryWebhooks is one person's webhooks. The store's own rules are
// PostgreSQL's to hold, and tested there.
type memoryWebhooks struct {
	webhook.Store
	hooks     []webhook.Webhook
	owner     grn.GRN
	at        map[webhook.ID]webhook.Receiver
	unopened  webhook.ID
	broken    error
	full      error
	kept      []webhook.Delivery
	waiting   []webhook.Request
	taken     []string
	waitsWith string
}

func (m *memoryWebhooks) Put(_ context.Context, owner, bot grn.GRN, automation, secret string) (webhook.Webhook, bool, error) {
	for i, h := range m.hooks {
		if h.Automation == automation && owner == m.owner {
			m.hooks[i].Bot = bot
			return m.hooks[i], false, nil
		}
	}
	h := webhook.Webhook{ID: webhook.NewID(), Automation: automation, Bot: bot, CreatedAt: time.Unix(60, 0).UTC()}
	m.hooks, m.owner = append(m.hooks, h), owner
	if m.at == nil {
		m.at = map[webhook.ID]webhook.Receiver{}
	}
	m.at[h.ID] = webhook.Receiver{Secret: secret}
	return h, true, nil
}

func (m *memoryWebhooks) List(_ context.Context, owner grn.GRN, _ string) ([]webhook.Webhook, error) {
	if owner != m.owner {
		return nil, nil
	}
	return m.hooks, nil
}

func (m *memoryWebhooks) ReplaceSecret(_ context.Context, owner grn.GRN, automation, secret string) error {
	for _, h := range m.hooks {
		if h.Automation == automation && owner == m.owner {
			m.at[h.ID] = webhook.Receiver{Secret: secret}
			return nil
		}
	}
	return webhook.ErrNotFound
}

func (m *memoryWebhooks) Receiver(_ context.Context, id webhook.ID) (webhook.Receiver, error) {
	if m.broken != nil {
		return webhook.Receiver{}, m.broken
	}
	if id == m.unopened {
		return webhook.Receiver{}, errors.Join(webhook.ErrUnopened, errorx.New(errorx.KindDataLoss, "sealed"))
	}
	at, ok := m.at[id]
	if !ok {
		return webhook.Receiver{}, webhook.ErrNotFound
	}
	return at, nil
}

func (m *memoryWebhooks) Keep(_ context.Context, _ webhook.ID, _ string, d webhook.Delivery) error {
	if m.full != nil {
		return m.full
	}
	m.kept = append(m.kept, d)
	return nil
}

func (m *memoryWebhooks) Waiting(context.Context, grn.GRN, string) ([]webhook.Request, error) {
	return m.waiting, nil
}

func (m *memoryWebhooks) Take(_ context.Context, _ grn.GRN, request string) error {
	m.taken = append(m.taken, request)
	return nil
}

func (m *memoryWebhooks) Waits(_ context.Context, _ grn.GRN, runner string) (bool, error) {
	m.waitsWith = runner
	return len(m.waiting) > 0, nil
}

const (
	hookSecret = "a secret"
	deskPC     = "desk-0123456789abcdef"
)

type webhookFixture struct {
	*personalFixture
	hooks    *memoryWebhooks
	open     webhook.ID
	unopened int
}

func newWebhookFixture(t *testing.T) *webhookFixture {
	t.Helper()
	f := &webhookFixture{personalFixture: newPersonalFixture(t), hooks: &memoryWebhooks{}, open: webhook.NewID()}
	f.hooks.at = map[webhook.ID]webhook.Receiver{f.open: {Secret: hookSecret}}
	console, err := url.Parse("https://garam.example")
	require.NoError(t, err)
	f.server.WithBotRecords(&memoryBotRecords{}, memoryPlaces{}).
		WithWebhooks(api.Webhooks{Store: f.hooks, Rates: webhook.NewRates(time.Now), Console: console, Unopened: func() { f.unopened++ }})
	return f
}

func signed(secret, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// send posts body to address with the headers given in pairs.
func (f *webhookFixture) send(address, body string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/webhooks/"+address, strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

const (
	signatureHeader = "X-Hub-Signature-256"
	eventHeader     = "X-GitHub-Event"
)

func TestReceiveWebhook_TakesWhatIsSignedWithItsSecret(t *testing.T) {
	f := newWebhookFixture(t)
	body := `{"action":"opened"}`

	rec := f.send(f.open.Address(), body, signatureHeader, signed(hookSecret, body), eventHeader, "issues")

	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	assert.Empty(t, rec.Body.String())
	mac := hmac.New(sha256.New, []byte(hookSecret))
	mac.Write([]byte(body))
	assert.Equal(t, []webhook.Delivery{{Signature: mac.Sum(nil), Event: "issues", Body: []byte(body)}}, f.hooks.kept)

	rec = f.send(f.open.Address(), body, signatureHeader, signed(hookSecret, body), eventHeader, "Issues")
	require.Equal(t, http.StatusAccepted, rec.Code)
	assert.Empty(t, f.hooks.kept[1].Event, "what is no event's name is dropped")
}

// Every reason a request is none of a webhook's has one answer, so the
// answer says of an address nothing.
func TestReceiveWebhook_EveryRefusalIsTheSameToTheLetter(t *testing.T) {
	f := newWebhookFixture(t)
	off := webhook.NewID()
	f.hooks.at[off] = webhook.Receiver{Secret: hookSecret, Closed: true}
	f.hooks.unopened = webhook.NewID()
	body, right := "x", signed(hookSecret, "x")

	var first *httptest.ResponseRecorder
	for name, c := range map[string]struct{ address, signature string }{
		"no such webhook":       {webhook.NewID().Address(), right},
		"no address":            {"nothing", right},
		"an address in capital": {strings.ToUpper(f.open.Address()), right},
		"another body's":        {f.open.Address(), signed(hookSecret, "y")},
		"another secret's":      {f.open.Address(), signed("other", "x")},
		"no signature":          {f.open.Address(), ""},
		"takes nothing now":     {off.Address(), right},
		"does not open":         {f.hooks.unopened.Address(), right},
	} {
		headers := []string{eventHeader, "ping"}
		if c.signature != "" {
			headers = append(headers, signatureHeader, c.signature)
		}
		rec := f.send(c.address, body, headers...)
		require.Equal(t, http.StatusNotFound, rec.Code, name)
		if first == nil {
			first = rec
		}
		assert.Equal(t, first.Body.String(), rec.Body.String(), name)
		assert.Equal(t, first.Header(), rec.Header(), name)
		assert.NotContains(t, rec.Body.String(), c.address, name)
	}
	assert.Empty(t, f.hooks.kept)
	assert.Equal(t, 1, f.unopened, "the one that garam failed on is counted")

	f.hooks.broken = errorx.New(errorx.KindInternal, "the database is away")
	rec := f.send(f.open.Address(), body, signatureHeader, right)
	assert.Equal(t, http.StatusInternalServerError, rec.Code, "garam's own failure is not the sender's")
	assert.NotContains(t, rec.Body.String(), f.open.Address())
}

func TestReceiveWebhook_ASenderThatLeftIsNoSecretThatDoesNotOpen(t *testing.T) {
	f := newWebhookFixture(t)
	f.hooks.unopened = webhook.NewID()
	post := func(ctx context.Context) {
		req := httptest.NewRequest(http.MethodPost, "/v1/webhooks/"+f.hooks.unopened.Address(), strings.NewReader("x"))
		f.handler.ServeHTTP(httptest.NewRecorder(), req.WithContext(ctx))
	}
	left, leave := context.WithCancel(context.Background())
	leave()

	post(left)
	assert.Zero(t, f.unopened)
	post(context.Background())
	assert.Equal(t, 1, f.unopened, "control: one that stayed is counted")
}

func TestReceiveWebhook_ASignedPingIsAnsweredAndNotKept(t *testing.T) {
	f := newWebhookFixture(t)

	rec := f.send(f.open.Address(), "{}", signatureHeader, signed(hookSecret, "{}"), eventHeader, "ping")

	assert.Equal(t, http.StatusAccepted, rec.Code)
	assert.Empty(t, f.hooks.kept)
}

func TestReceiveWebhook_ReadsNoBodyPastItsBound(t *testing.T) {
	f := newWebhookFixture(t)
	most := strings.Repeat("a", webhook.MaxBody)

	assert.Equal(t, http.StatusAccepted, f.send(f.open.Address(), most, signatureHeader, signed(hookSecret, most)).Code)
	require.Len(t, f.hooks.kept, 1)
	assert.Len(t, f.hooks.kept[0].Body, webhook.MaxKeptBody)
	assert.True(t, f.hooks.kept[0].Cut)

	over := most + "a"
	assert.Equal(t, http.StatusRequestEntityTooLarge, f.send(f.open.Address(), over, signatureHeader, signed(hookSecret, over)).Code)
	assert.Equal(t, http.StatusRequestEntityTooLarge, f.send(webhook.NewID().Address(), over).Code, "whether there is a webhook or not")
	assert.Len(t, f.hooks.kept, 1)
}

func TestReceiveWebhook_SaysWhenToComeAgain(t *testing.T) {
	f := newWebhookFixture(t)
	f.hooks.full = &webhook.Full{Retry: 90 * time.Second}

	rec := f.send(f.open.Address(), "x", signatureHeader, signed(hookSecret, "x"))
	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.Equal(t, "90", rec.Header().Get("Retry-After"))

	f = newWebhookFixture(t)
	for range webhook.MaxFromClientToOne {
		require.Equal(t, http.StatusNotFound, f.send(f.open.Address(), "x").Code)
	}
	rec = f.send(f.open.Address(), "x", signatureHeader, signed(hookSecret, "x"))
	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.NotEmpty(t, rec.Header().Get("Retry-After"))
	assert.NotContains(t, rec.Body.String(), f.open.Address())
	assert.Empty(t, f.hooks.kept)
}

func TestWebhooks_APersonMakesListsAndResignsTheirs(t *testing.T) {
	f := newWebhookFixture(t)
	automation := strings.Repeat("A", 25) + "7"
	path := "/me/webhooks/" + automation
	bot := grn.New(grn.RootOwner, botrecord.ServiceType, "pb-1").String()

	rec := f.do(t, "PUT", path, `{"bot":"`+bot+`"}`, f.member)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	made := decodeBody[apigen.WebhookMade](t, rec)
	id := f.hooks.hooks[0].ID
	assert.Equal(t, apigen.Webhook{
		Address: "https://garam.example/api/v1/webhooks/" + id.Address(), Automation: automation, Bot: bot, CreatedAt: time.Unix(60, 0).UTC(),
	}, made.Webhook)
	assert.Equal(t, http.StatusAccepted, f.send(id.Address(), "x", signatureHeader, signed(made.Secret, "x")).Code)

	rec = f.do(t, "PUT", path, `{"bot":"`+bot+`"}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "secret", "the secret is answered once")
	rec = f.do(t, "GET", "/me/webhooks?pc="+deskPC, "", f.member)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []apigen.Webhook{made.Webhook}, decodeBody[apigen.WebhookList](t, rec).Items)
	assert.NotContains(t, rec.Body.String(), made.Secret)
	assert.Empty(t, decodeBody[apigen.WebhookList](t, f.do(t, "GET", "/me/webhooks?pc="+deskPC, "", f.reader)).Items)

	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", path+"/secret", "", f.reader).Code)
	rec = f.do(t, "POST", path+"/secret", "", f.member)
	require.Equal(t, http.StatusOK, rec.Code)
	next := decodeBody[apigen.WebhookSecret](t, rec).Secret
	assert.Equal(t, http.StatusNotFound, f.send(id.Address(), "x", signatureHeader, signed(made.Secret, "x")).Code)
	assert.Equal(t, http.StatusAccepted, f.send(id.Address(), "x", signatureHeader, signed(next, "x")).Code)

	for name, c := range map[string]struct {
		path, body string
		status     int
	}{
		"no automation's ID":  {"/me/webhooks/a1", `{"bot":"` + bot + `"}`, http.StatusBadRequest},
		"no GRN":              {path, `{"bot":"ops"}`, http.StatusBadRequest},
		"no personal bot":     {path, `{"bot":"grn:acme/iam/bot/ops"}`, http.StatusNotFound},
		"what is not JSON":    {path, `{`, http.StatusBadRequest},
		"nothing about a bot": {path, `{}`, http.StatusBadRequest},
	} {
		assert.Equal(t, c.status, f.do(t, "PUT", c.path, c.body, f.member).Code, name)
	}
	for _, c := range [][2]string{
		{"POST", "/me/webhooks/a1/secret"}, {"DELETE", "/me/webhooks/a1"},
		{"GET", "/me/webhooks?pc=%00"}, {"GET", "/me/webhook-requests?pc=" + deskPC + "%00"},
	} {
		assert.Equal(t, http.StatusBadRequest, f.do(t, c[0], c[1], "", f.member).Code, c)
	}
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "GET", "/me/webhooks?pc="+deskPC, "").Code)
}

func TestWebhooks_NoneIsMadeWithoutAnAddressToGive(t *testing.T) {
	f := newWebhookFixture(t)
	f.server.WithWebhooks(api.Webhooks{Store: f.hooks})
	bot := grn.New(grn.RootOwner, botrecord.ServiceType, "pb-1").String()

	rec := f.do(t, "PUT", "/me/webhooks/"+strings.Repeat("A", 26), `{"bot":"`+bot+`"}`, f.member)

	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Empty(t, f.hooks.hooks)
}

func TestWebhooks_ThePCIsToldThatARequestWaitsAndTakesIt(t *testing.T) {
	f := newPersonalFixture(t)
	hooks := &memoryWebhooks{}
	f.server.WithPresence(&memoryPresence{revisions: map[string]int64{}, said: map[grn.GRN]map[string]presence.Said{}})
	f.server.WithBotRecords(&memoryBotRecords{}, nil).WithWebhooks(api.Webhooks{Store: hooks})
	report := func(revision string) *bool {
		rec := f.do(t, "PUT", "/me/runner", `{"revision":`+revision+`,"changes":[]}`, f.member)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeBody[apigen.RunnerState](t, rec).Webhooks
	}
	require.NotNil(t, report("1"))
	assert.False(t, *report("2"))

	id := uuid.New()
	hooks.waiting = []webhook.Request{{ID: id.String(), Automation: "A", ReceivedAt: time.Unix(5, 0).UTC(), Body: "b", Cut: true}}
	assert.True(t, *report("3"))
	assert.True(t, strings.HasPrefix(hooks.waitsWith, "pc/"), "the session's own PC: %s", hooks.waitsWith)

	rec := f.do(t, "GET", "/me/webhook-requests?pc="+deskPC, "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []apigen.WebhookRequest{{Id: id, Automation: "A", ReceivedAt: time.Unix(5, 0).UTC(), Body: "b", Cut: true}},
		decodeBody[apigen.WebhookRequestList](t, rec).Items)
	// A body a service sent is not kept by anything on the way.
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", "/me/webhook-requests/"+id.String(), "", f.member).Code)
	assert.Equal(t, []string{id.String()}, hooks.taken)
}
