package cli

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/photo"
	"github.com/garamsh/garam/lib/cowork"

	"github.com/garamsh/garam-server/platform/internal/blob/memory"
)

// storeEnv sets every variable of the store, with an endpoint nothing
// listens at, and returns the two credentials.
func storeEnv(t *testing.T) (accessKey, secretKey string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	endpoint := "http://" + listener.Addr().String()
	require.NoError(t, listener.Close())

	accessKey, secretKey = "AKIACLITESTKEY", "cli-test-secret-that-stays-here"
	dir := t.TempDir()
	for name, value := range map[string]string{"access": accessKey, "secret": secretKey} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(value+"\n"), 0o600))
	}
	for name, value := range map[envName]string{
		envCoworkS3Endpoint:      endpoint,
		envCoworkS3Region:        "us-east-1",
		envCoworkS3Bucket:        "bucket",
		envCoworkS3Prefix:        "p/",
		envCoworkS3AccessKeyFile: filepath.Join(dir, "access"),
		envCoworkS3SecretKeyFile: filepath.Join(dir, "secret"),
	} {
		t.Setenv(string(name), value)
	}
	return accessKey, secretKey
}

func clearStoreEnv(t *testing.T) {
	t.Helper()
	for _, name := range append([]envName{envCoworkFileLimit, envCoworkFilesLimit, envCoworkFileKeep, envOrgExportsLimit}, coworkFileStoreEnv...) {
		t.Setenv(string(name), "")
	}
}

func TestCoworkFileSettings_NothingSetIsNoStoreAndTheDefaults(t *testing.T) {
	clearStoreEnv(t)
	files, err := coworkFileSettings()
	require.NoError(t, err)
	assert.Nil(t, files.Store)
	assert.Equal(t, int64(500<<20), files.FileLimit)
	assert.Equal(t, int64(10<<30), files.FilesLimit)
	assert.Equal(t, int64(100<<30), files.ExportsLimit)
	assert.Equal(t, 7*24*time.Hour, files.Keep)
}

func TestCoworkFileSettings_ReadsTheLimits(t *testing.T) {
	clearStoreEnv(t)
	t.Setenv(string(envCoworkFileLimit), "1024")
	t.Setenv(string(envCoworkFilesLimit), "4096")
	t.Setenv(string(envOrgExportsLimit), "8192")
	t.Setenv(string(envCoworkFileKeep), "36h")
	files, err := coworkFileSettings()
	require.NoError(t, err)
	assert.Equal(t, int64(1024), files.FileLimit)
	assert.Equal(t, int64(4096), files.FilesLimit)
	assert.Equal(t, int64(8192), files.ExportsLimit)
	assert.Equal(t, 36*time.Hour, files.Keep)
}

func TestCoworkFileSettings_RefusesALimitThatIsNotPositive(t *testing.T) {
	for name, values := range map[envName][]string{
		envCoworkFileLimit:  {"0", "-1", "10GiB"},
		envCoworkFilesLimit: {"0", "-1", "1.5"},
		envOrgExportsLimit:  {"0", "-1", "1.5"},
		envCoworkFileKeep:   {"0s", "-1h", "7d"},
	} {
		for _, value := range values {
			clearStoreEnv(t)
			t.Setenv(string(name), value)
			_, err := coworkFileSettings()
			assert.ErrorContains(t, err, string(name), value)
		}
	}
}

func TestCoworkFileSettings_RefusesAStoreSetInPart(t *testing.T) {
	for _, missing := range coworkFileStoreEnv {
		t.Run("without "+string(missing), func(t *testing.T) {
			clearStoreEnv(t)
			storeEnv(t)
			t.Setenv(string(missing), "")
			_, err := coworkFileSettings()
			assert.ErrorContains(t, err, string(missing)+" missing")
		})
		t.Run("with "+string(missing)+" alone", func(t *testing.T) {
			clearStoreEnv(t)
			t.Setenv(string(missing), "x")
			_, err := coworkFileSettings()
			assert.ErrorContains(t, err, "set in part")
		})
	}
}

func TestCoworkFileSettings_RefusesACredentialFileOthersCanRead(t *testing.T) {
	clearStoreEnv(t)
	_, secretKey := storeEnv(t)
	require.NoError(t, os.Chmod(os.Getenv(string(envCoworkS3SecretKeyFile)), 0o644))
	_, err := coworkFileSettings()
	require.ErrorContains(t, err, string(envCoworkS3SecretKeyFile))
	assert.NotContains(t, err.Error(), secretKey)
}

func TestCoworkFileSettings_StartsWithTheStoreDownAndLogsIt(t *testing.T) {
	clearStoreEnv(t)
	accessKey, secretKey := storeEnv(t)
	files, err := coworkFileSettings()
	require.NoError(t, err)
	require.NotNil(t, files.Store)

	var log bytes.Buffer
	reachCoworkFileStore(context.Background(), slog.New(slog.NewTextHandler(&log, nil)), files.Store)
	assert.Contains(t, log.String(), "level=WARN")
	assert.Contains(t, log.String(), "connection refused")
	assert.NotContains(t, log.String(), accessKey)
	assert.NotContains(t, log.String(), secretKey)
}

func TestReachCoworkFileStore_SaysAStoreThatAnswersIsReached(t *testing.T) {
	var log bytes.Buffer
	reachCoworkFileStore(context.Background(), slog.New(slog.NewTextHandler(&log, nil)), memory.New())
	assert.Contains(t, log.String(), "level=INFO")
	assert.NotContains(t, log.String(), "level=WARN")
}

// TestBoundedAPIBodies_AFileAndAPartAreReadPastTheListenersBound holds
// that a Cowork file and a part of one reach their routes, and that no
// other body does.
func TestBoundedAPIBodies_AFileAndAPartAreReadPastTheListenersBound(t *testing.T) {
	read := boundedAPIBodies(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		}
	}))
	const org = "/v1/orgs/acme/cowork"
	for _, c := range []struct {
		method, path string
		size, want   int
	}{
		{http.MethodPut, org + "/uploads/u/parts/0", cowork.PieceSize, http.StatusOK},
		{http.MethodPut, org + "/uploads/u/parts/0", cowork.PieceSize + 2, http.StatusRequestEntityTooLarge},
		{http.MethodPut, org + "/pages/p/file", document.MaxFileBytes, http.StatusOK},
		{http.MethodPut, org + "/nodes/p/file", document.MaxFileBytes, http.StatusOK},
		{http.MethodPut, org + "/pages/p/file", document.MaxFileBytes + 2, http.StatusRequestEntityTooLarge},
		{http.MethodPost, org + "/uploads", 2 * maxRequestBody, http.StatusRequestEntityTooLarge},
		{http.MethodPost, org + "/pages", 2 * maxRequestBody, http.StatusRequestEntityTooLarge},
		{http.MethodPost, org + "/pages", maxRequestBody, http.StatusOK},
		{http.MethodPut, "/v1/me/photo", photo.MaxUploadBytes + 1, http.StatusOK},
		{http.MethodPut, "/v1/me/photo", photo.MaxUploadBytes + 2, http.StatusRequestEntityTooLarge},
	} {
		rec := httptest.NewRecorder()
		read.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, bytes.NewReader(make([]byte, c.size))))
		assert.Equal(t, c.want, rec.Code, "%s %s of %d", c.method, c.path, c.size)
	}
}
