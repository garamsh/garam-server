package identity

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Paths of the code flow's operations, beneath the issuer (garam ADR
// 0340).
const (
	AuthorizePath = "/oauth/authorize"
	UserInfoPath  = "/oauth/userinfo"
)

// The grants the token endpoint takes besides the exchange.
const (
	GrantTypeAuthorizationCode = "authorization_code"
	GrantTypeRefreshToken      = "refresh_token"
)

// The scopes a client may ask for; `openid` is required.
const (
	ScopeOpenID  = "openid"
	ScopeProfile = "profile"
)

// The code flow's refusals besides [ErrInvalidRequest] and
// [ErrInvalidGrant]. The first two are answered at the authorization
// endpoint without a redirect, since the redirect URI cannot be trusted
// (RFC 6749 §4.1.2.1).
var (
	// ErrInvalidClient is a client_id no registered client has.
	ErrInvalidClient = errorx.New(errorx.KindInvalidArgument, "identity: client_id names no registered client")
	// ErrInvalidRedirectURI is a redirect URI the client did not
	// register.
	ErrInvalidRedirectURI = errorx.New(errorx.KindInvalidArgument,
		"identity: redirect_uri is not one the client registered")
	// ErrInvalidToken is a bearer that names no live session.
	ErrInvalidToken = errorx.New(errorx.KindUnauthenticated, "identity: the access token names no live session")
)

// maxNonce and maxState bound the values a code carries back, so a
// request cannot make a code row or a redirect of any size.
const (
	maxNonce = 512
	maxState = 1024
	// maxDeviceName bounds what a device says it runs on, in characters,
	// as sessions.device_name does.
	maxDeviceName = 100
)

// cleanDeviceName trims what a device says it runs on and reports
// whether it is one: absent, or text of one to maxDeviceName
// characters with no control character, not blank.
func cleanDeviceName(sent string) (string, bool) {
	if sent == "" {
		return "", true
	}
	name := strings.TrimSpace(sent)
	ok := name != "" && utf8.ValidString(name) && utf8.RuneCountInString(name) <= maxDeviceName &&
		!strings.ContainsFunc(name, unicode.IsControl)
	return name, ok
}

// Refresher spends a native client's refresh token.
type Refresher interface {
	// RefreshDevice spends a device session's refresh token for next
	// where the session is bound to key, or answers
	// authn.ErrRefreshTokenNotLive.
	RefreshDevice(ctx context.Context, refresh, client, key string, next authn.CLITokens) (*authn.Session, error)
}

// Users is what the code flow reads a person through.
type Users interface {
	Get(ctx context.Context, g grn.GRN) (*user.User, error)
}

// codeFlow is the authorization code flow of the issuer's registered
// clients (garam ADR 0340).
type codeFlow struct {
	clients   map[string]Client
	codes     authn.AuthorizationCodeStore
	refresher Refresher
	users     Users
}

// WithClients has the issuer serve the authorization code flow to
// clients: codes through codes, native clients' refreshes through
// refresher, and the person UserInfo answers through users (garam ADR
// 0340). Without it the issuer refuses every authorization request as
// an unknown client.
func WithClients(clients []Client, codes authn.AuthorizationCodeStore, refresher Refresher, users Users) Option {
	return func(i *Issuer) {
		byID := make(map[string]Client, len(clients))
		for _, c := range clients {
			byID[c.ID] = c
		}
		i.flow = &codeFlow{clients: byID, codes: codes, refresher: refresher, users: users}
	}
}

// hasNative reports whether a registered client is native.
func (f *codeFlow) hasNative() bool {
	for _, c := range f.clients {
		if c.Kind == ClientNative {
			return true
		}
	}
	return false
}

// Nonce answers the DPoP nonce a native client's token request sends
// back after use_dpop_nonce (RFC 9449 §8), or an error where the issuer
// holds no verifier.
func (i *Issuer) Nonce(ctx context.Context) (string, error) {
	if i.proofs == nil {
		return "", ErrInvalidRequest
	}
	return i.proofs.Nonce(ctx)
}

// prove verifies the proof of a native client's token request and
// answers the thumbprint of the key that signed it. A proof missing or
// refused is [dpop.ErrProofInvalid]; one that carries no nonce garam issued is
// [dpop.ErrNonceRequired].
func (i *Issuer) prove(ctx context.Context, proof string) (string, error) {
	return i.proofs.Verify(ctx, proof, dpop.Request{Method: "POST", URL: i.issuer + TokenPath, Nonce: true})
}

