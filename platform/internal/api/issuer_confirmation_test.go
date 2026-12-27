package api_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
)

// cancel posts the confirmation page's cancel as a browser would from
// a page of origin.
func cancel(t *testing.T, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	h := issuerHandlerOver(t, liveSessions{}, identity.WithDPoP(dpop.NewVerifier(dpoptest.NewStore(nil), nil)), identity.WithClients([]identity.Client{{
		ID: "mobile", Kind: identity.ClientNative, RedirectURIs: []string{"sh.garam.mobile:/oauth/callback"},
	}}, nil, nil, nil))
	request := url.Values{
		"response_type": {"code"}, "client_id": {"mobile"}, "scope": {"openid"}, "state": {"xyz"},
		"redirect_uri":          {"sh.garam.mobile:/oauth/callback"},
		"code_challenge":        {"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"},
		"code_challenge_method": {"S256"},
	}
	form := url.Values{"request": {request.Encode()}, "decision": {"cancel"}}
	req := httptest.NewRequest(http.MethodPost, "https://garam.test/oauth/authorize", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAnswerAuthorization_APageOfThisOriginIsRedirected(t *testing.T) {
	for name, headers := range map[string]map[string]string{
		"by origin": {"Origin": "https://garam.test"},
		// A page whose referrer policy is no-referrer sends this origin.
		"with an origin withheld": {"Origin": "null", "Sec-Fetch-Site": "same-origin"},
	} {
		rec := cancel(t, headers)

		require.Equal(t, http.StatusSeeOther, rec.Code, name+": "+rec.Body.String())
		assert.Contains(t, rec.Header().Get("Location"), "sh.garam.mobile:/oauth/callback?", name)
		assert.Contains(t, rec.Header().Get("Location"), "error=access_denied", name)
		assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"), name)
	}
}

func TestAnswerAuthorization_AnyOtherSenderIsRefused(t *testing.T) {
	for name, headers := range map[string]map[string]string{
		"no origin":      {},
		"another origin": {"Origin": "https://evil.test"},
		"another site":   {"Origin": "https://garam.test", "Sec-Fetch-Site": "cross-site"},
		"a null origin":  {"Origin": "null"},
	} {
		rec := cancel(t, headers)

		assert.Equal(t, http.StatusForbidden, rec.Code, name)
		assert.Empty(t, rec.Header().Get("Location"), name)
	}
}
