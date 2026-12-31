package seal

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/errorx"
)

// scriptedRoot answers what it is told to, and counts.
type scriptedRoot struct {
	err   error
	calls int
}

func (r *scriptedRoot) Wrap(_ context.Context, plaintext []byte) (string, error) {
	r.calls++
	return string(plaintext), r.err
}

func (r *scriptedRoot) Unwrap(_ context.Context, wrapped string) ([]byte, error) {
	r.calls++
	return []byte(wrapped), r.err
}

func (r *scriptedRoot) Rewrap(_ context.Context, wrapped string) (string, error) {
	r.calls++
	return wrapped, r.err
}

// TestKeyring_ARootOutOfReachIsAskedAgainOnceAWhile holds that calls
// are refused at once while the root key cannot be reached, that one
// asks again when the while has passed, and that a refusal starts none.
func TestKeyring_ARootOutOfReachIsAskedAgainOnceAWhile(t *testing.T) {
	ctx := context.Background()
	root := &scriptedRoot{}
	k := NewKeyring(root)
	now := time.Now()
	k.now = func() time.Time { return now }
	owner := Owner{GRN: "o"}
	kept, err := k.New(ctx, owner, 1)
	require.NoError(t, err)
	call := func(ctx context.Context) error { _, err := k.New(ctx, owner, 2); return err }

	root.err = errorx.New(errorx.KindPermissionDenied, "refused")
	require.Error(t, call(ctx))
	require.Error(t, call(ctx))
	assert.Equal(t, 3, root.calls, "a refusal is an answer, and the next call asks")

	root.err = errorx.New(errorx.KindUnavailable, "out of reach")
	require.Error(t, call(ctx))
	assert.Equal(t, 4, root.calls)
	for range 3 {
		err := call(ctx)
		assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
	}
	assert.Equal(t, 4, root.calls, "nobody waits on a root key out of reach")
	_, err = k.Open(ctx, owner, 1, kept)
	assert.NoError(t, err, "a key opened before is answered from memory")

	now = now.Add(retryRootAfter)
	require.Error(t, call(ctx))
	require.Error(t, call(ctx))
	assert.Equal(t, 5, root.calls, "one call asks again, and the rest wait another while")
	now = now.Add(retryRootAfter)
	root.err = nil
	require.NoError(t, call(ctx))
	require.NoError(t, call(ctx))
	assert.Equal(t, 7, root.calls, "once it answers, every call asks")
}

// heldRoot opens a key once it is let to, and counts what it is asked.
type heldRoot struct {
	Root
	calls atomic.Int32
	free  chan struct{}
}

func (r *heldRoot) Unwrap(ctx context.Context, wrapped string) ([]byte, error) {
	r.calls.Add(1)
	select {
	case <-r.free:
		return []byte(wrapped), nil
	case <-ctx.Done():
		return nil, errorx.Wrap(ctx.Err(), "left", errorx.KindUnavailable)
	}
}

// TestKeyring_CallersOfOneKeyShareOneCall holds that many callers of a
// key not opened yet ask the root key once, that the one whose call it
// is may leave without ending it for the rest or marking the root key
// out of reach, and that another key is not held up.
func TestKeyring_CallersOfOneKeyShareOneCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		root := &heldRoot{free: make(chan struct{})}
		k := NewKeyring(root)
		owner := Owner{GRN: "o"}
		wrapped := func(version int32) string {
			return string(keyBinding(owner, version)) + strings.Repeat("k", keySize)
		}
		leaving, leave := context.WithCancel(t.Context())
		first := make(chan error, 1)
		go func() { _, err := k.Open(leaving, owner, 1, wrapped(1)); first <- err }()
		synctest.Wait()
		rest := make(chan error, 50)
		for range cap(rest) {
			go func() { _, err := k.Open(t.Context(), owner, 1, wrapped(1)); rest <- err }()
		}
		other := make(chan error, 1)
		go func() { _, err := k.Open(t.Context(), owner, 2, wrapped(2)); other <- err }()
		synctest.Wait()
		assert.EqualValues(t, 2, root.calls.Load(), "one call a key")
		leave()
		require.ErrorIs(t, <-first, context.Canceled)
		close(root.free)
		for range cap(rest) {
			require.NoError(t, <-rest)
		}
		require.NoError(t, <-other)
		_, err := k.Open(t.Context(), owner, 1, wrapped(1))
		require.NoError(t, err)
		assert.EqualValues(t, 2, root.calls.Load())
	})
}
