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
	"github.com/garamsh/garam/lib/grn"
)

// slowStore writes a bot's edits no sooner than BotWriteEvery apart, as
// the store does, and keeps each write.
type slowStore struct {
	document.EditStore
	mu     sync.Mutex
	last   time.Time
	writes [][]document.PageEdit
	fail   error
}

func (s *slowStore) EditBlocks(_ context.Context, _ grn.GRN, _, _, _ string, _ bool, e []document.PageEdit) ([]document.EditAnswer, time.Duration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return nil, 0, s.fail
	}
	if wait := document.BotWriteEvery - time.Since(s.last); !s.last.IsZero() && wait > 0 {
		return nil, wait, nil
	}
	s.last = time.Now()
	s.writes = append(s.writes, e)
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
