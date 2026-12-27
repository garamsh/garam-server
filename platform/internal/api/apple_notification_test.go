package api_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
)

// appleNotice is the claims of a notice Apple signs, as it documents them.
func appleNotice(issuer, event string, at time.Time) map[string]any {
	return map[string]any{"iss": issuer, "aud": "web-id", "iat": at.Unix(), "jti": "n1",
		"events": map[string]any{"type": event, "sub": "001234.abc.0042", "event_time": at.Unix()}}
}

// TestReceiveAppleNotification_EndsTheSignInsBeforeIt: a notice of either
// audience that ends the consent ends what the person signed in to by
// Apple before its time, as often as it comes, and one of the forwarding
// is answered alike and ends nothing.
func TestReceiveAppleNotification_EndsTheSignInsBeforeIt(t *testing.T) {
	f, apple, post := appleNoticeFixture(t)
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	person, err := authn.ProviderSignIn("apple", authn.AppleSubject("001234.abc.0042"))
	require.NoError(t, err)
	want := signInKey(person) + at.UTC().Format(time.RFC3339)

	for _, event := range []string{"email-disabled", "email-enabled", "something-new"} {
		assert.Equal(t, http.StatusOK, post(apple.sign(t, appleNotice(apple.url, event, at))).Code, event)
	}
	assert.Empty(t, f.signIns.ended)

	for name, change := range map[string]func(claims, event map[string]any){
		"consent-revoked": func(_, _ map[string]any) {},
		"account-deleted": func(_, event map[string]any) { event["type"] = "account-deleted" },
		"the app's":       func(claims, _ map[string]any) { claims["aud"] = "app-id" },
		"in milliseconds": func(_, event map[string]any) { event["event_time"] = at.UnixMilli() },
		"in a string": func(claims, event map[string]any) {
			raw, err := json.Marshal(event)
			require.NoError(t, err)
			claims["events"] = string(raw)
		},
	} {
		f.signIns.ended = nil
		claims := appleNotice(apple.url, "consent-revoked", at)
		change(claims, claims["events"].(map[string]any))
		signed := apple.sign(t, claims)
		for range 2 {
			rec := post(signed)
			assert.Equal(t, http.StatusOK, rec.Code, name)
			assert.Empty(t, rec.Body.String(), name)
		}
		assert.Equal(t, []string{want, want}, f.signIns.ended, name)
	}
}

// TestReceiveAppleNotification_RefusesWhatIsNotApples: each changes
// nothing. The notice each is made of is taken, as the control.
func TestReceiveAppleNotification_RefusesWhatIsNotApples(t *testing.T) {
	f, apple, post := appleNoticeFixture(t)
	at := time.Now().Add(-time.Hour)
	good := func() map[string]any { return appleNotice(apple.url, "consent-revoked", at) }
	with := func(claim string, value any) string {
		claims := good()
		claims[claim] = value
		if value == nil {
			delete(claims, claim)
		}
		return apple.sign(t, claims)
	}
	event := func(claim string, value any) string {
		events := maps.Clone(good()["events"].(map[string]any))
		events[claim] = value
		return with("events", events)
	}
	require.Equal(t, http.StatusOK, post(apple.sign(t, good())).Code)
	require.Len(t, f.signIns.ended, 1)

	ahead := time.Now().Add(time.Hour)
	own, other := strings.Split(apple.sign(t, good()), "."), strings.Split(event("sub", "another"), ".")
	for name, tc := range map[string]struct {
		payload string
		status  int
	}{
		"another's signature":      {newIDProvider(t).sign(t, good()), http.StatusUnauthorized},
		"a changed payload":        {strings.Join([]string{own[0], other[1], own[2]}, "."), http.StatusUnauthorized},
		"another issuer":           {with("iss", "https://evil.example"), http.StatusUnauthorized},
		"another audience":         {with("aud", "someone-else"), http.StatusUnauthorized},
		"two audiences":            {with("aud", []string{"web-id", "someone-else"}), http.StatusUnauthorized},
		"issued ahead":             {with("iat", ahead.Unix()), http.StatusUnauthorized},
		"no time of issue":         {with("iat", nil), http.StatusUnauthorized},
		"of a time ahead":          {event("event_time", ahead.Unix()), http.StatusUnauthorized},
		"of no time":               {event("event_time", nil), http.StatusUnauthorized},
		"of nothing that happened": {event("type", ""), http.StatusUnauthorized},
		"of nobody":                {event("sub", ""), http.StatusUnauthorized},
		"an ID token":              {with("events", nil), http.StatusUnauthorized},
		"no JWT":                   {"x", http.StatusUnauthorized},
		"nothing":                  {"", http.StatusBadRequest},
		"too long":                 {strings.Repeat("a", 8193), http.StatusBadRequest},
		"far too long":             {strings.Repeat("a", 1<<20), http.StatusRequestEntityTooLarge},
	} {
		rec := post(tc.payload)
		assert.Equal(t, tc.status, rec.Code, "%s: %s", name, rec.Body.String())
	}
	assert.Len(t, f.signIns.ended, 1)
}

// TestReceiveAppleNotification_IsNotFoundWithoutApple: where garam does not
// sign in with Apple there is no such route.
func TestReceiveAppleNotification_IsNotFoundWithoutApple(t *testing.T) {
	f := newFixture(t)
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", "/auth/apple/notifications", `{"payload":"x"}`).Code)
}

func appleNoticeFixture(t *testing.T) (*fixture, *idProvider, func(payload string) *httptest.ResponseRecorder) {
	t.Helper()
	f, apple := newFixture(t), newIDProvider(t)
	notices, err := authn.NewAppleNotices(t.Context(), []string{"web-id", "app-id"}, apple.url)
	require.NoError(t, err)
	f.server.WithAppleNotices(notices)
	return f, apple, func(payload string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, versioned("/auth/apple/notifications"), strings.NewReader(jsonOf(t, map[string]any{"payload": payload})))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		return rec
	}
}
