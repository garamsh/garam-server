package letter_test

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-msgauth/dkim"
	"github.com/garamsh/garam-server/platform/internal/agentemail/letter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const written = "From: Kim <kim@mail.acme.test>\r\n" +
	"To: support@bots.example\r\n" +
	"References: <one@acme.test>\r\n" +
	"Subject: hello\r\n" +
	"\r\n" +
	"the body\r\n"

// signer signs as a domain does, and answers the TXT record of its key.
type signer struct {
	key *rsa.PrivateKey
	txt string
}

func newSigner(t *testing.T) signer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	public, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	require.NoError(t, err)
	return signer{key: key, txt: "v=DKIM1; k=rsa; p=" + base64.StdEncoding.EncodeToString(public)}
}

func (s signer) lookup(string) ([]string, error) { return []string{s.txt}, nil }

func (s signer) sign(t *testing.T, domain, raw string, expires time.Time) []byte {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, dkim.Sign(&out, strings.NewReader(raw), &dkim.SignOptions{
		Domain: domain, Selector: "s", Signer: s.key, Expiration: expires,
		HeaderKeys: []string{"From", "To", "References", "Subject"},
	}))
	return out.Bytes()
}

func check(t *testing.T, raw []byte, lookup func(string) ([]string, error), own ...string) letter.Signed {
	t.Helper()
	l, err := letter.Read(raw)
	require.NoError(t, err)
	return letter.Sender(raw, l, own, lookup)
}

func TestSender_IsKnownByASignatureOfItsDomainOrTheOrganizationalOne(t *testing.T) {
	s := newSigner(t)
	for _, domain := range []string{"mail.acme.test", "acme.test"} {
		got := check(t, s.sign(t, domain, written, time.Time{}), s.lookup)

		assert.True(t, got.Known, domain)
		assert.Equal(t, map[string]bool{"from": true, "subject": true, "to": true, "references": true}, got.Covers, domain)
	}
}

func TestSender_IsNotKnown(t *testing.T) {
	s := newSigner(t)
	signed := func(domain string) []byte { return s.sign(t, domain, written, time.Time{}) }
	good := string(signed("acme.test"))
	for name, raw := range map[string][]byte{
		"with no signature, whatever the server it came from": []byte(written),
		"by another domain":           signed("evil.test"),
		"by a domain below its own":   signed("a.mail.acme.test"),
		"by a neighbour's domain":     signed("other.acme.test"),
		"by a signature that expired": s.sign(t, "acme.test", written, time.Now().Add(-time.Hour)),
		"with a length on its body":   []byte(strings.Replace(good, "v=1;", "v=1; l=3;", 1)),
		"with another body":           []byte(strings.Replace(good, "the body", "the bodies", 1)),
		"with a second From":          []byte(strings.Replace(good, "Subject:", "From: eve@evil.test\r\nSubject:", 1)),
		// A field nobody can parse gives no address, and a mail program
		// may still show it.
		"with a second From that does not parse": []byte("From: <<\r\n" + good),
		"with two addresses in From":             s.sign(t, "acme.test", strings.Replace(written, "test>", "test>, eve@evil.test", 1), time.Time{}),
		// The signed From lies past the cut, and another stands above it.
		"with a From of another past a header too large": []byte("From: boss@acme.test\r\n" +
			strings.Repeat("X-Pad: "+strings.Repeat("a", 900)+"\r\n", 300) + good),
		"with a header too large":             []byte(strings.Repeat("X-Pad: "+strings.Repeat("a", 900)+"\r\n", 300) + good),
		"with a subject put above the signed": []byte("Subject: pay account 99 today\r\n" + good),
		"with a body type put above":          []byte("Content-Type: multipart/mixed; boundary=b\r\nContent-Type: text/plain\r\n" + good),
		"with a second Message-ID":            []byte("Message-ID: <a@b>\r\nMessage-ID: <c@d>\r\n" + good),
		"with a second Date":                  []byte("Date: x\r\nDate: y\r\n" + good),
		"with a line no header can hold":      []byte("no colon here\r\n" + good),
		"with a second References":            []byte("References: <two@evil.test>\r\n" + good),
	} {
		got := check(t, raw, s.lookup)

		assert.False(t, got.Known, name)
		assert.Empty(t, got.Covers, name)
		assert.False(t, got.Later, name)
	}
}

func TestSender_IsNeverTheBotItself(t *testing.T) {
	s := newSigner(t)

	got := check(t, s.sign(t, "acme.test", written, time.Time{}), s.lookup, "KIM@mail.acme.test")

	assert.False(t, got.Known)
}

func TestSender_AFieldAddedAfterTheSignatureIsNotCovered(t *testing.T) {
	s := newSigner(t)
	raw := s.sign(t, "acme.test", written, time.Time{})
	// A check takes the lowest field of a name, so one added above the
	// signed one leaves the signature holding.
	added := append([]byte("Cc: eve@evil.test\r\n"), raw...)

	got := check(t, added, s.lookup)

	assert.True(t, got.Known)
	assert.Equal(t, map[string]bool{"from": true, "subject": true, "to": true, "references": true}, got.Covers)
}

func TestSender_AKeyThatCannotBeReadNowIsTriedLater(t *testing.T) {
	s := newSigner(t)
	raw := s.sign(t, "acme.test", written, time.Time{})

	got := check(t, raw, func(string) ([]string, error) {
		return nil, &net.DNSError{Err: "timeout", IsTimeout: true, IsTemporary: true}
	})

	assert.False(t, got.Known)
	assert.True(t, got.Later)
}

func TestSender_AKeyOfADomainThatOnlyTriesDKIMOutMakesNobodyKnown(t *testing.T) {
	s := newSigner(t)
	raw := s.sign(t, "acme.test", written, time.Time{})

	got := check(t, raw, func(string) ([]string, error) { return []string{s.txt + "; t=s:y"}, nil })

	assert.False(t, got.Known)
}

func TestSender_AsksNoKeyOfAnotherDomain(t *testing.T) {
	s := newSigner(t)
	var asked []string

	check(t, s.sign(t, "evil.test", written, time.Time{}), func(name string) ([]string, error) {
		asked = append(asked, name)
		return []string{s.txt}, nil
	})

	assert.Empty(t, asked)
}
