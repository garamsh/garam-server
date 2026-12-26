package integration_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/document/seal"
	presencepg "github.com/garamsh/garam-server/platform/internal/presence/postgres"
	"github.com/garamsh/garam-server/platform/internal/webhook"
	webhookpg "github.com/garamsh/garam-server/platform/internal/webhook/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// hookHTTP is the browser API over the webhooks of a [hookWorld], whose
// person made one with a request.
type hookHTTP struct {
	hookWorld
	coworkHTTP
	address, secret string
}

func newHookHTTP(t *testing.T, name string) hookHTTP {
	t.Helper()
	h := hookHTTP{hookWorld: newHookWorld(t, name)}
	h.coworkHTTP = coworkHTTP{t: t, tokens: map[string]string{}, server: h.serve(h.hooks)}
	h.signIn("ada", h.owner)
	require.NoError(t, h.hooks.Delete(context.Background(), h.owner, automation("A")))
	status, _, made := h.do("ada", http.MethodPut, "/v1/me/webhooks/"+automation("A"), map[string]any{"bot": h.bot.String()})
	require.Equal(t, http.StatusCreated, status, made)
	h.secret = made["secret"].(string)
	h.address = strings.TrimPrefix(made["webhook"].(map[string]any)["address"].(string), "https://garam.example/api")
	return h
}

// serve answers the API over hooks.
func (w hookWorld) serve(hooks webhook.Store) *httptest.Server {
	w.t.Helper()
	served := httptest.NewServer(apigen.HandlerWithOptions(w.api(hooks), apigen.StdHTTPServerOptions{ErrorHandlerFunc: api.BindingError}))
	w.t.Cleanup(served.Close)
	return served
}

// api is the API over hooks.
func (w hookWorld) api(hooks webhook.Store) *api.Server {
	w.t.Helper()
	console, err := url.Parse("https://garam.example")
	require.NoError(w.t, err)
	return api.NewServer(w.users, nil, nil, nil, nil, authnpg.NewSessionStore(w.pool), nil, nil, nil, nil, nil, nil,
		api.Config{SessionTTL: time.Hour}).
		WithBotRecords(w.bots, nil).WithPresence(presencepg.New(w.pool)).
		WithWebhooks(api.Webhooks{Store: hooks, Rates: webhook.NewRates(time.Now), Console: console, Unopened: func() {}})
}

func (h hookHTTP) signIn(as string, who grn.GRN) {
	h.hookWorld.t.Helper()
	token, err := authn.NewToken()
	require.NoError(h.hookWorld.t, err)
	require.NoError(h.hookWorld.t, authnpg.NewSessionStore(h.pool).Create(context.Background(), token, authn.NewSession(who, time.Hour)))
	h.tokens[as] = token
}

// answer is what a sender is told, without the time it was told at.
type answer struct {
	status int
	header http.Header
	body   string
}

func sendHook(server, address, secret, body string) (answer, error) {
	return sendHookBy(http.DefaultClient, server, address, secret, body)
}

func sendHookBy(client *http.Client, server, address, secret, body string) (answer, error) {
	req, err := http.NewRequest(http.MethodPost, server+address, strings.NewReader(body))
	if err != nil {
		return answer{}, err
	}
	if secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(body))
		req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	req.Header.Set("X-GitHub-Event", "issues")
	res, err := client.Do(req)
	if err != nil {
		return answer{}, err
	}
	defer func() { _ = res.Body.Close() }()
	said, err := io.ReadAll(res.Body)
	res.Header.Del("Date")
	return answer{res.StatusCode, res.Header, string(said)}, err
}

func (h hookHTTP) post(secret, body string) answer {
	h.hookWorld.t.Helper()
	got, err := sendHook(h.server.URL, h.address, secret, body)
	require.NoError(h.hookWorld.t, err)
	return got
}

