package skill

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The bounds of what one application copies (ADR-0429 decision 13).
const (
	// MaxBodyBytes is the most bytes of UTF-8 a skill's text holds.
	MaxBodyBytes = 64 << 10
	// MaxSummaryRunes is the character the first paragraph is cut at.
	MaxSummaryRunes = 200
)

// Text is what bots are given of a skill's page: what is applied, and
// what the dialog that applies it shows, character for character.
type Text struct {
	Name, Summary, Body string
	// Left counts the files and pictures of the page, which bots are
	// not given.
	Left int
}

// The links of a stored body that bots are given the name of alone
// (garam ADR-0429 decision 2): a file or a picture, which are counted,
// and a page or a view of one.
var (
	// label is the name between a link's brackets, which may hold an
	// escaped bracket or a pair of brackets of its own.
	label = `(?:\\.|[^\[\]\\\n]|\[(?:\\.|[^\[\]\\\n])*\])*`
	// A file line is `[name](file:<id>)`, or `file:pc:<id>` for one
	// that a PC holds; a picture is also markdown's own.
	fileLink = regexp.MustCompile(`!?\[(` + label + `)\]\(file:[^()\s]+\)|!\[(` + label + `)\]\([^()\s]*\)`)
	pageLink = regexp.MustCompile(`\[(` + label + `)\]\((?:node|view):[^()\s]+\)`)
)

// fence is the line that opens or closes a block of code: its marks,
// and what follows them.
var fence = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")

// closes says whether a line of the marks mark, followed by rest, ends
// the block that open began: as many of the same or more, and nothing
// after them.
func closes(open, mark, rest string) bool {
	return mark[0] == open[0] && len(mark) >= len(open) && strings.TrimSpace(rest) == ""
}

// blockLine is a line that is no line of a paragraph: a heading, a
// list's, a quote's, a table's, a divider, a comment or markup, or a
// line that is a link to a file, a page or a question alone.
var blockLine = regexp.MustCompile(`^\s*(#{1,6}(\s|$)|[-*+](\s|$)|\d+[.)](\s|$)|>|\||(-{3,}|\*{3,}|_{3,})\s*$|<|!?\[` + label + `\]\((file|node|view|question):[^()\s]+\)\s*$)`)

// TextOf answers what bots are given of the page titled title whose
// stored body is body. A block of code is left as it stands, and so is
// whatever the page does not draw: nothing is taken out that the dialog
// does not show too.
func TextOf(title, body string) Text {
	t := Text{Name: strings.TrimSpace(title)}
	lines := strings.Split(body, "\n")
	var summary []string
	summed, fenced := false, ""
	for i, line := range lines {
		mark := fence.FindStringSubmatch(line)
		inCode := fenced != "" || mark != nil
		switch {
		case fenced == "" && mark != nil:
			fenced = mark[1]
		case mark != nil && closes(fenced, mark[1], mark[2]):
			fenced = ""
		}
		plain := !inCode && strings.TrimSpace(line) != "" && !blockLine.MatchString(line)
		if !inCode {
			t.Left += len(fileLink.FindAllString(line, -1))
			line = fileLink.ReplaceAllString(line, "$1$2")
			line = pageLink.ReplaceAllString(line, "$1")
			lines[i] = line
		}
		switch {
		case summed:
		case plain:
			summary = append(summary, strings.TrimSpace(line))
		case summary != nil:
			summed = true
		}
	}
	t.Body = strings.Join(lines, "\n")
	t.Summary = cut(strings.Join(summary, "\n"), MaxSummaryRunes)
	return t
}

// cut answers s up to its n-th character.
func cut(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}

// Check refuses a text that is not applied: one with no name or no
// body, one past its bounds, or one that holds a character nobody sees
// or one that turns the direction of the text (ADR-0429 decision 3).
func (t Text) Check() error {
	switch {
	case t.Name == "":
		return refusedText("the skill's page has no title", 0)
	case utf8.RuneCountInString(t.Name) > MaxTitleRunes:
		return refusedText(fmt.Sprintf("a skill's title is at most %d characters", MaxTitleRunes), 0)
	case strings.TrimSpace(t.Body) == "":
		return refusedText("the skill's page has no text", 0)
	case len(t.Body) > MaxBodyBytes:
		return refusedText(fmt.Sprintf("a skill's text is at most %d bytes", MaxBodyBytes), 0)
	}
	// A title is no line of the text, so none is named for it.
	if unseenLine(t.Name) != 0 {
		return refusedText("the skill's title holds a character nobody sees", 0)
	}
	if line := unseenLine(t.Body); line != 0 {
		return refusedText("the skill's text holds a character nobody sees", line)
	}
	return nil
}

// unseenLine answers the line, counted from 1, of the first character of
// s that a reader does not see, and 0 where there is none. Tab and line
// feed are seen, and so is the carriage return before a line feed. The
// joiner and the selector that emoji are written with are taken between
// emoji alone.
func unseenLine(s string) int {
	runes := []rune(s)
	at := func(i int) rune {
		if i < 0 || i >= len(runes) {
			return 0
		}
		return runes[i]
	}
	line := 1
	for i, r := range runes {
		switch {
		case r == '\n':
			line++
		case r == '\t', r == '\r' && at(i+1) == '\n':
		case r == zeroWidthJoiner:
			before := at(i - 1)
			if before == emojiSelector {
				before = at(i - 2)
			}
			if !emoji(before) || !emoji(at(i+1)) {
				return line
			}
		case r == emojiSelector:
			// A keycap is a digit, # or * with the selector and the
			// enclosing mark.
			keycap := strings.ContainsRune("0123456789#*", at(i-1)) && at(i+1) == enclosingKeycap
			if !emoji(at(i-1)) && !keycap {
				return line
			}
		case unseen(r):
			return line
		}
	}
	return 0
}

const (
	zeroWidthJoiner = '\u200d'
	emojiSelector   = '\ufe0f'
	enclosingKeycap = '\u20e3'
)

// unseen says whether r is a control, a character nobody sees or one
// that turns the direction of the text.
func unseen(r rune) bool {
	return unicode.IsControl(r) ||
		unicode.In(r, unicode.Zl, unicode.Zp, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) ||
		unicode.Is(unicode.Cf, r) && !unicode.Is(unicode.Prepended_Concatenation_Mark, r)
}

// emoji says whether r is drawn as a picture: the symbols, the planes
// emoji are kept in with their skin tones, and the few emoji that are
// punctuation, arrows or letters.
func emoji(r rune) bool {
	return unicode.Is(unicode.So, r) || r >= 0x1f000 && r <= 0x1faff ||
		strings.ContainsRune("\u203c\u2049\u2139\u2194\u2195\u25fb\u25fc\u25fd\u25fe\u2934\u2935\u3030", r)
}
