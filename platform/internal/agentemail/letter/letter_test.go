package letter_test

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/garamsh/garam-server/platform/internal/agentemail/letter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func lines(all ...string) []byte { return []byte(strings.Join(all, "\r\n") + "\r\n") }

// nested is an email of multiparts, one inside another, levels deep.
func nested(levels int) []byte {
	body := "Content-Type: text/plain\r\n\r\nbottom"
	for i := range levels - 1 {
		body = fmt.Sprintf("Content-Type: multipart/mixed; boundary=b%d\r\n\r\n--b%d\r\n%s\r\n--b%d--\r\n", i, i, body, i)
	}
	return []byte("From: a@b.test\r\n" + body)
}

func manyParts(n int) []byte {
	out := "From: a@b.test\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n"
	for range n {
		out += "--b\r\nContent-Type: text/plain\r\n\r\nx\r\n"
	}
	return []byte(out + "--b--\r\n")
}

func TestRead_Korean(t *testing.T) {
	// "안녕" in EUC-KR.
	euckr := []byte{0xbe, 0xc8, 0xb3, 0xe7}
	csv := append([]byte{}, euckr...)
	got, err := letter.Read(lines(
		"From: =?euc-kr?B?"+base64.StdEncoding.EncodeToString(euckr)+"?= <kim@acme.test>",
		"To: a@bots.example, B <b@bots.example>",
		"Subject: =?euc-kr?B?"+base64.StdEncoding.EncodeToString(euckr)+"?=",
		"Message-ID: <id-1@acme.test>",
		"In-Reply-To: <id-0@acme.test>",
		"References: <x@y.test> <id-0@acme.test>",
		"Content-Type: multipart/mixed; boundary=b",
		"",
		"--b",
		"Content-Type: text/plain; charset=euc-kr",
		"Content-Transfer-Encoding: base64",
		"",
		base64.StdEncoding.EncodeToString(euckr),
		"--b",
		"Content-Type: text/csv; charset=euc-kr; name=list.csv",
		"Content-Transfer-Encoding: base64",
		"",
		base64.StdEncoding.EncodeToString(csv),
		"--b--",
	))

	require.NoError(t, err)
	assert.Equal(t, []letter.Address{{Name: "안녕", Address: "kim@acme.test"}}, got.From)
	assert.Equal(t, []letter.Address{{Address: "a@bots.example"}, {Name: "B", Address: "b@bots.example"}}, got.To)
	assert.Equal(t, "안녕", got.Subject)
	assert.Equal(t, "id-1@acme.test", got.MessageID)
	assert.Equal(t, []string{"id-0@acme.test"}, got.InReplyTo)
	assert.Equal(t, []string{"x@y.test", "id-0@acme.test"}, got.References)
	assert.Equal(t, "안녕", got.Text)
	// An attachment is the bytes it was, whatever its charset.
	assert.Equal(t, []letter.Attachment{{Name: "list.csv", Type: "text/csv", Content: csv}}, got.Attachments)
	assert.False(t, got.Cut)
	assert.False(t, got.Automatic)
}

func TestRead_MakesATextOfHTMLOnlyWhereThereIsNoTextPart(t *testing.T) {
	html := `<html><head><title>no</title><style>p{}</style></head><body><p>Hello <b>there</b></p>` +
		`<img src="https://track.test/x"><script>alert(1)</script><div>bye</div></body></html>`
	only, err := letter.Read(lines("From: a@b.test", "Content-Type: text/html", "", html))
	require.NoError(t, err)
	both, err := letter.Read(lines("From: a@b.test", "Content-Type: multipart/alternative; boundary=b", "",
		"--b", "Content-Type: text/plain", "", "plain", "--b", "Content-Type: text/html", "", html, "--b--"))
	require.NoError(t, err)

	assert.Equal(t, "Hello there\n\nbye", only.Text)
	assert.Equal(t, "plain", both.Text)
	assert.Empty(t, both.Attachments)
}

func TestRead_KeepsWhatItReadWithinTheBounds(t *testing.T) {
	for name, one := range map[string]struct {
		raw []byte
		cut bool
	}{
		"parts at the bound":  {manyParts(letter.MaxParts - 1), false},
		"parts past it":       {manyParts(letter.MaxParts), true},
		"levels at the bound": {nested(letter.MaxLevels), false},
		"levels past it":      {nested(letter.MaxLevels + 1), true},
		"text past it":        {lines("From: a@b.test", "", strings.Repeat("a", letter.MaxText+10)), true},
		"header past it":      {lines("From: a@b.test", "X-Long: "+strings.Repeat("a", letter.MaxHeaders), "", "body"), true},
		"part headers past it": {lines("From: a@b.test", "Content-Type: multipart/mixed; boundary=b", "",
			"--b", "X-Long: "+strings.Repeat("a", letter.MaxHeaders), "", "body", "--b--"), true},
		"broken off": {lines("From: a@b.test", "Content-Type: multipart/mixed; boundary=b", "", "--b", "", "half"), true},
	} {
		got, err := letter.Read(one.raw)

		require.NoError(t, err, name)
		assert.Equal(t, one.cut, got.Cut, name)
		assert.LessOrEqual(t, len(got.Text), letter.MaxText, name)
		assert.Equal(t, "a@b.test", got.From[0].Address, name)
	}
}

func TestRead_MarksWhatSaysItIsAutomatic(t *testing.T) {
	for field, want := range map[string]bool{
		"Auto-Submitted: auto-replied":                        true,
		"Auto-Submitted: no":                                  false,
		"Precedence: bulk":                                    true,
		"List-Id: <news.acme.test>":                           true,
		"Return-Path: <>":                                     true,
		"Return-Path: <a@b.test>":                             false,
		"Content-Type: multipart/report; boundary=b":          true,
		"Content-Type: multipart/mixed; boundary=b":           false,
		"List-Unsubscribe: <mailto:stop@news.acme.test>":      true,
		"Precedence: first-class":                             false,
		"List-Post: <mailto:all@acme.test>":                   true,
		"Auto-Submitted: auto-generated; owner-email=x@y.com": true,
	} {
		got, err := letter.Read(lines("From: a@b.test", field, "", "--b--"))

		require.NoError(t, err, field)
		assert.Equal(t, want, got.Automatic, field)
	}
}

func TestRead_RefusesWhatIsNoEmail(t *testing.T) {
	for _, raw := range []string{"", "\r\n\r\nbody", "no header here\r\n\r\n"} {
		_, err := letter.Read([]byte(raw))

		assert.ErrorIs(t, err, letter.ErrUnreadable, "%q", raw)
	}
}

func TestRead_ALineNoHeaderCanHoldDoesNotCostTheEmail(t *testing.T) {
	got, err := letter.Read([]byte("no colon here\r\n continued\r\nBad Name: x\r\nSubject: hi\r\n\r\nbody\r\n"))

	require.NoError(t, err)
	assert.Equal(t, "hi", got.Subject)
	assert.Equal(t, "body", got.Text)
	assert.True(t, got.Cut)
}

func TestRead_ANameOrSubjectIsOneLineReadAsItIsWritten(t *testing.T) {
	got, err := letter.Read([]byte("From: =?utf-8?b?YQ0KVG86IHjigK4=?= <a@b.test>\r\n" +
		"Subject: =?utf-8?q?pay=E2=80=AE=09now=0A!?=\r\n\r\nbody\r\n"))

	require.NoError(t, err)
	require.Len(t, got.From, 1)
	assert.Equal(t, "a  To: x", got.From[0].Name)
	assert.Equal(t, "pay now !", got.Subject)
}
