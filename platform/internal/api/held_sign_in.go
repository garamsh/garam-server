package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/user"
)

// finishPath is the site's page that reads a held sign-in and asks its
// person what to do.
const finishPath = "/register/finish"

// heldCookie is the cookie that names the proven sign-in held for its
// browser. The prefix keeps every other host from setting it (RFC 6265bis
// §4.1.3), and a browser takes it over https alone.
func (s *Server) heldCookie() string {
	if s.cfg.CookieSecure {
		return "__Host-garam_held_sign_in"
	}
	return "garam_held_sign_in"
}

// dropHeld forgets what is held for r's browser as its person signs out.
func (s *Server) dropHeld(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(s.heldCookie())
	if err != nil || s.held == nil {
		return
	}
	if err := s.held.Drop(r.Context(), cookie.Value); err != nil {
		slog.WarnContext(r.Context(), "held sign-in not dropped", slog.String("error", err.Error()))
	}
	s.expireCookie(w, s.heldCookie())
}

// WithHeldSignIns gives the server the store of proven sign-ins that wait
// for their person (garam ADR-0462). Without it a provider's sign-in with
// no account is refused.
func (s *Server) WithHeldSignIns(store authn.HeldSignInStore) *Server {
	s.held = store
	return s
}

// holdSignIn spends the login whose state is state, holds what it proved
// for the browser and sends its person on: to the page that asks them, or
// back to where they were adding a way.
func (s *Server) holdSignIn(w http.ResponseWriter, r *http.Request, state string, signIn authn.SignIn, identity *authn.Identity) {
	asked, err := s.states.Consume(r.Context(), state)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.held == nil {
		writeError(w, errSignInsUnconfigured)
		return
	}
	token, err := authn.NewToken()
	if err != nil {
		writeError(w, err)
		return
	}
	landing, ok := safeReturnPath(asked.ReturnPath)
	if !ok {
		landing = defaultReturnPath
	}
	if err := s.held.Hold(r.Context(), token, authn.HeldSignIn{SignIn: signIn, Nickname: identity.Nickname,
		Address: verifiedAddress(identity), ReturnPath: landing, AddFor: asked.AddFor}); err != nil {
		writeError(w, err)
		return
	}
	s.expireLoginCookies(w)
	s.setCookie(w, s.heldCookie(), token, authn.HeldSignInTTL)
	if asked.AddFor != "" {
		http.Redirect(w, r, landing, http.StatusFound)
		return
	}
	s.keepAddress(w, r, token, identity.VerifiedEmail)
	http.Redirect(w, r, finishPath, http.StatusFound)
}

// heldBy answers the sign-in held for r's browser and what names it.
func (s *Server) heldBy(r *http.Request) (string, authn.HeldSignIn, error) {
	cookie, err := r.Cookie(s.heldCookie())
	if s.held == nil || err != nil || cookie.Value == "" {
		return "", authn.HeldSignIn{}, authn.ErrHeldSignInNotFound
	}
	held, err := s.held.Held(r.Context(), cookie.Value)
	return cookie.Value, held, err
}

