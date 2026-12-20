package sns_test

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1" //nolint:gosec // SNS signature version 1 is SHA1withRSA.
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam-server/platform/internal/mail/sns"
)

const (
	topic   = "arn:aws:sns:ap-northeast-2:123456789012:garam-mail"
	certURL = "https://sns.ap-northeast-2.amazonaws.com/SimpleNotificationService-test.pem"
)

// suppressions is the suppression store a test reads back.
type suppressions struct {
	mu   sync.Mutex
	kept map[mail.Hash]mail.Cause
}

func (s *suppressions) Suppress(_ context.Context, h mail.Hash, r mail.Cause) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.kept[h]; !ok {
		s.kept[h] = r
	}
	return nil
}

func (s *suppressions) Suppressed(_ context.Context, h mail.Hash) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.kept[h]
	return ok, nil
}

// signer signs envelopes as SNS would, with a certificate the stubbed
// SNS host serves.
type signer struct {
	key     *rsa.PrivateKey
	certPEM []byte
}

func newSigner(t *testing.T) *signer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "sns.amazonaws.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	return &signer{key: key, certPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}
}

// sign fills env's signature over its fields, in version.
func (s *signer) sign(t *testing.T, env map[string]string, version string) map[string]string {
	t.Helper()
	env["SignatureVersion"] = version
	env["SigningCertURL"] = certURL
	var names []string
	if env["Type"] == "Notification" {
		names = []string{"Message", "MessageId"}
		if _, ok := env["Subject"]; ok {
			names = append(names, "Subject")
		}
		names = append(names, "Timestamp", "TopicArn", "Type")
	} else {
		names = []string{"Message", "MessageId", "SubscribeURL", "Timestamp", "Token", "TopicArn", "Type"}
	}
	var b strings.Builder
	for _, n := range names {
		b.WriteString(n + "\n" + env[n] + "\n")
	}
	var sig []byte
	var err error
	if version == "1" {
		d := sha1.Sum([]byte(b.String())) //nolint:gosec // SNS signature version 1.
		sig, err = rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA1, d[:])
	} else {
		d := sha256.Sum256([]byte(b.String()))
		sig, err = rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, d[:])
	}
	require.NoError(t, err)
	env["Signature"] = base64.StdEncoding.EncodeToString(sig)
	return env
}

// snsHost answers as SNS: the certificate, and a confirmation's GET,
// which it records.
type snsHost struct {
	cert      []byte
	mu        sync.Mutex
	requested []string
}

func (h *snsHost) RoundTrip(r *http.Request) (*http.Response, error) {
	h.mu.Lock()
	h.requested = append(h.requested, r.URL.String())
	h.mu.Unlock()
	body := []byte("<ConfirmSubscriptionResponse/>")
	if strings.HasSuffix(r.URL.Path, ".pem") {
		body = h.cert
	}
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
}

func setup(t *testing.T) (*sns.Handler, *signer, *suppressions, *snsHost) {
	t.Helper()
	sg := newSigner(t)
	store := &suppressions{kept: map[mail.Hash]mail.Cause{}}
	host := &snsHost{cert: sg.certPEM}
	h, err := sns.New(sns.Config{Topics: []string{topic}, Suppressions: store, Client: &http.Client{Transport: host}})
	require.NoError(t, err)
	return h, sg, store, host
}

func deliver(t *testing.T, h http.Handler, env map[string]string) int {
	t.Helper()
	raw, err := json.Marshal(env)
	require.NoError(t, err)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mail/sns", bytes.NewReader(raw)))
	return rec.Code
}

func notification(message string) map[string]string {
	return map[string]string{
		"Type":      "Notification",
		"MessageId": "m-1",
		"TopicArn":  topic,
		"Message":   message,
		"Timestamp": "2026-12-21T00:00:00.000Z",
	}
}

const permanentBounce = `{"notificationType":"Bounce","bounce":{"bounceType":"Permanent","bouncedRecipients":[{"emailAddress":"Ada@Example.com"}]}}`

// TestServeHTTP_SuppressesABouncedAddress: a permanent bounce, signed
// in version 1, suppresses the address it names, by its Hash.
func TestServeHTTP_SuppressesABouncedAddress(t *testing.T) {
	h, sg, store, _ := setup(t)
	code := deliver(t, h, sg.sign(t, notification(permanentBounce), "1"))
	require.Equal(t, http.StatusNoContent, code)
	assert.Equal(t, map[mail.Hash]mail.Cause{mail.HashOf("ada@example.com"): mail.CauseBounce}, store.kept)
}

