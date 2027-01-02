// Package sns receives the mail service's bounce and complaint events
// as Amazon SNS delivers them over HTTPS (ADR-0359), and suppresses
// each address they name. Every message is checked against SNS's own
// signature, on a certificate fetched from SNS alone, and against the
// topics the deployment named; nothing it logs names an address.
package sns

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha1" //nolint:gosec // SNS signature version 1 is SHA1withRSA.
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam/lib/errorx"
)

// Route is where SNS delivers, on the api's listener.
const Route = "POST /mail/sns"

// Config is the topics whose messages are taken and what they change.
type Config struct {
	// Topics are the ARNs of the SNS topics the mail service publishes
	// its events to. A message from any other topic is refused, though
	// SNS signed it: any AWS account's topic is signed by SNS.
	Topics       []string
	Suppressions mail.SuppressionStore
	// EmailTopics are those of the events of bots' email, apart from
	// those above, and EmailEvent takes one of their messages.
	EmailTopics []string
	EmailEvent  func(ctx context.Context, message string) error
	// Client fetches signing certificates and confirms subscriptions;
	// nil is a client with a short timeout.
	Client *http.Client
	// Logger records what was taken and what was refused; nil is the
	// default logger.
	Logger *slog.Logger
}

// Handler answers SNS's deliveries.
type Handler struct {
	cfg Config
	*Verifier
}

// Verifier checks that a message is SNS's and of a topic the deployment
// named, however the message arrived.
type Verifier struct {
	topics []string
	client *http.Client
	mu     sync.Mutex
	certs  map[string]*x509.Certificate
}

// maxRedirects bounds the redirects a fetch from SNS follows.
const maxRedirects = 3

// maxMessage bounds a delivery: SNS's largest message is 256 KiB, and
// its envelope adds little.
const maxMessage = 300 << 10

// New answers a Handler for cfg.
func New(cfg Config) (*Handler, error) {
	if len(cfg.Topics) > 0 && cfg.Suppressions == nil {
		return nil, errorx.New(errorx.KindInvalidArgument, "a suppression store is required")
	}
	if len(cfg.EmailTopics) > 0 && cfg.EmailEvent == nil {
		return nil, errorx.New(errorx.KindInvalidArgument, "the events of bots' email need a taker")
	}
	// One topic's events are read one way.
	for _, topic := range cfg.EmailTopics {
		if slices.Contains(cfg.Topics, topic) {
			return nil, errorx.New(errorx.KindInvalidArgument, "an SNS topic is named for both kinds of mail")
		}
	}
	verifier, err := NewVerifier(slices.Concat(cfg.Topics, cfg.EmailTopics), cfg.Client)
	if err != nil {
		return nil, err
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Handler{cfg: cfg, Verifier: verifier}, nil
}

// NewVerifier answers a Verifier of topics. client fetches signing
// certificates and confirms subscriptions; nil is a client with a short
// timeout.
func NewVerifier(topics []string, client *http.Client) (*Verifier, error) {
	if len(topics) == 0 {
		return nil, errorx.New(errorx.KindInvalidArgument, "at least one SNS topic is required")
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	// A redirect is followed only to another SNS URL: the host rule
	// holds for every hop, not for the first alone. The client is
	// copied so a caller's is left as it was.
	own := *client
	own.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return errorx.New(errorx.KindUnavailable, "sns redirected too often")
		}
		_, err := snsURL(req.URL.String())
		return err
	}
	return &Verifier{topics: topics, client: &own, certs: map[string]*x509.Certificate{}}, nil
}

// Notification answers the message of a notification that SNS signed, of
// one of the topics. An error of KindUnavailable says that the check
// could not be made now; any other that the delivery is not one to take.
func (v *Verifier) Notification(ctx context.Context, raw []byte) (string, error) {
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil || env.Type != "Notification" {
		return "", errorx.New(errorx.KindPermissionDenied, "not an sns notification")
	}
	if !slices.Contains(v.topics, env.TopicArn) {
		return "", errorx.New(errorx.KindPermissionDenied, "sns topic is not configured")
	}
	if err := v.verify(ctx, env); err != nil {
		return "", err
	}
	return env.Message, nil
}

// envelope is an SNS message as delivered over HTTP(S).
type envelope struct {
	Type             string
	MessageID        string `json:"MessageId"`
	Token            string
	TopicArn         string
	Subject          *string
	Message          string
	SubscribeURL     string
	Timestamp        string
	SignatureVersion string
	Signature        string
	SigningCertURL   string
}

