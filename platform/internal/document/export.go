package document

import (
	"bytes"
	"html"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"

	"github.com/garamsh/garam/lib/errorx"
)

// ExportFormat is a file a page is exported to (ADR-0299). A PDF is the
// HTML export printed by the app that asked for it, so the server
// answers only these two.
type ExportFormat string

// The formats a page is exported to here.
const (
	ExportMarkdown ExportFormat = "markdown"
	ExportHTML     ExportFormat = "html"
)

// ErrExportFormat is a format no page is exported to.
var ErrExportFormat = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.export_format",
	"a page is exported to markdown or html", nil)

// pageMarkdown renders GitHub's markdown; HTML written in the body is
// dropped, not passed on.
var pageMarkdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

// pageHTML is what an exported or published page keeps of the HTML its
// markdown renders to: text, structure, tables and links, with no
// script, style, frame or form, so nothing in it runs.
var pageHTML = func() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.RequireNoReferrerOnLinks(true)
	p.AllowAttrs("type").Matching(bluemonday.SpaceSeparatedTokens).OnElements("input")
	p.AllowAttrs("checked", "disabled").OnElements("input")
	return p
}()

// RenderPage renders a page's markdown body as sanitized HTML, the
// fragment a published page shows.
func RenderPage(body string) (string, error) {
	var out bytes.Buffer
	if err := pageMarkdown.Convert([]byte(body), &out); err != nil {
		return "", errorx.Wrap(err, "render the page", errorx.KindInternal)
	}
	return pageHTML.Sanitize(out.String()), nil
}

// exportStyle is the exported HTML's look, readable on screen and on
// paper alike.
const exportStyle = `body{font-family:system-ui,-apple-system,"Pretendard","Noto Sans KR",sans-serif;` +
	`line-height:1.6;max-width:46rem;margin:2.5rem auto;padding:0 1.5rem;color:#111}` +
	`h1{font-size:2rem;margin:0 0 1.5rem}pre,code{font-family:ui-monospace,monospace}` +
	`pre{background:#f4f4f5;padding:1rem;overflow-x:auto;border-radius:.5rem}` +
	`table{border-collapse:collapse}td,th{border:1px solid #d4d4d8;padding:.25rem .5rem}` +
	`blockquote{border-left:3px solid #d4d4d8;margin:0;padding-left:1rem;color:#52525b}` +
	`@media print{body{margin:0;max-width:none}}`

// Export answers a page named name, whose body is body, as a file of
// format: its bytes, its media type and its file name.
func Export(name, body string, format ExportFormat) ([]byte, string, string, error) {
	switch format {
	case ExportMarkdown:
		text := "# " + name + "\n\n" + strings.TrimLeft(body, "\n")
		if !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		return []byte(text), "text/markdown; charset=utf-8", fileName(name) + ".md", nil
	case ExportHTML:
		rendered, err := RenderPage(body)
		if err != nil {
			return nil, "", "", err
		}
		title := html.EscapeString(name)
		doc := "<!doctype html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n" +
			"<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n" +
			"<title>" + title + "</title>\n<style>" + exportStyle + "</style>\n</head>\n<body>\n<article>\n<h1>" +
			title + "</h1>\n" + rendered + "</article>\n</body>\n</html>\n"
		return []byte(doc), "text/html; charset=utf-8", fileName(name) + ".html", nil
	}
	return nil, "", "", ErrExportFormat
}

// fileName is a page's name as a file is named on any system: what a
// file name may not hold becomes "-".
func fileName(name string) string {
	clean := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < ' ' {
			return '-'
		}
		return r
	}, name)
	return strings.TrimSpace(clean)
}
