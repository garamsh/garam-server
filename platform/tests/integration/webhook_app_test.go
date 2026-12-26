package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	platformsdk "github.com/garamsh/garam/lib/platform-sdk-go"
	"github.com/garamsh/garam/lib/session"
)

// signedInApp is the desktop app's session with the API over the
// webhooks of w, signed in as its person by the code the app signs in
// by, and the origin the API is served at.
func (w hookWorld) signedInApp() (app *session.Session, origin string) {
	w.t.Helper()
	ctx := w.t.Context()
	listener, issuer := issuerAt(w.t, w.pool)
	srv := w.api(w.hooks).WithIdentity(issuer)
	listener.Config.Handler = http.StripPrefix("/api",
		apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{ErrorHandlerFunc: api.BindingError}))
	token, err := authn.NewToken()
	require.NoError(w.t, err)
	require.NoError(w.t, authnpg.NewSessionStore(w.pool).Create(ctx, token, authn.NewSession(w.owner, time.Hour)))

	app = session.New(session.App{Name: "garam-desktop", SignIn: "sign in", Client: "desktop"}, listener.URL,
		filepath.Join(w.t.TempDir(), "session.json"), listener.Client())
	w.t.Cleanup(app.Close)
	sign, err := app.Authorize(ctx)
	require.NoError(w.t, err)
	browser := make(chan error, 1)
	go func() { browser <- openIn(ctx, listener.Client(), sign.URL, token) }()
	require.NoError(w.t, app.Complete(ctx, sign))
	require.NoError(w.t, <-browser)
	return app, listener.URL
}

// openIn opens target as a browser signed in on the site with token,
// and follows it back to the app.
func openIn(ctx context.Context, client *http.Client, target, token string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.AddCookie(&http.Cookie{Name: "garam_session", Value: token})
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// TestWebhookApp_TheAppsOwnClientMakesFetchesAndTakes calls the routes as
// garam-desktop's internal/account does: by lib/session and the client
// of garam's specification, reading the fields and the statuses the app
// reads.
func TestWebhookApp_TheAppsOwnClientMakesFetchesAndTakes(t *testing.T) {
	w := newHookWorld(t, "hookapp")
	app, origin := w.signedInApp()
	ctx := t.Context()
	garam, err := app.SignedIn(ctx)
	require.NoError(t, err)
	id, pc := automation("B"), deskPC

	made, err := garam.PutMyWebhookWithResponse(ctx, id, platformsdk.WebhookPut{Bot: w.bot.String()})
	require.NoError(t, err)
	require.NotNil(t, made.JSON201, string(made.Body))
	hook := made.JSON201.Webhook
	kept, err := garam.PutMyWebhookWithResponse(ctx, id, platformsdk.WebhookPut{Bot: w.bot.String()})
	require.NoError(t, err)
	require.NotNil(t, kept.JSON200, string(kept.Body))
	assert.Equal(t, hook.Address, kept.JSON200.Webhook.Address)
	listed, err := garam.ListMyWebhooksWithResponse(ctx, &platformsdk.ListMyWebhooksParams{Pc: pc})
	require.NoError(t, err)
	require.NotNil(t, listed.JSON200, string(listed.Body))
	bots := map[string]string{}
	for _, h := range listed.JSON200.Items {
		bots[h.Automation] = h.Bot
	}
	assert.Equal(t, map[string]string{automation("A"): w.bot.String(), id: w.bot.String()}, bots)
	renewed, err := garam.ReplaceMyWebhookSecretWithResponse(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, renewed.JSON200, string(renewed.Body))
	assert.NotEqual(t, made.JSON201.Secret, renewed.JSON200.Secret)

	path, ok := strings.CutPrefix(hook.Address, "https://garam.example")
	require.True(t, ok, hook.Address)
	sent, err := sendHookBy(app.HTTP, origin, path, renewed.JSON200.Secret, "words")
	require.NoError(t, err)
	require.Equal(t, http.StatusAccepted, sent.status, sent.body)
	told, err := garam.ReportMyRunnerWithResponse(ctx, platformsdk.RunnerReport{Revision: 1, All: new(true),
		Changes: &[]platformsdk.RunnerBot{{Bot: w.bot.String(), Status: platformsdk.PresenceOnline}}})
	require.NoError(t, err)
	require.NotNil(t, told.JSON200, string(told.Body))
	require.NotNil(t, told.JSON200.Webhooks)
	assert.True(t, *told.JSON200.Webhooks)
	waiting, err := garam.ListMyWebhookRequestsWithResponse(ctx, &platformsdk.ListMyWebhookRequestsParams{Pc: pc})
	require.NoError(t, err)
	require.NotNil(t, waiting.JSON200, string(waiting.Body))
	assert.Equal(t, "no-store", waiting.HTTPResponse.Header.Get("Cache-Control"))
	require.Len(t, waiting.JSON200.Items, 1)
	request := waiting.JSON200.Items[0]
	require.NotNil(t, request.Event)
	assert.Equal(t, []any{id, "issues", "words", false}, []any{request.Automation, *request.Event, request.Body, request.Cut})
	assert.WithinDuration(t, time.Now(), request.ReceivedAt, time.Minute)

	// What is not there any more is taken and deleted all the same.
	for range 2 {
		taken, err := garam.TakeMyWebhookRequestWithResponse(ctx, request.Id)
		require.NoError(t, err)
		assert.Equal(t, http.StatusNoContent, taken.StatusCode(), string(taken.Body))
	}
	for range 2 {
		deleted, err := garam.DeleteMyWebhookWithResponse(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, http.StatusNoContent, deleted.StatusCode(), string(deleted.Body))
	}

	// The app reads a 404 without a detail as a garam with no webhooks.
	gone, err := garam.ReplaceMyWebhookSecretWithResponse(ctx, id)
	require.NoError(t, err)
	assertRefusedInWords(t, http.StatusNotFound, gone.StatusCode(), gone.Body)
	nobodys, err := garam.PutMyWebhookWithResponse(ctx, id, platformsdk.WebhookPut{Bot: strings.TrimSuffix(w.bot.String(), w.bot.Identifier) + uuid.NewString()})
	require.NoError(t, err)
	assertRefusedInWords(t, http.StatusNotFound, nobodys.StatusCode(), nobodys.Body)
}

// assertRefusedInWords holds that a refusal has the status and is a
// problem that says why.
func assertRefusedInWords(t *testing.T, want, status int, body []byte) {
	t.Helper()
	assert.Equal(t, want, status)
	var problem platformsdk.Error
	require.NoError(t, json.Unmarshal(body, &problem), string(body))
	require.NotNil(t, problem.Detail, string(body))
	assert.NotEmpty(t, *problem.Detail)
}
