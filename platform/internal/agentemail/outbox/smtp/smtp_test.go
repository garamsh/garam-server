package smtp_test

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"io"
	"math/big"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/outbox/outboxtest"
	"github.com/garamsh/garam-server/platform/internal/agentemail/outbox/smtp"
	mailsmtp "github.com/garamsh/garam-server/platform/internal/mail/smtp"
)

// service is a submission server that keeps what it takes. onData is its
// answer to a message, and "" closes the connection without one.
type service struct {
	mu     sync.Mutex
	took   []took
	onData string
}

type took struct {
	from string
	to   []string
	data string
}

func (s *service) messages() []took {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]took(nil), s.took...)
}

func serve(t *testing.T) (*service, mailsmtp.Server) {
	t.Helper()
	cert, roots := selfSigned(t)
	s := &service{onData: "250 Ok 0100-service-id"}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.talk(conn, cert)
		}
	}()
	return s, mailsmtp.Server{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port,
		TLS: &tls.Config{RootCAs: roots, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12}}
}

func (s *service) talk(conn net.Conn, cert tls.Certificate) {
	defer func() { _ = conn.Close() }()
	var m took
	secured := false
	rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
	say := func(line string) {
		_, _ = rw.WriteString(line + "\r\n")
		_ = rw.Flush()
	}
	say("220 test ESMTP")
	for {
		line, err := rw.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		verb := strings.ToUpper(strings.SplitN(line, " ", 2)[0])
		switch verb {
		case "EHLO":
			if !secured {
				say("250-test")
				say("250 STARTTLS")
				continue
			}
			say("250 test")
		case "STARTTLS":
			say("220 go ahead")
			tlsConn := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
			if tlsConn.Handshake() != nil {
				return
			}
			conn, secured = tlsConn, true
			rw = bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
		case "MAIL":
			m.from = between(line)
			say("250 ok")
		case "RCPT":
			m.to = append(m.to, between(line))
			say("250 ok")
		case "DATA":
			say("354 go")
			var data strings.Builder
			for {
				l, err := rw.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				data.WriteString(strings.TrimPrefix(l, "."))
			}
			m.data = data.String()
			s.mu.Lock()
			answer := s.onData
			if strings.HasPrefix(answer, "250") || answer == "" {
				s.took = append(s.took, m)
			}
			s.mu.Unlock()
			if answer == "" {
				return
			}
			say(answer)
		case "QUIT":
			say("221 bye")
			return
		default:
			say("502 no")
		}
	}
}

func between(line string) string {
	_, rest, _ := strings.Cut(line, "<")
	address, _, _ := strings.Cut(rest, ">")
	return address
}

