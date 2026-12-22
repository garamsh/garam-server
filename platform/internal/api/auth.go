package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	sessionCookie  = "garam_session"
	stateCookie    = "garam_oauth_state"
	verifierCookie = "garam_oauth_verifier"
	// nicknameCookie carries the name a form post brought from the
	// cross-site post to the same-site GET that completes the flow,
	// bound to the state it came with (ADR-0235).
	nicknameCookie = "garam_oauth_nickname"

	// maxFormCallbackBody bounds a form post's body: a code, a state,
	// and a name.
	maxFormCallbackBody = 16 << 10

	// oauthFlowTTL bounds the login redirect round trip.
	oauthFlowTTL = 10 * time.Minute
)

// Login starts the OAuth authorization code flow with PKCE.
func (s *Server) Login(w http.ResponseWriter, r *http.Request, provider apigen.Provider) {
	s.startLogin(w, r, provider, "")
}

// LoginWithReturnPath starts the same flow, landing once it completes
// on the path the form body names: a console path, or the issuer's
// authorization request the site's sign-in continues to (garam ADR
// 0340). The destination is held with the login's state rather than
// echoed anywhere, and any other path is dropped for the console: a
// cross-site form can start a login, and the most it decides is which
// console page or authorization request that login lands on.
func (s *Server) LoginWithReturnPath(w http.ResponseWriter, r *http.Request, provider apigen.Provider) {
	if err := r.ParseForm(); err != nil {
		writeError(w, errorx.Wrap(err, "login form", errorx.KindInvalidArgument))
		return
	}
	s.startLogin(w, r, provider, loginDestination(r.PostForm.Get("next")))
}

// startLogin issues the state, records it with returnPath, and sends
// the browser to the provider.
func (s *Server) startLogin(w http.ResponseWriter, r *http.Request, provider apigen.Provider, returnPath string) {
	p, ok := s.providers[provider]
	if !ok {
		writeError(w, errorx.New(errorx.KindNotFound, "unknown provider"))
		return
	}
	state, err := randomHex(stateBytes)
	if err != nil {
		writeError(w, err)
		return
	}
	verifier, err := randomHex(32)
	if err != nil {
		writeError(w, err)
		return
	}
	// Recorded before it is handed out, and for the same lifetime the
	// cookie gets: the callback spends the record, so a state that
	// outlived it would be a cookie no callback accepts.
	if err := s.states.Issue(r.Context(), state, oauthFlowTTL, returnPath); err != nil {
		writeError(w, err)
		return
	}
	s.setCookie(w, stateCookie, state, oauthFlowTTL)
	s.setCookie(w, verifierCookie, verifier, oauthFlowTTL)
	http.Redirect(w, r, p.AuthCodeURL(state, verifier), http.StatusFound)
}

// OauthCallback completes the flow: it validates state, exchanges the
// code, upserts the user, spends the state, and issues a session
// cookie. Spending the state is what makes the callback single-use.
func (s *Server) OauthCallback(w http.ResponseWriter, r *http.Request, provider apigen.Provider, params apigen.OauthCallbackParams) {
	p, ok := s.providers[provider]
	if !ok {
		writeError(w, errorx.New(errorx.KindNotFound, "unknown provider"))
		return
	}
	// Compared in constant time, as formNickname compares the state its
	// cookie is bound to: the time a refusal takes says nothing about
	// how much of the cookie the query matched.
	state, err := r.Cookie(stateCookie)
	if err != nil || state.Value == "" || subtle.ConstantTimeCompare([]byte(state.Value), []byte(params.State)) != 1 {
		writeError(w, errorx.New(errorx.KindUnauthenticated, "oauth state mismatch"))
		return
	}
	verifier, err := r.Cookie(verifierCookie)
	if err != nil || verifier.Value == "" {
		writeError(w, errorx.New(errorx.KindUnauthenticated, "missing pkce verifier"))
		return
	}
	identity, err := p.Exchange(r.Context(), params.Code, verifier.Value)
	if err != nil {
		writeError(w, err)
		return
	}
	if _, formPost := p.(authn.FormPostProvider); formPost {
		if nickname := formNickname(r, state.Value); nickname != "" {
			identity.Nickname = nickname
		}
	}
	u, created, err := s.upsertUser(r, p.Name(), identity)
	if err != nil {
		writeError(w, err)
		return
	}
	identify(r, u)
	if err := s.recordSignInAddress(r, u, identity); err != nil {
		writeError(w, err)
		return
	}
	token, err := authn.NewToken()
	if err != nil {
		writeError(w, err)
		return
	}
	// Spent before the session exists, so two callbacks carrying one
	// state leave one session between them. Nothing that fails above
	// reaches here, which leaves the state live for the browser that
	// owns it — as a refused membership leaves an invitation unburned.
	returnPath, err := s.states.Consume(r.Context(), state.Value)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.sessions.Create(r.Context(), token, authn.NewSession(u.GRN, s.cfg.SessionTTL)); err != nil {
		writeError(w, err)
		return
	}
	s.expireCookie(w, stateCookie)
	s.expireCookie(w, verifierCookie)
	s.expireCookie(w, nicknameCookie)
	s.setCookie(w, sessionCookie, token, s.cfg.SessionTTL)
	// `/` is the public landing page; a signed-in visitor belongs on
	// the console page or the authorization request the login was
	// started for. It was checked before it was stored, and is checked
	// again here so a row written by anything else cannot redirect off
	// the site.
	destination, ok := safeReturnPath(returnPath)
	if !ok {
		destination = defaultReturnPath
	}
	// Only the sign-in that created the user waits: it stored the one
	// mark no member's change will raise again, and a user whose entity
	// was written earlier is not held by a feed that is behind. The
	// session, the spent state and the cookies are stored by now and a
	// browser would show a 503 on this redirect, so at the bound the
	// person goes on as after a success, and the first request that
	// needs the user in the service waits on the mark again (ADR-0165
	// item 4).
	if created {
		err := s.awaitMarks(r.Context(), u.GRN.String(),
			policyfeed.Entity{Type: policyfeed.UserType, ID: u.GRN.String()})
		switch {
		case err == nil:
		case errors.Is(err, policyfeed.ErrNotApplied), errors.Is(err, policyfeed.ErrLinkSetAside):
			slog.WarnContext(r.Context(), "sign-in redirected with the user's mark pending",
				slog.String("user_id", u.GRN.String()),
				slog.String("error", err.Error()))
		default:
			writeError(w, err)
			return
		}
	}
	http.Redirect(w, r, destination, http.StatusFound)
}