func (h hookHTTP) requests(who, pc string) []any {
	h.hookWorld.t.Helper()
	status, _, got := h.do(who, http.MethodGet, "/v1/me/webhook-requests?pc="+pc, nil)
	require.Equal(h.hookWorld.t, http.StatusOK, status, got)
	return got["items"].([]any)
}

func (h hookHTTP) kept() int {
	return countRows(h.hookWorld.t, h.pool, `SELECT count(*) FROM webhook_requests r JOIN webhooks w ON w.id = r.webhook_id WHERE w.bot_grn = $1`, h.bot.String())
}

func TestWebhookHTTP_ARequestWaitsForThePCOnceAndIsTaken(t *testing.T) {
	h := newHookHTTP(t, "hookhttp")
	body := `{"text":"` + secret + `"}`
	require.Equal(t, http.StatusNotFound, h.post(h.secret+"0", body).status)

	var both [2]answer
	var errs [2]error
	var wait sync.WaitGroup
	for i := range both {
		wait.Go(func() { both[i], errs[i] = sendHook(h.server.URL, h.address, h.secret, body) })
	}
	wait.Wait()
	for i := range both {
		require.NoError(t, errs[i])
		assert.Equal(t, http.StatusAccepted, both[i].status, both[i].body)
	}
	assert.Equal(t, 1, h.kept(), "two at once are one")

	// The PC has the app just open: no presence says what its bots do.
	require.Zero(t, countRows(t, h.pool, `SELECT count(*) FROM presence_states WHERE participant_grn = $1`, h.bot.String()))
	waiting := h.requests("ada", deskPC)
	require.Len(t, waiting, 1)
	got := waiting[0].(map[string]any)
	assert.Equal(t, []any{automation("A"), "issues", body, false}, []any{got["automation"], got["event"], got["body"], got["cut"]})
	assert.Empty(t, h.requests("ada", lapPC), "another PC's list has none")
	h.signIn("ben", createPerson(t, h.users, "hookhttpben"))
	assert.Empty(t, h.requests("ben", deskPC))

	path := "/v1/me/webhook-requests/" + got["id"].(string)
	status, _, _ := h.do("ben", http.MethodDelete, path, nil)
	require.Equal(t, http.StatusNoContent, status)
	require.Len(t, h.requests("ada", deskPC), 1, "another person takes none of it")
	for range 2 {
		status, _, _ = h.do("ada", http.MethodDelete, path, nil)
		require.Equal(t, http.StatusNoContent, status)
	}
	assert.Empty(t, h.requests("ada", deskPC))
	assert.Equal(t, http.StatusAccepted, h.post(h.secret, body).status)
	assert.Equal(t, 1, h.kept(), "one that was taken is not taken again")
	assert.Empty(t, h.requests("ada", deskPC))
}

func TestWebhookHTTP_WhateverRefusesIsAnsweredAlike(t *testing.T) {
	ctx := context.Background()
	h := newHookHTTP(t, "hookalike")
	root := &watchedRoot{Root: fileRoot(t)}
	root.down.Store(true)
	keyless := h.serve(webhookpg.New(h.pool, documentpg.New(h.pool, yjsEngine(t), seal.NewKeyring(root)), nil))
	to := func(server, address, secret string) answer {
		got, err := sendHook(server, address, secret, "x")
		require.NoError(t, err)
		return got
	}
	first := to(h.server.URL, "/v1/webhooks/"+webhook.NewID().Address(), h.secret)
	require.Equal(t, http.StatusNotFound, first.status)

	assert.Equal(t, first, h.post("other", "x"), "another secret")
	assert.Equal(t, first, h.post("", "x"), "no signature")
	assert.Equal(t, first, to(keyless.URL, h.address, h.secret), "a secret that does not open")
	_, err := h.bots.SwitchPersonal(ctx, h.owner, h.bot, true)
	require.NoError(t, err)
	assert.Equal(t, first, h.post(h.secret, "x"), "a bot that is off")
	_, err = h.bots.SwitchPersonal(ctx, h.owner, h.bot, false)
	require.NoError(t, err)
	execSQL(t, h.pool, `UPDATE users SET deletion_requested_at = now(), deletion_due_at = now() + interval '7 days' WHERE grn = $1`, h.owner.String())
	assert.Equal(t, first, h.post(h.secret, "x"), "an account whose deletion was asked for")
	assert.Zero(t, h.kept())

	execSQL(t, h.pool, `UPDATE users SET deletion_requested_at = NULL, deletion_due_at = NULL WHERE grn = $1`, h.owner.String())
	assert.Equal(t, http.StatusAccepted, h.post(h.secret, "x").status, "control: nothing else is in the way")
}

