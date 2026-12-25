package chat

import (
	"context"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// What a bot's engine suggests a person says next is as private as the
// conversation and is kept nowhere (ADR-0423): it travels between
// garam's processes unstored, and the one a person reads from holds it
// in memory. Nothing here logs one.

// MaxSuggestionBytes is the longest suggestion that is shown.
const MaxSuggestionBytes = 500

// suggestionsHeld bounds how many conversations one process holds a
// suggestion of, and suggestionHeldFor how long it holds one.
const (
	suggestionsHeld   = 10_000
	suggestionHeldFor = 24 * time.Hour
)

// Dialogue names a person's chat with a bot.
type Dialogue struct {
	Org    string `json:"org"`
	Person string `json:"person"`
	Bot    string `json:"bot"`
}

// Suggestion is what the person of a conversation might say after the
// answer After.
type Suggestion struct {
	Dialogue
	After string `json:"after"`
	Text  string `json:"text"`
}

// Announcer tells every process that answers reads of a suggestion.
type Announcer interface {
	Announce(ctx context.Context, s Suggestion) error
}

// Showable reports whether text is a suggestion to show: one line of at
// most MaxSuggestionBytes in which every character is seen as itself, so
// that a person sends what they read.
func Showable(text string) bool {
	return len(text) <= MaxSuggestionBytes && utf8.ValidString(text) &&
		strings.TrimSpace(text) != "" && !strings.ContainsFunc(text, unseen)
}

// unseen reports a character that shows nothing of its own, or changes
// how another is shown: a control or format character, a line or
// paragraph separator, private use or unassigned, and the blanks Unicode
// files among letters and symbols.
func unseen(r rune) bool {
	if !unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S, unicode.Zs) {
		return true
	}
	return r == '\u2800' || unicode.In(r, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

// Suggestions is the latest suggestion of each conversation this process
// was told of. The zero value holds none.
type Suggestions struct {
	// Now is the clock a suggestion ages by; nil is time.Now.
	Now func() time.Time

	mu    sync.Mutex
	held  map[Dialogue]held
	swept time.Time
}

type held struct {
	Suggestion
	at time.Time
}

func (h *Suggestions) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// Hold keeps s in place of its conversation's last one, dropping
// another's where the process holds all it may. One with no text drops
// the conversation's, which is how a deleted chat is told.
func (h *Suggestions) Hold(s Suggestion) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	h.sweep(now)
	if s.Text == "" {
		delete(h.held, s.Dialogue)
		return
	}
	if h.held == nil {
		h.held = map[Dialogue]held{}
	}
	if _, ok := h.held[s.Dialogue]; !ok && len(h.held) >= suggestionsHeld {
		for other := range h.held {
			delete(h.held, other)
			break
		}
	}
	h.held[s.Dialogue] = held{Suggestion: s, at: now}
}

// sweep drops what has aged out, at most once an hour.
func (h *Suggestions) sweep(now time.Time) {
	if now.Sub(h.swept) < time.Hour {
		return
	}
	h.swept = now
	for c, s := range h.held {
		if now.Sub(s.at) >= suggestionHeldFor {
			delete(h.held, c)
		}
	}
}

// After answers what is suggested after the message id of c, empty where
// nothing is held for that message.
func (h *Suggestions) After(c Dialogue, id string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.held[c]
	if !ok || s.After != id || h.now().Sub(s.at) >= suggestionHeldFor {
		return ""
	}
	return s.Text
}

// Forget drops what is held of c.
func (h *Suggestions) Forget(c Dialogue) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.held, c)
}