// read is what the recipient of a message reads.
func read(t *testing.T, m took) outboxtest.Received {
	t.Helper()
	msg, err := mail.ReadMessage(strings.NewReader(m.data))
	require.NoError(t, err)
	from, err := msg.Header.AddressList("From")
	require.NoError(t, err)
	assert.Equal(t, m.from, from[0].Address, "the envelope's sender is the From")
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	require.NoError(t, err)
	out := outboxtest.Received{From: from[0].Address, To: m.to, Subject: subject, Attachments: map[string]string{}}
	kind, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	require.NoError(t, err)
	decode := func(r io.Reader) string {
		b, err := io.ReadAll(r)
		require.NoError(t, err)
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	if kind != "multipart/mixed" {
		out.Text = decode(quotedprintable.NewReader(msg.Body))
		return out
	}
	parts := multipart.NewReader(msg.Body, params["boundary"])
	for {
		p, err := parts.NextPart()
		if err != nil {
			break
		}
		if p.FileName() == "" {
			out.Text = decode(p)
			continue
		}
		require.Equal(t, "base64", p.Header.Get("Content-Transfer-Encoding"), "an attachment")
		out.Attachments[p.FileName()] = decode(base64.NewDecoder(base64.StdEncoding, p))
	}
	return out
}

func TestOutbox_KeepsTheContract(t *testing.T) {
	outboxtest.Run(t, func(t *testing.T) outboxtest.Harness {
		s, server := serve(t)
		o, err := smtp.New(smtp.Config{Server: server})
		require.NoError(t, err)
		return outboxtest.Harness{Outbox: o, Got: func() []outboxtest.Received {
			var out []outboxtest.Received
			for _, m := range s.messages() {
				out = append(out, read(t, m))
			}
			return out
		}}
	})
}

var from = agentemail.FromRow{Address: "support@acme.example", Name: "Support - Acme"}

func TestSend_SaysWhetherTheServiceMayHaveTheEmail(t *testing.T) {
	for name, tt := range map[string]struct {
		answer  string
		id      string
		unclear bool
		failed  bool
	}{
		"taken":            {answer: "250 Ok 0100-service-id", id: "0100-service-id"},
		"refused":          {answer: "554 no", failed: true},
		"lost after data":  {answer: "", unclear: true, failed: true},
		"not said in SMTP": {answer: "what", unclear: true, failed: true},
	} {
		t.Run(name, func(t *testing.T) {
			s, server := serve(t)
			s.onData = tt.answer
			o, err := smtp.New(smtp.Config{Server: server})
			require.NoError(t, err)
			id, err := o.Send(t.Context(), from, agentemail.Outgoing{ID: uuid.New(), To: []string{"kim@elsewhere.test"}, Text: "t"})
			assert.Equal(t, tt.id, id)
			assert.Equal(t, tt.failed, err != nil, err)
			if tt.unclear {
				assert.ErrorIs(t, err, agentemail.ErrUnclear)
			} else {
				assert.NotErrorIs(t, err, agentemail.ErrUnclear)
			}
			if err != nil {
				assert.NotContains(t, err.Error(), "kim@")
			}
		})
	}
}

func TestSend_WritesTheHeadersOfTheSendAndTheSettings(t *testing.T) {
	s, server := serve(t)
	o, err := smtp.New(smtp.Config{Server: server, Headers: []string{"X-Fixed: yes"},
		TagHeader: "X-Tag: send={}", DivisionHeader: "X-Division: {}"})
	require.NoError(t, err)
	id := uuid.New()
	_, err = o.Send(t.Context(), from, agentemail.Outgoing{ID: id, To: []string{"kim@elsewhere.test"}, Text: "t",
		InReplyTo: "<a@b>", References: []string{"<z@b>", "<a@b>"}, Automatic: true, Division: "org-7"})
	require.NoError(t, err)
	msg, err := mail.ReadMessage(strings.NewReader(s.messages()[0].data))
	require.NoError(t, err)
	for header, want := range map[string]string{
		"Message-Id": "<" + id.String() + "@acme.example>", "In-Reply-To": "<a@b>", "References": "<z@b> <a@b>",
		"Auto-Submitted": "auto-replied", "X-Fixed": "yes", "X-Tag": "send=" + id.String(), "X-Division": "org-7",
	} {
		assert.Equal(t, want, msg.Header.Get(header), header)
	}
}

// Every line of an email stays within what SMTP takes, its subject reads
// as it was written, and an attachment grows by a third.
func TestSend_FoldsTheSubjectAndBoundsWhatAnAttachmentBecomes(t *testing.T) {
	for _, subject := range []string{
		strings.Repeat("견적", 400), strings.Repeat("a", 998), "=?utf-8?q?another?= words", "plain",
	} {
		s, server := serve(t)
		o, err := smtp.New(smtp.Config{Server: server})
		require.NoError(t, err)
		content := make([]byte, 100_000)
		_, err = o.Send(t.Context(), from, agentemail.Outgoing{ID: uuid.New(), To: []string{"kim@elsewhere.test"},
			Subject: subject, Text: "t",
			Attachments: []agentemail.OutFile{{Name: "a.bin", Type: "application/octet-stream", Content: content}}})
		require.NoError(t, err)
		data := s.messages()[0].data
		for _, line := range strings.Split(data, "\r\n") {
			require.LessOrEqual(t, len(line), 78, line)
		}
		assert.Less(t, len(data), len(content)*3/2)
		msg, err := mail.ReadMessage(strings.NewReader(data))
		require.NoError(t, err)
		decoded, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
		require.NoError(t, err)
		assert.Equal(t, subject, decoded)
	}
}

func selfSigned(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	parsed, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(parsed)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

// A setting is the one thing beside the row that writes a header.
func TestSend_RefusesAFinishedEmailFromAnotherThanTheRow(t *testing.T) {
	for _, header := range []string{"From: x@elsewhere.test", "Sender: x@elsewhere.test"} {
		s, server := serve(t)
		o, err := smtp.New(smtp.Config{Server: server, Headers: []string{header}})
		require.NoError(t, err)
		_, err = o.Send(t.Context(), from, agentemail.Outgoing{ID: uuid.New(), To: []string{"kim@elsewhere.test"}, Text: "t"})
		assert.Error(t, err, header)
		assert.Empty(t, s.messages(), header)
	}
}
