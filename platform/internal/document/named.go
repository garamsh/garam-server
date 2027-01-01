package document

import (
	"slices"
	"strings"
)

// WithLines is text with each of lines that it does not hold as a line of
// its own added at its end, a paragraph each. A writer's words keep their
// place.
func WithLines(text string, lines []string) string {
	held := strings.Split(text, "\n")
	for _, line := range lines {
		if slices.ContainsFunc(held, func(at string) bool { return strings.TrimSpace(at) == line }) {
			continue
		}
		if text = strings.TrimRight(text, "\r\n"); text != "" {
			text += "\n\n"
		}
		text += line
	}
	return text
}