// OauthFormCallback takes the answer a provider posts by form and
// continues it as the GET callback (ADR-0235). The post is cross-site,
// so it carries none of the login's SameSite=Lax cookies and nothing
// is decided here: the 303 to the same URL is a top-level GET that
// carries them, where the state and the PKCE verifier are checked as
// for any provider. A name the post carries travels on in a cookie
// bound to the state, never in a URL. The cookie is set or expired on
// every post, so one planted earlier never outlives the next sign-in.
func (s *Server) OauthFormCallback(w http.ResponseWriter, r *http.Request, provider apigen.Provider) {
	p, ok := s.providers[provider]
	if !ok {
		writeError(w, errorx.New(errorx.KindNotFound, "unknown provider"))
		return
	}
	formPost, ok := p.(authn.FormPostProvider)
	if !ok {
		writeError(w, errorx.New(errorx.KindNotFound, "provider does not answer by form post"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFormCallbackBody)
	if err := r.ParseForm(); err != nil {
		writeError(w, errorx.Wrap(err, "callback form", errorx.KindInvalidArgument))
		return
	}
	// A person who stops at the provider is a person and not a client:
	// they go back to the sign-in page, which says so, rather than to
	// an error body. Nothing was issued, so nothing needs undoing; the
	// login's state lapses with its cookie.
	if r.PostForm.Get("error") != "" {
		loginError := loginErrorFailed
		if formPost.FormCancelled(r.PostForm) {
			loginError = loginErrorCancelled
		}
		w.Header().Set("Location", "/login?"+url.Values{"error": {loginError}}.Encode())
		w.WriteHeader(http.StatusSeeOther)
		return
	}
	code, state := r.PostForm.Get("code"), r.PostForm.Get("state")
	if code == "" || state == "" {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "callback form needs a code and a state"))
		return
	}
	// Checked before the state reaches a cookie value: every state this
	// server hands out has this shape, and a post is anonymous, so one
	// carrying bytes a cookie cannot hold would otherwise have
	// net/http log a line for each.
	if !issuedStateShape(state) {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "callback form state is not one this server issues"))
		return
	}
	if nickname := formPost.FormNickname(r.PostForm); nickname != "" {
		s.setCookie(w, nicknameCookie, encodeFormNickname(state, nickname), oauthFlowTTL)
	} else {
		s.expireCookie(w, nicknameCookie)
	}
	query := url.Values{"code": {code}, "state": {state}}
	// A reference that is a query alone keeps the path the browser
	// posted to, whatever prefix a proxy in front of the api adds.
	// http.Redirect would rewrite it against the request's own path.
	w.Header().Set("Location", "?"+query.Encode())
	w.WriteHeader(http.StatusSeeOther)
}

// stateBytes is how many random bytes startLogin draws for a state.
const stateBytes = 16

// The values of the login page's error parameter a form callback sends.
// The site's login page names them in turn.
const (
	loginErrorCancelled = "oauth_cancelled"
	loginErrorFailed    = "oauth_failed"
)

