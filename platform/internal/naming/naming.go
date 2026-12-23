// Package naming says which text people and bots may read as the name of
// a person, a bot, a team or a project. A name is material to whoever
// reads it, so it holds nothing that is not seen, and it is no email
// address (ADR-0394 decision 6).
package naming

import (
	"strings"
	"unicode"

	"github.com/garamsh/garam/lib/errorx"
)

// ErrUnseen is a name that holds a character nobody sees.
var ErrUnseen = errorx.NewWithCode(errorx.KindInvalidArgument, "name.unseen",
	"a name holds no control, zero-width or direction character", nil)

// unseen reports whether r is drawn as nothing, or changes how the text
// around it is drawn: a control, zero-width or direction character, a
// line or paragraph separator, or one of the Hangul fillers. A sign set
// before a number is of the format category too, and is seen.
func unseen(r rune) bool {
	return unicode.IsControl(r) ||
		unicode.In(r, unicode.Zl, unicode.Zp, unicode.Other_Default_Ignorable_Code_Point) ||
		unicode.Is(unicode.Cf, r) && !unicode.Is(unicode.Prepended_Concatenation_Mark, r)
}

// Check refuses a name to be written that holds a character nobody sees.
func Check(name string) error {
	if strings.ContainsFunc(name, unseen) {
		return ErrUnseen
	}
	return nil
}

// Shown is what a stored name is answered as: without the characters
// nobody sees, which one written before Check may hold. It is empty
// where nothing is left.
func Shown(name string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unseen(r) {
			return -1
		}
		return r
	}, name))
}

// OfPerson is Shown of a person's nickname, and empty where that is an
// email address.
func OfPerson(nickname string) string {
	shown := Shown(nickname)
	if IsEmailAddress(shown) {
		return ""
	}
	return shown
}

// IsEmailAddress reports whether name has the form of an email address:
// one word with an @ inside it.
func IsEmailAddress(name string) bool {
	at := strings.LastIndex(name, "@")
	return at > 0 && at < len(name)-1 && !strings.ContainsFunc(name, unicode.IsSpace)
}
