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
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/outside"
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
	s.startLogin(w, r, provider, authn.LoginAsked{})
}

// LoginWithReturnPath starts the same flow, landing once it completes
// on the path the form body names: a console path, or the issuer's
// authorization request the site's sign-in continues to (garam ADR
// 0340). The destination is held with the login's state rather than
// echoed anywhere, and any other path is dropped for the console: a
// cross-site form can start a login, and the most it decides is which
// console page or authorization request that login lands on. Whether the
// person confirmed their age is held with them, and read only where the
// login would make an account.
//
// With add it proves a way to add to the account of the browser's sign-in
// (garam ADR-0462). That is bound to who is signed in here, so a page of
// this site has to have asked for it.
func (s *Server) LoginWithReturnPath(w http.ResponseWriter, r *http.Request, provider apigen.Provider) {
	if err := r.ParseForm(); err != nil {
		writeError(w, errorx.Wrap(err, "login form", errorx.KindInvalidArgument))
		return
	}
	add := r.PostForm.Get("add") == "true"
	asked := authn.LoginAsked{
		ReturnPath:   loginDestination(r.PostForm.Get("next"), add),
		AgeConfirmed: r.PostForm.Get("ageConfirmed") == "true",
	}
	if add {
		if !fromOwnPage(r) {
			writeError(w, errOtherSite)
			return
		}
		current, err := s.currentSession(r)
		if err != nil {
			writeError(w, err)
			return
		}
		asked.AddFor = current.session.SignIn
	}
	s.startLogin(w, r, provider, asked)
}

// startLogin issues the state, records it with what was asked, and sends
// the browser to the provider.
func (s *Server) startLogin(w http.ResponseWriter, r *http.Request, provider apigen.Provider, asked authn.LoginAsked) {
	p, ok := s.providers[provider]
	if !ok {
		writeError(w, errorx.New(errorx.KindNotFound, "unknown provider"))
		return
	}
	// A browser says what a request is for. A login is a page it goes to,
	// so one another page asked for as its image, frame or script is
	// refused before it counts against the person's bound. A request that
	// says nothing, as an older browser's, is taken.
	if dest := r.Header.Get("Sec-Fetch-Dest"); dest != "" && dest != "document" {
		writeError(w, errorx.New(errorx.KindPermissionDenied, "a login is started by opening it"))
		return
	}
	// A browser opens this address, so a refusal lands on the page the
	// login was started on, as one that stopped at the provider does,
	// carrying where it was to land.
	if err := s.loginStarts.take(s.cfg.Proxies.clientOf(r)); err != nil {
		var exceeded *operator.Exceeded
		if !errors.As(err, &exceeded) {
			writeError(w, err)
			return
		}
		w.Header().Set("Retry-After", strconv.Itoa(exceeded.RetryAfterSeconds()))
		http.Redirect(w, r, refusedLogin(asked, loginErrorRateLimited), http.StatusFound)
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
	if err := s.states.Issue(r.Context(), state, oauthFlowTTL, asked); err != nil {
		writeError(w, err)
		return
	}
	s.setCookie(w, stateCookie, state, oauthFlowTTL)
	s.setCookie(w, verifierCookie, verifier, oauthFlowTTL)
	http.Redirect(w, r, p.AuthCodeURL(state, verifier), http.StatusFound)
}

// OauthCallback completes the flow: it validates state, exchanges the
// code, finds or makes the account, spends the state, and issues a
// session cookie. Spending the state is what makes the callback
// single-use. A login that would make an account for a person who did
// not confirm their age, or whose address other accounts have, makes
// nothing: it is held, and lands on the page that asks. So is one that
// proves a way to add, which signs nobody in.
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
	signIn, err := providerSignIn(p.Name(), identity)
	if err != nil {
		writeError(w, err)
		return
	}
	asked, err := s.states.Asked(r.Context(), state.Value)
	if err != nil {
		writeError(w, err)
		return
	}
	if asked.AddFor != "" {
		s.holdSignIn(w, r, state.Value, signIn, identity)
		return
	}
	u, created, err := s.accountOf(r, signIn, identity, agreement{ageConfirmed: asked.AgeConfirmed})
	var elsewhere *authn.ErrAccountElsewhere
	if errors.Is(err, authn.ErrAgeUnconfirmed) || errors.As(err, &elsewhere) {
		s.holdSignIn(w, r, state.Value, signIn, identity)
		return
	}
	if errors.Is(err, user.ErrAccountErasing) {
		s.expireLoginCookies(w)
		http.Redirect(w, r, refusedLogin(authn.LoginAsked{}, loginErrorErasing), http.StatusFound)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	identify(r, u)
	token, err := authn.NewToken()
	if err != nil {
		writeError(w, err)
		return
	}
	// Spent before the session exists, so two callbacks carrying one
	// state leave one session between them. Nothing that fails above
	// reaches here, which leaves the state live for the browser that
	// owns it — as a refused membership leaves an invitation unburned.
	if asked, err = s.states.Consume(r.Context(), state.Value); err != nil {
		writeError(w, err)
		return
	}
	if err := s.sessions.Create(r.Context(), token, s.newSession(u.GRN, signIn.Kind)); err != nil {
		writeError(w, err)
		return
	}
	s.keepGrant(r, token, identity)
	s.keepAddress(w, r, token, identity.VerifiedEmail)
	s.expireLoginCookies(w)
	if err := s.signBrowserIn(w, r, token); err != nil {
		writeError(w, err)
		return
	}
	// `/` is the public landing page; a signed-in visitor belongs on
	// the console page or the authorization request the login was
	// started for. It was checked before it was stored, and is checked
	// again here so a row written by anything else cannot redirect off
	// the site.
	destination, ok := safeReturnPath(asked.ReturnPath)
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
		if err := s.awaitNewUser(r, u); err != nil {
			writeError(w, err)
			return
		}
	}
	http.Redirect(w, r, destination, http.StatusFound)
}

