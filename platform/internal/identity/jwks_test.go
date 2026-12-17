package identity_test

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam/lib/errorx"
)

// publisher is one app's JWKS URL: it answers whatever its fields say
// and counts what it was asked.
type publisher struct {
	status       int
	body         string
	cacheControl string
	asked        int
}

type jwksFixture struct {
	app    *publisher
	now    time.Time
	source *identity.JWKSKeys
}

func newJWKSFixture(t *testing.T, other identity.KeySource) *jwksFixture {
	t.Helper()
	f := &jwksFixture{app: &publisher{status: http.StatusOK}, now: noon}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/moved-to" {
			_, _ = io.WriteString(w, f.app.body)
			return
		}
		f.app.asked++
		w.Header().Set("Cache-Control", f.app.cacheControl)
		w.Header().Set("Location", "/moved-to")
		w.WriteHeader(f.app.status)
		_, _ = io.WriteString(w, f.app.body)
	}))
	t.Cleanup(server.Close)
	urls, err := identity.ParseJWKSURLs([]byte(`{"` + billingSlug + `":"` + server.URL + `/jwks"}`))
	require.NoError(t, err)
	f.source = identity.NewJWKSKeys(identity.JWKSConfig{
		URLs: urls, Other: other, Logger: slog.New(slog.DiscardHandler),
		Client: server.Client(), Now: func() time.Time { return f.now },
	})
	return f
}

// kids asks the source for slug's keys naming kid and answers the kids
// it holds.
func (f *jwksFixture) kids(t *testing.T, slug, kid string) ([]string, error) {
	t.Helper()
	keys, err := f.source.Keys(t.Context(), slug, kid)
	var kids []string
	for _, k := range keys {
		kids = append(kids, k.KID)
	}
	return kids, err
}

func published(t *testing.T, private *rsa.PrivateKey, kid string) jose.JSONWebKey {
	t.Helper()
	return jose.JSONWebKey{Key: &private.PublicKey, KeyID: kid, Algorithm: "RS256", Use: "sig"}
}

func jwks(t *testing.T, keys ...jose.JSONWebKey) string {
	t.Helper()
	raw, err := json.Marshal(jose.JSONWebKeySet{Keys: append([]jose.JSONWebKey{}, keys...)})
	require.NoError(t, err)
	return string(raw)
}

func TestJWKSKeys_CacheForTheMaxAgeWithinTheBounds(t *testing.T) {
	key := rsaKey(t)
	for name, tc := range map[string]struct {
		cacheControl string
		held         time.Duration
	}{
		"max-age":             {"public, max-age=600", 10 * time.Minute},
		"no header":           {"", time.Minute},
		"no-cache":            {"max-age=600, no-cache", time.Minute},
		"under a minute":      {"max-age=1", time.Minute},
		"over an hour":        {"max-age=86400", time.Hour},
		"a max-age not a num": {"max-age=soon", time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			f := newJWKSFixture(t, nil)
			f.app.body, f.app.cacheControl = jwks(t, published(t, key, "a")), tc.cacheControl

			_, err := f.kids(t, billingSlug, "a")
			require.NoError(t, err)
			f.now = noon.Add(tc.held - time.Second)
			_, err = f.kids(t, billingSlug, "a")
			require.NoError(t, err)
			assert.Equal(t, 1, f.app.asked, "held until the age")
			f.now = noon.Add(tc.held)
			_, err = f.kids(t, billingSlug, "a")
			require.NoError(t, err)
			assert.Equal(t, 2, f.app.asked, "asked again at the age")
		})
	}
}

func TestJWKSKeys_AskAgainForAnUnknownKIDOnceAMinute(t *testing.T) {
	first, second := rsaKey(t), rsaKey(t)
	f := newJWKSFixture(t, nil)
	f.app.body, f.app.cacheControl = jwks(t, published(t, first, "a")), "max-age=3600"
	kids, err := f.kids(t, billingSlug, "a")
	require.NoError(t, err)
	require.Equal(t, []string{"a"}, kids)

	f.app.body = jwks(t, published(t, first, "a"), published(t, second, "b"))
	f.now = noon.Add(time.Minute - time.Second)
	kids, err = f.kids(t, billingSlug, "b")
	require.NoError(t, err)
	assert.Equal(t, []string{"a"}, kids, "not asked within the minute")
	assert.Equal(t, 1, f.app.asked)

	f.now = noon.Add(time.Minute)
	kids, err = f.kids(t, billingSlug, "b")
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, kids)
	assert.Equal(t, 2, f.app.asked)

	for range 3 {
		_, err = f.kids(t, billingSlug, "nobody")
		require.NoError(t, err)
	}
	assert.Equal(t, 2, f.app.asked, "unknown kids do not drive the URL")
}

