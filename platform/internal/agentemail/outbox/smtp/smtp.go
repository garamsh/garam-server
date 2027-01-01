// Package smtp hands a bot's email to a mail service over SMTP
// (ADR-0476 decision 16), with a host and a credential of its own. It
// names no service: what a service wants said in a header is a setting.
package smtp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	mailsmtp "github.com/garamsh/garam-server/platform/internal/mail/smtp"
	"github.com/garamsh/garam/lib/errorx"
)

// Config is where email is submitted and what is said beside it.
type Config struct {
	Server mailsmtp.Server
	// Headers are written on every email, each "Name: value".
	Headers []string
	// TagHeader and DivisionHeader are "Name: value" lines in which {}
	// stands for the send's ID and for the organization's division.
	// Empty writes none.
	TagHeader      string
	DivisionHeader string
}

// Outbox submits each email on a connection of its own.
type Outbox struct{ cfg Config }

var _ agentemail.Outbox = (*Outbox)(nil)

// New checks cfg and answers an Outbox. It dials nothing.
func New(cfg Config) (*Outbox, error) {
	if cfg.Server.Host == "" || cfg.Server.Port < 1 || cfg.Server.Port > 65535 {
		return nil, errorx.New(errorx.KindInvalidArgument, "the outbox needs a host and a port from 1 to 65535")
	}
	if (cfg.Server.Username == "") != (cfg.Server.Password == "") {
		return nil, errorx.New(errorx.KindInvalidArgument, "the outbox's username and password are set together or not at all")
	}
	for _, h := range append([]string{cfg.TagHeader, cfg.DivisionHeader}, cfg.Headers...) {
		if h != "" && (strings.ContainsAny(h, "\r\n") || !strings.Contains(h, ":")) {
			return nil, errorx.New(errorx.KindInvalidArgument, "an outbox header is Name: value")
		}
	}
	return &Outbox{cfg: cfg}, nil
}

// Send implements agentemail.Outbox.
func (o *Outbox) Send(ctx context.Context, from agentemail.FromRow, m agentemail.Outgoing) (string, error) {
	sender, err := mailbox(from.Address)
	if err != nil {
		return "", err
	}
	to := make([]string, len(m.To))
	for i, address := range m.To {
		if to[i], err = mailbox(address); err != nil {
			return "", err
		}
	}
	body, err := o.compose(sender, from.Name, to, m)
	if err != nil {
		return "", err
	}
	// The finished email is read back, so nothing but the row's
	// address stands as its sender.
	read, err := mail.ReadMessage(bytes.NewReader(body))
	if err != nil {
		return "", errorx.Wrap(err, "read the finished email", errorx.KindInternal)
	}
	written, err := read.Header.AddressList("From")
	if err != nil || len(written) != 1 || written[0].Address != sender || len(read.Header["From"]) != 1 ||
		read.Header.Get("Sender") != "" {
		return "", errorx.New(errorx.KindInternal, "the finished email's sender is not the address's")
	}
	answer, err := o.cfg.Server.Submit(ctx, sender, to, body)
	if errors.Is(err, mailsmtp.ErrUnclear) {
		return "", errorx.Wrap(agentemail.ErrUnclear, err.Error())
	}
	if err != nil {
		return "", err
	}
	// A service says its ID of the email last.
	words := strings.Fields(answer)
	if len(words) == 0 {
		return "", nil
	}
	return words[len(words)-1], nil
}

// mailbox answers address where it is one mailbox and nothing else.
func mailbox(address string) (string, error) {
	parsed, err := mail.ParseAddress(address)
	if err != nil || parsed.Name != "" || parsed.Address != address || strings.ContainsAny(address, "\r\n<>") {
		return "", errorx.New(errorx.KindInvalidArgument, "not an email address")
	}
	return address, nil
}