// awaitNewUser waits for the policy service to hold u, whom the request
// made. At the bound it answers nothing: the sign-in stands, and the
// first request that needs the user in the service waits on the mark
// again (ADR-0165 item 4).
func (s *Server) awaitNewUser(r *http.Request, u *user.User) error {
	err := s.awaitMarks(r.Context(), u.GRN.String(),
		policyfeed.Entity{Type: policyfeed.UserType, ID: u.GRN.String()})
	if errors.Is(err, policyfeed.ErrNotApplied) || errors.Is(err, policyfeed.ErrLinkSetAside) {
		slog.WarnContext(r.Context(), "signed in with the user's mark pending",
			slog.String("user_id", u.GRN.String()),
			slog.String("error", err.Error()))
		return nil
	}
	return err
}

// refusedLogin is the page of the site a login that was started with asked
// and stopped for the reason code lands on: the one it was started on.
func refusedLogin(asked authn.LoginAsked, code string) string {
	if asked.AddFor != "" {
		return methodsPage + "?" + url.Values{"error": {code}}.Encode()
	}
	query := landingQuery(asked)
	query.Set("error", code)
	return "/login?" + query.Encode()
}

// landingQuery carries where a login was to land to a page of the site,
// under the name that page reads it by.
func landingQuery(asked authn.LoginAsked) url.Values {
	query := url.Values{}
	if path, ok := safeReturnPath(asked.ReturnPath); ok && path != defaultReturnPath {
		name := "next"
		if strings.HasPrefix(path, authorizePrefix) {
			name = "continue"
		}
		query.Set(name, path)
	}
	return query
}

