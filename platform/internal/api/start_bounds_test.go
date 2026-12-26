package api_test

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/api"
)

// The bounds are spelled here rather than imported, so a change to one
// is a change to what a test says.
const (
	wantStartsPerClient  = 30
	wantStartsPerNetwork = 150
)

// startKind is one way a sign-in starts before anybody is signed in.
type startKind struct {
	name string
	req  func() *http.Request
	// admitted and refused are the statuses of each.
	admitted, refused int
	// taken counts the slots of the deployment's own bound.
	taken func(f *fixture) int
}

func startKinds() []startKind {
	form := func(path, body string) func() *http.Request {
		return func() *http.Request {
			req := httptest.NewRequest(http.MethodPost, versioned(path), strings.NewReader(body))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			return req
		}
	}
	states := func(f *fixture) int { return len(f.states.expiryOf) }
	return []startKind{
		{"login link", func() *http.Request {
			return httptest.NewRequest(http.MethodGet, versioned("/auth/login/google"), nil)
		}, http.StatusFound, http.StatusFound, states},
		{"login form", form("/auth/login/google", ""), http.StatusFound, http.StatusFound, states},
		{"device code", form("/auth/device", "client_id=garam-cli"), http.StatusOK, http.StatusTooManyRequests,
			func(f *fixture) int { return len(f.devices.issued) }},
	}
}

// behindProxy is a fixture whose peer is the deployment's own proxy, so
// X-Forwarded-For names the client.
func behindProxy(t *testing.T) *fixture {
	t.Helper()
	return newFixtureConfigured(t, api.Config{SessionTTL: time.Hour, TokenURL: fixtureTokenURL,
		Proxies: api.Proxies{Own: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}}})
}

// start sends one start of kind as forwarded says it came, and answers
// whether it was admitted.
func (k startKind) start(t *testing.T, f *fixture, forwarded string) bool {
	t.Helper()
	req := k.req()
	req.Header.Set("X-Forwarded-For", forwarded)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	limited := rec.Header().Get("Retry-After") != ""
	if !limited {
		require.Equal(t, k.admitted, rec.Code, rec.Body.String())
		return true
	}
	require.Equal(t, k.refused, rec.Code, rec.Body.String())
	seconds, err := strconv.Atoi(rec.Header().Get("Retry-After"))
	require.NoError(t, err)
	assert.InDelta(t, 600, seconds, 60)
	return false
}

func TestSignInStarts_AreBoundedForOneAddressAlone(t *testing.T) {
	for _, kind := range startKinds() {
		t.Run(kind.name, func(t *testing.T) {
			f := behindProxy(t)
			for range wantStartsPerClient {
				require.True(t, kind.start(t, f, "198.51.100.7"))
			}
			assert.False(t, kind.start(t, f, "198.51.100.7"))
			assert.Equal(t, wantStartsPerClient, kind.taken(f), "a refused start takes no slot of the deployment's")
			// What a client writes left of its own address is not read.
			assert.False(t, kind.start(t, f, "203.0.113.9, 198.51.100.7"))
			assert.True(t, kind.start(t, f, "198.51.100.8"), "another address has its own")
		})
	}
}

func TestSignInStarts_AreBoundedForAnIPv6Network(t *testing.T) {
	for _, kind := range startKinds() {
		t.Run(kind.name, func(t *testing.T) {
			f := behindProxy(t)
			address := func(subnet int) string { return "2001:db8:1:" + strconv.Itoa(subnet) + "::1" }
			// One /64 past its own bound spends nothing of its network's.
			for range wantStartsPerClient {
				require.True(t, kind.start(t, f, address(1)))
			}
			for range wantStartsPerNetwork {
				require.False(t, kind.start(t, f, address(1)))
			}
			for i := wantStartsPerClient; i < wantStartsPerNetwork; i++ {
				require.True(t, kind.start(t, f, address(2+i/wantStartsPerClient)), "start %d", i)
			}
			assert.False(t, kind.start(t, f, address(99)))
			assert.True(t, kind.start(t, f, "2001:db8:2::1"), "another network has its own")
		})
	}
}

// A refused login lands on the sign-in page, which says so, and keeps
// where the login was to land.
func TestLogin_PastTheBoundLandsOnTheSignInPage(t *testing.T) {
	f := newFixture(t)
	var rec *httptest.ResponseRecorder
	for range wantStartsPerClient + 1 {
		req := httptest.NewRequest(http.MethodPost, versioned("/auth/login/google"),
			strings.NewReader(url.Values{"next": {"/console/chat"}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec = httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
	}
	assert.Equal(t, "/login?error=too_many_sign_ins&next=%2Fconsole%2Fchat", rec.Header().Get("Location"))
	assert.Empty(t, rec.Result().Cookies())
}

// The CLI's poll of a code it was given is not a start.
func TestDeviceToken_IsNotBoundAsAStartIs(t *testing.T) {
	f := newFixture(t)
	for range wantStartsPerClient + 1 {
		rec := f.postForm(t, "/auth/device/token", pollForm)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.Empty(t, rec.Header().Get("Retry-After"))
	}
}

// A request a browser sends for something other than a page is refused
// and counts nothing.
func TestLogin_IsStartedByOpeningItAlone(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		t.Run(method, func(t *testing.T) {
			f := newFixture(t)
			start := func(dest string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(method, versioned("/auth/login/google"), nil)
				if method == http.MethodPost {
					req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				}
				if dest != "" {
					req.Header.Set("Sec-Fetch-Dest", dest)
				}
				rec := httptest.NewRecorder()
				f.handler.ServeHTTP(rec, req)
				return rec
			}
			for _, dest := range []string{"image", "iframe", "script", "empty"} {
				for range wantStartsPerClient {
					require.Equal(t, http.StatusForbidden, start(dest).Code, dest)
				}
			}
			assert.Empty(t, f.states.expiryOf)
			for i := range wantStartsPerClient {
				rec := start([]string{"document", ""}[i%2])
				require.Equal(t, http.StatusFound, rec.Code)
				require.Empty(t, rec.Header().Get("Retry-After"))
			}
		})
	}
}