// ServeHTTP takes one delivery. A message it cannot verify is answered
// 403 and changes nothing; one it verified and took, 204. An error
// while suppressing is answered 503, so SNS delivers it again.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxMessage+1))
	if err != nil || len(raw) > maxMessage {
		http.Error(w, "unreadable message", http.StatusBadRequest)
		return
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		http.Error(w, "unreadable message", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	if !slices.Contains(h.topics, env.TopicArn) {
		h.cfg.Logger.WarnContext(ctx, "sns message from a topic not configured refused")
		http.Error(w, "unknown topic", http.StatusForbidden)
		return
	}
	if err := h.verify(ctx, env); err != nil {
		h.cfg.Logger.WarnContext(ctx, "sns message refused", slog.String("error", err.Error()))
		http.Error(w, "unverified message", http.StatusForbidden)
		return
	}
	switch env.Type {
	case "SubscriptionConfirmation":
		if err := h.confirm(ctx, env.SubscribeURL); err != nil {
			h.cfg.Logger.WarnContext(ctx, "sns subscription not confirmed", slog.String("error", err.Error()))
			http.Error(w, "not confirmed", http.StatusBadGateway)
			return
		}
		h.cfg.Logger.InfoContext(ctx, "sns subscription confirmed", slog.String("topic", env.TopicArn))
	case "Notification":
		if slices.Contains(h.cfg.EmailTopics, env.TopicArn) {
			if err := h.cfg.EmailEvent(ctx, env.Message); err != nil {
				h.cfg.Logger.ErrorContext(ctx, "email event not taken", slog.String("error", err.Error()))
				http.Error(w, "not taken", http.StatusServiceUnavailable)
				return
			}
			break
		}
		n, err := h.take(ctx, env.Message)
		if err != nil {
			h.cfg.Logger.ErrorContext(ctx, "mail event not taken", slog.String("error", err.Error()))
			http.Error(w, "not taken", http.StatusServiceUnavailable)
			return
		}
		h.cfg.Logger.InfoContext(ctx, "mail event taken", slog.Int("suppressed", n))
	}
	w.WriteHeader(http.StatusNoContent)
}

// event is the part of a mail service event this reads: SES's bounce
// and complaint, whether it came as an identity notification
// (notificationType) or a configuration set's event (eventType).
type event struct {
	NotificationType string
	EventType        string
	Bounce           *struct {
		BounceType        string
		BouncedRecipients []struct{ EmailAddress string }
	}
	Complaint *struct {
		ComplainedRecipients []struct{ EmailAddress string }
	}
}

// take suppresses the addresses one event names and answers how many.
// A transient bounce suppresses nothing: the address may take mail
// later.
func (h *Handler) take(ctx context.Context, message string) (int, error) {
	var e event
	if err := json.Unmarshal([]byte(message), &e); err != nil {
		// Not an event of the shape this reads, such as SES's own test
		// message: nothing to suppress.
		return 0, nil
	}
	kind := e.NotificationType
	if kind == "" {
		kind = e.EventType
	}
	var addresses []string
	var cause mail.Cause
	switch {
	case kind == "Bounce" && e.Bounce != nil && e.Bounce.BounceType == "Permanent":
		cause = mail.CauseBounce
		for _, r := range e.Bounce.BouncedRecipients {
			addresses = append(addresses, r.EmailAddress)
		}
	case kind == "Complaint" && e.Complaint != nil:
		cause = mail.CauseComplaint
		for _, r := range e.Complaint.ComplainedRecipients {
			addresses = append(addresses, r.EmailAddress)
		}
	}
	taken := 0
	for _, sent := range addresses {
		// garam mailed to no address it does not parse, so an event about
		// one names nobody it would mail again.
		a, err := mail.ParseAddress(sent)
		if err != nil {
			continue
		}
		if err := h.cfg.Suppressions.Suppress(ctx, mail.HashOf(a), cause); err != nil {
			return 0, err
		}
		taken++
	}
	return taken, nil
}

// verify checks env's signature against the certificate SNS names,
// which is fetched from an SNS host alone.
func (v *Verifier) verify(ctx context.Context, env envelope) error {
	var hash crypto.Hash
	switch env.SignatureVersion {
	case "1":
		hash = crypto.SHA1
	case "2":
		hash = crypto.SHA256
	default:
		return errorx.New(errorx.KindPermissionDenied, "unknown sns signature version")
	}
	text, err := signedText(env)
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(env.Signature)
	if err != nil {
		return errorx.New(errorx.KindPermissionDenied, "sns signature is not base64")
	}
	cert, err := v.certificate(ctx, env.SigningCertURL)
	if err != nil {
		return err
	}
	key, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok {
		return errorx.New(errorx.KindPermissionDenied, "sns certificate holds no RSA key")
	}
	var digest []byte
	if hash == crypto.SHA1 {
		d := sha1.Sum([]byte(text)) //nolint:gosec // SNS signature version 1.
		digest = d[:]
	} else {
		d := sha256.Sum256([]byte(text))
		digest = d[:]
	}
	if err := rsa.VerifyPKCS1v15(key, hash, digest, sig); err != nil {
		return errorx.New(errorx.KindPermissionDenied, "sns signature does not verify")
	}
	return nil
}

// signedText is the string SNS signs for env's type: each named field
// as its name, a newline, its value and a newline, in this order.
func signedText(env envelope) (string, error) {
	var fields [][2]string
	switch env.Type {
	case "Notification":
		fields = append(fields, [2]string{"Message", env.Message}, [2]string{"MessageId", env.MessageID})
		if env.Subject != nil {
			fields = append(fields, [2]string{"Subject", *env.Subject})
		}
		fields = append(fields, [2]string{"Timestamp", env.Timestamp}, [2]string{"TopicArn", env.TopicArn}, [2]string{"Type", env.Type})
	case "SubscriptionConfirmation", "UnsubscribeConfirmation":
		fields = [][2]string{
			{"Message", env.Message}, {"MessageId", env.MessageID}, {"SubscribeURL", env.SubscribeURL},
			{"Timestamp", env.Timestamp}, {"Token", env.Token}, {"TopicArn", env.TopicArn}, {"Type", env.Type},
		}
	default:
		return "", errorx.New(errorx.KindPermissionDenied, "unknown sns message type")
	}
	var b strings.Builder
	for _, f := range fields {
		b.WriteString(f[0] + "\n" + f[1] + "\n")
	}
	return b.String(), nil
}

// snsHost is a host SNS serves from: its certificates and its
// subscription confirmations are fetched from nothing else.
var snsHost = regexp.MustCompile(`^sns\.[a-z0-9-]+\.amazonaws\.com(\.cn)?$`)

// snsURL refuses a URL that is not https on an SNS host.
func snsURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !snsHost.MatchString(u.Hostname()) {
		return nil, errorx.New(errorx.KindPermissionDenied, "url is not on an SNS host")
	}
	return u, nil
}

