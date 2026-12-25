// Package smtp sends mail.Message over standard SMTP (ADR-0359): a
// connection the server upgrades with STARTTLS before anything is
// said, then PLAIN authentication where a username is configured. It
// names no mail service: any that speaks SMTP on submission is one
// configuration away.
package smtp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	garammail "github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam/lib/errorx"
)

// Config is where and as whom mail is submitted.
type Config struct {
	Host string
	Port int
	// Username and Password are set together or not at all; without
	// them nothing authenticates.
	Username string
	Password string
	// From is the sender as a reader sees it, such as
	// "garam <noreply@garam.sh>".
	From string
	// ReplyTo is where a reader's reply goes; empty sets none.
	ReplyTo string
	// TLS is the TLS configuration STARTTLS uses; nil verifies the
	// server's certificate for Host against the system's roots.
	TLS *tls.Config
}

// Sender submits each Message on a connection of its own.
type Sender struct {
	cfg  Config
	from *mail.Address
}

var _ garammail.Sender = (*Sender)(nil)

// sendTimeout bounds one submission where the caller's context sets no
// deadline, so a service that stops answering holds no request.
const sendTimeout = 30 * time.Second

// New checks cfg and answers a Sender. It dials nothing.
func New(cfg Config) (*Sender, error) {
	if cfg.Host == "" {
		return nil, errorx.New(errorx.KindInvalidArgument, "smtp host is required")
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return nil, errorx.New(errorx.KindInvalidArgument, "smtp port must be 1 to 65535")
	}
	if (cfg.Username == "") != (cfg.Password == "") {
		return nil, errorx.New(errorx.KindInvalidArgument, "smtp username and password are set together or not at all")
	}
	from, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return nil, errorx.Wrap(err, "smtp from", errorx.KindInvalidArgument)
	}
	if cfg.ReplyTo != "" {
		if _, err := mail.ParseAddress(cfg.ReplyTo); err != nil {
			return nil, errorx.Wrap(err, "smtp reply-to", errorx.KindInvalidArgument)
		}
	}
	return &Sender{cfg: cfg, from: from}, nil
}

// Send submits m. An Address nobody parsed names no mailbox and is
// refused; one that was parsed holds no line break, which would be a
// header of the caller's choosing.
func (s *Sender) Send(ctx context.Context, m garammail.Message) error {
	to := m.To.Mailbox()
	if to == "" {
		return garammail.ErrAddressInvalid
	}
	body, err := s.compose(to, m)
	if err != nil {
		return err
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, sendTimeout)
		defer cancel()
	}
	return s.submit(ctx, to, body)
}

// submit speaks SMTP for one message. Every error is the service's or
// the network's, so each is unavailable and none names the address.
func (s *Sender) submit(ctx context.Context, to string, body []byte) error {
	addr := net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port))
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return errorx.Wrap(err, "smtp dial", errorx.KindUnavailable)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	c, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		_ = conn.Close()
		return errorx.Wrap(err, "smtp greeting", errorx.KindUnavailable)
	}
	defer func() { _ = c.Close() }()
	if err := c.Hello(helloName(s.from.Address)); err != nil {
		return errorx.Wrap(err, "smtp hello", errorx.KindUnavailable)
	}
	// Nothing is said in the clear: a server that offers no STARTTLS
	// is refused rather than written to.
	if ok, _ := c.Extension("STARTTLS"); !ok {
		return errorx.New(errorx.KindUnavailable, "smtp server offers no STARTTLS")
	}
	tlsCfg := s.cfg.TLS
	if tlsCfg == nil {
		tlsCfg = &tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12}
	}
	if err := c.StartTLS(tlsCfg); err != nil {
		return errorx.Wrap(err, "smtp starttls", errorx.KindUnavailable)
	}
	if s.cfg.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)); err != nil {
			return errorx.Wrap(err, "smtp auth", errorx.KindUnavailable)
		}
	}
	if err := c.Mail(s.from.Address); err != nil {
		return errorx.Wrap(err, "smtp mail from", errorx.KindUnavailable)
	}
	if err := c.Rcpt(to); err != nil {
		return errorx.New(errorx.KindUnavailable, "smtp recipient refused")
	}
	w, err := c.Data()
	if err != nil {
		return errorx.Wrap(err, "smtp data", errorx.KindUnavailable)
	}
	if _, err := w.Write(body); err != nil {
		return errorx.Wrap(err, "smtp data", errorx.KindUnavailable)
	}
	if err := w.Close(); err != nil {
		return errorx.Wrap(err, "smtp data", errorx.KindUnavailable)
	}
	if err := c.Quit(); err != nil {
		return errorx.Wrap(err, "smtp quit", errorx.KindUnavailable)
	}
	return nil
}

// compose writes m as a MIME message: a multipart/alternative of its
// text and its HTML, each quoted-printable UTF-8, under headers whose
// words are encoded where they are not ASCII.
func (s *Sender) compose(to string, m garammail.Message) ([]byte, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	id, err := messageID(s.from.Address)
	if err != nil {
		return nil, err
	}
	headers := []string{
		"From: " + s.from.String(),
		"To: " + to,
		"Subject: " + mime.QEncoding.Encode("utf-8", m.Subject),
		"Date: " + time.Now().UTC().Format(time.RFC1123Z),
		"Message-ID: " + id,
		"MIME-Version: 1.0",
		"Content-Type: multipart/alternative; boundary=" + mw.Boundary(),
	}
	if s.cfg.ReplyTo != "" {
		headers = append(headers, "Reply-To: "+s.cfg.ReplyTo)
	}
	for _, h := range headers {
		if strings.ContainsAny(h, "\r\n") {
			return nil, errorx.New(errorx.KindInvalidArgument, "mail header holds a line break")
		}
		buf.WriteString(h + "\r\n")
	}
	buf.WriteString("\r\n")
	for _, part := range []struct{ kind, content string }{
		{"text/plain", m.Text},
		{"text/html", m.HTML},
	} {
		pw, err := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {part.kind + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, errorx.Wrap(err, "compose mail", errorx.KindInternal)
		}
		qw := quotedprintable.NewWriter(pw)
		if _, err := qw.Write([]byte(part.content)); err != nil {
			return nil, errorx.Wrap(err, "compose mail", errorx.KindInternal)
		}
		if err := qw.Close(); err != nil {
			return nil, errorx.Wrap(err, "compose mail", errorx.KindInternal)
		}
	}
	if err := mw.Close(); err != nil {
		return nil, errorx.Wrap(err, "compose mail", errorx.KindInternal)
	}
	return buf.Bytes(), nil
}

// messageID answers a Message-ID under the sender's domain.
func messageID(from string) (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", errorx.Wrap(err, "message id", errorx.KindInternal)
	}
	return fmt.Sprintf("<%s@%s>", hex.EncodeToString(b[:]), helloName(from)), nil
}

// helloName is the domain of the sender's address, which this host
// names itself by in EHLO.
func helloName(from string) string {
	if _, domain, ok := strings.Cut(from, "@"); ok && domain != "" {
		return domain
	}
	return "localhost"
}
