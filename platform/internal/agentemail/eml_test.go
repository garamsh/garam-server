package agentemail

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-message/mail"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriteEML_WritesAnEmailThatAProgramReads(t *testing.T) {
	var out strings.Builder
	require.NoError(t, WriteEML(&out, KeptEmail{
		From: []Person{{Name: "Ada 한", Address: "ada@example.com"}}, To: []Person{{Address: "bot@mail.example.com"}},
		Subject: "회의 notes", Text: "first\nsecond = 2", MessageID: "<a@example.com>", References: []string{"b@example.com"},
		Date: time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC),
		Files: []KeptFile{{Name: "sum 1.txt", Type: "text/plain", Write: func(w io.Writer) error {
			_, err := io.WriteString(w, "three")
			return err
		}}},
	}))
	r, err := mail.CreateReader(strings.NewReader(out.String()))
	require.NoError(t, err)
	subject, err := r.Header.Subject()
	require.NoError(t, err)
	assert.Equal(t, "회의 notes", subject)
	from, err := r.Header.AddressList("From")
	require.NoError(t, err)
	assert.Equal(t, []*mail.Address{{Name: "Ada 한", Address: "ada@example.com"}}, from)
	ids, err := r.Header.MsgIDList("References")
	require.NoError(t, err)
	assert.Equal(t, []string{"b@example.com"}, ids)
	var parts []string
	for {
		p, err := r.NextPart()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		body, err := io.ReadAll(p.Body)
		require.NoError(t, err)
		if a, ok := p.Header.(*mail.AttachmentHeader); ok {
			name, err := a.Filename()
			require.NoError(t, err)
			body = []byte(name + ": " + string(body))
		}
		parts = append(parts, strings.ReplaceAll(string(body), "\r\n", "\n"))
	}
	assert.Equal(t, []string{"first\nsecond = 2", "sum 1.txt: three"}, parts)
}

func TestWriteEML_LetsNoValueBringALineIntoAHeader(t *testing.T) {
	const bad = "x\r\nBcc: eve@example.com"
	var out strings.Builder
	require.NoError(t, WriteEML(&out, KeptEmail{
		From: []Person{{Name: bad, Address: bad}}, To: []Person{{Name: bad, Address: "a@example.com"}},
		Cc: []Person{{Address: bad}}, ReplyTo: []Person{{Address: bad}},
		Subject: bad, MessageID: bad, InReplyTo: []string{bad}, References: []string{bad},
		Files: []KeptFile{{Name: bad, Type: bad, Write: func(io.Writer) error { return nil }}},
	}))
	for _, line := range strings.Split(out.String(), "\n") {
		assert.False(t, strings.HasPrefix(line, "Bcc:"), "a header of a sender's choosing: %q", out.String())
	}
	// Nor does a value that a program reads back out of one.
	r, err := mail.CreateReader(strings.NewReader(out.String()))
	require.NoError(t, err)
	subject, err := r.Header.Subject()
	require.NoError(t, err)
	assert.NotContains(t, subject, "\n")
	for {
		p, err := r.NextPart()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		if a, ok := p.Header.(*mail.AttachmentHeader); ok {
			name, err := a.Filename()
			require.NoError(t, err)
			assert.NotContains(t, name, "\n")
		}
	}
}
