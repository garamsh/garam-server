package smtp_test

import (
	"bufio"
	"context"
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
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	garammail "github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam-server/platform/internal/mail/smtp"
)

// received is what the test's SMTP server was told on one connection.
type received struct {
	tls      bool
	auth     string
	from, to string
	data     string
}

// serveSMTP answers one connection as a submission server would,
// offering STARTTLS where offerTLS, and reports what it was told.
func serveSMTP(t *testing.T, offerTLS bool) (port int, roots *x509.CertPool, got <-chan received) {
	t.Helper()
	cert, roots := selfSigned(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	out := make(chan received, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		var r received
		defer func() { out <- r }()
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
				switch {
				case r.tls:
					say("250-test")
					say("250 AUTH PLAIN")
				case offerTLS:
					say("250-test")
					say("250 STARTTLS")
				default:
					say("250 test")
				}
			case "STARTTLS":
				say("220 go ahead")
				tc := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{cert}})
				if err := tc.Handshake(); err != nil {
					return
				}
				conn = tc
				rw = bufio.NewReadWriter(bufio.NewReader(tc), bufio.NewWriter(tc))
				r.tls = true
			case "AUTH":
				fields := strings.Fields(line)
				raw, _ := base64.StdEncoding.DecodeString(fields[len(fields)-1])
				r.auth = string(raw)
				say("235 ok")
			case "MAIL":
				r.from = line
				say("250 ok")
			case "RCPT":
				r.to = line
				say("250 ok")
			case "DATA":
				say("354 go")
				var b strings.Builder
				for {
					l, err := rw.ReadString('\n')
					if err != nil {
						return
					}
					if l == ".\r\n" {
						break
					}
					b.WriteString(l)
				}
				r.data = b.String()
				say("250 queued")
			case "QUIT":
				say("221 bye")
				return
			default:
				say("502 no")
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, roots, out
}

// selfSigned makes a certificate for 127.0.0.1 and the pool that
// trusts it.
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

func sender(t *testing.T, port int, roots *x509.CertPool) *smtp.Sender {
	t.Helper()
	s, err := smtp.New(smtp.Config{
		Host:     "127.0.0.1",
		Port:     port,
		Username: "user",
		Password: "pass",
		From:     "garam <noreply@garam.sh>",
		ReplyTo:  "support@garam.sh",
		TLS:      &tls.Config{RootCAs: roots, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12},
	})
	require.NoError(t, err)
	return s
}

// TestSend_SubmitsOverSTARTTLSWithBothParts sends one message and
// reads back, from what the server was told, that the connection was
// upgraded before authenticating and that the mail carries its
// headers, its text and its HTML.
func TestSend_SubmitsOverSTARTTLSWithBothParts(t *testing.T) {
	port, roots, got := serveSMTP(t, true)
	err := sender(t, port, roots).Send(context.Background(), garammail.Message{
		To:      "ada@example.com",
		Subject: "초대 · Invitation",
		Text:    "안녕하세요 hello",
		HTML:    "<p>안녕하세요 hello</p>",
	})
	require.NoError(t, err)
	r := <-got

	assert.True(t, r.tls)
	assert.Equal(t, "\x00user\x00pass", r.auth)
	assert.Equal(t, "MAIL FROM:<noreply@garam.sh>", strings.SplitN(r.from, " BODY", 2)[0])
	assert.Equal(t, "RCPT TO:<ada@example.com>", r.to)

	msg, err := mail.ReadMessage(strings.NewReader(r.data))
	require.NoError(t, err)
	assert.Equal(t, "ada@example.com", msg.Header.Get("To"))
	assert.Equal(t, "support@garam.sh", msg.Header.Get("Reply-To"))
	from, err := msg.Header.AddressList("From")
	require.NoError(t, err)
	assert.Equal(t, []*mail.Address{{Name: "garam", Address: "noreply@garam.sh"}}, from)
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	require.NoError(t, err)
	assert.Equal(t, "초대 · Invitation", subject)

	_, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	require.NoError(t, err)
	parts := map[string]string{}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	for {
		p, err := mr.NextRawPart()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		body, err := io.ReadAll(quotedprintable.NewReader(p))
		require.NoError(t, err)
		parts[strings.SplitN(p.Header.Get("Content-Type"), ";", 2)[0]] = string(body)
	}
	assert.Equal(t, map[string]string{
		"text/plain": "안녕하세요 hello",
		"text/html":  "<p>안녕하세요 hello</p>",
	}, parts)
}