// TestServeHTTP_SuppressesAComplaint: a configuration set's complaint
// event, signed in version 2.
func TestServeHTTP_SuppressesAComplaint(t *testing.T) {
	h, sg, store, _ := setup(t)
	msg := `{"eventType":"Complaint","complaint":{"complainedRecipients":[{"emailAddress":"eve@example.com"}]}}`
	env := notification(msg)
	env["Subject"] = "Amazon SES Email Event Notification"
	require.Equal(t, http.StatusNoContent, deliver(t, h, sg.sign(t, env, "2")))
	assert.Equal(t, map[mail.Hash]mail.Cause{mail.HashOf("eve@example.com"): mail.CauseComplaint}, store.kept)
}

// TestServeHTTP_LeavesATransientBounce: an address that bounced for
// now may take mail later.
func TestServeHTTP_LeavesATransientBounce(t *testing.T) {
	h, sg, store, _ := setup(t)
	msg := strings.Replace(permanentBounce, "Permanent", "Transient", 1)
	require.Equal(t, http.StatusNoContent, deliver(t, h, sg.sign(t, notification(msg), "1")))
	assert.Empty(t, store.kept)
}

// TestServeHTTP_RefusesAMessageItsSignatureDoesNotCover: the message
// changed after signing is refused and suppresses nothing; the same
// message as signed is the control.
func TestServeHTTP_RefusesAMessageItsSignatureDoesNotCover(t *testing.T) {
	h, sg, store, _ := setup(t)
	env := sg.sign(t, notification(permanentBounce), "1")
	env["Message"] = strings.Replace(permanentBounce, "Ada@Example.com", "victim@example.com", 1)
	assert.Equal(t, http.StatusForbidden, deliver(t, h, env))
	assert.Empty(t, store.kept)

	assert.Equal(t, http.StatusNoContent, deliver(t, h, sg.sign(t, notification(permanentBounce), "1")))
	assert.Len(t, store.kept, 1)
}

// TestServeHTTP_RefusesATopicNotConfigured: SNS signs every account's
// topic, so a signature alone admits nothing; the configured topic is
// the control.
func TestServeHTTP_RefusesATopicNotConfigured(t *testing.T) {
	h, sg, store, _ := setup(t)
	env := notification(permanentBounce)
	env["TopicArn"] = "arn:aws:sns:ap-northeast-2:999999999999:other"
	assert.Equal(t, http.StatusForbidden, deliver(t, h, sg.sign(t, env, "1")))
	assert.Empty(t, store.kept)

	assert.Equal(t, http.StatusNoContent, deliver(t, h, sg.sign(t, notification(permanentBounce), "1")),
		"the same message on the configured topic is taken")
	assert.Len(t, store.kept, 1)
}

// TestServeHTTP_RefusesACertificateOffSNS: a certificate URL on any
// host but SNS's is never fetched; the same message naming SNS's is
// the control.
func TestServeHTTP_RefusesACertificateOffSNS(t *testing.T) {
	h, sg, store, host := setup(t)
	env := sg.sign(t, notification(permanentBounce), "1")
	env["SigningCertURL"] = "https://sns.ap-northeast-2.amazonaws.com.evil.example/cert.pem"
	assert.Equal(t, http.StatusForbidden, deliver(t, h, env))
	assert.Empty(t, store.kept)
	assert.Empty(t, host.requested)

	env["SigningCertURL"] = certURL
	assert.Equal(t, http.StatusNoContent, deliver(t, h, env), "the same message with SNS's certificate is taken")
	assert.Equal(t, []string{certURL}, host.requested)
}

// TestServeHTTP_ConfirmsASubscription: a verified confirmation is
// followed to its SubscribeURL on SNS.
func TestServeHTTP_ConfirmsASubscription(t *testing.T) {
	h, sg, _, host := setup(t)
	subscribe := "https://sns.ap-northeast-2.amazonaws.com/?Action=ConfirmSubscription&TopicArn=x&Token=t"
	env := sg.sign(t, map[string]string{
		"Type":         "SubscriptionConfirmation",
		"MessageId":    "m-2",
		"Token":        "t",
		"TopicArn":     topic,
		"Message":      "You have chosen to subscribe.",
		"SubscribeURL": subscribe,
		"Timestamp":    "2026-12-21T00:00:00.000Z",
	}, "1")
	require.Equal(t, http.StatusNoContent, deliver(t, h, env))
	assert.Equal(t, []string{certURL, subscribe}, host.requested)
}
