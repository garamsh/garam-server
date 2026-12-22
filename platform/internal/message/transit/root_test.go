package transit_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/message/transit"
	"github.com/garamsh/garam/lib/errorx"
)

// rootOver answers the root key cowork-root on a server that answers
// with f.
func rootOver(t *testing.T, f http.HandlerFunc) *transit.Root {
	t.Helper()
	srv := httptest.NewTLSServer(f)
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	caFile, tokenFile := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "token")
	require.NoError(t, os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600))
	require.NoError(t, os.WriteFile(tokenFile, []byte(token), 0o600))
	r, err := transit.NewRoot(transit.Settings{Address: srv.URL, CAFile: caFile, TokenFile: tokenFile, Key: "cowork-root"})
	require.NoError(t, err)
	return r
}

// TestRoot_CallsTheThreePathsItsPolicyGrants holds what the root sends:
// one path for each of what it does, under the token it was given.
func TestRoot_CallsTheThreePathsItsPolicyGrants(t *testing.T) {
	ctx := context.Background()
	asked := map[string]map[string]string{}
	r := rootOver(t, func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, token, req.Header.Get("X-Vault-Token"))
		body := map[string]string{}
		assert.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		asked[req.URL.Path] = body
		if strings.Contains(req.URL.Path, "/decrypt/") {
			writeData(w, map[string]string{"plaintext": base64.StdEncoding.EncodeToString([]byte("key"))})
			return
		}
		writeData(w, map[string]string{"ciphertext": "vault:v2:abc"})
	})
	wrapped, err := r.Wrap(ctx, []byte("key"))
	require.NoError(t, err)
	assert.Equal(t, "vault:v2:abc", wrapped)
	plaintext, err := r.Unwrap(ctx, "vault:v1:abc")
	require.NoError(t, err)
	assert.Equal(t, "key", string(plaintext))
	rewrapped, err := r.Rewrap(ctx, "vault:v1:abc")
	require.NoError(t, err)
	assert.Equal(t, "vault:v2:abc", rewrapped)
	assert.Equal(t, map[string]map[string]string{
		"/v1/transit/encrypt/cowork-root": {"plaintext": base64.StdEncoding.EncodeToString([]byte("key"))},
		"/v1/transit/decrypt/cowork-root": {"ciphertext": "vault:v1:abc"},
		"/v1/transit/rewrap/cowork-root":  {"ciphertext": "vault:v1:abc"},
	}, asked)
}

// TestRoot_AnAnswerItCannotUseIsAnErrorWithoutWhatWasAnswered holds
// that an outage is unavailable, that an odd answer is not, and that no
// error carries the key or the token.
func TestRoot_AnAnswerItCannotUseIsAnErrorWithoutWhatWasAnswered(t *testing.T) {
	ctx := context.Background()
	key := []byte("the-space-key")
	for name, c := range map[string]struct {
		status      int
		data        map[string]string
		unavailable bool
	}{
		"sealed":              {status: http.StatusServiceUnavailable, unavailable: true},
		"denied":              {status: http.StatusForbidden},
		"no ciphertext":       {status: http.StatusOK, data: map[string]string{"ciphertext": "the-space-key"}},
		"plaintext in no b64": {status: http.StatusOK, data: map[string]string{"plaintext": "the-space-key!"}},
	} {
		r := rootOver(t, func(w http.ResponseWriter, _ *http.Request) {
			if c.status != http.StatusOK {
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(`{"errors":["permission denied"]}`))
				return
			}
			writeData(w, c.data)
		})
		_, wrapErr := r.Wrap(ctx, key)
		_, openErr := r.Unwrap(ctx, "vault:v1:abc")
		_, rewrapErr := r.Rewrap(ctx, "vault:v1:abc")
		for _, err := range []error{wrapErr, openErr, rewrapErr} {
			require.Error(t, err, name)
			assert.Equal(t, c.unavailable, errorx.IsKind(err, errorx.KindUnavailable), "%s: %v", name, err)
			for _, secret := range []string{"the-space-key", base64.StdEncoding.EncodeToString(key), token} {
				assert.NotContains(t, err.Error(), secret, name)
			}
		}
	}
	_, err := rootOver(t, func(http.ResponseWriter, *http.Request) { t.Error("asked") }).Unwrap(ctx, "file:v1:abc")
	assert.True(t, errorx.IsKind(err, errorx.KindDataLoss), "a key the file root wrapped is not sent: %v", err)

	// OpenBao answers 400 for a ciphertext it cannot open, which is one
	// owner's, and for a plaintext it does not take, which is garam's.
	refusing := rootOver(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"errors":["cipher: message authentication failed"]}`))
	})
	_, err = refusing.Unwrap(ctx, "vault:v1:abc")
	assert.True(t, errorx.IsKind(err, errorx.KindDataLoss), "%v", err)
	_, err = refusing.Rewrap(ctx, "vault:v1:abc")
	assert.True(t, errorx.IsKind(err, errorx.KindDataLoss), "%v", err)
	_, err = refusing.Wrap(ctx, key)
	assert.True(t, errorx.IsKind(err, errorx.KindInternal), "%v", err)
}
