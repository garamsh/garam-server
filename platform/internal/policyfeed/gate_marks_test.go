package policyfeed_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/policyfeed"
)

func TestGate_AwaitMarksAnswersAtOnceWithNoMarks(t *testing.T) {
	// The control is the test below: the same gate reads the store once
	// there is a mark to read.
	store := &pendingStore{}
	store.pending.Store(1 << 40)
	svc := &wakeCounter{}

	err := policyfeed.NewGate(store, svc, time.Hour).AwaitMarks(context.Background(), nil)

	require.NoError(t, err)
	assert.Zero(t, store.reads.Load(), "nothing was read")
	assert.Zero(t, svc.wakes.Load(), "the loop was not woken")
}

func TestGate_AwaitMarksReadsEachKindByItsOwnRead(t *testing.T) {
	cases := []struct {
		name  string
		mark  policyfeed.Entity
		check func(t *testing.T, s *pendingStore)
	}{
		{"role link", policyfeed.Entity{Type: policyfeed.RoleLinkType, ID: "grn:acme grn:root/iam/user/u"},
			func(t *testing.T, s *pendingStore) {
				assert.Equal(t, "grn:acme", s.org)
				assert.Equal(t, "grn:root/iam/user/u", s.user)
			}},
		{"scoped link", policyfeed.Entity{Type: policyfeed.ScopedRoleLinkType, ID: "grn:acme/iam/group/g"},
			func(t *testing.T, s *pendingStore) { assert.Equal(t, "grn:acme/iam/group/g", s.owner) }},
		{"bot link", policyfeed.Entity{Type: policyfeed.BotLinkType, ID: "grn:acme/iam/bot/b"},
			func(t *testing.T, s *pendingStore) { assert.Equal(t, "grn:acme/iam/bot/b", s.owner) }},
		{"team link", policyfeed.Entity{Type: policyfeed.TeamLinkType, ID: "grn:acme/iam/group/g grn:root/iam/org/acme"},
			func(t *testing.T, s *pendingStore) {
				assert.Equal(t, "grn:acme/iam/group/g grn:root/iam/org/acme", s.owner)
			}},
		{"entity", policyfeed.Entity{Type: policyfeed.BotType, ID: "grn:acme/iam/bot/a"},
			func(t *testing.T, s *pendingStore) {
				assert.Equal(t, policyfeed.Entity{Type: policyfeed.BotType, ID: "grn:acme/iam/bot/a"}, s.entity)
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			store := &pendingStore{}
			store.pending.Store(1)

			err := policyfeed.NewGate(store, &wakeCounter{}, time.Second).
				AwaitMarks(context.Background(), []policyfeed.Entity{c.mark})

			require.NoError(t, err)
			assert.EqualValues(t, 2, store.reads.Load(), "one read with the mark, one without")
			c.check(t, store)
		})
	}
}

func TestGate_AwaitMarksRefusesAtTheBoundWhileOneMarkStays(t *testing.T) {
	store := &pendingStore{}
	store.pending.Store(1 << 40)

	err := policyfeed.NewGate(store, &wakeCounter{}, 120*time.Millisecond).
		AwaitMarks(context.Background(), []policyfeed.Entity{
			{Type: policyfeed.OrgType, ID: "grn:acme"}, {Type: policyfeed.UserType, ID: "grn:root/iam/user/u"}})

	require.ErrorIs(t, err, policyfeed.ErrNotApplied)
}

func TestGate_AwaitMarksAnswersASetAsideLinkAtOnce(t *testing.T) {
	// The bound test above is the control: a pending mark is held to the
	// bound, a set-aside link among the marks is not.
	store := &pendingStore{setAside: true}

	start := time.Now()
	err := policyfeed.NewGate(store, &wakeCounter{}, time.Hour).
		AwaitMarks(context.Background(), []policyfeed.Entity{
			{Type: policyfeed.RoleLinkType, ID: "grn:acme grn:root/iam/user/u"}})

	require.ErrorIs(t, err, policyfeed.ErrLinkSetAside)
	assert.Less(t, time.Since(start), time.Second, "no wait for the bound")
}

// TestGate_AwaitMarksAnswersARefusedRestrictionAtOnce holds that a
// request that restricts a page answers failure where the service refuses
// the restriction for good, and not that it was done.
func TestGate_AwaitMarksAnswersARefusedRestrictionAtOnce(t *testing.T) {
	store := &pendingStore{setAside: true}
	id := policyfeed.DocumentRestrict + " grn:acme/iam/document/p"

	start := time.Now()
	err := policyfeed.NewGate(store, &wakeCounter{}, time.Hour).
		AwaitMarks(context.Background(), []policyfeed.Entity{{Type: policyfeed.DocumentAccessType, ID: id}})

	require.ErrorIs(t, err, policyfeed.ErrLinkSetAside)
	assert.Equal(t, id, store.owner, "it asks of the restriction")
	assert.Less(t, time.Since(start), time.Second, "no wait for the bound")
}

func TestObservingGate_ReadsTheOutboxWithoutALoop(t *testing.T) {
	store := &pendingStore{}
	store.pending.Store(1)

	err := policyfeed.NewObservingGate(store, time.Second).
		AwaitMarks(context.Background(), []policyfeed.Entity{{Type: policyfeed.OrgType, ID: "grn:acme"}})

	require.NoError(t, err, "it reads the outbox until the mark is gone")
	assert.EqualValues(t, 2, store.reads.Load())
}

// entityStore holds each entity of pending for as many reads as it
// maps it to, and counts each entity's reads.
type entityStore struct {
	scriptedStore
	pending map[string]int
	reads   map[string]int
}

func (s *entityStore) EntityPending(_ context.Context, e policyfeed.Entity) (bool, error) {
	s.reads[e.ID]++
	if s.pending[e.ID] > 0 {
		s.pending[e.ID]--
		return true, nil
	}
	return false, nil
}

// TestGate_AwaitMarksReadsOnlyTheMarksStillPending holds that a mark
// seen absent is not read again by the same wait: the one still held is
// read each tick and the settled one once.
//
// The held mark's three reads are the control: the gate did keep
// reading until it was delivered.
func TestGate_AwaitMarksReadsOnlyTheMarksStillPending(t *testing.T) {
	store := &entityStore{pending: map[string]int{"held": 2}, reads: map[string]int{}}

	err := policyfeed.NewGate(store, &wakeCounter{}, time.Second).
		AwaitMarks(context.Background(), []policyfeed.Entity{
			{Type: policyfeed.BotType, ID: "settled"}, {Type: policyfeed.BotType, ID: "held"}})

	require.NoError(t, err)
	assert.Equal(t, 3, store.reads["held"], "read until delivered")
	assert.Equal(t, 1, store.reads["settled"], "read once")
}
