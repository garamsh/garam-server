package skill_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam/lib/errorx"
)

func TestTextOf(t *testing.T) {
	long := strings.Repeat("가", skill.MaxSummaryRunes)
	for _, tc := range []struct {
		name, body      string
		wantSummary     string
		wantBody        string
		wantLeft        int
		sameAsGivenBody bool
	}{
		{name: "the first paragraph says when", body: "# Refunds\n\nWhen a customer asks\nfor money back.\n\nDo this.", wantSummary: "When a customer asks\nfor money back.", sameAsGivenBody: true},
		{name: "no paragraph", body: "# Refunds\n\n- one\n- [x] two\n\n> said\n\n| a |\n|---|\n\n---\n", sameAsGivenBody: true},
		{name: "a paragraph of exactly the bound", body: long, wantSummary: long, sameAsGivenBody: true},
		{name: "a paragraph past the bound is cut", body: long + "나", wantSummary: long, sameAsGivenBody: true},
		{name: "what a page does not draw stays", body: "<!-- bot secret -->\n\nHello <b>you</b>", wantSummary: "Hello <b>you</b>", sameAsGivenBody: true},
		{name: "code is left as it stands", body: "```\n[a](file:1)\n[b](node:2)\n```\n\nAfter", wantSummary: "After", sameAsGivenBody: true},
		{
			name:        "files, pictures and page links leave their names",
			body:        "See [the form](node:abc) and [the view](view:abc/v).\n\n[report.pdf](file:1)\n![a cat](https://example.com/c.png)\n[scan](file:pc:2)",
			wantSummary: "See the form and the view.",
			wantBody:    "See the form and the view.\n\nreport.pdf\na cat\nscan",
			wantLeft:    3,
		},
		{name: "a file line is no paragraph", body: "[report.pdf](file:1)\n\nText", wantSummary: "Text", wantBody: "report.pdf\n\nText", wantLeft: 1},
		{name: "a block of code opened by more marks ends at as many", body: "````\n```\n[a](file:1)\n```\n````\n\n[b](file:2)", wantBody: "````\n```\n[a](file:1)\n```\n````\n\nb", wantLeft: 1},
		{name: "a line with words after its marks ends no block", body: "```\n``` go\n[a](file:1)\n```", sameAsGivenBody: true},
		{
			name:        "a name that holds brackets",
			body:        "See [the [old] form](node:abc).\n\n[report [v2].pdf](file:1)\n[a\\].txt](file:2)",
			wantSummary: "See the [old] form.",
			wantBody:    "See the [old] form.\n\nreport [v2].pdf\na\\].txt",
			wantLeft:    2,
		},
		{name: "emoji", body: "Smile 👩‍💻 ❤️", wantSummary: "Smile 👩‍💻 ❤️", sameAsGivenBody: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := skill.TextOf("  Title ", tc.body)
			want := tc.wantBody
			if tc.sameAsGivenBody {
				want = tc.body
			}
			require.Equal(t, "Title", got.Name)
			require.Equal(t, tc.wantSummary, got.Summary)
			require.Equal(t, want, got.Body)
			require.Equal(t, tc.wantLeft, got.Left)
		})
	}
}

// refusal answers the line an application of the text is refused at.
func refusal(t *testing.T, text skill.Text) int {
	t.Helper()
	err := text.Check()
	var refused *skill.TextError
	require.ErrorAs(t, err, &refused)
	require.True(t, errorx.IsKind(err, errorx.KindInvalidArgument))
	reason, ok := errorx.ReasonOf(err)
	require.True(t, ok)
	require.Equal(t, "skill.text", reason.Code)
	require.True(t, errors.Is(err, refused))
	return refused.Line
}

func TestText_Bounds(t *testing.T) {
	title := strings.Repeat("가", skill.MaxTitleRunes)
	body := strings.Repeat("a", skill.MaxBodyBytes)
	require.NoError(t, skill.Text{Name: title, Body: body}.Check())
	refusal(t, skill.Text{Name: title + "a", Body: "x"})
	refusal(t, skill.Text{Name: "n", Body: body + "a"})
	refusal(t, skill.Text{Name: "", Body: "x"})
	refusal(t, skill.Text{Name: "n", Body: ""})
	refusal(t, skill.Text{Name: "n", Body: " \n\t\n"})
	// The bound is of bytes: a third as many of a character of three.
	require.NoError(t, skill.Text{Name: "n", Body: strings.Repeat("가", skill.MaxBodyBytes/3)}.Check())
	refusal(t, skill.Text{Name: "n", Body: strings.Repeat("가", skill.MaxBodyBytes/3+1)})
}

func TestText_CharactersNobodySees(t *testing.T) {
	for name, held := range map[string]string{
		"null":                      "\x00",
		"escape":                    "\x1b",
		"delete":                    "\x7f",
		"a next line":               "\u0085",
		"a carriage return alone":   "\ry",
		"zero width space":          "\u200b",
		"joiner between letters":    "a\u200db",
		"joiner after an emoji":     "👩\u200d",
		"joiner before an emoji":    "\u200d💻",
		"joiner between Hangul":     "가\u200d나",
		"selector after a letter":   "a\ufe0f",
		"selector of a lone digit":  "1\ufe0f",
		"two selectors":             "❤\ufe0f\ufe0f",
		"another selector":          "❤\ufe00",
		"a supplementary selector":  "a\U000e0100",
		"a tag character":           "\U000e0061",
		"right to left override":    "\u202e",
		"a direction isolate":       "\u2066",
		"a byte order mark":         "\ufeff",
		"a soft hyphen":             "\u00ad",
		"a Hangul filler":           "\u3164",
		"a line separator":          "\u2028",
		"a paragraph separator":     "\u2029",
		"a combining grapheme join": "\u034f",
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, 3, refusal(t, skill.Text{Name: "n", Body: "one\ntwo\nx " + held + "\nfour"}))
			require.Zero(t, refusal(t, skill.Text{Name: "n " + held, Body: "x"}))
		})
	}
	for name, held := range map[string]string{
		"a tab":                        "a\tb",
		"a return before a line feed":  "a\r\nb",
		"a joined emoji":               "👩\u200d💻",
		"a joined emoji with a tone":   "👩🏽\u200d💻",
		"a joiner after a selector":    "🏳\ufe0f\u200d🌈",
		"a selector after a symbol":    "❤\ufe0f",
		"a keycap":                     "1\ufe0f\u20e3 #\ufe0f\u20e3",
		"an arrow drawn as an emoji":   "↔\ufe0f ‼\ufe0f ℹ\ufe0f",
		"Hangul, kana and Han":         "한글 かな 漢字",
		"a prepended mark of a script": "\u0600",
	} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, skill.Text{Name: "n", Body: held}.Check())
		})
	}
}
