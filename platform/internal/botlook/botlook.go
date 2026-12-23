// Package botlook is how a personal bot is drawn, as its owner's PC
// says it (garam ADR-0403): what a bot's record holds and an errand
// keeps. Nothing is found, matched or decided by it.
package botlook

import (
	"encoding/json"
	"regexp"

	"github.com/garamsh/garam/lib/errorx"
)

// ErrInvalid refuses a look without a colour, or with a part whose name
// is not of the form the screens' kit gives one.
var ErrInvalid = errorx.New(errorx.KindInvalidArgument,
	"a bot's look names a color, and each part it names is 1 to 32 lowercase letters, digits and hyphens that start with a letter")

var part = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// Look is the names of a bot's body colour and of what it wears on its
// head, on its face and holds, each empty where it has none. The zero
// Look is none at all. Which names there are is the screens' to say.
type Look struct {
	Color string `json:"color"`
	Head  string `json:"head,omitempty"`
	Face  string `json:"face,omitempty"`
	Tool  string `json:"tool,omitempty"`
}

// IsZero reports whether l is none.
func (l Look) IsZero() bool { return l == Look{} }

// Check refuses a look that is not one. None passes.
func (l Look) Check() error {
	if l.IsZero() {
		return nil
	}
	if !part.MatchString(l.Color) {
		return ErrInvalid
	}
	for _, p := range []string{l.Head, l.Face, l.Tool} {
		if p != "" && !part.MatchString(p) {
			return ErrInvalid
		}
	}
	return nil
}

// Column is l as a row holds it, null where it is none.
func (l Look) Column() ([]byte, error) {
	if l.IsZero() {
		return nil, nil
	}
	b, err := json.Marshal(l)
	return b, errorx.Wrap(err, "write a bot's look", errorx.KindInternal)
}

// FromColumn reads back what Column wrote.
func FromColumn(column []byte) (Look, error) {
	var l Look
	if column == nil {
		return l, nil
	}
	if err := json.Unmarshal(column, &l); err != nil {
		return Look{}, errorx.Wrap(err, "stored look of a bot", errorx.KindInternal)
	}
	return l, nil
}
