// Package apns asks Apple's push service to show an iPhone the one
// sentence a push says.
package apns

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/garamsh/garam-server/platform/internal/device"
)

// Apple's two addresses. No other is sent to.
const (
	production  = "https://api.push.apple.com"
	development = "https://api.sandbox.push.apple.com"
)

// Apple refuses a token signed longer than an hour ago, and one signed
// anew more often than every twenty minutes.
const signedFor = 45 * time.Minute

// How long Apple keeps a push for a phone that is away.
const keptFor = 24 * time.Hour

// Config is what a team's push key is used with. Environment is
// "production" or "development".
type Config struct {
	// Key is the .p8 file's content.
	Key                               []byte
	KeyID, TeamID, Topic, Environment string
}

// Pusher is the device.Pusher of iOS.
type Pusher struct {
	client *http.Client
	signer jose.Signer
	team   string
	topic  string
	base   string
	now    func() time.Time

	mu     sync.Mutex
	token  string
	signed time.Time
}

var _ device.Pusher = (*Pusher)(nil)

// reasonName is Apple's reason where it is a name as Apple's are, so that
// an answer puts nothing else into an error.
func reasonName(reason string) string {
	if len(reason) > 64 || strings.Trim(reason, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
		return ""
	}
	return reason
}

// New reads config. transport is nil for the process's own.
func New(config Config, transport http.RoundTripper, now func() time.Time) (*Pusher, error) {
	bases := map[string]string{"production": production, "development": development}
	base, ok := bases[config.Environment]
	if !ok {
		return nil, errors.New(`apns: the environment is "production" or "development"`)
	}
	if config.KeyID == "" || config.TeamID == "" || config.Topic == "" {
		return nil, errors.New("apns: the key's ID, the team's ID and the topic are all needed")
	}
	block, _ := pem.Decode(config.Key)
	if block == nil {
		return nil, errors.New("apns: the key is not a PEM file")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ec := parsed.(*ecdsa.PrivateKey)
	if err != nil || !ec {
		return nil, errors.New("apns: the key is not an ECDSA private key")
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key},
		(&jose.SignerOptions{}).WithHeader("kid", config.KeyID))
	if err != nil {
		return nil, fmt.Errorf("apns: %w", err)
	}
	return &Pusher{client: &http.Client{Transport: transport, CheckRedirect: stay},
		signer: signer, team: config.TeamID, topic: config.Topic, base: base, now: now}, nil
}

func stay(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func (p *Pusher) authorization() (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	if p.token != "" && now.Sub(p.signed) < signedFor {
		return p.token, nil
	}
	claims, err := json.Marshal(map[string]any{"iss": p.team, "iat": now.Unix()})
	if err != nil {
		return "", err
	}
	signed, err := p.signer.Sign(claims)
	if err != nil {
		return "", err
	}
	token, err := signed.CompactSerialize()
	if err != nil {
		return "", err
	}
	p.token, p.signed = token, now
	return token, nil
}

// Push implements device.Pusher. The request's address holds the token,
// so no error of the request is passed on.
func (p *Pusher) Push(ctx context.Context, to device.PushToken) error {
	// Apple's token is bytes written in hexadecimal and part of the path.
	if _, err := hex.DecodeString(to.Token); err != nil {
		return fmt.Errorf("apns: the token is not hexadecimal: %w", device.ErrPushDeclined)
	}
	body, err := json.Marshal(map[string]any{"aps": map[string]any{
		"alert": map[string]string{"body": to.Sentence()}, "mutable-content": 1}})
	if err != nil {
		return err
	}
	authorization, err := p.authorization()
	if err != nil {
		return errors.New("apns: the provider token was not signed")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"/3/device/"+to.Token, bytes.NewReader(body))
	if err != nil {
		return errors.New("apns: the request was not made")
	}
	req.Header.Set("Authorization", "bearer "+authorization)
	req.Header.Set("Apns-Topic", p.topic)
	req.Header.Set("Apns-Push-Type", "alert")
	req.Header.Set("Apns-Priority", "10")
	req.Header.Set("Apns-Expiration", strconv.FormatInt(p.now().Add(keptFor).Unix(), 10))
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("apns: Apple was not reached: %w", device.ErrPushLater)
	}
	defer func() { _ = resp.Body.Close() }()
	var answer struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<14)).Decode(&answer)
	if resp.StatusCode == http.StatusBadRequest && answer.Reason == "BadDeviceToken" {
		return device.ErrPushGone
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusGone:
		return device.ErrPushGone
	case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusServiceUnavailable:
		return fmt.Errorf("apns: Apple answered %d: %w", resp.StatusCode, device.ErrPushLater)
	default:
		return fmt.Errorf("apns: Apple answered %d %s: %w",
			resp.StatusCode, reasonName(answer.Reason), device.ErrPushDeclined)
	}
}
