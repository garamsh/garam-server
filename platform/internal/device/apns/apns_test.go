package apns

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/device"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func answering(status int) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Location": {"https://elsewhere.invalid/"}},
		Body: io.NopCloser(strings.NewReader(`{"reason":"said"}`))}
}

func newKey(t *testing.T) (*ecdsa.PrivateKey, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	return key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func config(key []byte, environment string) Config {
	return Config{Key: key, KeyID: "KEY123", TeamID: "TEAM123", Topic: "sh.garam.app", Environment: environment}
}

func TestPushSendsTheFixedSentenceAndNothingElse(t *testing.T) {
	for _, tc := range []struct{ environment, host, language, body string }{
		{"production", "api.push.apple.com", "ko", `{"aps":{"alert":{"body":"새 메시지"},"mutable-content":1}}`},
		{"development", "api.sandbox.push.apple.com", "en", `{"aps":{"alert":{"body":"New message"},"mutable-content":1}}`},
	} {
		t.Run(tc.environment, func(t *testing.T) {
			key, pemKey := newKey(t)
			now := time.Unix(1_800_000_000, 0)
			var sent []*http.Request
			var bodies []string
			p, err := New(config(pemKey, tc.environment), roundTrip(func(r *http.Request) (*http.Response, error) {
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				sent, bodies = append(sent, r), append(bodies, string(body))
				return answering(http.StatusOK), nil
			}), func() time.Time { return now })
			require.NoError(t, err)
			to := device.PushToken{Platform: device.PlatformIOS, Token: "ab12", Language: tc.language, Registration: "r"}
			require.NoError(t, p.Push(t.Context(), to))
			now = now.Add(signedFor - time.Second)
			require.NoError(t, p.Push(t.Context(), to))
			now = now.Add(time.Second)
			require.NoError(t, p.Push(t.Context(), to))

			require.Len(t, sent, 3)
			assert.Equal(t, http.MethodPost, sent[0].Method)
			assert.Equal(t, "https://"+tc.host+"/3/device/ab12", sent[0].URL.String())
			assert.Equal(t, tc.body, bodies[0])
			authorization := sent[0].Header.Get("Authorization")
			assert.Equal(t, http.Header{"Authorization": {authorization}, "Apns-Topic": {"sh.garam.app"},
				"Apns-Push-Type": {"alert"}, "Apns-Priority": {"10"},
				// A day after it was sent.
				"Apns-Expiration": {"1800086400"}}, sent[0].Header)
			assert.Equal(t, "1800089099", sent[1].Header.Get("Apns-Expiration"), "a day after its own sending")
			assert.Equal(t, authorization, sent[1].Header.Get("Authorization"), "one token for 45 minutes")
			assert.NotEqual(t, authorization, sent[2].Header.Get("Authorization"), "then a new one")

			token, ok := strings.CutPrefix(authorization, "bearer ")
			require.True(t, ok)
			signed, err := jose.ParseSigned(token, []jose.SignatureAlgorithm{jose.ES256})
			require.NoError(t, err)
			assert.Equal(t, "KEY123", signed.Signatures[0].Header.KeyID)
			claims, err := signed.Verify(&key.PublicKey)
			require.NoError(t, err)
			assert.JSONEq(t, `{"iss":"TEAM123","iat":1800000000}`, string(claims))
		})
	}
}

func TestPushSaysWhatAppleAnsweredWithoutTheToken(t *testing.T) {
	const token = "beefbeefbeef"
	_, key := newKey(t)
	for name, tc := range map[string]struct {
		status int
		want   error
	}{
		"gone":           {http.StatusGone, device.ErrPushGone},
		"too many":       {http.StatusTooManyRequests, device.ErrPushLater},
		"failed":         {http.StatusInternalServerError, device.ErrPushLater},
		"shut down":      {http.StatusServiceUnavailable, device.ErrPushLater},
		"bad request":    {http.StatusBadRequest, device.ErrPushDeclined},
		"forbidden":      {http.StatusForbidden, device.ErrPushDeclined},
		"sent off":       {http.StatusTemporaryRedirect, device.ErrPushDeclined},
		"not reached":    {0, device.ErrPushLater},
		"not of Apple's": {-1, device.ErrPushDeclined},
	} {
		t.Run(name, func(t *testing.T) {
			asked := 0
			p, err := New(config(key, "production"), roundTrip(func(*http.Request) (*http.Response, error) {
				asked++
				if tc.status == 0 {
					return nil, errors.New("dial failed")
				}
				return answering(tc.status), nil
			}), time.Now)
			require.NoError(t, err)
			to := device.PushToken{Platform: device.PlatformIOS, Token: token, Language: "en"}
			want := 1
			if tc.status == -1 {
				to.Token, want = "../"+token, 0
			}
			err = p.Push(t.Context(), to)
			require.ErrorIs(t, err, tc.want)
			assert.NotContains(t, err.Error(), token)
			assert.Equal(t, want, asked, "a redirect is not followed")
		})
	}
}

func TestPushReadsWhyAppleRefused(t *testing.T) {
	const token = "beefbeefbeef"
	_, key := newKey(t)
	for name, tc := range map[string]struct {
		status       int
		reason, said string
		want         error
	}{
		"a bad token":        {http.StatusBadRequest, "BadDeviceToken", "", device.ErrPushGone},
		"another topic":      {http.StatusBadRequest, "BadTopic", "BadTopic", device.ErrPushDeclined},
		"a bad signature":    {http.StatusForbidden, "InvalidProviderToken", "InvalidProviderToken", device.ErrPushDeclined},
		"an echo":            {http.StatusBadRequest, "bad " + token, "answered 400 :", device.ErrPushDeclined},
		"the word elsewhere": {http.StatusForbidden, "BadDeviceToken", "403", device.ErrPushDeclined},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := New(config(key, "production"), roundTrip(func(*http.Request) (*http.Response, error) {
				answer := answering(tc.status)
				answer.Body = io.NopCloser(strings.NewReader(`{"reason":"` + tc.reason + `"}`))
				return answer, nil
			}), time.Now)
			require.NoError(t, err)
			err = p.Push(t.Context(), device.PushToken{Platform: device.PlatformIOS, Token: token, Language: "en"})
			require.ErrorIs(t, err, tc.want)
			assert.Contains(t, err.Error(), tc.said)
			assert.NotContains(t, err.Error(), token)
		})
	}
}

func TestNewRefusesWhatItCannotSignWith(t *testing.T) {
	_, key := newKey(t)
	for name, edit := range map[string]func(*Config){
		"environment": func(c *Config) { c.Environment = "https://elsewhere.invalid" },
		"key ID":      func(c *Config) { c.KeyID = "" },
		"team":        func(c *Config) { c.TeamID = "" },
		"topic":       func(c *Config) { c.Topic = "" },
		"not PEM":     func(c *Config) { c.Key = []byte("key") },
		"not a key": func(c *Config) {
			c.Key = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("key")})
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := config(key, "production")
			edit(&c)
			_, err := New(c, nil, time.Now)
			require.Error(t, err)
		})
	}
}
