package fcm

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"github.com/garamsh/garam-server/platform/internal/device"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func answering(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)),
		Header: http.Header{"Content-Type": {"application/json"}, "Location": {"https://elsewhere.invalid/"}}}
}

func serviceAccount(t *testing.T, edit ...map[string]any) []byte {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	file := map[string]any{"type": "service_account", "client_email": "push@p.iam.gserviceaccount.com",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		"token_uri":   "https://oauth2.googleapis.com/token"}
	return written(t, file, edit...)
}

// externalAccount is a workload's identity, whose subject token is read
// from a file.
func externalAccount(t *testing.T, edit ...map[string]any) []byte {
	t.Helper()
	subject := filepath.Join(t.TempDir(), "token")
	require.NoError(t, os.WriteFile(subject, []byte("subject-token"), 0o600))
	file := map[string]any{"type": "external_account",
		"audience":           "//iam.googleapis.com/projects/1/locations/global/workloadIdentityPools/p/providers/c",
		"subject_token_type": "urn:ietf:params:oauth:token-type:jwt",
		"token_url":          "https://sts.googleapis.com/v1/token",
		"service_account_impersonation_url": "https://iamcredentials.googleapis.com/v1/projects/-/" +
			"serviceAccounts/push@p.iam.gserviceaccount.com:generateAccessToken",
		"credential_source": map[string]any{"file": subject}}
	return written(t, file, edit...)
}

func written(t *testing.T, file map[string]any, edit ...map[string]any) []byte {
	t.Helper()
	for _, members := range edit {
		for name, value := range members {
			file[name] = value
		}
	}
	out, err := json.Marshal(file)
	require.NoError(t, err)
	return out
}

// fakeGoogle answers what a credential asks on the way to a push, and records
// every address asked.
func fakeGoogle(t *testing.T, asked *[]string, send func(*http.Request) (*http.Response, error)) roundTrip {
	return func(r *http.Request) (*http.Response, error) {
		*asked = append(*asked, r.URL.String())
		switch r.URL.Host {
		case "oauth2.googleapis.com", "sts.googleapis.com":
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			form, err := url.ParseQuery(string(body))
			require.NoError(t, err)
			if scope := form.Get("scope"); r.URL.Host == "sts.googleapis.com" {
				assert.Equal(t, "https://www.googleapis.com/auth/cloud-platform", scope,
					"the exchange is for asking to act as the account alone")
			}
			return answering(http.StatusOK, `{"access_token":"first","token_type":"Bearer","expires_in":3600,
				"issued_token_type":"urn:ietf:params:oauth:token-type:access_token"}`), nil
		case "iamcredentials.googleapis.com":
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			assert.Contains(t, string(body), `"scope":["https://www.googleapis.com/auth/firebase.messaging"]`)
			return answering(http.StatusOK, `{"accessToken":"acting","expireTime":"2099-01-01T00:00:00Z"}`), nil
		case "fcm.googleapis.com":
			return send(r)
		}
		t.Errorf("asked %s", r.URL)
		return nil, errors.New("not Google")
	}
}

func TestPushSendsTheFixedSentenceAndNothingElse(t *testing.T) {
	for _, tc := range []struct {
		kind, bearer, language, sentence string
		file                             func(*testing.T, ...map[string]any) []byte
		asks                             []string
	}{
		{"service_account", "first", "ko", "새 메시지", serviceAccount,
			[]string{"https://oauth2.googleapis.com/token"}},
		{"external_account", "acting", "en", "New message", externalAccount,
			[]string{"https://sts.googleapis.com/v1/token", "https://iamcredentials.googleapis.com/v1/projects/-/" +
				"serviceAccounts/push@p.iam.gserviceaccount.com:generateAccessToken"}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			var asked []string
			var sent, header string
			p, err := New(Config{Credentials: tc.file(t), Type: tc.kind, ProjectID: "garam-1"},
				fakeGoogle(t, &asked, func(r *http.Request) (*http.Response, error) {
					body, err := io.ReadAll(r.Body)
					require.NoError(t, err)
					assert.Equal(t, http.MethodPost, r.Method)
					sent, header = string(body), r.Header.Get("Authorization")
					return answering(http.StatusOK, `{"name":"projects/garam-1/messages/1"}`), nil
				}))
			require.NoError(t, err)
			require.NoError(t, p.Push(t.Context(), device.PushToken{
				Platform: device.PlatformAndroid, Token: "fcm:token", Language: tc.language, Registration: "r"}))

			assert.Equal(t, append(tc.asks, "https://fcm.googleapis.com/v1/projects/garam-1/messages:send"), asked)
			assert.Equal(t, "Bearer "+tc.bearer, header)
			assert.Equal(t, `{"message":{"android":{"collapse_key":"garam.message","priority":"HIGH","ttl":"86400s"},`+
				`"data":{"body":"`+tc.sentence+`"},"token":"fcm:token"}}`, sent)
		})
	}
}