// issuedStateShape reports whether state has the shape startLogin
// gives every state: stateBytes bytes in lowercase hex.
func issuedStateShape(state string) bool {
	if len(state) != 2*stateBytes {
		return false
	}
	for i := 0; i < len(state); i++ {
		c := state[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// encodeFormNickname binds a name to the state it came with, as the
// cookie value carries it: the state, a dot, and the name in base64url.
func encodeFormNickname(state, nickname string) string {
	return state + "." + base64.RawURLEncoding.EncodeToString([]byte(nickname))
}

// formNickname reads the name a form post left for the flow whose state
// is state, or "" where it left none or left it for another flow.
func formNickname(r *http.Request, state string) string {
	cookie, err := r.Cookie(nicknameCookie)
	if err != nil {
		return ""
	}
	bound, encoded, ok := strings.Cut(cookie.Value, ".")
	if !ok || subtle.ConstantTimeCompare([]byte(bound), []byte(state)) != 1 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || !utf8.Valid(raw) {
		return ""
	}
	return authn.CleanNickname(string(raw))
}

// ListProviders returns the names of the registered sign-in providers.
// A name absent from it has no login route: /auth/login/{provider} is
// generic and answers 404 for a provider nothing registered.
func (s *Server) ListProviders(w http.ResponseWriter, _ *http.Request) {
	names := make([]string, 0, len(s.providers))
	for name := range s.providers {
		names = append(names, name)
	}
	slices.Sort(names)
	writeJSON(w, http.StatusOK, names)
}

// Logout revokes the current session, whether a cookie or a bearer
// presents it.
func (s *Server) Logout(w http.ResponseWriter, r *http.Request) {
	token, bearer, ok := presentedSession(r)
	if !ok {
		writeError(w, errorx.New(errorx.KindUnauthenticated, "no session"))
		return
	}
	if err := s.sessions.Delete(r.Context(), token); err != nil {
		writeError(w, err)
		return
	}
	if !bearer {
		s.expireCookie(w, sessionCookie)
	}
	w.WriteHeader(http.StatusNoContent)
}

// Me returns the signed-in user, and whether the account has a
// password to change (ADR-0378).
func (s *Server) Me(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	_, err = s.credentials.Get(r.Context(), u.GRN)
	if err != nil && !errorx.IsKind(err, errorx.KindNotFound) {
		writeError(w, err)
		return
	}
	hasPassword := err == nil
	writeJSON(w, http.StatusOK, apigen.User{Grn: u.GRN.String(), Nickname: u.Nickname, HasPassword: &hasPassword})
}

// UpdateMe changes the signed-in user's nickname. A user is named by
// their session and by nothing in the request, so they can change no
// one's but their own.
func (s *Server) UpdateMe(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.UserPatch
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	nickname, err := user.ParseNickname(body.Nickname)
	if err != nil {
		writeError(w, err)
		return
	}
	updated, err := s.users.Update(r.Context(), u.GRN, user.Patch{Nickname: &nickname})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.User{Grn: updated.GRN.String(), Nickname: updated.Nickname})
}

// preferencesOf is the wire form of a person's preferences.
func preferencesOf(p user.Preferences) apigen.Preferences {
	return apigen.Preferences{
		Notifications: apigen.Notifications{
			Chats: p.Notifications.Chats, HandOffs: p.Notifications.HandOffs, Faults: p.Notifications.Faults, Email: p.Notifications.Email,
		},
		Language: apigen.Language(p.Language),
	}
}

// GetMyPreferences reads the signed-in user's preferences.
func (s *Server) GetMyPreferences(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preferencesOf(u.Preferences))
}

// UpdateMyPreferences changes the signed-in user's preferences. A user
// is named by their session and by nothing in the request, so they can
// change no one's but their own.
func (s *Server) UpdateMyPreferences(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.PreferencesPatch
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	patch := user.PreferencesPatch{}
	if n := body.Notifications; n != nil {
		patch.Notifications = &user.NotificationsPatch{Chats: n.Chats, HandOffs: n.HandOffs, Faults: n.Faults, Email: n.Email}
	}
	if body.Language != nil {
		language, err := user.ParseLanguage(string(*body.Language))
		if err != nil {
			writeError(w, err)
			return
		}
		patch.Language = &language
	}
	updated, err := s.users.Update(r.Context(), u.GRN, user.Patch{Preferences: &patch})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preferencesOf(updated.Preferences))
}

