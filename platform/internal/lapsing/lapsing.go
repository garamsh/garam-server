// Package lapsing holds what is worth something for one window of time
// alone, such as a count or an answer, and forgets it after.
package lapsing

import (
	"sync"
	"time"
)

// Map holds values for one window each, of at most a bound of keys.
type Map[V any] struct {
	window time.Duration
	most   int
	now    func() time.Time

	mu    sync.Mutex
	held  map[string]*entry[V]
	swept time.Time
}

type entry[V any] struct {
	value V
	since time.Time
}

// New constructs a Map whose values last window, of most keys. now is
// nil for time.Now.
func New[V any](window time.Duration, most int, now func() time.Time) *Map[V] {
	if now == nil {
		now = time.Now
	}
	return &Map[V]{window: window, most: most, now: now, held: map[string]*entry[V]{}}
}

// Get answers what key holds, while its window lasts.
func (m *Map[V]) Get(key string) (V, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sweep()
	if e, ok := m.live(key); ok {
		return e.value, true
	}
	var none V
	return none, false
}

// Put holds value for key for one window from now. A new key past the
// bound is not held.
func (m *Map[V]) Put(key string, value V) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sweep()
	if _, ok := m.held[key]; ok || len(m.held) < m.most {
		m.held[key] = &entry[V]{value: value, since: m.now()}
	}
}

// Take counts one more for key in m and answers whether it is within
// limit for the window that began at the first. A new key past m's bound
// is not admitted.
func Take(m *Map[int], key string, limit int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sweep()
	if e, ok := m.live(key); ok {
		if e.value >= limit {
			return false
		}
		e.value++
		return true
	}
	if _, ok := m.held[key]; !ok && len(m.held) >= m.most {
		return false
	}
	m.held[key] = &entry[int]{value: 1, since: m.now()}
	return true
}

// live is what key holds while its window lasts.
func (m *Map[V]) live(key string) (*entry[V], bool) {
	e, ok := m.held[key]
	if !ok || m.now().Sub(e.since) >= m.window {
		return nil, false
	}
	return e, true
}

// Len is how many keys are held.
func (m *Map[V]) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.held)
}

// sweep forgets every key whose window has closed, at most once a
// window.
func (m *Map[V]) sweep() {
	now := m.now()
	if now.Sub(m.swept) < m.window {
		return
	}
	m.swept = now
	for key, e := range m.held {
		if now.Sub(e.since) >= m.window {
			delete(m.held, key)
		}
	}
}
