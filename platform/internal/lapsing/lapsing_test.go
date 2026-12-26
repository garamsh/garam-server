package lapsing_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/lapsing"
)

func TestMap_WhatItHoldsLapsesAndIsForgotten(t *testing.T) {
	now := time.Unix(1000, 0)
	m := lapsing.New[string](time.Second, 2, func() time.Time { return now })
	m.Put("a", "one")
	m.Put("b", "two")
	m.Put("c", "three")

	_, held := m.Get("c")
	assert.False(t, held, "a key past the bound is not held")
	now = now.Add(999 * time.Millisecond)
	got, held := m.Get("a")
	assert.True(t, held)
	assert.Equal(t, "one", got)

	now = now.Add(time.Millisecond)
	_, held = m.Get("a")
	assert.False(t, held, "its window has closed")
	assert.Zero(t, m.Len(), "and nothing of it is kept")
}

func TestTake_CountsWithinOneWindow(t *testing.T) {
	now := time.Unix(1000, 0)
	m := lapsing.New[int](time.Second, 2, func() time.Time { return now })

	assert.True(t, lapsing.Take(m, "a", 2))
	now = now.Add(600 * time.Millisecond)
	assert.True(t, lapsing.Take(m, "a", 2))
	assert.False(t, lapsing.Take(m, "a", 2), "past the limit")
	assert.True(t, lapsing.Take(m, "b", 2), "another key counts apart")
	assert.False(t, lapsing.Take(m, "c", 2), "a key past the bound is refused")

	now = now.Add(400 * time.Millisecond)
	assert.True(t, lapsing.Take(m, "a", 2), "the window began at the first count")
	now = now.Add(time.Hour)
	assert.True(t, lapsing.Take(m, "c", 2))
	assert.Equal(t, 1, m.Len(), "the closed windows are dropped")
}
