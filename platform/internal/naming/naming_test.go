package naming_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/naming"
)

func TestCheckAndShown(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		written string
		shown   string
		refused bool
	}{
		"letters of two scripts":  {"결제팀 Payments", "결제팀 Payments", false},
		"an emoji with its style": {"❤️ Care", "❤️ Care", false},
		"a sign before a number":  {"\u0600٣", "\u0600٣", false},
		"empty":                   {"", "", false},
		"NUL":                     {"Pay\x00ments", "Payments", true},
		"a new line":              {"Pay\nments", "Payments", true},
		"a line separator":        {"Pay\u2028ments", "Payments", true},
		"a zero-width space":      {"Pay\u200bments", "Payments", true},
		"a zero-width joiner":     {"Pay\u200dments", "Payments", true},
		"a byte order mark":       {"\ufeffPayments", "Payments", true},
		"a soft hyphen":           {"Pay\u00adments", "Payments", true},
		"a direction override":    {"Pay\u202ements", "Payments", true},
		"a direction isolate":     {"Pay\u2066ments", "Payments", true},
		"a tag letter":            {"Payments\U000e0061", "Payments", true},
		"a Hangul filler":         {"홍길동\u3164", "홍길동", true},
		"a halfwidth filler":      {"홍\uffa0길동", "홍길동", true},
		"a leading filler":        {"\u115f홍길동", "홍길동", true},
		"a vowel filler":          {"홍길동\u1160", "홍길동", true},
		"fillers alone":           {"\u3164\u3164", "", true},
		"a space left at its end": {"Payments \u200b", "Payments", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.shown, naming.Shown(tt.written))
			if tt.refused {
				assert.ErrorIs(t, naming.Check(tt.written), naming.ErrUnseen)
				return
			}
			assert.NoError(t, naming.Check(tt.written))
		})
	}
}

func TestOfPerson(t *testing.T) {
	t.Parallel()
	for nickname, want := range map[string]string{
		"Ada Lovelace":          "Ada Lovelace",
		"ada@example.com":       "",
		"ada@localhost":         "",
		"ada@\u200bexample.com": "",
		" ada@example.com ":     "",
		"@ada":                  "@ada",
		"ada@":                  "ada@",
		"Ada @ Payments":        "Ada @ Payments",
		"":                      "",
	} {
		assert.Equal(t, want, naming.OfPerson(nickname), "%q", nickname)
	}
}