// GetHeldSignIn answers the sign-in held for the caller's browser, and how
// the accounts that have its address are signed in to where its provider
// vouches for the address.
func (s *Server) GetHeldSignIn(w http.ResponseWriter, r *http.Request) {
	_, held, err := s.heldBy(r)
	if err != nil {
		writeError(w, err)
		return
	}
	kinds, err := s.kindsElsewhere(r.Context(), held.Address)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.HeldSignIn{Kind: apigen.HeldSignInKind(held.SignIn.Kind), Add: held.AddFor != "",
		Accounts: kindsToAPI(kinds), Next: held.ReturnPath, ExpiresAt: held.ExpiresAt}
	if held.Nickname != "" {
		out.Nickname = &held.Nickname
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// kindsElsewhere answers how the accounts that have address are signed in
// to, and none for an address nobody vouches for.
func (s *Server) kindsElsewhere(ctx context.Context, address *authn.VerifiedAddress) ([]authn.SignInKind, error) {
	if address == nil || !address.Vouched {
		return nil, nil
	}
	return s.signIns.KindsOf(ctx, address.Hash)
}

func kindsToAPI(kinds []authn.SignInKind) []apigen.SignInKind {
	out := make([]apigen.SignInKind, len(kinds))
	for i, kind := range kinds {
		out[i] = apigen.SignInKind(kind)
	}
	return out
}

// CreateAccountOfHeldSignIn makes the account of the sign-in held for the
// caller's browser and signs them in, or signs them in to the one that way
// got meanwhile.
func (s *Server) CreateAccountOfHeldSignIn(w http.ResponseWriter, r *http.Request) {
	var body apigen.HeldAccountRequest
	if err := decodeCredentials(r, &body); err != nil {
		writeError(w, err)
		return
	}
	token, held, err := s.heldBy(r)
	if err == nil && held.AddFor != "" {
		err = authn.ErrHeldSignInNotFound
	}
	if err != nil {
		writeError(w, err)
		return
	}
	session, err := authn.NewToken()
	if err != nil {
		writeError(w, err)
		return
	}
	u, created, err := s.openHeld(r, token, session, held, agreedOf(body.AgeConfirmed, body.Separate))
	if err != nil {
		writeError(w, err)
		return
	}
	identify(r, u)
	s.expireCookie(w, s.heldCookie())
	if err := s.signBrowserIn(w, r, session); err != nil {
		writeError(w, err)
		return
	}
	proven := ""
	if address, ok := addressAtHand(r, token); ok {
		proven = address.Mailbox()
	}
	s.keepAddress(w, r, session, proven)
	status := http.StatusOK
	if created {
		status = http.StatusCreated
		if err := s.awaitNewUser(r, u); err != nil {
			writeError(w, err)
			return
		}
	}
	writeJSON(w, status, apigen.HeldAccount{
		User: apigen.User{Grn: u.GRN.String(), Nickname: u.Nickname}, Next: held.ReturnPath})
}

// openHeld opens the session named session on the account held leads to,
// or on the one it makes.
func (s *Server) openHeld(r *http.Request, token, session string, held authn.HeldSignIn,
	agreed agreement) (*user.User, bool, error) {
	open := func(u *user.User) authn.Opening {
		return authn.OpenBrowser(session, s.newSession(u.GRN, held.SignIn.Kind))
	}
	u, err := s.accountToOpen(r.Context(), held.SignIn)
	if errors.Is(err, authn.ErrSignInNotFound) {
		a, refused := s.newAccount(r, held.SignIn, held.Nickname, held.Address, agreed)
		if refused == nil {
			refused = s.held.SignUp(r.Context(), token, a, open(a.User))
		}
		if refused == nil {
			return a.User, true, nil
		}
		// As accountOf has it.
		if u, err = s.accountToOpen(r.Context(), held.SignIn); errors.Is(err, authn.ErrSignInNotFound) {
			err = refused
		}
	}
	if err != nil {
		return nil, false, err
	}
	if err := s.signIns.RecordAddress(r.Context(), held.SignIn, held.Address); err != nil {
		return nil, false, err
	}
	return u, false, s.held.SignIn(r.Context(), token, open(u))
}

// WithSignInGrants keeps what a provider takes to revoke garam's access
// with the sign-in it came with, for a deletion asked for on that one
// (garam ADR-0462 decision 19). Without it nothing is kept.
func (s *Server) WithSignInGrants(store authn.SignInGrantStore) *Server {
	s.grants = store
	return s
}

// keepGrant keeps identity's grant with the session of token. A sign-in
// stands without it: its person ends garam's access themselves.
func (s *Server) keepGrant(r *http.Request, token string, identity *authn.Identity) {
	if s.grants == nil || identity.Grant == "" {
		return
	}
	if err := s.grants.Keep(r.Context(), token, identity.Grant); err != nil {
		slog.WarnContext(r.Context(), "sign-in grant not kept", slog.String("error", err.Error()))
	}
}
