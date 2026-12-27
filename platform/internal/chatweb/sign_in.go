package chatweb

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/garamsh/garam/lib/errorx"
)

// flowCookie holds a sign-in in flight: what the callback checks the
// issuer's answer by.
const (
	flowCookie = "__Host-garam_chat_flow"
	flowTTL    = 10 * time.Minute
)

type flow struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
}

type discovery struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
}

// signIn sends the browser to the issuer's authorization endpoint with
// a state, a nonce and a PKCE challenge of its own. A browser whose
// session is live goes to the chat instead: another site can send it
// here, and each sign-in would add a session beside the one that holds
// the browser's device.
func (s *server) signIn(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.signedIn(r) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	issuer, err := s.discover(r.Context())
	if err != nil {
		unavailable(w, r, err)
		return
	}
	f := flow{State: rand.Text(), Nonce: rand.Text(), Verifier: rand.Text() + rand.Text()}
	sealed, err := json.Marshal(f)
	if err != nil {
		unavailable(w, r, err)
		return
	}
	challenge := sha256.Sum256([]byte(f.Verifier))
	target, err := url.Parse(issuer.AuthorizationEndpoint)
	if err != nil {
		unavailable(w, r, err)
		return
	}
	target.RawQuery = url.Values{
		"response_type":         {"code"},
		"client_id":             {s.cfg.ClientID},
		"redirect_uri":          {s.redirectURI()},
		"scope":                 {"openid"},
		"state":                 {f.State},
		"nonce":                 {f.Nonce},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
	}.Encode()
	http.SetCookie(w, cookie(flowCookie, base64.RawURLEncoding.EncodeToString(sealed), int(flowTTL.Seconds())))
	http.Redirect(w, r, target.String(), http.StatusSeeOther)
}

// signedIn says the API takes the session this browser holds. Any other
// answer starts a sign-in, which needs the API itself.
func (s *server) signedIn(r *http.Request) bool {
	held, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet,
		s.cfg.API.JoinPath("/v1/me").String(), nil)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+held.Value)
	_, err = s.call(req, nil)
	return err == nil
}

// callback takes the issuer's answer to the sign-in this browser
// started, and plants the session its code opens. An answer that does
// not hold plants nothing and sends the browser to sign in.
func (s *server) callback(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, expired(flowCookie))
	w.Header().Set("Cache-Control", "no-store")
	token, lasts, err := s.redeem(r)
	if errorx.IsKind(err, errorx.KindUnauthenticated) {
		http.Redirect(w, r, s.cfg.SignInURL.String(), http.StatusSeeOther)
		return
	}
	if err != nil {
		unavailable(w, r, err)
		return
	}
	http.SetCookie(w, cookie(sessionCookie, token, lasts))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

var errSignInRefused = errorx.New(errorx.KindUnauthenticated, "the sign-in's answer does not hold")

// redeem answers the session token the issuer's answer opens and the
// seconds it lasts.
func (s *server) redeem(r *http.Request) (string, int, error) {
	held, ok := heldFlow(r)
	query := r.URL.Query()
	states, codes := query["state"], query["code"]
	if !ok || len(states) != 1 || subtle.ConstantTimeCompare([]byte(states[0]), []byte(held.State)) != 1 ||
		len(codes) != 1 || codes[0] == "" || query.Has("error") {
		return "", 0, errSignInRefused
	}
	issuer, err := s.discover(r.Context())
	if err != nil {
		return "", 0, err
	}
	// RFC 9207: the answer says which issuer gave it.
	if strings.Join(query["iss"], ",") != issuer.Issuer {
		return "", 0, errSignInRefused
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {s.cfg.ClientID},
		"code":          {codes[0]},
		"redirect_uri":  {s.redirectURI()},
		"code_verifier": {held.Verifier},
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost,
		s.cfg.API.JoinPath("/oauth/token").String(), strings.NewReader(form.Encode()))
	if err != nil {
		return "", 0, errorx.Wrap(err, "redeem a code", errorx.KindInternal)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var tokens struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		IDToken     string `json:"id_token"`
	}
	status, err := s.call(req, &tokens)
	if status == http.StatusBadRequest {
		return "", 0, errSignInRefused
	}
	if err != nil {
		return "", 0, errorx.Wrap(err, "redeem a code")
	}
	verifier := oidc.NewVerifier(issuer.Issuer, s.keys, &oidc.Config{ClientID: s.cfg.ClientID})
	id, err := verifier.Verify(r.Context(), tokens.IDToken)
	if err != nil {
		slog.WarnContext(r.Context(), "ID token refused", slog.String("error", err.Error()))
		return "", 0, errSignInRefused
	}
	if subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(held.Nonce)) != 1 ||
		tokens.AccessToken == "" || tokens.ExpiresIn <= 0 {
		return "", 0, errSignInRefused
	}
	return tokens.AccessToken, tokens.ExpiresIn, nil
}

func heldFlow(r *http.Request) (flow, bool) {
	var f flow
	held, err := r.Cookie(flowCookie)
	if err != nil {
		return f, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(held.Value)
	if err != nil || json.Unmarshal(raw, &f) != nil {
		return f, false
	}
	return f, f.State != "" && f.Nonce != "" && f.Verifier != ""
}

// discover reads the issuer's discovery document. Its authorization
// endpoint is under its identity, or the document is refused rather
// than followed elsewhere.
func (s *server) discover(ctx context.Context) (discovery, error) {
	var d discovery
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		s.cfg.API.JoinPath("/.well-known/openid-configuration").String(), nil)
	if err != nil {
		return d, errorx.Wrap(err, "discover the issuer", errorx.KindInternal)
	}
	if _, err := s.call(req, &d); err != nil {
		return d, errorx.Wrap(err, "discover the issuer")
	}
	if d.Issuer == "" || !strings.HasPrefix(d.AuthorizationEndpoint, d.Issuer+"/") {
		return d, errorx.New(errorx.KindUnavailable, "the issuer's authorization endpoint is not under it")
	}
	return d, nil
}

func (s *server) redirectURI() string { return s.origin + callbackPath }

// call makes a request of this server's own. It answers the status, and
// fills into from a 200.
func (s *server) call(req *http.Request, into any) (int, error) {
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, errorx.Wrap(err, "call the API", errorx.KindUnavailable)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return resp.StatusCode, errorx.New(errorx.KindUnavailable, "the API answered "+resp.Status)
	}
	if into != nil {
		if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, maxBody)).Decode(into); err != nil {
			return resp.StatusCode, errorx.Wrap(err, "read the API's answer", errorx.KindUnavailable)
		}
	}
	return resp.StatusCode, nil
}

func unavailable(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "sign-in unavailable", slog.String("error", err.Error()))
	http.Error(w, "unavailable", http.StatusBadGateway)
}

// cookie is a __Host- cookie of this origin. Lax, not Strict: the
// sign-out and the callback are reached by a navigation from another
// site.
func cookie(name, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	}
}

func expired(name string) *http.Cookie { return cookie(name, "", -1) }
