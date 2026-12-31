package document_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/outside"
	"github.com/garamsh/garam/lib/grn"
)

// slowStore writes a bot's edits no sooner than BotWriteEvery apart, as
// the store does, and keeps each write.
type slowStore struct {
	document.EditStore
	mu     sync.Mutex
	last   time.Time
	writes [][]document.PageEdit
	// writers is who made each of writes.
	writers []string
	fail    error
}

func (s *slowStore) EditBlocks(ctx context.Context, _ grn.GRN, _, _, _ string, _ bool, e []document.PageEdit) ([]document.EditAnswer, time.Duration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return nil, 0, s.fail
	}
	if wait := document.BotWriteEvery - time.Since(s.last); !s.last.IsZero() && wait > 0 {
		return nil, wait, nil
	}
	s.last = time.Now()
	s.writes, s.writers = append(s.writes, e), append(s.writers, outside.Writer(ctx))
	answers := make([]document.EditAnswer, len(e))
	for i := range e {
		answers[i].Version = len(s.writes)
		if e[i].Blocks[0].After == "stale" {
			answers[i] = document.EditAnswer{Reason: document.RetryChanged}
		}
	}
	return answers, 0, nil
}

func TestBatcher_WhatABotSendsWithinTwoSecondsIsOneWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &slowStore{}
		b := document.NewBatcher(store)
		org := grn.Org("acme")
		start := time.Now()
		first, err := b.Edit(t.Context(), org, "b", "p", "", edits(put("", "0")))
		require.NoError(t, err)
		assert.Equal(t, 1, first.Version)
		assert.Zero(t, time.Since(start), "the first is written at once")

		var wg sync.WaitGroup
		answers := make([]document.EditAnswer, 5)
		for i := range answers {
			wg.Go(func() {
				time.Sleep(time.Duration(i) * 300 * time.Millisecond)
				after := ""
				if i == 3 {
					after = "stale"
				}
				a, err := b.Edit(t.Context(), org, "b", "p", "", edits(put(after, "x")))
				assert.NoError(t, err)
				answers[i] = a
			})
		}
		wg.Wait()
		assert.Equal(t, document.BotWriteEvery, time.Since(start))
		require.Len(t, store.writes, 2)
		assert.Len(t, store.writes[1], 5)
		for i, a := range answers {
			assert.Equal(t, i != 3, a.Applied(), "each is answered on its own")
		}
	})
}

func TestBatcher_AnEditWhoseCallerLeftIsNotWrittenAndAFailureReachesEveryone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &slowStore{}
		b := document.NewBatcher(store)
		org := grn.Org("acme")
		_, err := b.Edit(t.Context(), org, "b", "p", "", edits(put("", "0")))
		require.NoError(t, err)

		go func() { _, _ = b.Edit(t.Context(), org, "b", "p", "", edits(put("", "1"))) }()
		synctest.Wait()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		_, err = b.Edit(ctx, org, "b", "p", "", edits(put("", "left")))
		require.Error(t, err)
		time.Sleep(3 * time.Second)
		synctest.Wait()
		require.Len(t, store.writes, 2)
		assert.Len(t, store.writes[1], 1)

		store.fail = errors.New("down")
		_, err = b.Edit(t.Context(), org, "b", "p", "", edits(put("", "2")))
		assert.ErrorContains(t, err, "down")
	})
}

// TestBatcher_WhatWaitsIsBounded holds that an edit past the most that
// waits is to be sent again, by count and by bytes, that the edits
// taken are written, and that one of any size is taken alone.
func TestBatcher_WhatWaitsIsBounded(t *testing.T) {
	large := strings.Repeat("x", document.MaxBatchBytes/2)
	for name, tc := range map[string]struct {
		text  string
		taken int
	}{
		"edits": {"x", document.MaxBatchEdits},
		"bytes": {large, 2},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				store := &slowStore{}
				b := document.NewBatcher(store)
				org := grn.Org("acme")
				_, err := b.Edit(t.Context(), org, "b", "p", "", edits(put("", large+large+large)))
				require.NoError(t, err, "a lone edit is taken")

				var wg sync.WaitGroup
				for range tc.taken {
					wg.Go(func() {
						a, err := b.Edit(t.Context(), org, "b", "p", "", edits(put("", tc.text)))
						assert.NoError(t, err)
						assert.True(t, a.Applied())
					})
				}
				synctest.Wait()
				a, err := b.Edit(t.Context(), org, "b", "p", "", edits(put("", tc.text)))
				require.NoError(t, err)
				assert.Equal(t, document.EditAnswer{Reason: document.RetryFull, RetryAt: time.Now().Add(document.BotWriteEvery)}, a)
				_, err = b.Edit(t.Context(), org, "b", "other", "", edits(put("", tc.text)))
				require.NoError(t, err, "each page has its own")
				wg.Wait()

				a, err = b.Edit(t.Context(), org, "b", "p", "", edits(put("", tc.text)))
				require.NoError(t, err)
				assert.True(t, a.Applied(), "what was written waits no longer")
			})
		})
	}
}