// certificate answers the certificate at raw, fetched once.
func (v *Verifier) certificate(ctx context.Context, raw string) (*x509.Certificate, error) {
	u, err := snsURL(raw)
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(u.Path, ".pem") {
		return nil, errorx.New(errorx.KindPermissionDenied, "sns certificate url names no pem")
	}
	v.mu.Lock()
	cert, ok := v.certs[u.String()]
	v.mu.Unlock()
	if ok {
		return cert, nil
	}
	body, err := v.get(ctx, u)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(body)
	if block == nil {
		return nil, errorx.New(errorx.KindUnavailable, "sns certificate is not pem")
	}
	cert, err = x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, errorx.Wrap(err, "sns certificate", errorx.KindUnavailable)
	}
	v.mu.Lock()
	v.certs[u.String()] = cert
	v.mu.Unlock()
	return cert, nil
}

// confirm follows a verified subscription's SubscribeURL, which is
// how SNS starts delivering a topic here.
func (v *Verifier) confirm(ctx context.Context, raw string) error {
	u, err := snsURL(raw)
	if err != nil {
		return err
	}
	_, err = v.get(ctx, u)
	return err
}

func (v *Verifier) get(ctx context.Context, u *url.URL) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errorx.Wrap(err, "sns request", errorx.KindInternal)
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return nil, errorx.Wrap(err, "sns fetch", errorx.KindUnavailable)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, errorx.New(errorx.KindUnavailable, "sns answered "+resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, errorx.Wrap(err, "sns fetch", errorx.KindUnavailable)
	}
	return body, nil
}
