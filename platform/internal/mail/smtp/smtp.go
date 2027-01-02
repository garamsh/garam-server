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
	"errors"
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
	return s.submit(ctx, to, body)
}

// submit speaks SMTP for one message.
func (s *Sender) submit(ctx context.Context, to string, body []byte) error {
	server := Server{Host: s.cfg.Host, Port: s.cfg.Port, Username: s.cfg.Username, Password: s.cfg.Password, TLS: s.cfg.TLS}
	_, err := server.Submit(ctx, s.from.Address, []string{to}, body)
	return err
}

// Server is a submission server and as whom it is spoken to.
type Server struct {
	Host     string
	Port     int
	Username string
	Password string
	// TLS is the TLS configuration STARTTLS uses; nil verifies the
	// server's certificate for Host against the system's roots.
	TLS *tls.Config
}

// ErrUnclear is a submission whose end the server did not answer: it may
// have the message.
var ErrUnclear = errorx.New(errorx.KindUnavailable, "smtp data: whether the server took the message is not known")

// unclear is a failure that is also [ErrUnclear], in its own words.
type unclear struct{ error }

func (u unclear) Unwrap() error { return u.error }

func (unclear) Is(target error) bool { return target == ErrUnclear }

// Submit hands body to the server for every one of to, and answers what
// the server said as it took it. Every error is the service's or the
// network's, so each is unavailable and none names an address; any but
// ErrUnclear says that the server has nothing.
func (s Server) Submit(ctx context.Context, from string, to []string, body []byte) (string, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, sendTimeout)
		defer cancel()
	}
	addr := net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", errorx.Wrap(err, "smtp dial", errorx.KindUnavailable)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		_ = conn.Close()
		return "", failedAt("greeting", err)
	}
	defer func() { _ = c.Close() }()
	if err := c.Hello(helloName(from)); err != nil {
		return "", failedAt("hello", err)
	}
	// Nothing is said in the clear: a server that offers no STARTTLS
	// is refused rather than written to.
	if ok, _ := c.Extension("STARTTLS"); !ok {
		return "", errorx.New(errorx.KindUnavailable, "smtp server offers no STARTTLS")
	}
	tlsCfg := s.TLS
	if tlsCfg == nil {
		tlsCfg = &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}
	}
	if err := c.StartTLS(tlsCfg); err != nil {
		return "", failedAt("starttls", err)
	}
	if s.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", s.Username, s.Password, s.Host)); err != nil {
			return "", failedAt("auth", err)
		}
	}
	if err := c.Mail(from); err != nil {
		return "", failedAt("mail from", err)
	}
	for _, recipient := range to {
		if err := c.Rcpt(recipient); err != nil {
			return "", failedAt("recipient", err)
		}
	}
	answer, err := data(c.Text, body)
	if err != nil {
		return "", err
	}
	// The server has the message: how the connection ends changes nothing.
	_ = c.Quit()
	return answer, nil
}

// data sends body and answers the server's words on taking it, which
// [smtp.Client.Data] drops.
func data(text *textproto.Conn, body []byte) (string, error) {
	if err := text.PrintfLine("DATA"); err != nil {
		return "", failedAt("data", err)
	}
	if _, _, err := text.ReadResponse(354); err != nil {
		return "", failedAt("data", err)
	}
	w := text.DotWriter()
	// Until the closing dot is written the server has no message.
	if _, err := w.Write(body); err != nil {
		return "", failedAt("data", err)
	}
	if err := w.Close(); err != nil {
		return "", unclear{failedAt("data", err)}
	}
	_, answer, err := text.ReadResponse(250)
	var refused *textproto.Error
	switch {
	case errors.As(err, &refused):
		return "", failedAt("data", err)
	case err != nil:
		return "", unclear{failedAt("data", err)}
	}
	return answer, nil
}

// failedAt names the step a server refused by the number of its answer. Its
// words are left out: they may repeat the address the message is for.
func failedAt(step string, err error) error {
	var refused *textproto.Error
	var garbled textproto.ProtocolError
	switch {
	case errors.As(err, &refused):
		return errorx.New(errorx.KindUnavailable, "smtp "+step+": the server answered "+strconv.Itoa(refused.Code))
	case errors.As(err, &garbled):
		return errorx.New(errorx.KindUnavailable, "smtp "+step+": the server did not answer in SMTP")
	}
	return errorx.Wrap(err, "smtp "+step, errorx.KindUnavailable)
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