// client answers the registered client id names.
func (i *Issuer) client(id string) (Client, bool) {
	if i.flow == nil {
		return Client{}, false
	}
	c, ok := i.flow.clients[id]
	return c, ok
}

// Authorize answers where the browser goes for an authorization
// request of query, made on signIn, the browser session's token on the
// issuer's host, empty where it holds none. That is the client's
// redirect URI with a code or an error, or the site's sign-in page
// continuing to this request. A client unknown or a redirect URI it
// did not register is [ErrInvalidClient] or [ErrInvalidRedirectURI],
// which the caller answers without a redirect.
func (i *Issuer) Authorize(ctx context.Context, query url.Values, signIn string) (string, error) {
	for _, name := range []string{"client_id", "redirect_uri"} {
		if len(query[name]) != 1 {
			return "", ErrInvalidRequest
		}
	}
	client, ok := i.client(query.Get("client_id"))
	if !ok {
		return "", ErrInvalidClient
	}
	redirect := query.Get("redirect_uri")
	if !client.allows(redirect) {
		return "", ErrInvalidRedirectURI
	}
	state := query.Get("state")
	if len(state) > maxState {
		state = ""
	}
	refuse := func(code, description string) string {
		return i.redirect(redirect, url.Values{"error": {code}, "error_description": {description}}, state)
	}
	for name, values := range query {
		if len(values) > 1 {
			return refuse("invalid_request", name+" is sent more than once"), nil
		}
	}
	switch {
	case len(query.Get("state")) > maxState:
		return refuse("invalid_request", "state is longer than 1024 characters"), nil
	case query.Get("response_type") == "":
		return refuse("invalid_request", "response_type is required"), nil
	case query.Get("response_type") != "code":
		return refuse("unsupported_response_type", "the one response type is code"), nil
	case query.Get("code_challenge_method") != "S256":
		return refuse("invalid_request", "PKCE with code_challenge_method S256 is required"), nil
	case !validChallenge(query.Get("code_challenge")):
		return refuse("invalid_request", "code_challenge is BASE64URL(SHA256(code_verifier)), 43 characters"), nil
	case len(query.Get("nonce")) > maxNonce:
		return refuse("invalid_request", "nonce is longer than 512 characters"), nil
	}
	scope, ok := grantedScope(query.Get("scope"))
	if !ok {
		return refuse("invalid_scope", "scope holds openid, and profile beside it at most"), nil
	}
	prompts := strings.Fields(query.Get("prompt"))
	if signIn == "" || slices.Contains(prompts, "login") {
		if slices.Contains(prompts, "none") {
			return refuse("login_required", "no one is signed in"), nil
		}
		return i.signInFirst(query, slices.Contains(prompts, "login")), nil
	}
	code, err := authn.NewToken()
	if err != nil {
		return "", err
	}
	err = i.flow.codes.Issue(ctx, signIn, code, authn.AuthorizationCode{
		ClientID: client.ID, RedirectURI: redirect, CodeChallenge: query.Get("code_challenge"),
		Nonce: query.Get("nonce"), Scope: scope,
	}, authn.AuthorizationCodeTTL)
	switch {
	case errors.Is(err, authn.ErrSessionNotFound) && slices.Contains(prompts, "none"):
		return refuse("login_required", "no one is signed in"), nil
	case errors.Is(err, authn.ErrSessionNotFound):
		return i.signInFirst(query, false), nil
	case err != nil:
		return "", err
	}
	return i.redirect(redirect, url.Values{"code": {code}}, state), nil
}

// redirect is the client's redirect URI with params, state where the
// request sent one, and the issuer's identity (RFC 9207), added to any
// query the URI already holds.
func (i *Issuer) redirect(uri string, params url.Values, state string) string {
	u, err := url.Parse(uri)
	if err != nil {
		return uri
	}
	q := u.Query()
	for name, values := range params {
		q[name] = values
	}
	if state != "" {
		q.Set("state", state)
	}
	q.Set("iss", i.issuer)
	u.RawQuery = q.Encode()
	return u.String()
}

