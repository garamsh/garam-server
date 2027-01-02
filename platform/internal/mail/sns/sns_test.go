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
	"errors"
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

func (s *suppressions) Allow(context.Context, mail.Hash) (bool, error) {
	return false, errors.New("an event lifts nothing")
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
	// redirect answers a URL in it 302 to the URL it names.
	redirect map[string]string
}

func (h *snsHost) RoundTrip(r *http.Request) (*http.Response, error) {
	h.mu.Lock()
	h.requested = append(h.requested, r.URL.String())
	to, moved := h.redirect[r.URL.String()]
	h.mu.Unlock()
	if moved {
		header := http.Header{"Location": []string{to}}
		return &http.Response{StatusCode: http.StatusFound, Status: "302 Found", Header: header, Body: io.NopCloser(bytes.NewReader(nil)), Request: r}, nil
	}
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
	assert.Equal(t, map[mail.Hash]mail.Cause{addressHash(t, "ada@example.com"): mail.CauseBounce}, store.kept)
}

// TestServeHTTP_SuppressesAComplaint: a configuration set's complaint
// event, signed in version 2.
func TestServeHTTP_SuppressesAComplaint(t *testing.T) {
	h, sg, store, _ := setup(t)
	msg := `{"eventType":"Complaint","complaint":{"complainedRecipients":[{"emailAddress":"eve@example.com"}]}}`
	env := notification(msg)
	env["Subject"] = "Amazon SES Email Event Notification"
	require.Equal(t, http.StatusNoContent, deliver(t, h, sg.sign(t, env, "2")))
	assert.Equal(t, map[mail.Hash]mail.Cause{addressHash(t, "eve@example.com"): mail.CauseComplaint}, store.kept)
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

// TestServeHTTP_ConfirmsNoSubscriptionOffSNS: a confirmation SNS signed
// whose SubscribeURL is on another host is not followed; the same
// confirmation on SNS's host is the control.
func TestServeHTTP_ConfirmsNoSubscriptionOffSNS(t *testing.T) {
	h, sg, _, host := setup(t)
	confirmation := func(subscribe string) map[string]string {
		return sg.sign(t, map[string]string{
			"Type":         "SubscriptionConfirmation",
			"MessageId":    "m-3",
			"Token":        "t",
			"TopicArn":     topic,
			"Message":      "You have chosen to subscribe.",
			"SubscribeURL": subscribe,
			"Timestamp":    "2026-12-21T00:00:00.000Z",
		}, "2")
	}
	off := "https://attacker.example/?Action=ConfirmSubscription"
	assert.Equal(t, http.StatusBadGateway, deliver(t, h, confirmation(off)))
	assert.NotContains(t, host.requested, off)

	on := "https://sns.ap-northeast-2.amazonaws.com/?Action=ConfirmSubscription&Token=t"
	assert.Equal(t, http.StatusNoContent, deliver(t, h, confirmation(on)))
	assert.Contains(t, host.requested, on)
}

// TestServeHTTP_RefusesASignatureVersionItDoesNotKnow: a version other
// than 1 and 2 is refused, though the signature is good for version 2;
// the same message as version 2 is the control.
func TestServeHTTP_RefusesASignatureVersionItDoesNotKnow(t *testing.T) {
	h, sg, store, _ := setup(t)
	env := sg.sign(t, notification(permanentBounce), "2")
	env["SignatureVersion"] = "3"
	assert.Equal(t, http.StatusForbidden, deliver(t, h, env))
	assert.Empty(t, store.kept)

	env["SignatureVersion"] = "2"
	assert.Equal(t, http.StatusNoContent, deliver(t, h, env))
	assert.Len(t, store.kept, 1)
}

// TestServeHTTP_RefusesASignatureThatIsNotBase64: the signature's
// encoding broken is refused; the signature as SNS encoded it is the
// control.
func TestServeHTTP_RefusesASignatureThatIsNotBase64(t *testing.T) {
	h, sg, store, _ := setup(t)
	env := sg.sign(t, notification(permanentBounce), "1")
	good := env["Signature"]
	env["Signature"] = "%%" + good[2:]
	assert.Equal(t, http.StatusForbidden, deliver(t, h, env))
	assert.Empty(t, store.kept)

	env["Signature"] = good
	assert.Equal(t, http.StatusNoContent, deliver(t, h, env))
	assert.Len(t, store.kept, 1)
}

// TestServeHTTP_VerifiesANotificationsSubject: a notification with a
// Subject is signed over it, so the Subject changed is refused and the
// Subject as signed is taken.
func TestServeHTTP_VerifiesANotificationsSubject(t *testing.T) {
	h, sg, store, _ := setup(t)
	env := notification(permanentBounce)
	env["Subject"] = "Amazon SES Email Event Notification"
	env = sg.sign(t, env, "1")
	env["Subject"] = "Something else"
	assert.Equal(t, http.StatusForbidden, deliver(t, h, env))
	assert.Empty(t, store.kept)

	env["Subject"] = "Amazon SES Email Event Notification"
	assert.Equal(t, http.StatusNoContent, deliver(t, h, env))
	assert.Len(t, store.kept, 1)
}

// TestServeHTTP_FollowsNoRedirectOffSNS: a certificate URL on SNS's
// host that redirects elsewhere is not followed there, so nothing is
// verified against what another host serves; a redirect to another
// SNS URL is the control.
func TestServeHTTP_FollowsNoRedirectOffSNS(t *testing.T) {
	h, sg, store, host := setup(t)
	elsewhere := "https://attacker.example/cert.pem"
	host.redirect = map[string]string{certURL: elsewhere}
	assert.Equal(t, http.StatusForbidden, deliver(t, h, sg.sign(t, notification(permanentBounce), "1")))
	assert.Empty(t, store.kept)
	assert.NotContains(t, host.requested, elsewhere)

	moved := "https://sns.ap-northeast-2.amazonaws.com/moved/cert.pem"
	host.redirect = map[string]string{certURL: moved}
	assert.Equal(t, http.StatusNoContent, deliver(t, h, sg.sign(t, notification(permanentBounce), "1")))
	assert.Contains(t, host.requested, moved)
}

func addressHash(t *testing.T, s string) mail.Hash {
	t.Helper()
	a, err := mail.ParseAddress(s)
	require.NoError(t, err)
	return mail.HashOf(a)
}

func TestVerifier_AnswersTheMessageOfASignedNotificationOfItsTopicAlone(t *testing.T) {
	s := newSigner(t)
	v, err := sns.NewVerifier([]string{topic}, &http.Client{Transport: &snsHost{cert: s.certPEM}})
	require.NoError(t, err)
	envelope := func(kind, of, message string) []byte {
		raw, err := json.Marshal(s.sign(t, map[string]string{
			"Type": kind, "MessageId": "m", "TopicArn": of, "Message": message,
			"Timestamp": "2027-01-01T00:00:00Z", "Token": "t", "SubscribeURL": certURL,
		}, "2"))
		require.NoError(t, err)
		return raw
	}

	got, err := v.Notification(context.Background(), envelope("Notification", topic, "hello"))
	require.NoError(t, err)
	assert.Equal(t, "hello", got)

	for name, raw := range map[string][]byte{
		"of another topic":   envelope("Notification", topic+"-other", "hello"),
		"no notification":    envelope("SubscriptionConfirmation", topic, "hello"),
		"changed on the way": bytes.Replace(envelope("Notification", topic, "hello"), []byte("hello"), []byte("other"), 1),
		"not an envelope":    []byte("{"),
	} {
		got, err := v.Notification(context.Background(), raw)

		assert.Error(t, err, name)
		assert.Empty(t, got, name)
	}
}

// TestServeHTTP_HandsTheEventsOfBotsEmailToTheirTaker: a message of an
// email topic suppresses nothing, and one not taken is answered so that
// SNS delivers it again.
func TestServeHTTP_HandsTheEventsOfBotsEmailToTheirTaker(t *testing.T) {
	sg := newSigner(t)
	store := &suppressions{kept: map[mail.Hash]mail.Cause{}}
	var taken []string
	var fail error
	h, err := sns.New(sns.Config{
		EmailTopics: []string{topic},
		EmailEvent: func(_ context.Context, message string) error {
			taken = append(taken, message)
			return fail
		},
		Client: &http.Client{Transport: &snsHost{cert: sg.certPEM}},
	})
	require.NoError(t, err)

	require.Equal(t, http.StatusNoContent, deliver(t, h, sg.sign(t, notification(permanentBounce), "2")))
	assert.Equal(t, []string{permanentBounce}, taken)
	assert.Empty(t, store.kept)

	fail = errors.New("still going")
	assert.Equal(t, http.StatusServiceUnavailable, deliver(t, h, sg.sign(t, notification(permanentBounce), "2")))
}

func TestNew_RefusesOneTopicForBothKindsOfMail(t *testing.T) {
	take := func(context.Context, string) error { return nil }
	_, err := sns.New(sns.Config{
		Topics: []string{topic}, Suppressions: &suppressions{}, EmailTopics: []string{topic}, EmailEvent: take,
	})
	require.Error(t, err)
	_, err = sns.New(sns.Config{EmailTopics: []string{topic}})
	require.Error(t, err)
}
