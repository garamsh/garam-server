package cli

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	garamapi "github.com/garamsh/garam/api"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/mail/sns"
)

// sentElsewhere are the writes another site's sender posts, which the
// listener takes from anywhere.
var sentElsewhere = []string{
	"POST /v1/auth/login/{provider}",
	"POST /v1/auth/callback/{provider}",
	"POST /mail/sns",
	"POST /slack/events",
	"POST /v1/webhooks/{webhook}",
	"POST /oauth/token",
}

var pathParameter = regexp.MustCompile(`\{[^}]+\}`)

// unsafeRoutes is every operation of the specification that is not a
// safe method, and what another service sends, which it does not list.
func unsafeRoutes(t *testing.T) []string {
	t.Helper()
	var spec struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	require.NoError(t, yaml.Unmarshal(garamapi.OpenAPI, &spec))
	routes := []string{"POST /mail/sns", "POST /slack/events"}
	for path, operations := range spec.Paths {
		for method := range operations {
			switch method {
			case "post", "put", "patch", "delete":
				routes = append(routes, strings.ToUpper(method)+" "+path)
			}
		}
	}
	require.Greater(t, len(routes), 100, "the specification's routes were read")
	return routes
}

// TestAPIHandler_TakesACookiesWriteFromItsOwnOriginAlone walks every
// write of the surface through the handler serve api listens with, so a
// route added to the specification is held by being listed there.
func TestAPIHandler_TakesACookiesWriteFromItsOwnOriginAlone(t *testing.T) {
	// Internal: the wrapping is the composition root's.
	var out lines
	srv := api.NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, api.Config{})
	handler := recordingObservability(&out).apiHandler(srv, map[string]http.Handler{
		sns.Route:            http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }),
		api.SlackEventsRoute: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }),
	})

	for _, route := range unsafeRoutes(t) {
		method, path, _ := strings.Cut(route, " ")
		path = pathParameter.ReplaceAllString(path, "x")
		exempt := false
		for _, other := range sentElsewhere {
			m, p, _ := strings.Cut(other, " ")
			exempt = exempt || m == method && pathParameter.ReplaceAllString(p, "x") == path
		}
		for _, site := range []string{"cross-site", "same-site"} {
			req := httptest.NewRequest(method, path, strings.NewReader("{}"))
			req.Header.Set("Content-Type", "text/plain")
			req.Header.Set("Sec-Fetch-Site", site)
			req.AddCookie(&http.Cookie{Name: "garam_session", Value: "s"})
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			refused := strings.Contains(rec.Body.String(), `"reason":"other_site"`)
			assert.Equal(t, !exempt, refused, "%s %s: %d %s", site, route, rec.Code, rec.Body)
			if !exempt {
				assert.Equal(t, http.StatusForbidden, rec.Code, route)
			}
		}
	}
}

// TestAPIHandler_JudgesWhereAWriteCameFrom holds which requests the
// refusal reaches, at one route.
func TestAPIHandler_JudgesWhereAWriteCameFrom(t *testing.T) {
	// Internal: the wrapping is the composition root's.
	var out lines
	srv := api.NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, api.Config{})
	handler := recordingObservability(&out).apiHandler(srv, nil)
	for name, c := range map[string]struct {
		method  string
		headers map[string]string
		refused bool
	}{
		"same origin":   {"POST", map[string]string{"Sec-Fetch-Site": "same-origin"}, false},
		"typed address": {"POST", map[string]string{"Sec-Fetch-Site": "none"}, false},
		"no browser":    {"POST", nil, false},
		"a read":        {"GET", map[string]string{"Sec-Fetch-Site": "cross-site"}, false},
		"a bearer beside the cookie": {"POST",
			map[string]string{"Sec-Fetch-Site": "cross-site", "Authorization": "Bearer t"}, false},
		"a DPoP token beside the cookie": {"POST",
			map[string]string{"Sec-Fetch-Site": "cross-site", "Authorization": "DPoP t"}, false},
		"an old browser on the host it asked": {"POST",
			map[string]string{"Origin": "https://example.com"}, false},
		"an old browser behind a web app": {"POST",
			map[string]string{"Origin": "https://console.test", "X-Forwarded-Host": "console.test"}, false},
		"an old browser from another origin": {"POST",
			map[string]string{"Origin": "https://site.test", "X-Forwarded-Host": "console.test"}, true},
		"an opaque origin": {"POST", map[string]string{"Origin": "null"}, true},
		"same-site naming the forwarded host": {"POST",
			map[string]string{"Sec-Fetch-Site": "same-site", "Origin": "https://site.test",
				"X-Forwarded-Host": "site.test"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(c.method, "/v1/me", nil)
			for header, value := range c.headers {
				req.Header.Set(header, value)
			}
			req.AddCookie(&http.Cookie{Name: "garam_session", Value: "s"})
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			assert.Equal(t, c.refused, strings.Contains(rec.Body.String(), `"reason":"other_site"`), rec.Body.String())
		})
	}
}