func TestPushSaysWhatGoogleAnsweredWithoutTheToken(t *testing.T) {
	const token = "a-phone's-token"
	const unregistered = `{"error":{"message":"a-phone's-token","details":[{"errorCode":"UNREGISTERED"}]}}`
	const invalid = `{"error":{"message":"a-phone's-token","details":[{"errorCode":"INVALID_ARGUMENT"}]}}`
	credentials := serviceAccount(t)
	for name, tc := range map[string]struct {
		status int
		body   string
		want   error
	}{
		"gone":        {http.StatusNotFound, unregistered, device.ErrPushGone},
		"no project":  {http.StatusNotFound, `{}`, device.ErrPushDeclined},
		"bad request": {http.StatusBadRequest, invalid, device.ErrPushDeclined},
		"too many":    {http.StatusTooManyRequests, `{}`, device.ErrPushLater},
		"failed":      {http.StatusInternalServerError, `{}`, device.ErrPushLater},
		"unavailable": {http.StatusServiceUnavailable, `{}`, device.ErrPushLater},
		"sent off":    {http.StatusTemporaryRedirect, ``, device.ErrPushDeclined},
		"not reached": {0, ``, device.ErrPushLater},
	} {
		t.Run(name, func(t *testing.T) {
			var asked []string
			p, err := New(Config{Credentials: credentials, Type: "service_account", ProjectID: "garam-1"},
				fakeGoogle(t, &asked, func(*http.Request) (*http.Response, error) {
					if tc.status == 0 {
						return nil, errors.New("dial failed")
					}
					return answering(tc.status, tc.body), nil
				}))
			require.NoError(t, err)
			err = p.Push(t.Context(), device.PushToken{Platform: device.PlatformAndroid, Token: token, Language: "en"})
			require.ErrorIs(t, err, tc.want)
			assert.NotContains(t, err.Error(), token)
			assert.Len(t, asked, 2, "a redirect is not followed")
		})
	}
}

type tokenSource func() (*oauth2.Token, error)

func (f tokenSource) Token() (*oauth2.Token, error) { return f() }

func TestPushWaitsForAnAccessTokenNoLongerThanItsContext(t *testing.T) {
	p, err := New(Config{Credentials: serviceAccount(t), Type: "service_account", ProjectID: "garam-1"}, nil)
	require.NoError(t, err)
	var asked atomic.Int32
	release := make(chan struct{})
	defer close(release)
	p.tokens = tokenSource(func() (*oauth2.Token, error) {
		asked.Add(1)
		<-release
		return nil, errors.New("too late")
	})
	for range 3 {
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		began := time.Now()
		err := p.Push(ctx, device.PushToken{Platform: device.PlatformAndroid, Token: "t", Language: "en"})
		cancel()
		require.ErrorIs(t, err, device.ErrPushLater)
		assert.Less(t, time.Since(began), time.Second)
	}
	assert.Equal(t, int32(1), asked.Load(), "one request is on its way at a time")
}

func TestNewTakesGoogleAddressesAlone(t *testing.T) {
	_, err := New(Config{Credentials: serviceAccount(t), Type: "service_account", ProjectID: "garam-1"}, nil)
	require.NoError(t, err)
	_, err = New(Config{Credentials: externalAccount(t), Type: "external_account", ProjectID: "garam-1"}, nil)
	require.NoError(t, err)

	elsewhere := []string{"https://elsewhere.invalid/token", "http://sts.googleapis.com/v1/token",
		"https://evilgoogleapis.com/token", "https://googleapis.com.elsewhere.invalid/token",
		"https://sts.googleapis.com:8443/token", "https://elsewhere.invalid@sts.googleapis.com/token"}
	for _, member := range []string{"token_uri", "token_url", "token_info_url", "service_account_impersonation_url"} {
		kind, file := "external_account", externalAccount
		if member == "token_uri" {
			kind, file = "service_account", serviceAccount
		}
		for _, address := range elsewhere {
			_, err := New(Config{Credentials: file(t, map[string]any{member: address}), Type: kind,
				ProjectID: "garam-1"}, nil)
			require.ErrorContains(t, err, member, address)
		}
	}
	for name, tc := range map[string]Config{
		"another universe": {Credentials: externalAccount(t, map[string]any{"universe_domain": "elsewhere.invalid"}),
			Type: "external_account", ProjectID: "garam-1"},
		"a program": {Credentials: externalAccount(t, map[string]any{"credential_source": map[string]any{
			"executable": map[string]any{"command": "/bin/true"}}}), Type: "external_account", ProjectID: "garam-1"},
		"an address to ask": {Credentials: externalAccount(t, map[string]any{"credential_source": map[string]any{
			"url": "http://169.254.169.254/"}}), Type: "external_account", ProjectID: "garam-1"},
		"not the type said":        {Credentials: serviceAccount(t), Type: "external_account", ProjectID: "garam-1"},
		"a type not taken":         {Credentials: serviceAccount(t), Type: "authorized_user", ProjectID: "garam-1"},
		"a project that is a path": {Credentials: serviceAccount(t), Type: "service_account", ProjectID: "a/../b"},
		"not JSON":                 {Credentials: []byte("key"), Type: "service_account", ProjectID: "garam-1"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := New(tc, nil)
			require.Error(t, err)
		})
	}
}