// signInFirst is the site's sign-in page, continuing to the
// authorization request of query once the person signed in. The
// issuer is the site's origin with the path /api, so the page is the
// origin's /login, and the request it continues to a path on that
// origin. The prompt is dropped from it, so the request made after a
// sign-in that `prompt=login` asked for issues the code rather than
// asking again. again has the page ask although somebody is signed in,
// which it otherwise passes by.
func (i *Issuer) signInFirst(query url.Values, again bool) string {
	next := url.Values{}
	for name, values := range query {
		if name != "prompt" {
			next[name] = values
		}
	}
	origin := strings.TrimSuffix(i.issuer, "/api")
	continueTo := "/api" + AuthorizePath + "?" + next.Encode()
	page := url.Values{"continue": {continueTo}}
	if again {
		page.Set("again", "1")
	}
	return origin + "/login?" + page.Encode()
}

// grantedScope answers the scope granted for requested: `openid`, and
// `profile` where it was asked; ok false where `openid` is missing or
// another scope is asked.
func grantedScope(requested string) (string, bool) {
	fields := strings.Fields(requested)
	if !slices.Contains(fields, ScopeOpenID) {
		return "", false
	}
	granted := []string{ScopeOpenID}
	for _, f := range fields {
		switch f {
		case ScopeOpenID:
		case ScopeProfile:
			if !slices.Contains(granted, ScopeProfile) {
				granted = append(granted, ScopeProfile)
			}
		default:
			return "", false
		}
	}
	return strings.Join(granted, " "), true
}

// validChallenge reports whether challenge is an S256 challenge: the
// unpadded base64url of 32 bytes.
func validChallenge(challenge string) bool {
	decoded, err := base64.RawURLEncoding.DecodeString(challenge)
	return err == nil && len(decoded) == sha256.Size && len(challenge) == 43
}

// validVerifier reports whether verifier is RFC 7636 §4.1's: 43 to 128
// characters of its unreserved set.
func validVerifier(verifier string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	for _, c := range verifier {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' ||
			c == '-' || c == '.' || c == '_' || c == '~') {
			return false
		}
	}
	return true
}

// s256 is RFC 7636's S256 transform of verifier.
func s256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// ClientTokens are a token request's answer to a registered client.
type ClientTokens struct {
	AccessToken string
	// ExpiresIn is the access token's lifetime in whole seconds.
	ExpiresIn int
	// IDToken is answered to a code and not to a refresh.
	IDToken string
	// RefreshToken is a native client's alone.
	RefreshToken string
	Scope        string
}

// CodeRequest is RFC 6749's access token request under the
// authorization code grant, with RFC 7636's verifier.
type CodeRequest struct {
	ClientID     string
	Code         string
	RedirectURI  string
	CodeVerifier string
	// Proof is the DPoP header, required of a native client.
	Proof string
	// DeviceName is what a native client says it runs on, at most 100
	// characters.
	DeviceName string
}

