package letter

import (
	"bytes"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// fromHTML makes a text of an HTML body, for an email with no text part
// (ADR-0482 decision 11). Nothing is drawn and nothing is fetched.
func fromHTML(body []byte) string {
	var out strings.Builder
	hidden := 0
	for z := html.NewTokenizer(bytes.NewReader(body)); ; {
		switch kind := z.Next(); kind {
		case html.ErrorToken:
			var lines []string
			for _, line := range strings.Split(out.String(), "\n") {
				line = strings.Join(strings.Fields(line), " ")
				if line != "" || (len(lines) > 0 && lines[len(lines)-1] != "") {
					lines = append(lines, line)
				}
			}
			return strings.Join(lines, "\n")
		case html.TextToken:
			if hidden == 0 {
				out.Write(z.Text())
			}
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			switch atom.Lookup(name) {
			case atom.Script, atom.Style, atom.Title:
				if kind == html.StartTagToken {
					hidden++
				} else if kind == html.EndTagToken && hidden > 0 {
					hidden--
				}
			case atom.Br, atom.P, atom.Div, atom.Li, atom.Tr, atom.Table, atom.Blockquote,
				atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
				out.WriteByte('\n')
			case atom.Td, atom.Th:
				out.WriteByte(' ')
			}
		}
	}
}