// expireLoginCookies clears what a provider login keeps in the browser.
func (s *Server) expireLoginCookies(w http.ResponseWriter) {
	s.expireCookie(w, stateCookie)
	s.expireCookie(w, verifierCookie)
	s.expireCookie(w, nicknameCookie)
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
		// Nothing here is the browser's word, and the state says only which
		// page the login was started on.
		var asked authn.LoginAsked
		if state := r.PostForm.Get("state"); issuedStateShape(state) {
			if held, err := s.states.Asked(r.Context(), state); err == nil {
				asked.AddFor = held.AddFor
			}
		}
		w.Header().Set("Location", refusedLogin(asked, loginError))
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

// The values of the login page's error parameter a callback sends.
// The site's login page names them in turn.
const (
	loginErrorCancelled = "oauth_cancelled"
	loginErrorFailed    = "oauth_failed"
	loginErrorErasing   = user.ReasonAccountErasing
	// loginErrorRateLimited is a login refused before the provider, to a
	// client that started too many.
	loginErrorRateLimited = "too_many_sign_ins"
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

// ListProviders returns the names of the registered sign-in providers,
// and emailProvider where codes are mailed.
// A name absent from it has no login route: /auth/login/{provider} is
// generic and answers 404 for a provider nothing registered.
func (s *Server) ListProviders(w http.ResponseWriter, _ *http.Request) {
	names := make([]string, 0, len(s.providers))
	for name := range s.providers {
		names = append(names, name)
	}
	if s.emailSignUp != nil {
		names = append(names, emailProvider)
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
		s.keepAddress(w, r, "", "")
		s.dropHeld(w, r)
	}
	w.WriteHeader(http.StatusNoContent)
}

// Me returns the signed-in user, whether the account has a password to
// change (ADR-0378), and what changed lately of how it is signed in to.
func (s *Server) Me(w http.ResponseWriter, r *http.Request) {
	current, err := s.currentSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	u := current.user
	_, err = s.credentials.Get(r.Context(), u.GRN)
	if err != nil && !errorx.IsKind(err, errorx.KindNotFound) {
		writeError(w, err)
		return
	}
	hasPassword := err == nil
	changes, err := s.signInChanges(r.Context(), u.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	picture, err := s.photoOf(r.Context(), u.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.User{
		Grn: u.GRN.String(), Nickname: u.Nickname, HasPassword: &hasPassword, SignInChanges: changes, Photo: picture,
		PhotoUploads: &s.photoUploads,
	})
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
	picture, err := s.photoOf(r.Context(), updated.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.User{Grn: updated.GRN.String(), Nickname: updated.Nickname, Photo: picture})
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

// menusOf is the menus of the organizations u is a member of, by slug:
// what a person kept for one they left is kept and not answered.
func (s *Server) menusOf(ctx context.Context, u *user.User) (*map[string]apigen.CoworkMenu, error) {
	if len(u.Preferences.Cowork) == 0 {
		return nil, nil
	}
	orgs, err := s.orgs.ListOrgsByMember(ctx, u.GRN, listfilter.Filter{})
	if err != nil {
		return nil, err
	}
	out := map[string]apigen.CoworkMenu{}
	for _, o := range orgs {
		if m, kept := u.Preferences.Cowork[o.GRN.String()]; kept {
			out[o.GRN.Identifier] = apigen.CoworkMenu{Order: m.Order, Collapsed: m.Collapsed, Hidden: m.Hidden, Favorites: m.Favorites}
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return &out, nil
}

// menuPatch reads the menus a patch names by slug. Each is of an
// organization u is a member of.
func (s *Server) menuPatch(ctx context.Context, u *user.User, named map[string]apigen.CoworkMenu) (map[string]user.CoworkMenu, error) {
	out := make(map[string]user.CoworkMenu, len(named))
	for slug, m := range named {
		g := orgGRN(slug)
		if err := g.Validate(); err != nil {
			return nil, err
		}
		if _, err := s.orgs.GetMember(ctx, g, u.GRN); err != nil {
			return nil, err
		}
		menu := user.CoworkMenu{Order: m.Order, Collapsed: m.Collapsed, Hidden: m.Hidden, Favorites: m.Favorites}
		if err := menu.Check(); err != nil {
			return nil, err
		}
		out[g.String()] = menu
	}
	return out, nil
}

// writePreferences answers u's preferences.
func (s *Server) writePreferences(w http.ResponseWriter, r *http.Request, u *user.User) {
	out := preferencesOf(u.Preferences)
	var err error
	if out.Cowork, err = s.menusOf(r.Context(), u); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// GetMyPreferences reads the signed-in user's preferences.
func (s *Server) GetMyPreferences(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writePreferences(w, r, u)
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
	if body.Cowork != nil {
		if patch.Cowork, err = s.menuPatch(r.Context(), u, *body.Cowork); err != nil {
			writeError(w, err)
			return
		}
	}
	updated, err := s.users.Update(r.Context(), u.GRN, user.Patch{Preferences: &patch})
	if err != nil {
		writeError(w, err)
		return
	}
	s.writePreferences(w, r, updated)
}

// agreement is what a person said of the account their sign-in makes.
type agreement struct {
	ageConfirmed bool
	// separate says they want one of its own though others have its address.
	separate bool
}

func agreedOf(ageConfirmed, separate *bool) agreement {
	return agreement{ageConfirmed: ageConfirmed != nil && *ageConfirmed, separate: separate != nil && *separate}
}

// providerSignIn is the way to sign in of the person provider asserted.
func providerSignIn(provider string, identity *authn.Identity) (authn.SignIn, error) {
	if reservedSubject(provider, identity.Subject) {
		return authn.SignIn{}, errorx.New(errorx.KindUnauthenticated, "provider subject claims a reserved identifier")
	}
	return authn.ProviderSignIn(provider, identity.Subject)
}

// accountOf returns the user signIn, proven by identity, signs in to, and
// whether this sign-in made them, as newAccount does. The address the
// provider verified this time is kept in place of the last one.
func (s *Server) accountOf(r *http.Request, signIn authn.SignIn, identity *authn.Identity,
	agreed agreement) (*user.User, bool, error) {
	if s.signIns == nil {
		return nil, false, errSignInsUnconfigured
	}
	address := verifiedAddress(identity)
	u, err := s.accountToOpen(r.Context(), signIn)
	if errors.Is(err, authn.ErrSignInNotFound) {
		a, refused := s.newAccount(r, signIn, identity.Nickname, address, agreed)
		if refused == nil {
			refused = s.signIns.CreateAccount(r.Context(), a)
		}
		if refused == nil {
			return a.User, true, nil
		}
		// Of two first sign-ins at once one makes the account. The other is
		// refused, by the way or by its address, and signs in to it.
		if u, err = s.accountToOpen(r.Context(), signIn); errors.Is(err, authn.ErrSignInNotFound) {
			err = refused
		}
	}
	if err != nil {
		return nil, false, err
	}
	return u, false, s.signIns.RecordAddress(r.Context(), signIn, address)
}

// newAccount answers the account to make for signIn. It is refused with
// *authn.ErrAccountElsewhere where other accounts have address and the
// person did not ask for one of its own, and with authn.ErrAgeUnconfirmed
// where they did not confirm their age.
func (s *Server) newAccount(r *http.Request, signIn authn.SignIn, nickname string, address *authn.VerifiedAddress,
	agreed agreement) (authn.Account, error) {
	var none authn.Account
	if !agreed.separate {
		kinds, err := s.kindsElsewhere(r.Context(), address)
		if err != nil {
			return none, err
		}
		if len(kinds) > 0 {
			return none, &authn.ErrAccountElsewhere{Kinds: kinds}
		}
	}
	if !agreed.ageConfirmed {
		return none, authn.ErrAgeUnconfirmed
	}
	g, err := user.NewGRN()
	if err != nil {
		return none, err
	}
	if nickname == "" {
		nickname = unnamed(r)
	}
	return authn.Account{User: user.New(g, nickname), SignIn: signIn, Address: address}, nil
}

// unnamed is the nickname of a person whose provider gave no name, in
// the language their browser asks for: the first of its list garam is
// written in, as the site chooses it.
func unnamed(r *http.Request) string {
	for entry := range strings.SplitSeq(r.Header.Get("Accept-Language"), ",") {
		tag, _, _ := strings.Cut(entry, ";")
		language, _, _ := strings.Cut(strings.TrimSpace(tag), "-")
		switch strings.ToLower(language) {
		case "ko":
			return "사용자"
		case "en":
			return "User"
		}
	}
	return "User"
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
	return s.sessionBy(r, s.sessions.Get)
}

// sessionBy is currentSession with the session read by get.
func (s *Server) sessionBy(r *http.Request, get func(context.Context, string) (*authn.Session, error)) (signedIn, error) {
	token, _, ok := presentedSession(r)
	if !ok {
		return signedIn{}, errorx.New(errorx.KindUnauthenticated, "no session")
	}
	sess, err := get(r.Context(), token)
	if errors.Is(err, user.ErrAccountClosing) {
		return signedIn{}, err
	}
	if err != nil {
		return signedIn{}, errorx.Wrap(err, "session", errorx.KindUnauthenticated)
	}
	u, err := s.users.Get(r.Context(), sess.User)
	if err != nil {
		return signedIn{}, err
	}
	identify(r, u)
	orgchange.By(r.Context(), orgchange.Person, u.GRN.String(), sess.SignIn)
	outside.ByPerson(r.Context(), u.GRN)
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
	orgchange.By(r.Context(), orgchange.Person, u.GRN.String(), "")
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

// signBrowserIn writes the cookie of the sign-in just made and ends
// the one whose cookie r came with: that cookie is written over, after
// which no sign-out could end it. Sign-ins of other browsers, devices
// and apps stand. Where the end fails no cookie is written, and the
// browser keeps the one it has.
func (s *Server) signBrowserIn(w http.ResponseWriter, r *http.Request, token string) error {
	if previous, err := r.Cookie(sessionCookie); err == nil {
		if err := s.sessions.Delete(r.Context(), previous.Value); err != nil {
			return err
		}
	}
	s.setCookie(w, sessionCookie, token, s.cfg.SessionTTL)
	return nil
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

// randomHex returns n random bytes hex-encoded.
func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", errorx.Wrap(err, "random")
	}
	return hex.EncodeToString(b[:]), nil
}

// verifiedAddress is the address the provider verified, or nil. One that
// is not a single bare address is taken as none.
func verifiedAddress(identity *authn.Identity) *authn.VerifiedAddress {
	address, err := mail.ParseAddress(identity.VerifiedEmail)
	if identity.VerifiedEmail == "" || err != nil {
		return nil
	}
	return &authn.VerifiedAddress{Hash: mail.HashOf(address), Relayed: identity.EmailRelayed, Vouched: identity.EmailVouched}
}

// newSession is a browser's session of who, signed in by kind.
func (s *Server) newSession(who grn.GRN, kind authn.SignInKind) *authn.Session {
	sess := authn.NewSession(who, s.cfg.SessionTTL)
	sess.SignedInBy = kind
	return sess
}
