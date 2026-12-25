package chat

import (
	"context"
	"strings"
	"sync"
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
// suggestion of.
const suggestionsHeld = 10_000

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
// most MaxSuggestionBytes.
func Showable(text string) bool {
	return len(text) <= MaxSuggestionBytes && utf8.ValidString(text) &&
		strings.TrimSpace(text) != "" && !strings.ContainsFunc(text, unicode.IsControl)
}

// Suggestions is the latest suggestion of each conversation this process
// was told of. The zero value holds none.
type Suggestions struct {
	mu   sync.Mutex
	held map[Dialogue]Suggestion
}

// Hold keeps s in place of its conversation's last one, dropping
// another's where the process holds all it may.
func (h *Suggestions) Hold(s Suggestion) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.held == nil {
		h.held = map[Dialogue]Suggestion{}
	}
	if _, ok := h.held[s.Dialogue]; !ok && len(h.held) >= suggestionsHeld {
		for other := range h.held {
			delete(h.held, other)
			break
		}
	}
	h.held[s.Dialogue] = s
}

// After answers what is suggested after the message id of c, empty where
// nothing is held for that message.
func (h *Suggestions) After(c Dialogue, id string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s := h.held[c]; s.After == id {
		return s.Text
	}
	return ""
}

// Forget drops what is held of c.
func (h *Suggestions) Forget(c Dialogue) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.held, c)
}
