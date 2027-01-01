// Package sourcetest is the contract every source of email keeps.
package sourcetest

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/garamsh/garam-server/platform/internal/agentemail/source"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Harness is a source and what a test does to the service behind it.
type Harness struct {
	Source source.Source
	// Deliver has the service receive an email, with its ID, addresses,
	// time and verdicts as given.
	Deliver func(source.Taken, []byte)
	// Elapse passes the time a taken email stays hidden.
	Elapse func()
	// Pass passes d.
	Pass func(d time.Duration)
}

// Run holds the source that each call of fresh answers to the contract.
func Run(t *testing.T, fresh func(t *testing.T) Harness) {
	ctx := context.Background()
	received := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	email := func(id string) source.Taken {
		return source.Taken{ID: id, To: []string{"support@mail.acme.test", "sales@mail.acme.test"},
			ReceivedAt: received, Spam: source.Passed, Virus: source.Failed, DMARC: source.Failed, Asks: source.AsksReject}
	}
	raw := []byte("From: a@b.test\r\nSubject: hi\r\n\r\nbody\r\n")

	t.Run("none waits", func(t *testing.T) {
		h := fresh(t)

		_, err := h.Source.Take(ctx)

		assert.ErrorIs(t, err, source.ErrNone)
	})

	t.Run("a taken email says what the source knows of it, and reads as it came", func(t *testing.T) {
		h := fresh(t)
		h.Deliver(email("one"), raw)

		got, err := h.Source.Take(ctx)
		require.NoError(t, err)

		want := email("one")
		want.Size, want.Receipt, want.Tries = int64(len(raw)), got.Receipt, 1
		assert.True(t, want.ReceivedAt.Equal(got.ReceivedAt))
		want.ReceivedAt = got.ReceivedAt
		assert.Equal(t, want, got)
		body, err := h.Source.Open(ctx, got)
		require.NoError(t, err)
		defer func() { _ = body.Close() }()
		read, err := io.ReadAll(body)
		require.NoError(t, err)
		assert.Equal(t, raw, read)
	})

	t.Run("a taken email is hidden for a time and comes again", func(t *testing.T) {
		h := fresh(t)
		h.Deliver(email("one"), raw)
		_, err := h.Source.Take(ctx)
		require.NoError(t, err)

		_, err = h.Source.Take(ctx)
		require.ErrorIs(t, err, source.ErrNone)
		h.Elapse()
		again, err := h.Source.Take(ctx)

		require.NoError(t, err)
		assert.Equal(t, "one", again.ID)
	})

	t.Run("one put off comes again after that time, and says how often it was taken", func(t *testing.T) {
		h := fresh(t)
		h.Deliver(email("one"), raw)
		first, err := h.Source.Take(ctx)
		require.NoError(t, err)

		require.NoError(t, h.Source.Later(ctx, first, 3*time.Hour))

		h.Pass(3*time.Hour - time.Second)
		_, err = h.Source.Take(ctx)
		require.ErrorIs(t, err, source.ErrNone)
		h.Pass(time.Second)
		again, err := h.Source.Take(ctx)
		require.NoError(t, err)
		assert.Equal(t, 2, again.Tries)
	})

	t.Run("one that is done is gone, and its text with it", func(t *testing.T) {
		h := fresh(t)
		h.Deliver(email("one"), raw)
		h.Deliver(email("two"), raw)
		first, err := h.Source.Take(ctx)
		require.NoError(t, err)

		require.NoError(t, h.Source.Done(ctx, first))
		require.NoError(t, h.Source.Done(ctx, first))

		_, err = h.Source.Open(ctx, first)
		assert.Equal(t, errorx.KindNotFound, errorx.KindOf(err))
		h.Elapse()
		second, err := h.Source.Take(ctx)
		require.NoError(t, err)
		assert.NotEqual(t, first.ID, second.ID)
		require.NoError(t, h.Source.Done(ctx, second))
		h.Elapse()
		_, err = h.Source.Take(ctx)
		assert.ErrorIs(t, err, source.ErrNone)
	})

	t.Run("a text past the bound is not read", func(t *testing.T) {
		h := fresh(t)
		h.Deliver(email("large"), make([]byte, source.MaxRaw+1))
		got, err := h.Source.Take(ctx)
		require.NoError(t, err)

		_, err = h.Source.Open(ctx, got)

		assert.ErrorIs(t, err, source.ErrTooLarge)
	})
}
