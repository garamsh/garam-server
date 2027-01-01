package post

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	// maxPart is how many characters one post holds, as they are sent
	// (docs.slack.dev/reference/methods/chat.postMessage), and maxParts how
	// many posts a text is cut into.
	maxPart  = 4000
	maxParts = 3
)

// letters writes the three characters Slack reads as markup as themselves
// (docs.slack.dev/messaging/formatting-message-text, read 2027-01-01).
var letters = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// cut answers text as it is posted, in maxParts at most, and how many
// characters are left out. The last part then ends with that number.
func cut(text string) ([]string, int) {
	rest := strings.TrimSpace(text)
	var parts []string
	for len(parts) < maxParts-1 {
		part, more := head(rest, maxPart)
		parts = append(parts, letters.Replace(part))
		if more == "" {
			return parts, 0
		}
		rest = more
	}
	part, more := head(rest, maxPart)
	if more == "" {
		return append(parts, letters.Replace(part)), 0
	}
	part, more = head(rest, maxPart-len("\n(… +)")-len(fmt.Sprint(utf8.RuneCountInString(rest))))
	left := utf8.RuneCountInString(more)
	return append(parts, letters.Replace(part)+fmt.Sprintf("\n(… +%d)", left)), left
}

// head cuts text so that its first part is posted in limit characters: at
// the last paragraph that fits, else a line, else a space, each past the
// half of it, and else anywhere. What it cuts at is in neither part.
func head(text string, limit int) (string, string) {
	end, sent := len(text), 0
	for i, r := range text {
		sent += sentAs(r)
		if sent > limit {
			end = i
			break
		}
	}
	if end == len(text) {
		return text, ""
	}
	for _, at := range []string{"\n\n", "\n", " "} {
		// What follows the cut may be the break itself. One in the first half
		// would leave too little of the text in the parts there are.
		if i := strings.LastIndex(text[:min(end+len(at), len(text))], at); i > end/2 {
			return strings.TrimRight(text[:i], " \n"), strings.TrimLeft(text[i:], " \n")
		}
	}
	return text[:end], text[end:]
}

// sentAs is how many characters r is sent as.
func sentAs(r rune) int {
	switch r {
	case '&':
		return len("&amp;")
	case '<', '>':
		return len("&lt;")
	}
	return 1
}
