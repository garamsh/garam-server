package s3_test

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam-server/platform/internal/blob/s3"
	"github.com/garamsh/garam/lib/errorx"
)

const (
	accessKey = "AKIATESTACCESSKEY"
	secretKey = "test-secret-key-that-stays-here"
)

func store(t *testing.T, endpoint string, timeout time.Duration) *s3.Store {
	t.Helper()
	s, err := s3.New(s3.Config{
		Endpoint: endpoint, Region: "us-east-1", Bucket: "bucket", Prefix: "p/",
		AccessKey: accessKey, SecretKey: secretKey, Timeout: timeout,
	})
	require.NoError(t, err)
	return s
}

// calls makes each of the port's calls once and returns their errors.
func calls(s blob.Store) map[string]error {
	ctx := context.Background()
	_, got := s.Get(ctx, "name")
	_, streamed := s.Stream(ctx, "name", 1)
	var listed error
	for _, err := range s.List(ctx) {
		listed = err
	}
	return map[string]error{
		"put":    s.Put(ctx, "name", []byte("x")),
		"get":    got,
		"stream": streamed,
		"delete": s.Delete(ctx, []string{"name"}),
		"list":   listed,
	}
}

func TestStore_FailsInTimeWhenTheStoreStops(t *testing.T) {
	release := make(chan struct{})
	silent := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-release
	}))
	defer silent.Close()
	halfway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte("part of it"))
		w.(http.Flusher).Flush()
		<-release
	}))
	defer halfway.Close()
	// Deferred last, so it runs first: Close waits for the handlers.
	defer close(release)

	const limit = 300 * time.Millisecond
	for name, endpoint := range map[string]string{"never answers": silent.URL, "stops midway": halfway.URL} {
		t.Run(name, func(t *testing.T) {
			s := store(t, endpoint, limit)
			started := time.Now()
			_, err := s.Get(context.Background(), "name")
			require.Error(t, err)
			assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err))
			assert.Less(t, time.Since(started), 10*limit)
		})
	}
	t.Run("a stream that stops midway", func(t *testing.T) {
		started := time.Now()
		r, err := store(t, halfway.URL, limit).Stream(context.Background(), "name", 1000)
		require.NoError(t, err)
		defer func() { _ = r.Close() }()
		got, err := io.ReadAll(r)
		assert.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err))
		assert.Equal(t, "part of it", string(got))
		assert.Less(t, time.Since(started), 10*limit)
	})
	t.Run("every call", func(t *testing.T) {
		started := time.Now()
		for op, err := range calls(store(t, silent.URL, limit)) {
			assert.ErrorIs(t, err, context.DeadlineExceeded, op)
		}
		assert.Less(t, time.Since(started), 40*limit)
	})
}

func TestStore_FailsWhenNothingListens(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	endpoint := "http://" + listener.Addr().String()
	require.NoError(t, listener.Close())

	for op, err := range calls(store(t, endpoint, 5*time.Second)) {
		require.Error(t, err, op)
		assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err), op)
		assert.ErrorContains(t, err, "connection refused", op)
		assert.NotContains(t, err.Error(), accessKey, op)
		assert.NotContains(t, err.Error(), secretKey, op)
	}
}

func TestStore_SaysTheStatusAndCodeOfARefusalAndNotItsWords(t *testing.T) {
	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, "<Error><Code>AccessDenied</Code><Message>no: "+
			r.Header.Get("Authorization")+" "+secretKey+"</Message></Error>")
	}))
	defer refusing.Close()

	for op, err := range calls(store(t, refusing.URL, 5*time.Second)) {
		require.Error(t, err, op)
		assert.ErrorContains(t, err, "403 AccessDenied", op)
		assert.NotContains(t, err.Error(), accessKey, op)
		assert.NotContains(t, err.Error(), secretKey, op)
	}
}

func TestStore_DeleteReportsAnObjectLeftBehind(t *testing.T) {
	answer := ""
	answering := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = io.WriteString(w, "<DeleteResult><Error><Key>p/name</Key><Code>"+answer+"</Code></Error></DeleteResult>")
	}))
	defer answering.Close()
	s := store(t, answering.URL, 5*time.Second)

	answer = "NoSuchKey"
	require.NoError(t, s.Delete(context.Background(), []string{"name"}), "one already gone counts as deleted")
	answer = "InternalError"
	assert.ErrorContains(t, s.Delete(context.Background(), []string{"name"}), "InternalError")
}

func TestStore_GetRefusesAnObjectLargerThanAnyStored(t *testing.T) {
	size := blob.MaxObjectSize
	answering := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(make([]byte, size))
	}))
	defer answering.Close()
	s := store(t, answering.URL, 5*time.Second)

	got, err := s.Get(context.Background(), "name")
	require.NoError(t, err)
	require.Len(t, got, blob.MaxObjectSize)
	size++
	_, err = s.Get(context.Background(), "name")
	assert.Equal(t, errorx.KindDataLoss, errorx.KindOf(err))
}

func TestNew_RefusesAnEndpointThatIsNotAPlainURL(t *testing.T) {
	for _, endpoint := range []string{
		"store:9000", "ftp://store", "https://", "https://user:pass@store", "https://store?x=1", "https://store#x",
	} {
		_, err := s3.New(s3.Config{Endpoint: endpoint})
		require.Error(t, err, endpoint)
		assert.NotContains(t, err.Error(), "pass@", endpoint)
	}
}

// TestStore_NamesWhatADeletionLeft reads an answer that refuses one of
// three, which the caller keeps on its list, and says one was gone.
func TestStore_NamesWhatADeletionLeft(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = io.WriteString(w, `<?xml version="1.0"?><DeleteResult>
			<Error><Key>p/two</Key><Code>AccessDenied</Code></Error>
			<Error><Key>p/three</Key><Code>NoSuchKey</Code></Error></DeleteResult>`)
	}))
	defer srv.Close()
	err := store(t, srv.URL, time.Second).Delete(context.Background(), []string{"one", "two", "three"})
	var left *blob.NotDeletedError
	require.ErrorAs(t, err, &left)
	assert.Equal(t, []string{"two"}, left.Names)
	assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err))
	assert.Contains(t, err.Error(), "AccessDenied")
}

func TestStore_StreamsAnObjectLargerThanItPutsAndGivesTheCallerTheirOwnTime(t *testing.T) {
	large := bytes.Repeat([]byte{0x5a}, blob.MaxObjectSize+1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(large)))
		_, _ = w.Write(large)
	}))
	defer server.Close()
	const limit = 200 * time.Millisecond

	r, err := store(t, server.URL, limit).Stream(context.Background(), "name", int64(len(large)))
	require.NoError(t, err)
	defer func() { _ = r.Close() }()
	first := make([]byte, 1)
	_, err = io.ReadFull(r, first)
	require.NoError(t, err)
	// Longer than the limit of a call, between two reads.
	time.Sleep(2 * limit)
	rest, err := io.ReadAll(r)

	require.NoError(t, err)
	assert.Len(t, rest, len(large)-1)
}

func TestStore_SizeSaysHowManyBytesAnObjectHoldsWithoutReadingIt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead || !strings.HasSuffix(r.URL.Path, "/name") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Length", "41943040")
	}))
	defer srv.Close()
	s := store(t, srv.URL, time.Second)

	size, err := s.Size(context.Background(), "name")
	require.NoError(t, err)
	_, missing := s.Size(context.Background(), "other")

	assert.Equal(t, int64(41943040), size)
	assert.ErrorIs(t, missing, blob.ErrNotFound)
}