// TestBatcher_ALargeEditIsNotKeptOutBySmallOnes holds that a large edit
// that found no room is written on its next try however many small ones
// the bot keeps sending, and that one that never comes back keeps the
// small ones out for a moment alone.
func TestBatcher_ALargeEditIsNotKeptOutBySmallOnes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := document.NewBatcher(&slowStore{})
		org := grn.Org("acme")
		large := strings.Repeat("x", document.MaxBatchBytes+1)
		ctx, stop := context.WithCancel(t.Context())
		var wg sync.WaitGroup
		// A batch outlives its callers, and the bubble's clock stops with
		// this function: the last one is given the time to be written.
		defer time.Sleep(2 * document.BotWriteEvery)
		defer wg.Wait()
		defer stop()
		small := func(ctx context.Context) document.EditAnswer {
			a, err := b.Edit(ctx, org, "b", "p", "", edits(put("", "x")))
			if ctx.Err() == nil {
				assert.NoError(t, err)
			}
			return a
		}
		wg.Go(func() {
			for ctx.Err() == nil {
				wg.Go(func() { small(ctx) })
				time.Sleep(100 * time.Millisecond)
			}
		})
		time.Sleep(5*time.Second + 50*time.Millisecond)

		refused := time.Now()
		a, err := b.Edit(ctx, org, "b", "p", "", edits(put("", large)))
		require.NoError(t, err)
		require.Equal(t, document.RetryFull, a.Reason)
		assert.Equal(t, document.RetryFull, small(ctx).Reason, "the next turn is the large one's")
		time.Sleep(time.Until(a.RetryAt))
		a, err = b.Edit(ctx, org, "b", "p", "", edits(put("", large)))
		require.NoError(t, err)
		assert.True(t, a.Applied(), "the large one is written")
		assert.Less(t, time.Since(refused), 2*document.BotWriteEvery, "by the write after the one it found no room in")
		assert.True(t, small(ctx).Applied(), "and small ones after it")

		time.Sleep(time.Second)
		a, err = b.Edit(ctx, org, "b", "p", "", edits(put("", large)))
		require.NoError(t, err)
		require.Equal(t, document.RetryFull, a.Reason)
		time.Sleep(2*document.BotWriteEvery + time.Millisecond)
		assert.True(t, small(ctx).Applied(), "a turn nobody takes is given up")
	})
}

// Who writes sets the mark of outside words, so the edits of two runs
// are never one write (ADR-0475 decision 5).
func TestBatcher_TheEditsOfTwoRunsAreTwoWrites(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &slowStore{}
		b := document.NewBatcher(store)
		org := grn.Org("acme")
		_, err := b.Edit(t.Context(), org, "b", "p", "", edits(put("", "0")))
		require.NoError(t, err)

		var wg sync.WaitGroup
		for _, run := range []string{"one", "two", "one"} {
			wg.Go(func() {
				ctx := outside.WithWriter(t.Context())
				outside.ByRun(ctx, run)
				_, err := b.Edit(ctx, org, "b", "p", "", edits(put("", run)))
				assert.NoError(t, err)
			})
		}
		wg.Wait()
		require.Len(t, store.writes, 3)
		wrote := map[string]int{}
		for i, w := range store.writes[1:] {
			wrote[store.writers[i+1]] = len(w)
		}
		assert.Equal(t, map[string]int{"one": 2, "two": 1}, wrote)
	})
}