// TestSend_RefusesAServerWithoutSTARTTLS: a server that offers no
// upgrade is told nothing, neither the password nor the mail. The
// control is the same sender against a server that offers one.
func TestSend_RefusesAServerWithoutSTARTTLS(t *testing.T) {
	m := garammail.Message{To: "ada@example.com", Subject: "s", Text: "t", HTML: "h"}

	port, roots, got := serveSMTP(t, true)
	require.NoError(t, sender(t, port, roots).Send(context.Background(), m))
	assert.NotEmpty(t, (<-got).data)

	port, roots, got = serveSMTP(t, false)
	err := sender(t, port, roots).Send(context.Background(), m)
	require.Error(t, err)
	r := <-got
	assert.Empty(t, r.auth)
	assert.Empty(t, r.from)
	assert.Empty(t, r.data)
}

// TestSend_RefusesAnAddressThatIsNotOne: a line break or a second
// address in To is refused before anything is dialled. The control is
// one bare address, sent through the same server.
func TestSend_RefusesAnAddressThatIsNotOne(t *testing.T) {
	port, roots, got := serveSMTP(t, true)
	s := sender(t, port, roots)
	for _, to := range []string{"ada@example.com\r\nBcc: eve@example.com", "ada@example.com, eve@example.com", "Ada <ada@example.com>"} {
		err := s.Send(context.Background(), garammail.Message{To: to})
		assert.ErrorIs(t, err, garammail.ErrAddressInvalid, to)
	}

	require.NoError(t, s.Send(context.Background(), garammail.Message{To: "ada@example.com", Subject: "s", Text: "t", HTML: "h"}))
	assert.NotEmpty(t, (<-got).data)
}

func TestNew_RefusesHalfACredential(t *testing.T) {
	_, err := smtp.New(smtp.Config{Host: "h", Port: 587, Username: "u", From: "a@b.c"})
	require.Error(t, err)
	_, err = smtp.New(smtp.Config{Host: "h", Port: 587, Username: "u", Password: "p", From: "a@b.c"})
	require.NoError(t, err)
	_, err = smtp.New(smtp.Config{Host: "h", Port: 0, From: "a@b.c"})
	require.Error(t, err)
}

// TestSend_KeepsALineBreakInTheSubjectInsideIt: a subject carrying an
// organization's name with CR LF and a header after it stays one
// encoded Subject, and the header it smuggles is never one; a subject
// without the break is the control that the same name reads back.
func TestSend_KeepsALineBreakInTheSubjectInsideIt(t *testing.T) {
	for _, name := range []string{"acme\r\nBcc: eve@example.com", "acme Bcc: eve@example.com"} {
		port, roots, got := serveSMTP(t, true)
		subject := "[garam] " + name + " 초대 · Invitation to " + name
		require.NoError(t, sender(t, port, roots).Send(context.Background(), garammail.Message{
			To: "ada@example.com", Subject: subject, Text: "t", HTML: "h",
		}))
		r := <-got

		assert.Equal(t, "RCPT TO:<ada@example.com>", r.to, "one recipient")
		msg, err := mail.ReadMessage(strings.NewReader(r.data))
		require.NoError(t, err)
		assert.Empty(t, msg.Header.Get("Bcc"), name)
		assert.Len(t, msg.Header["Subject"], 1)
		decoded, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
		require.NoError(t, err)
		assert.Equal(t, subject, decoded)
	}
}