// RedeemCode spends the code req presents and answers the session it
// opens and an ID token. A client_id no registered client has is
// [ErrInvalidClient]; a parameter missing or a verifier not of RFC
// 7636's form is [ErrInvalidRequest]; a code not live, or presented
// with another client, redirect URI or verifier, is [ErrInvalidGrant].
// A native client's request is first checked for its DPoP proof, so a
// proof missing or refused leaves the code unspent (RFC 9449): the
// errors are [dpop.ErrProofInvalid] and [dpop.ErrNonceRequired].
// The code is spent before the rest is compared, so a wrong verifier
// spends it too.
func (i *Issuer) RedeemCode(ctx context.Context, req CodeRequest) (ClientTokens, error) {
	client, ok := i.client(req.ClientID)
	if !ok {
		return ClientTokens{}, ErrInvalidClient
	}
	deviceName, ok := cleanDeviceName(req.DeviceName)
	if req.Code == "" || req.RedirectURI == "" || !validVerifier(req.CodeVerifier) || !ok {
		return ClientTokens{}, ErrInvalidRequest
	}
	key := ""
	if client.Kind == ClientNative {
		var err error
		if key, err = i.prove(ctx, req.Proof); err != nil {
			return ClientTokens{}, err
		}
	}
	spent, err := i.flow.codes.Spend(ctx, req.Code)
	switch {
	case errors.Is(err, authn.ErrAuthorizationCodeNotLive):
		return ClientTokens{}, ErrInvalidGrant
	case err != nil:
		return ClientTokens{}, err
	}
	if spent.ClientID != client.ID || spent.RedirectURI != req.RedirectURI ||
		subtle.ConstantTimeCompare([]byte(s256(req.CodeVerifier)), []byte(spent.CodeChallenge)) != 1 {
		return ClientTokens{}, ErrInvalidGrant
	}
	now := i.now()
	var answer ClientTokens
	var session *authn.Session
	switch client.Kind {
	case ClientNative:
		tokens, err := authn.NewDeviceTokens(now)
		if err != nil {
			return ClientTokens{}, err
		}
		session, err = i.flow.codes.OpenDevice(ctx, spent.User, client.ID, key, deviceName, spent.SignedInAt, spent.SignedInBy, tokens)
		if errors.Is(err, authn.ErrSignInNotFound) {
			return ClientTokens{}, ErrInvalidGrant
		}
		if err != nil {
			return ClientTokens{}, err
		}
		answer = ClientTokens{AccessToken: tokens.Access, RefreshToken: tokens.Refresh,
			ExpiresIn: int(authn.CLIAccessTTL / time.Second)}
	default:
		token, err := authn.NewToken()
		if err != nil {
			return ClientTokens{}, err
		}
		kind := authn.SessionBrowser
		if client.Kind == ClientChat {
			kind = authn.SessionChat
		}
		session, err = i.flow.codes.OpenOfSignIn(ctx, spent.SignIn, token, kind)
		switch {
		case errors.Is(err, authn.ErrSessionNotFound):
			return ClientTokens{}, ErrInvalidGrant
		case err != nil:
			return ClientTokens{}, err
		}
		answer = ClientTokens{AccessToken: token, ExpiresIn: int(session.ExpiresAt.Sub(now) / time.Second)}
	}
	jti, err := newJTI()
	if err != nil {
		return ClientTokens{}, err
	}
	idToken, err := i.key.Sign(signer.Claims{
		Issuer:    i.issuer,
		Subject:   spent.User.String(),
		Audience:  client.ID,
		IssuedAt:  now,
		Lifetime:  signer.MaxLifetime,
		JTI:       jti,
		SessionID: session.ID,
		AuthTime:  spent.SignedInAt,
		Nonce:     spent.Nonce,
	})
	if err != nil {
		return ClientTokens{}, err
	}
	answer.IDToken, answer.Scope = idToken, spent.Scope
	return answer, nil
}

// RefreshClient spends a native client's refresh token for the next
// pair. A client_id no registered client has is [ErrInvalidClient], a
// refresh token missing [ErrInvalidRequest], and one not live, of a web
// client, of a session another client opened, or of a session bound to
// another key than the proof's, [ErrInvalidGrant]; the last is not
// spent. The proof is [dpop.ErrProofInvalid] or [dpop.ErrNonceRequired]
// where it is missing or refused (ADR-0362 decision 8).
func (i *Issuer) RefreshClient(ctx context.Context, clientID, refresh, proof string) (ClientTokens, error) {
	client, ok := i.client(clientID)
	if !ok {
		return ClientTokens{}, ErrInvalidClient
	}
	if refresh == "" {
		return ClientTokens{}, ErrInvalidRequest
	}
	if client.Kind != ClientNative {
		return ClientTokens{}, ErrInvalidGrant
	}
	key, err := i.prove(ctx, proof)
	if err != nil {
		return ClientTokens{}, err
	}
	next, err := authn.NewDeviceTokens(i.now())
	if err != nil {
		return ClientTokens{}, err
	}
	_, err = i.flow.refresher.RefreshDevice(ctx, refresh, client.ID, key, next)
	switch {
	case errors.Is(err, authn.ErrRefreshTokenNotLive):
		return ClientTokens{}, ErrInvalidGrant
	case err != nil:
		return ClientTokens{}, err
	}
	return ClientTokens{AccessToken: next.Access, RefreshToken: next.Refresh,
		ExpiresIn: int(authn.CLIAccessTTL / time.Second), Scope: ScopeOpenID}, nil
}

// UserInfo is OpenID Connect's UserInfo response.
type UserInfo struct {
	Subject string
	Name    string
}

// UserInfo answers the person of the live session whose access token
// is token, or [ErrInvalidToken].
func (i *Issuer) UserInfo(ctx context.Context, token string) (UserInfo, error) {
	if i.flow == nil || token == "" {
		return UserInfo{}, ErrInvalidToken
	}
	session, err := i.sessions.Get(ctx, token)
	switch {
	case noSession(err):
		return UserInfo{}, ErrInvalidToken
	case err != nil:
		return UserInfo{}, err
	}
	person, err := i.flow.users.Get(ctx, session.User)
	if err != nil {
		return UserInfo{}, err
	}
	return UserInfo{Subject: session.User.String(), Name: person.Nickname}, nil
}
