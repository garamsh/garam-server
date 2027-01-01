package connection

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/garamsh/garam/lib/errorx"
)

// providerTimeout bounds every call garam makes to a provider, and so
// how long a renewal holds its connection's row lock.
const providerTimeout = 15 * time.Second

// maxProviderAnswer bounds what garam reads of a provider's answer.
const maxProviderAnswer = 1 << 20

// tokens is a token endpoint's answer (RFC 6749 §5.1).
type tokens struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
	// Issuer is who answered, where the answer says (RFC 9207).
	Issuer string `json:"iss"`
	// account is what the answer's member Provider.AccountField names.
	account string
	// workspace is where garam's Slack app was installed.
	workspace *Workspace
}

// client is the client garam calls a provider's endpoints as.
type client struct {
	id, secret string
}

// oauth calls providers over hc.
type oauth struct {
	hc *http.Client
}

// pkceChallenge is the S256 challenge of verifier (RFC 7636 §4.2).
func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// authorizationURL is where the person signs in to the provider.
func authorizationURL(p Provider, c client, redirect, state, verifier string, scopes []string) (string, error) {
	if p.SlackApp != nil {
		return slackAuthorizationURL(p, c, redirect, state, scopes)
	}
	u, err := url.Parse(p.Authorization)
	if err != nil {
		return "", errorx.Wrap(err, "the provider's authorization endpoint", errorx.KindInternal)
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", c.id)
	q.Set("redirect_uri", redirect)
	q.Set("state", state)
	q.Set("code_challenge", pkceChallenge(verifier))
	q.Set("code_challenge_method", "S256")
	if resource := resourceOf(p); resource != "" {
		q.Set("resource", resource)
	}
	if len(scopes) > 0 {
		q.Set("scope", strings.Join(scopes, " "))
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// resourceOf is the resource p's token is for, empty where it names
// none.
func resourceOf(p Provider) string {
	if p.MCP == nil {
		return ""
	}
	return p.MCP.Resource
}

// maxAccount bounds the name of the account a service answered.
const maxAccount = 256

// accountOf is the text at the dotted path field of answer, and empty
// where there is none that a screen can show.
func accountOf(answer []byte, field string) string {
	if field == "" {
		return ""
	}
	var at any
	if json.Unmarshal(answer, &at) != nil {
		return ""
	}
	for member := range strings.SplitSeq(field, ".") {
		object, ok := at.(map[string]any)
		if !ok {
			return ""
		}
		at = object[member]
	}
	account, ok := at.(string)
	if !ok || len(account) > maxAccount || strings.ContainsFunc(account, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return ""
	}
	return account
}

// register registers a client for one connection at the provider's RFC
// 7591 endpoint.
func (o oauth) register(ctx context.Context, p Provider, redirect string) (client, error) {
	body, err := json.Marshal(map[string]any{
		"client_name":                "garam",
		"redirect_uris":              []string{redirect},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "client_secret_basic",
	})
	if err != nil {
		return client{}, errorx.Wrap(err, "encode a client registration", errorx.KindInternal)
	}
	status, answer, err := o.post(ctx, p.Registration, "application/json", strings.NewReader(string(body)), client{})
	if err != nil {
		return client{}, err
	}
	if status != http.StatusCreated && status != http.StatusOK {
		return client{}, ErrProviderUnavailable
	}
	var registered struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	if json.Unmarshal(answer, &registered) != nil || registered.ClientID == "" {
		return client{}, ErrProviderUnavailable
	}
	return client{id: registered.ClientID, secret: registered.ClientSecret}, nil
}

// exchange trades an authorization code for tokens.
func (o oauth) exchange(ctx context.Context, p Provider, c client, redirect, code, verifier string) (tokens, error) {
	if p.SlackApp != nil {
		return o.slackExchange(ctx, p, c, redirect, code)
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {redirect}, "code_verifier": {verifier}}
	return o.token(ctx, p, c, form)
}

// refresh renews the access token with the refresh token.
func (o oauth) refresh(ctx context.Context, p Provider, c client, refreshToken string) (tokens, error) {
	return o.token(ctx, p, c, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refreshToken}})
}

// token calls the token endpoint. A 400 or 401 is the provider's
// refusal (RFC 6749 §5.2), ErrProviderRefused; anything else that is
// not a token is ErrProviderUnavailable. Neither quotes the answer.
func (o oauth) token(ctx context.Context, p Provider, c client, form url.Values) (tokens, error) {
	if c.secret == "" {
		form.Set("client_id", c.id)
	}
	if resource := resourceOf(p); resource != "" {
		form.Set("resource", resource)
	}
	status, answer, err := o.post(ctx, p.Token, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), c)
	if err != nil {
		return tokens{}, err
	}
	switch {
	case status == http.StatusBadRequest || status == http.StatusUnauthorized:
		return tokens{}, ErrProviderRefused
	case status != http.StatusOK:
		return tokens{}, ErrProviderUnavailable
	}
	var t tokens
	if json.Unmarshal(answer, &t) != nil || t.AccessToken == "" || !issuedBy(p, t.Issuer) {
		return tokens{}, ErrProviderUnavailable
	}
	t.account = accountOf(answer, p.AccountField)
	return t, nil
}

// issuedBy reports whether iss, where an answer carries one, is p's.
func issuedBy(p Provider, iss string) bool {
	return iss == "" || p.Issuer == "" || iss == p.Issuer
}

// revoke asks the provider to revoke token (RFC 7009); its answer is
// not read, since a revocation that fails keeps nothing.
func (o oauth) revoke(ctx context.Context, p Provider, c client, token, hint string) error {
	if p.SlackApp != nil {
		return o.slackRevoke(ctx, p, token)
	}
	form := url.Values{"token": {token}, "token_type_hint": {hint}}
	if c.secret == "" {
		form.Set("client_id", c.id)
	}
	status, _, err := o.post(ctx, p.Revocation, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), c)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return ErrProviderUnavailable
	}
	return nil
}

// post sends body to endpoint as c, with HTTP basic authentication
// where c has a secret (RFC 6749 §2.3.1), and answers the status and
// the body. A provider that cannot be reached is ErrProviderUnavailable,
// with no part of the request in it.
func (o oauth) post(ctx context.Context, endpoint, contentType string, body io.Reader, c client) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, providerTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return 0, nil, errorx.Wrap(err, "build a provider request", errorx.KindInternal)
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	if c.secret != "" {
		req.SetBasicAuth(url.QueryEscape(c.id), url.QueryEscape(c.secret))
	}
	// No redirect is followed: a token's exchange sends its body to the
	// endpoint the deployment named and nowhere else.
	hc := *o.hc
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := hc.Do(req)
	if err != nil {
		return 0, nil, ErrProviderUnavailable
	}
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxProviderAnswer))
	if err != nil {
		return 0, nil, ErrProviderUnavailable
	}
	return resp.StatusCode, answer, nil
}
