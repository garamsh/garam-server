// Package fcm asks Firebase Cloud Messaging to show an Android phone the
// one sentence a push says.
package fcm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/garamsh/garam-server/platform/internal/device"
)

// Where a push goes. Where a token comes from is what the credential file
// says, and only an https address of googleapis.com is taken from it.
const (
	sendBase     = "https://fcm.googleapis.com/v1/projects/"
	scope        = "https://www.googleapis.com/auth/firebase.messaging"
	googleDomain = "googleapis.com"
)

const tokenTakesAtMost = 5 * time.Second

// How long FCM keeps a push for a phone that is away, and the key under
// which the pushes it keeps for one become one.
const (
	keptFor     = "86400s"
	collapsedAs = "garam.message"
)

// message is the body of a push: a data message, which the app shows as a
// notification each time (garam ADR-0447 §7). The token goes in `token`, which FCM's
// reference marks deprecated in favor of `fid` and which also takes an
// installation ID meanwhile. `android` is here and nowhere else, so that
// its successor `android_v2` changes this alone.
func message(to device.PushToken) ([]byte, error) {
	return json.Marshal(map[string]any{"message": map[string]any{
		"token": to.Token,
		"android": map[string]any{
			"priority": "HIGH", "ttl": keptFor, "collapse_key": collapsedAs,
		},
		"data": map[string]string{"body": to.Sentence()},
	}})
}

// Pusher is the device.Pusher of Android.
type Pusher struct {
	client *http.Client
	tokens oauth2.TokenSource
	url    string

	mu sync.Mutex
	// asking is the one request for an access token that is on its way.
	asking *asking
}

var _ device.Pusher = (*Pusher)(nil)

// Config is a Firebase project and the credential it is sent with. Type is
// "service_account" or "external_account", and the file is of that one.
type Config struct {
	Credentials     []byte
	Type, ProjectID string
}

// New reads config. transport is nil for the process's own.
func New(config Config, transport http.RoundTripper) (*Pusher, error) {
	kind := google.CredentialsType(config.Type)
	if kind != google.ServiceAccount && kind != google.ExternalAccount {
		return nil, errors.New(`fcm: the credential's type is "service_account" or "external_account"`)
	}
	if config.ProjectID == "" || strings.Trim(config.ProjectID, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
		return nil, errors.New("fcm: the project's ID is not one")
	}
	if err := checkAddresses(config.Credentials); err != nil {
		return nil, err
	}
	// The source keeps this context for every token it asks.
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient,
		&http.Client{Transport: transport, Timeout: tokenTakesAtMost, CheckRedirect: stay})
	credentials, err := google.CredentialsFromJSONWithType(ctx, config.Credentials, kind, scope)
	if err != nil {
		// The library's error may quote the file.
		return nil, errors.New("fcm: the credential file is not one of its type")
	}
	return &Pusher{url: sendBase + config.ProjectID + "/messages:send", tokens: credentials.TokenSource,
		client: &http.Client{Transport: transport, CheckRedirect: stay}}, nil
}

func stay(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// checkAddresses refuses a credential file that would send a secret, or
// ask for one, anywhere but Google. The library checks no address. Of
// where a subject token is read only a file is taken, since each other way
// asks an address or runs a program.
func checkAddresses(credentials []byte) error {
	var said struct {
		TokenURI        string                     `json:"token_uri"`
		TokenURL        string                     `json:"token_url"`
		TokenInfoURL    string                     `json:"token_info_url"`
		ImpersonateURL  string                     `json:"service_account_impersonation_url"`
		UniverseDomain  string                     `json:"universe_domain"`
		CredentialsFrom map[string]json.RawMessage `json:"credential_source"`
	}
	if err := json.Unmarshal(credentials, &said); err != nil {
		return errors.New("fcm: the credential file is not JSON")
	}
	for name, address := range map[string]string{"token_uri": said.TokenURI, "token_url": said.TokenURL,
		"token_info_url": said.TokenInfoURL, "service_account_impersonation_url": said.ImpersonateURL} {
		if address == "" {
			continue
		}
		at, err := url.Parse(address)
		if err != nil || at.Scheme != "https" || at.User != nil || at.Port() != "" ||
			!strings.HasSuffix(at.Hostname(), "."+googleDomain) {
			return fmt.Errorf("fcm: %s of the credential file is not an https address of %s", name, googleDomain)
		}
	}
	if said.UniverseDomain != "" && said.UniverseDomain != googleDomain {
		return fmt.Errorf("fcm: universe_domain of the credential file is not %s", googleDomain)
	}
	for member := range said.CredentialsFrom {
		if member != "file" && member != "format" {
			return errors.New("fcm: the credential file reads its subject token from something but a file")
		}
	}
	return nil
}

type asking struct {
	done  chan struct{}
	token *oauth2.Token
	err   error
}

// accessToken waits for the source no longer than ctx lasts. The source
// takes no context and is asked once at a time, so that a Google that
// answers nothing holds no worker and no more than one request.
func (p *Pusher) accessToken(ctx context.Context) (*oauth2.Token, error) {
	p.mu.Lock()
	ask := p.asking
	if ask == nil {
		ask = &asking{done: make(chan struct{})}
		p.asking = ask
		go func() {
			ask.token, ask.err = p.tokens.Token()
			p.mu.Lock()
			p.asking = nil
			p.mu.Unlock()
			close(ask.done)
		}()
	}
	p.mu.Unlock()
	select {
	case <-ask.done:
		return ask.token, ask.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Push implements device.Pusher.
func (p *Pusher) Push(ctx context.Context, to device.PushToken) error {
	body, err := message(to)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url, bytes.NewReader(body))
	if err != nil {
		return errors.New("fcm: the request was not made")
	}
	token, err := p.accessToken(ctx)
	if err != nil {
		// The error of a refused access token holds Google's answer.
		return fmt.Errorf("fcm: Google gave no access token: %w", device.ErrPushLater)
	}
	token.SetAuthHeader(req)
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("fcm: Google was not reached: %w", device.ErrPushLater)
	}
	defer func() { _ = resp.Body.Close() }()
	var answer struct {
		Error struct {
			Details []struct {
				ErrorCode string `json:"errorCode"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<14)).Decode(&answer)
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	for _, detail := range answer.Error.Details {
		if detail.ErrorCode == "UNREGISTERED" {
			return device.ErrPushGone
		}
	}
	answered := device.ErrPushDeclined
	switch resp.StatusCode {
	case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusServiceUnavailable:
		answered = device.ErrPushLater
	}
	return fmt.Errorf("fcm: Google answered %d: %w", resp.StatusCode, answered)
}
