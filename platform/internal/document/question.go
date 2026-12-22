package document

import (
	"regexp"
	"strings"
)

// Questions as text, for whoever reads a body and draws nothing: an
// export and a bot (garam ADR-0377 decision 5). The body holds only the
// line a question is drawn at; what it says is kept beside the page.

// questionLine is a line that draws a question.
var questionLine = regexp.MustCompile(`^[ \t]*\[\]\(question:([^)\s]+)\)[ \t]*$`)

// askedBy begins the text put after a question's line, by which it is
// told from what a writer put there.
const askedBy = "> **Question** from "

// HasQuestions says whether body draws a question.
func HasQuestions(body string) bool {
	for line := range strings.Lines(body) {
		if questionLine.MatchString(strings.TrimRight(line, "\r\n")) {
			return true
		}
	}
	return false
}

// WithQuestions is body with each question it draws after its line as
// text: who asked what, its buttons, and its answer. asked are those of
// the page, so a line that names another page's stays as it is, and
// names are the people's.
func WithQuestions(body string, asked []Asked, names map[string]string) string {
	byID := make(map[string]Asked, len(asked))
	for _, a := range asked {
		byID[a.ID] = a
	}
	var out strings.Builder
	for line := range strings.Lines(body) {
		out.WriteString(line)
		m := questionLine.FindStringSubmatch(strings.TrimRight(line, "\r\n"))
		if m == nil {
			continue
		}
		a, ok := byID[m[1]]
		if !ok {
			continue
		}
		if !strings.HasSuffix(line, "\n") {
			out.WriteString("\n")
		}
		out.WriteString("\n" + a.text(names) + "\n")
	}
	return out.String()
}

func (a Asked) text(names map[string]string) string {
	quote := func(s string) string { return strings.ReplaceAll(strings.TrimSpace(s), "\n", "\n> ") }
	who := func(id string) string {
		if name := names[id]; name != "" {
			return quote(name)
		}
		return id
	}
	var out strings.Builder
	out.WriteString(askedBy + who(a.By) + ": " + quote(a.Question.Text) + "\n")
	if len(a.Question.Buttons) > 0 {
		out.WriteString(">\n")
	}
	for _, b := range a.Question.Buttons {
		out.WriteString("> - " + quote(b.Label))
		if b.Note != "" {
			out.WriteString(": " + quote(b.Note))
		}
		out.WriteString("\n")
	}
	out.WriteString(">\n")
	switch {
	case a.Answer != nil:
		said := a.Answer.Words
		if b := a.Answer.Button; b != nil && *b < len(a.Question.Buttons) {
			said = a.Question.Buttons[*b].Label
		}
		out.WriteString("> **Answer** from " + who(a.Answer.By) + ": " + quote(said) + "\n")
	case a.WithdrawnAt != nil:
		out.WriteString("> Taken back.\n")
	default:
		out.WriteString("> Not answered yet.\n")
	}
	return out.String()
}

// WithoutQuestionText is body without what WithQuestions put in it, so
// that a bot which writes back what it read keeps none of it in the
// page.
func WithoutQuestionText(body string) string { return withoutQuestions(body, true) }

// WithoutQuestions is body with nothing of its questions, their lines
// neither: what the public is shown.
func WithoutQuestions(body string) string { return withoutQuestions(body, false) }

func withoutQuestions(body string, lines bool) string {
	in := strings.SplitAfter(body, "\n")
	var out strings.Builder
	for i := 0; i < len(in); i++ {
		at := questionLine.MatchString(strings.TrimRight(in[i], "\r\n"))
		if lines || !at {
			out.WriteString(in[i])
		}
		if !at || i+2 >= len(in) || strings.TrimSpace(in[i+1]) != "" || !strings.HasPrefix(in[i+2], askedBy) {
			continue
		}
		for i += 2; i < len(in) && strings.HasPrefix(in[i], ">"); i++ {
		}
		// The blank line WithQuestions ended it with goes too.
		if i >= len(in) || strings.TrimSpace(in[i]) != "" {
			i--
		}
	}
	return out.String()
}
