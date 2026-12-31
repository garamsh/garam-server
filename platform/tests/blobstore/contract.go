// Package blobstore holds what every blob.Store owes its callers, run
// against each implementation.
package blobstore

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/blob"
)

// Run runs the port's contract against store, which holds nothing.
func Run(t *testing.T, store blob.Store) {
	t.Helper()
	ctx := context.Background()
	require.Empty(t, names(t, store), "the store starts empty")

	t.Run("returns what was put, the largest object included", func(t *testing.T) {
		for name, data := range map[string][]byte{
			"small": []byte("sealed bytes\x00\xff"),
			"empty": {},
			"large": bytes.Repeat([]byte{0xa5}, blob.MaxObjectSize),
		} {
			require.NoError(t, store.Put(ctx, name, data))
			got, err := store.Get(ctx, name)
			require.NoError(t, err)
			assert.True(t, bytes.Equal(data, got), "%s: the bytes differ", name)
		}
		require.NoError(t, store.Delete(ctx, []string{"small", "empty", "large"}))
	})

	t.Run("replaces what a name held", func(t *testing.T) {
		require.NoError(t, store.Put(ctx, "again", []byte("first")))
		require.NoError(t, store.Put(ctx, "again", []byte("second")))
		got, err := store.Get(ctx, "again")
		require.NoError(t, err)
		assert.Equal(t, "second", string(got))
		require.NoError(t, store.Delete(ctx, []string{"again"}))
	})

	t.Run("refuses an object larger than it holds", func(t *testing.T) {
		require.Error(t, store.Put(ctx, "huge", make([]byte, blob.MaxObjectSize+1)))
		_, err := store.Get(ctx, "huge")
		assert.ErrorIs(t, err, blob.ErrNotFound)
	})

	t.Run("answers ErrNotFound for a name nothing holds", func(t *testing.T) {
		_, err := store.Get(ctx, "never")
		assert.ErrorIs(t, err, blob.ErrNotFound)
	})

	t.Run("streams what was put, within the caller's limit", func(t *testing.T) {
		data := bytes.Repeat([]byte("sealed bytes\x00\xff"), 10_000)
		require.NoError(t, store.Put(ctx, "streamed", data))
		for _, limit := range []int64{int64(len(data)), int64(len(data)) + 1} {
			got, err := readStream(ctx, store, "streamed", limit)
			require.NoError(t, err)
			assert.True(t, bytes.Equal(data, got), "limit %d: the bytes differ", limit)
		}
		for _, limit := range []int64{int64(len(data)) - 1, 1, 0} {
			got, err := readStream(ctx, store, "streamed", limit)
			assert.ErrorIs(t, err, blob.ErrTooLarge, "limit %d", limit)
			assert.LessOrEqual(t, int64(len(got)), limit, "limit %d", limit)
		}
		require.NoError(t, store.Put(ctx, "streamed", nil))
		got, err := readStream(ctx, store, "streamed", 0)
		require.NoError(t, err)
		assert.Empty(t, got)
		require.NoError(t, store.Delete(ctx, []string{"streamed"}))
		_, err = store.Stream(ctx, "streamed", 1)
		assert.ErrorIs(t, err, blob.ErrNotFound)
	})

	t.Run("deletes the names given and no other", func(t *testing.T) {
		for _, name := range []string{"a", "b", "c"} {
			require.NoError(t, store.Put(ctx, name, []byte(name)))
		}
		require.NoError(t, store.Delete(ctx, []string{"a", "c"}))
		_, err := store.Get(ctx, "a")
		assert.ErrorIs(t, err, blob.ErrNotFound)
		assert.Equal(t, []string{"b"}, names(t, store))
		require.NoError(t, store.Delete(ctx, []string{"a", "b"}), "one already gone counts as deleted")
		require.NoError(t, store.Delete(ctx, nil))
		assert.Empty(t, names(t, store))
	})

	t.Run("lists every object past one request's worth, in name order", func(t *testing.T) {
		// S3 answers at most 1000 names to a list and takes at most
		// 1000 to a delete.
		var want []string
		for i := range 1001 {
			want = append(want, "many/"+string([]byte{'a' + byte(i/676), 'a' + byte(i/26%26), 'a' + byte(i%26)}))
		}
		before := time.Now().Add(-time.Minute)
		for _, name := range want {
			require.NoError(t, store.Put(ctx, name, []byte("x")))
		}
		var got []string
		for o, err := range store.List(ctx) {
			require.NoError(t, err)
			got = append(got, o.Name)
			assert.True(t, o.Modified.After(before) && o.Modified.Before(time.Now().Add(time.Minute)),
				"%s was modified at %s", o.Name, o.Modified)
		}
		assert.Equal(t, want, got)
		require.NoError(t, store.Delete(ctx, want))
		assert.Empty(t, names(t, store))
	})

	t.Run("fails a call whose context has ended", func(t *testing.T) {
		ended, cancel := context.WithCancel(ctx)
		cancel()
		assert.Error(t, store.Put(ended, "late", []byte("x")))
		_, err := store.Get(ended, "late")
		assert.Error(t, err)
		assert.NotErrorIs(t, err, blob.ErrNotFound)
		_, err = store.Stream(ended, "late", 1)
		assert.Error(t, err)
		assert.NotErrorIs(t, err, blob.ErrNotFound)
	})
}

func readStream(ctx context.Context, store blob.Store, name string, limit int64) (data []byte, err error) {
	r, err := store.Stream(ctx, name, limit)
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, r.Close())
	}()
	return io.ReadAll(r)
}

func names(t *testing.T, store blob.Store) []string {
	t.Helper()
	var listed []string
	for o, err := range store.List(context.Background()) {
		require.NoError(t, err)
		listed = append(listed, o.Name)
	}
	return listed
}
