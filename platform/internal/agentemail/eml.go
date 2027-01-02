package agentemail

import (
	"io"
	"mime"
	"strings"
	"time"

	"github.com/emersion/go-message/mail"

	"github.com/garamsh/garam/lib/errorx"
)

// Person is a name and an address as an email writes them.
type Person struct{ Name, Address string }

// KeptFile is a file an email goes with. Write gives its content.
type KeptFile struct {
	Name, Type string
	Write      func(io.Writer) error
}

// KeptEmail is what is kept of an email that came or went, from which an
// .eml is made again (ADR-0479 decision 5). The IDs are written with or
// without their angle brackets.
type KeptEmail struct {
	From, To, Cc, ReplyTo []Person
	Subject, Text         string
	MessageID             string
	InReplyTo, References []string
	Date                  time.Time
	Files                 []KeptFile
	// State is how a send stood, and empty for an email that came.
	State string
}

// WriteEML writes m as an email. Much of m is what a sender chose, so no
// value brings a line break into a header.
func WriteEML(to io.Writer, m KeptEmail) error {
	var h mail.Header
	h.SetDate(m.Date.UTC())
	h.SetSubject(oneLine(m.Subject))
	// The file is made from what was kept: it is not the email as it went
	// over the wire, and a send in it may not have gone.
	h.Set("X-Garam-Remade", "yes")
	if m.State != "" {
		h.Set("X-Garam-State", oneLine(m.State))
	}
	for name, people := range map[string][]Person{"From": m.From, "To": m.To, "Cc": m.Cc, "Reply-To": m.ReplyTo} {
		var all []*mail.Address
		for _, p := range people {
			all = append(all, &mail.Address{Name: oneLine(p.Name), Address: oneLine(p.Address)})
		}
		if len(all) > 0 {
			h.SetAddressList(name, all)
		}
	}
	if id := messageID(m.MessageID); id != "" {
		h.SetMessageID(id)
	}
	for name, ids := range map[string][]string{"In-Reply-To": m.InReplyTo, "References": m.References} {
		var all []string
		for _, one := range ids {
			if id := messageID(one); id != "" {
				all = append(all, id)
			}
		}
		if len(all) > 0 {
			h.SetMsgIDList(name, all)
		}
	}
	w, err := mail.CreateWriter(to, h)
	if err != nil {
		return errorx.Wrap(err, "write an email")
	}
	var text mail.InlineHeader
	text.SetContentType("text/plain", map[string]string{"charset": "utf-8"})
	text.Set("Content-Transfer-Encoding", "quoted-printable")
	part, err := w.CreateSingleInline(text)
	if err != nil {
		return errorx.Wrap(err, "write an email")
	}
	if _, err := io.WriteString(part, m.Text); err != nil {
		return errorx.Wrap(err, "write an email")
	}
	if err := part.Close(); err != nil {
		return errorx.Wrap(err, "write an email")
	}
	for _, f := range m.Files {
		var ah mail.AttachmentHeader
		ah.Set("Content-Type", contentType(f.Type))
		ah.Set("Content-Transfer-Encoding", "base64")
		ah.SetFilename(oneLine(f.Name))
		part, err := w.CreateAttachment(ah)
		if err != nil {
			return errorx.Wrap(err, "write an email")
		}
		if err := f.Write(part); err != nil {
			return err
		}
		if err := part.Close(); err != nil {
			return errorx.Wrap(err, "write an email")
		}
	}
	return errorx.Wrap(w.Close(), "write an email")
}

// oneLine is s with no line break or other control character.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, s)
}

// messageID is id without its brackets, and empty where it is not one a
// header can hold.
func messageID(id string) string {
	id = strings.Trim(strings.TrimSpace(id), "<>")
	if strings.ContainsFunc(id, func(r rune) bool { return r <= ' ' || r >= 0x7f || r == '<' || r == '>' }) {
		return ""
	}
	return id
}

// contentType is the type a part is given, and of bytes where what was
// said is none.
func contentType(said string) string {
	if kind, _, err := mime.ParseMediaType(said); err == nil && strings.Contains(kind, "/") && !strings.HasPrefix(kind, "multipart/") {
		return kind
	}
	return "application/octet-stream"
}