// upsertUser returns the user for the identity provider asserted,
// creating it on first login. The provider subject becomes the user's
// GRN identifier.
func (s *Server) upsertUser(r *http.Request, provider string, identity *authn.Identity) (*user.User, bool, error) {
	if reservedSubject(provider, identity.Subject) {
		return nil, false, errorx.New(errorx.KindUnauthenticated, "provider subject claims a reserved identifier")
	}
	g := userGRN(identity.Subject)
	// The provider chooses the subject, so it is checked before it is
	// stored: a GRN written to a row it cannot be read back out of is
	// the one failure no later boundary can catch.
	if err := g.Validate(); err != nil {
		return nil, false, errorx.Wrap(err, "provider subject")
	}
	u, err := s.users.Get(r.Context(), g)
	if err == nil {
		return u, false, nil
	}
	if !errorx.IsKind(err, errorx.KindNotFound) {
		return nil, false, err
	}
	u = user.New(g, identity.Nickname)
	if err := s.users.Create(r.Context(), u); err != nil {
		return nil, false, err
	}
	return u, true, nil
}

// currentUser resolves the presented session to the user.
func (s *Server) currentUser(r *http.Request) (*user.User, error) {
	current, err := s.currentSession(r)
	if err != nil {
		return nil, err
	}
	return current.user, nil
}

// signedIn is a request's session and the user it names.
type signedIn struct {
	session *authn.Session
	user    *user.User
}

// currentSession resolves the presented session, a bearer or the
// cookie, to its row and its user.
func (s *Server) currentSession(r *http.Request) (signedIn, error) {
	token, _, ok := presentedSession(r)
	if !ok {
		return signedIn{}, errorx.New(errorx.KindUnauthenticated, "no session")
	}
	sess, err := s.sessions.Get(r.Context(), token)
	if err != nil {
		return signedIn{}, errorx.Wrap(err, "session", errorx.KindUnauthenticated)
	}
	u, err := s.users.Get(r.Context(), sess.User)
	if err != nil {
		return signedIn{}, err
	}
	identify(r, u)
	return signedIn{session: sess, user: u}, nil
}

// presentedSession is the session token a request presents and whether
// it came as a bearer. A request carrying an Authorization header is
// read by it alone (ADR-0120): a malformed one presents nothing rather
// than falling back to a cookie the caller did not mean.
func presentedSession(r *http.Request) (token string, bearer, ok bool) {
	if header := r.Header.Get("Authorization"); header != "" {
		scheme, value, found := strings.Cut(header, " ")
		if !found || !strings.EqualFold(scheme, "Bearer") || value == "" {
			return "", true, false
		}
		return value, true, true
	}
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || cookie.Value == "" {
		return "", false, false
	}
	return cookie.Value, false, true
}

// Principal is who a request turned out to be. A handler resolves
// that partway through, after any wrapping handler has started, so
// the answer travels back out through this cell rather than through a
// return value.
type Principal struct {
	// GRN is the signed-in user, empty until a handler
	// authenticates the request.
	GRN string
}

type principalKey struct{}

// WithPrincipal returns r carrying p, for a caller that wants the
// identity the handler resolves. A request served without a cell
// behaves identically; only the answer is lost.
func WithPrincipal(r *http.Request, p *Principal) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), principalKey{}, p))
}

// PrincipalFrom returns the cell [WithPrincipal] attached, or nil.
func PrincipalFrom(r *http.Request) *Principal {
	p, _ := r.Context().Value(principalKey{}).(*Principal)
	return p
}

// identify records u as the request's principal.
func identify(r *http.Request, u *user.User) {
	if p := PrincipalFrom(r); p != nil {
		p.GRN = u.GRN.String()
	}
}

// setCookie writes an HttpOnly SameSite=Lax cookie.
func (s *Server) setCookie(w http.ResponseWriter, name, value string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   int(ttl.Seconds()),
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

// expireCookie clears a cookie.
func (s *Server) expireCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

// userGRN builds the GRN for a user identified by provider subject.
// Users are root-owned: they exist before any org membership
// (ADR-0001).
func userGRN(subject string) grn.GRN {
	return grn.New(grn.RootOwner, user.ServiceType, subject)
}

// randomHex returns n random bytes hex-encoded.
func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", errorx.Wrap(err, "random")
	}
	return hex.EncodeToString(b[:]), nil
}

// recordSignInAddress keeps the hash of the address the provider
// verified at this sign-in, or forgets the one kept where it verified
// none, so an invitation mailed to another address refuses this user
// (ADR-0359). A provider's address that is not one bare address is
// taken as none.
func (s *Server) recordSignInAddress(r *http.Request, u *user.User, identity *authn.Identity) error {
	if s.signInAddresses == nil {
		return nil
	}
	var h *mail.Hash
	if address, err := mail.ParseAddress(identity.VerifiedEmail); identity.VerifiedEmail != "" && err == nil {
		sum := mail.HashOf(address)
		h = &sum
	}
	return s.signInAddresses.RecordSignInAddress(r.Context(), u.GRN, h)
}
