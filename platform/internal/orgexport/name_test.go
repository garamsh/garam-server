package orgexport_test

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/orgexport"
)

const id = "0197a0c0-0000-7000-8000-000000000001"

func TestName(t *testing.T) {
	for name, test := range map[string]struct{ title, extension, want string }{
		"a plain title":              {"Plan", ".md", "Plan " + id + ".md"},
		"no title":                   {"", ".md", id + ".md"},
		"a title of dots":            {"..", ".md", id + ".md"},
		"a way out of the folder":    {"../../etc/passwd", ".md", "-.-etc-passwd " + id + ".md"},
		"a separator of Windows":     {`..\a`, "", "-a " + id},
		"control characters":         {"a\x00b\nc", ".md", "a-b-c " + id + ".md"},
		"what Windows refuses":       {`a<b>c:d"e|f?g*h`, ".md", "a-b-c-d-e-f-g-h " + id + ".md"},
		"a mark that turns the text": {"a\u202egpj.exe", ".md", "agpj.exe " + id + ".md"},
		"a device's name":            {"con", "", "_con " + id},
		"a device before a dot":      {"LPT1.txt", ".md", "_LPT1.txt " + id + ".md"},
		"a device's name in a word":  {"console", "", "console " + id},
		"dots and spaces at the end": {"end. . ", "", "end " + id},
		"Korean":                     {"새해 계획", ".md", "새해 계획 " + id + ".md"},
		"bytes that are no text":     {"a\xffb", "", "a-b " + id},
	} {
		assert.Equal(t, test.want, orgexport.Name(test.title, id, test.extension), name)
	}
}

func TestName_IsAtMostAHundredAndTwentyBytesOfWholeCharacters(t *testing.T) {
	for _, title := range []string{strings.Repeat("a", 300), strings.Repeat("가", 300), strings.Repeat("a. ", 100), "con." + strings.Repeat("🙂", 300)} {
		got := orgexport.Name(title, id, ".md")
		assert.LessOrEqual(t, len(got), 120)
		assert.Greater(t, len(got), 110, "the title is cut no shorter than it has to be")
		assert.True(t, utf8.ValidString(got))
		assert.True(t, strings.HasSuffix(got, " "+id+".md"), got)
	}
}

func TestFileName_KeepsTheEndThatSaysWhatItIs(t *testing.T) {
	for name, want := range map[string]string{
		"report.pdf":            "report " + id + ".pdf",
		"a.tar.gz":              "a.tar " + id + ".gz",
		"no end":                "no end " + id + ".file",
		".env":                  "env " + id + ".file",
		"v1. a long sentence":   "v1. a long sentence " + id + ".file",
		"x." + "a/../b":         "x.a- " + id + ".-b",
		"nul.png":               "_nul " + id + ".png",
		"trick\u202efdp.exe":    "trickfdp " + id + ".exe",
		strings.Repeat("가", 99): strings.Repeat("가", 25) + " " + id + ".file",
	} {
		assert.Equal(t, want, orgexport.FileName(name, id), name)
		assert.NotEqual(t, orgexport.Name(name, id, ""), orgexport.FileName(name, id), "a folder of its page has another name")
	}
}

func FuzzFileName_IsSafe(f *testing.F) {
	for _, s := range []string{"../a", "con", "a\u202eb", ". .", "aux .txt", "a.b.c.", "\u2028", "com¹.x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := orgexport.FileName(s, id)
		if len(got) > 120 || !utf8.ValidString(got) || strings.Contains(got, "..") ||
			strings.ContainsAny(got, `/\:*?"<>|`) || strings.HasSuffix(got, ".") || strings.HasSuffix(got, " ") {
			t.Fatalf("%q becomes %q", s, got)
		}
		for _, r := range got {
			if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
				t.Fatalf("%q becomes %q", s, got)
			}
		}
		if first, _, _ := strings.Cut(strings.ToLower(got), "."); first == "con" || first == "aux" || first == "com1" {
			t.Fatalf("%q becomes %q", s, got)
		}
	})
}
