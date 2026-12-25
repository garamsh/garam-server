// Package skill is an organization's skills: the Cowork pages that say
// how it wants certain work done (ADR-0429).
package skill

import (
	"strings"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/errorx"
)

// MaxTitleRunes is the most characters a new skill's title holds.
const MaxTitleRunes = 100

// ErrTitle refuses a title no skill takes.
var ErrTitle = errorx.New(errorx.KindInvalidArgument, "a skill's title is 1 to 100 characters")

// Skill is one skill, which is named by the page it is written as.
type Skill struct {
	ID, Name string
}

// Title answers the title a new skill takes of title.
func Title(title string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" || utf8.RuneCountInString(title) > MaxTitleRunes {
		return "", ErrTitle
	}
	return title, nil
}