// Each answer here is refused: with no set read yet the app's keys are
// unavailable, and a set already read is kept.
func TestJWKSKeys_KeepTheLastSetWhereAFetchFails(t *testing.T) {
	key, other := rsaKey(t), rsaKey(t)
	small, err := rsa.GenerateKey(rand.Reader, 1024)
	require.NoError(t, err)
	good := jwks(t, published(t, key, "a"))
	with := func(change func(*jose.JSONWebKey)) string {
		k := published(t, other, "b")
		change(&k)
		return jwks(t, k)
	}
	for name, bad := range map[string]publisher{
		"a status other than 200": {status: http.StatusInternalServerError, body: good},
		"a redirect":              {status: http.StatusFound, body: good},
		"not JSON":                {body: "x"},
		"no keys member":          {body: `{}`},
		"too large":               {body: good + strings.Repeat(" ", 64<<10)},
		"three keys":              {body: jwks(t, published(t, key, "a"), published(t, other, "b"), published(t, other, "c"))},
		"no kid":                  {body: with(func(k *jose.JSONWebKey) { k.KeyID = "" })},
		"a kid not base64url":     {body: with(func(k *jose.JSONWebKey) { k.KeyID = "b.1" })},
		"one kid twice":           {body: jwks(t, published(t, key, "b"), published(t, other, "b"))},
		"another algorithm":       {body: with(func(k *jose.JSONWebKey) { k.Algorithm = "PS256" })},
		"a key for encryption":    {body: with(func(k *jose.JSONWebKey) { k.Use = "enc" })},
		"a private key":           {body: with(func(k *jose.JSONWebKey) { k.Key = other })},
		"a key too small":         {body: with(func(k *jose.JSONWebKey) { k.Key = &small.PublicKey })},
		"a symmetric key":         {body: with(func(k *jose.JSONWebKey) { k.Key, k.Algorithm = []byte("0123456789abcdef"), "" })},
	} {
		t.Run(name, func(t *testing.T) {
			if bad.status == 0 {
				bad.status = http.StatusOK
			}

			unread := newJWKSFixture(t, nil)
			*unread.app = bad
			kids, err := unread.kids(t, billingSlug, "a")
			assert.Empty(t, kids)
			assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err))

			read := newJWKSFixture(t, nil)
			read.app.body = good
			_, err = read.kids(t, billingSlug, "a")
			require.NoError(t, err)
			bad.asked = read.app.asked
			*read.app = bad
			read.now = noon.Add(2 * time.Hour)
			kids, err = read.kids(t, billingSlug, "a")
			require.NoError(t, err)
			assert.Equal(t, []string{"a"}, kids)
			assert.Equal(t, 2, read.app.asked, "it was asked and the answer refused")
		})
	}
}

func TestJWKSKeys_TakeAnEmptySetAsNoKey(t *testing.T) {
	f := newJWKSFixture(t, nil)
	f.app.body = jwks(t, published(t, rsaKey(t), "a"))
	_, err := f.kids(t, billingSlug, "a")
	require.NoError(t, err)

	f.app.body, f.now = jwks(t), noon.Add(time.Minute)
	kids, err := f.kids(t, billingSlug, "a")
	require.NoError(t, err)
	assert.Empty(t, kids, "an app that withdraws every key is believed")
}

func TestJWKSKeys_AskTheOtherSourceOnlyForAnAppWithNoURL(t *testing.T) {
	fromFile := identity.FixedKeys{
		billingSlug: {publicKeyOf(t, rsaKey(t))},
		codehubSlug: {publicKeyOf(t, rsaKey(t))},
	}
	f := newJWKSFixture(t, fromFile)
	f.app.status = http.StatusInternalServerError

	kids, err := f.kids(t, codehubSlug, "any")
	require.NoError(t, err)
	assert.Equal(t, []string{fromFile[codehubSlug][0].KID}, kids)

	kids, err = f.kids(t, billingSlug, fromFile[billingSlug][0].KID)
	assert.Empty(t, kids, "a named app never falls back to the file")
	assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err))

	kids, err = newJWKSFixture(t, nil).kids(t, codehubSlug, "any")
	require.NoError(t, err)
	assert.Empty(t, kids)
}

// The whole authentication: an assertion naming the published kid is
// admitted, and one naming another is refused as a bad client.
func TestPrincipals_AuthenticateByAPublishedKey(t *testing.T) {
	private := rsaKey(t)
	f := newJWKSFixture(t, nil)
	thumbprint := publicKeyOf(t, private).KID
	f.app.body = jwks(t, published(t, private, thumbprint))
	principals := principalsFrom(f.source, listing())

	_, err := authenticate(principals, identity.RouteExchange, "10.0.0.1",
		billingID.String(), assertion(t, private, billingID, jtiA))
	require.NoError(t, err)

	f.app.body, f.now = jwks(t, published(t, private, "renamed")), noon.Add(2*time.Minute)
	_, err = authenticate(principals, identity.RouteExchange, "10.0.0.1",
		billingID.String(), assertion(t, private, billingID, jtiB))
	assert.Error(t, err)
}

func TestParseJWKSURLs(t *testing.T) {
	urls, err := identity.ParseJWKSURLs([]byte(`{"billing":"https://billing.example/jwks.json"}`))
	require.NoError(t, err)
	assert.Equal(t, identity.JWKSURLs{"billing": "https://billing.example/jwks.json"}, urls)

	for name, raw := range map[string]string{
		"not an object":      `["https://billing.example"]`,
		"not a slug":         `{"Not A Slug":"https://billing.example"}`,
		"http":               `{"billing":"http://billing.example"}`,
		"relative":           `{"billing":"/jwks.json"}`,
		"user information":   `{"billing":"https://u:p@billing.example"}`,
		"a fragment":         `{"billing":"https://billing.example/#a"}`,
		"an empty URL value": `{"billing":""}`,
	} {
		_, err := identity.ParseJWKSURLs([]byte(raw))
		assert.Equal(t, errorx.KindInvalidArgument, errorx.KindOf(err), name)
	}
}