func TestWebhookHTTP_PastALimitItMayComeAgain(t *testing.T) {
	h := newHookHTTP(t, "hookhttplimit")
	answers, errs := make([]answer, 30), make([]error, 30)
	var wait sync.WaitGroup
	for i := range answers {
		wait.Go(func() { answers[i], errs[i] = sendHook(h.server.URL, h.address, h.secret, fmt.Sprint("b", i)) })
	}
	wait.Wait()
	refused := -1
	for i, a := range answers {
		require.NoError(t, errs[i])
		if a.status == http.StatusTooManyRequests {
			assert.Equal(t, "60", a.header.Get("Retry-After"))
			refused = i
			continue
		}
		assert.Equal(t, http.StatusAccepted, a.status, a.body)
	}
	require.GreaterOrEqual(t, refused, 0)
	require.Equal(t, webhook.MaxWaiting, h.kept())

	id := h.requests("ada", deskPC)[0].(map[string]any)["id"].(string)
	status, _, _ := h.do("ada", http.MethodDelete, "/v1/me/webhook-requests/"+id, nil)
	require.Equal(t, http.StatusNoContent, status)
	assert.Equal(t, http.StatusAccepted, h.post(h.secret, fmt.Sprint("b", refused)).status)
	assert.Equal(t, webhook.MaxWaiting+1, h.kept())
}

func TestWebhookHTTP_ANewSecretIsTheOnlyOne(t *testing.T) {
	h := newHookHTTP(t, "hookhttpsecret")
	require.Equal(t, http.StatusAccepted, h.post(h.secret, "x").status)

	status, _, got := h.do("ada", http.MethodPost, "/v1/me/webhooks/"+automation("A")+"/secret", nil)
	require.Equal(t, http.StatusOK, status)

	assert.Empty(t, h.requests("ada", deskPC), "what waited went with the secret before")
	assert.Equal(t, http.StatusNotFound, h.post(h.secret, "y").status)
	assert.Equal(t, http.StatusAccepted, h.post(got["secret"].(string), "y").status)
}

func TestWebhookHTTP_ThePCWhoseBotItIsIsTold(t *testing.T) {
	h := newHookHTTP(t, "hookhttptold")
	h.signIn("laptop", h.owner)
	revision := 0
	told := func(who string, changes ...map[string]any) bool {
		revision++
		status, _, got := h.do(who, http.MethodPut, "/v1/me/runner", map[string]any{"revision": revision, "all": true, "changes": changes})
		require.Equal(t, http.StatusOK, status, got)
		return got["webhooks"].(bool)
	}
	online := map[string]any{"bot": h.bot.String(), "status": "online"}
	assert.False(t, told("ada", online), "nothing waits")
	require.Equal(t, http.StatusAccepted, h.post(h.secret, "x").status)

	assert.True(t, told("ada", online))
	assert.False(t, told("laptop"), "a PC that has no such bot is not told")
	id := h.requests("ada", deskPC)[0].(map[string]any)["id"].(string)
	status, _, _ := h.do("ada", http.MethodDelete, "/v1/me/webhook-requests/"+id, nil)
	require.Equal(t, http.StatusNoContent, status)
	assert.False(t, told("ada", online), "one that was taken waits no more")
}