func (o *Outbox) compose(sender, name string, to []string, m agentemail.Outgoing) ([]byte, error) {
	_, domain, _ := strings.Cut(sender, "@")
	headers := []string{
		"From: " + (&mail.Address{Name: name, Address: sender}).String(),
		"To: " + strings.Join(to, ",\r\n "),
		"Subject: " + subject(m.Subject),
		"Date: " + time.Now().UTC().Format(time.RFC1123Z),
		"Message-ID: <" + m.ID.String() + "@" + domain + ">",
		"MIME-Version: 1.0",
	}
	if m.InReplyTo != "" {
		headers = append(headers, "In-Reply-To: "+m.InReplyTo)
	}
	if len(m.References) > 0 {
		headers = append(headers, "References: "+strings.Join(m.References, "\r\n "))
	}
	if m.Automatic {
		auto := "auto-generated"
		if m.InReplyTo != "" {
			auto = "auto-replied"
		}
		headers = append(headers, "Auto-Submitted: "+auto)
	}
	headers = append(headers, o.cfg.Headers...)
	if o.cfg.TagHeader != "" {
		headers = append(headers, strings.ReplaceAll(o.cfg.TagHeader, "{}", m.ID.String()))
	}
	if o.cfg.DivisionHeader != "" && m.Division != "" {
		headers = append(headers, strings.ReplaceAll(o.cfg.DivisionHeader, "{}", m.Division))
	}
	// A line break a caller brought would be a header of its choosing:
	// only the folds written above are let through.
	for _, value := range append([]string{m.InReplyTo, m.Division}, m.References...) {
		if strings.ContainsAny(value, "\r\n") {
			return nil, errorx.New(errorx.KindInvalidArgument, "an email header holds a line break")
		}
	}
	var body bytes.Buffer
	boundary, err := randomBoundary()
	if err != nil {
		return nil, err
	}
	if len(m.Attachments) == 0 {
		headers = append(headers, "Content-Type: text/plain; charset=utf-8", "Content-Transfer-Encoding: quoted-printable")
		if err := quoted(&body, []byte(m.Text)); err != nil {
			return nil, err
		}
	} else {
		headers = append(headers, "Content-Type: multipart/mixed; boundary="+boundary)
		if err := mixed(&body, boundary, m); err != nil {
			return nil, err
		}
	}
	return append([]byte(strings.Join(headers, "\r\n")+"\r\n\r\n"), body.Bytes()...), nil
}

// wordBytes is the most of a subject one encoded word holds, by which a
// line of one stays within the 76 characters RFC 2047 gives it.
const wordBytes = 39

// subject writes a subject as a header value. It is encoded where it is
// not printable ASCII, would not stay on one line, or holds what a reader
// would take for an encoded word, which is then shown as it was written.
func subject(s string) string {
	plain := len(s) <= 66 && !strings.Contains(s, "=?") &&
		!strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r > '~' })
	if plain {
		return s
	}
	var words []string
	for len(s) > 0 {
		n := min(wordBytes, len(s))
		for n < len(s) && n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		words = append(words, "=?utf-8?b?"+base64.StdEncoding.EncodeToString([]byte(s[:n]))+"?=")
		s = s[n:]
	}
	return strings.Join(words, "\r\n ")
}

func mixed(body *bytes.Buffer, boundary string, m agentemail.Outgoing) error {
	mw := multipart.NewWriter(body)
	if err := mw.SetBoundary(boundary); err != nil {
		return errorx.Wrap(err, "compose email", errorx.KindInternal)
	}
	part := func(header textproto.MIMEHeader, encoding string, write func(io.Writer, []byte) error, content []byte) error {
		header.Set("Content-Transfer-Encoding", encoding)
		w, err := mw.CreatePart(header)
		if err != nil {
			return errorx.Wrap(err, "compose email", errorx.KindInternal)
		}
		return write(w, content)
	}
	if err := part(textproto.MIMEHeader{"Content-Type": {"text/plain; charset=utf-8"}},
		"quoted-printable", quoted, []byte(m.Text)); err != nil {
		return err
	}
	for _, a := range m.Attachments {
		kind, _, err := mime.ParseMediaType(a.Type)
		if err != nil {
			kind = "application/octet-stream"
		}
		disposition := mime.FormatMediaType("attachment", map[string]string{"filename": a.Name})
		if disposition == "" {
			return errorx.New(errorx.KindInvalidArgument, "an attachment's name cannot be written")
		}
		if err := part(textproto.MIMEHeader{"Content-Type": {kind}, "Content-Disposition": {disposition}},
			"base64", lines, a.Content); err != nil {
			return err
		}
	}
	if err := mw.Close(); err != nil {
		return errorx.Wrap(err, "compose email", errorx.KindInternal)
	}
	return nil
}

// lines writes content base64 in lines of 76 characters, which keeps an
// attachment a third over its size whatever it holds.
func lines(w io.Writer, content []byte) error {
	encoded := base64.StdEncoding.EncodeToString(content)
	for len(encoded) > 0 {
		n := min(76, len(encoded))
		if _, err := io.WriteString(w, encoded[:n]+"\r\n"); err != nil {
			return errorx.Wrap(err, "compose email", errorx.KindInternal)
		}
		encoded = encoded[n:]
	}
	return nil
}

// quoted writes content quoted-printable, every byte as it is: a line
// break of the text's own is encoded and not rewritten.
func quoted(w io.Writer, content []byte) error {
	q := quotedprintable.NewWriter(w)
	q.Binary = true
	if _, err := q.Write(content); err != nil {
		return errorx.Wrap(err, "compose email", errorx.KindInternal)
	}
	if err := q.Close(); err != nil {
		return errorx.Wrap(err, "compose email", errorx.KindInternal)
	}
	return nil
}

func randomBoundary() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", errorx.Wrap(err, "compose email", errorx.KindInternal)
	}
	return "garam-" + hex.EncodeToString(b[:]), nil
}
