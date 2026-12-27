package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// addressCookie holds the address its browser's person signed in with, for
// authn.HeldSignInTTL: to fill in, and to mail a change to. garam keeps its
// hash alone (garam ADR-0462 decision 6).
const addressCookie = "garam_sign_in_address"

var (
	errOneProof       = errorx.New(errorx.KindInvalidArgument, "exactly one proof of the way is sent")
	errChangeSession  = errorx.New(errorx.KindPermissionDenied, "the ways to sign in are changed in a browser or in garam's app")
	errIDTokenFromApp = errorx.New(errorx.KindPermissionDenied, "an ID token is taken from garam's app alone")
)

// changingSession answers the session a request to change the ways of its
// account is made on: a browser's or that of garam's own app, whose person
// signed in just now. An account being deleted has none.
func (s *Server) changingSession(r *http.Request) (signedIn, error) {
	current, err := s.currentSession(r)
	if err != nil {
		return current, err
	}
	if s.signIns == nil {
		return current, errSignInsUnconfigured
	}
	if current.session.Kind != authn.SessionBrowser && !s.ofApp(current.session) {
		return current, errChangeSession
	}
	if time.Since(current.session.SignedInAt) > user.FreshSignIn {
		return current, authn.ErrChangeSignInAgain
	}
	return current, nil
}

// ofApp reports whether sess is a session of garam's own app, bound to a
// key of the phone's.
func (s *Server) ofApp(sess *authn.Session) bool {
	return s.issuer != nil && sess.Kind == authn.SessionCLI && sess.Key != "" && s.issuer.SignsInApp(sess.Name)
}

// ListMySignIns answers the ways the caller signs in.
func (s *Server) ListMySignIns(w http.ResponseWriter, r *http.Request) {
	current, err := s.currentSession(r)
	if err == nil && s.signIns == nil {
		err = errSignInsUnconfigured
	}
	if err != nil {
		writeError(w, err)
		return
	}
	ways, err := s.signIns.List(r.Context(), current.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.SignInWays{Ways: make([]apigen.SignInWay, len(ways))}
	for i, way := range ways {
		out.Ways[i] = wayToAPI(way, current.session)
	}
	if address := addressOf(r); address != nil {
		mailbox := address.Mailbox()
		out.Address = &mailbox
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

func wayToAPI(way authn.AccountSignIn, sess *authn.Session) apigen.SignInWay {
	return apigen.SignInWay{Kind: apigen.SignInKind(way.Kind), AddedAt: way.AddedAt, Current: way.Kind == sess.SignedInBy}
}

// AddMySignIn adds the way the request proves to the caller's account.
func (s *Server) AddMySignIn(w http.ResponseWriter, r *http.Request) {
	current, err := s.changingSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.SignInAddition
	if err := decodeCredentials(r, &body); err != nil {
		writeError(w, err)
		return
	}
	kind, err := s.addProven(w, r, current, body)
	if err != nil {
		writeError(w, err)
		return
	}
	s.tellSignInChange(r, addressOf(r), kind, true)
	ways, err := s.signIns.List(r.Context(), current.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	i := slices.IndexFunc(ways, func(way authn.AccountSignIn) bool { return way.Kind == kind })
	if i < 0 {
		// Another sign-in took it off meanwhile.
		writeError(w, authn.ErrSignInNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, wayToAPI(ways[i], current.session))
}

func (s *Server) addProven(w http.ResponseWriter, r *http.Request, current signedIn,
	body apigen.SignInAddition) (authn.SignInKind, error) {
	sent := 0
	for _, given := range []bool{body.Held != nil && *body.Held, body.Email != nil, body.Google != nil, body.Apple != nil} {
		if given {
			sent++
		}
	}
	switch {
	case sent != 1:
		return "", errOneProof
	case body.Email != nil:
		return authn.SignInEmail, s.addEmail(r, current, *body.Email)
	case body.Google != nil:
		return authn.SignInGoogle, s.addIDToken(r, current.session, "google", body.Google.IdToken)
	case body.Apple != nil:
		return authn.SignInApple, s.addIDToken(r, current.session, "apple", body.Apple.IdToken)
	}
	token, held, err := s.heldBy(r)
	if err != nil {
		return "", err
	}
	if err := s.mayAddHeld(r.Context(), current, held); err != nil {
		return "", err
	}
	err = s.held.Add(r.Context(), token, current.session, authn.SignInAddition{SignIn: held.SignIn, Address: held.Address})
	if err == nil {
		s.expireCookie(w, s.heldCookie())
	}
	return held.SignIn.Kind, err
}

// mayAddHeld refuses, as if nothing were held, a sign-in that was held for
// another sign-in to add, or for a login whose person is not known to have
// the account: who signs in next on that browser is not given the way of
// who was there before.
func (s *Server) mayAddHeld(ctx context.Context, current signedIn, held authn.HeldSignIn) error {
	if held.AddFor != "" {
		if held.AddFor != current.session.SignIn {
			return authn.ErrHeldSignInNotFound
		}
		return nil
	}
	if held.Address == nil || !held.Address.Vouched {
		return authn.ErrHeldSignInNotFound
	}
	has, err := s.signIns.HasAddress(ctx, current.user.GRN, held.Address.Hash)
	if err == nil && !has {
		err = authn.ErrHeldSignInNotFound
	}
	return err
}

// addIDToken adds the way of the person an ID token names, which the phone
// got from provider for the key its session is bound to.
func (s *Server) addIDToken(r *http.Request, sess *authn.Session, provider, token string) error {
	if !s.ofApp(sess) {
		return errIDTokenFromApp
	}
	verifier, ok := s.appTokens[provider]
	if !ok {
		return errAppNoSuchSignIn
	}
	who, err := verifier.Verify(r.Context(), token, authn.AppNonce(provider, sess.Key))
	if err != nil {
		return err
	}
	signIn, err := providerSignIn(provider, who)
	if err != nil {
		return err
	}
	return s.signIns.Add(r.Context(), sess, authn.SignInAddition{SignIn: signIn, Address: verifiedAddress(who)})
}

// addEmail adds an address whose code the person holds, with a password
// where their account has none. What the request and the account say by
// themselves is refused before a try is spent.
func (s *Server) addEmail(r *http.Request, current signedIn, body apigen.EmailAddition) error {
	if s.emailSignUp == nil {
		return authn.ErrEmailCodeUnconfigured
	}
	address, err := mail.ParseAddress(body.Email)
	if err != nil {
		return err
	}
	ways, err := s.signIns.List(r.Context(), current.user.GRN)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(ways, func(way authn.AccountSignIn) bool { return way.Kind == authn.SignInEmail }) {
		return authn.ErrWayExists
	}
	password, err := s.passwordToAdd(r.Context(), current.user.GRN, body.Password)
	if err != nil {
		return err
	}
	flow := authn.EmailFlow(body.Flow)
	if err := s.emailSignUp.Codes.Try(r.Context(), flow, address, authn.ParseEmailCode(body.Code)); err != nil {
		return err
	}
	a := authn.SignInAddition{SignIn: authn.EmailSignIn(address),
		Address: &authn.VerifiedAddress{Hash: mail.HashOf(address), Vouched: true}}
	err = s.addProvenEmail(r.Context(), current.session, flow, address, a, password)
	if err != nil && !errors.Is(err, authn.ErrCodeRejected) {
		s.giveBackTry(r, flow)
	}
	return err
}

func (s *Server) addProvenEmail(ctx context.Context, on *authn.Session, flow authn.EmailFlow, address mail.Address,
	a authn.SignInAddition, password authn.Password) error {
	// Looked for before the verifier is derived, as signUpWithEmail does.
	switch _, err := s.signIns.Find(ctx, a.SignIn); {
	case err == nil:
		return authn.ErrWayElsewhere
	case !errors.Is(err, authn.ErrSignInNotFound):
		return err
	}
	if password != "" {
		var err error
		if a.Verifier, err = authn.NewVerifier(password); err != nil {
			return err
		}
	}
	return s.emailSignUp.Codes.Add(ctx, flow, address, on, a)
}

// passwordToAdd answers the password an address added to who's account
// brings, empty where the account keeps the one it has.
func (s *Server) passwordToAdd(ctx context.Context, who grn.GRN, sent *string) (authn.Password, error) {
	_, err := s.credentials.Get(ctx, who)
	switch {
	case err != nil && !errorx.IsKind(err, errorx.KindNotFound):
		return "", err
	case err == nil && sent != nil:
		return "", authn.ErrPasswordKept
	case err == nil:
		return "", nil
	case sent == nil:
		return "", authn.ErrPasswordNeeded
	}
	return authn.Password(*sent), authn.CheckNewPassword(authn.Password(*sent))
}

// RemoveMySignIn takes a way off the caller's account and ends what came
// by it.
func (s *Server) RemoveMySignIn(w http.ResponseWriter, r *http.Request, kind apigen.SignInKind) {
	current, err := s.changingSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	off := authn.SignInKind(kind)
	// Read before the way goes, whose address it may be.
	address := addressOf(r)
	if err := s.signIns.Remove(r.Context(), current.session, off); err != nil {
		writeError(w, err)
		return
	}
	s.tellSignInChange(r, address, off, false)
	w.WriteHeader(http.StatusNoContent)
}

// signInChanges is what the sign-ins of who's account are told of its ways.
func (s *Server) signInChanges(ctx context.Context, who grn.GRN) (*[]apigen.SignInChange, error) {
	if s.signIns == nil {
		return nil, nil
	}
	changes, err := s.signIns.Changes(ctx, who)
	if err != nil || len(changes) == 0 {
		return nil, err
	}
	// An account changes one way at a time, so the moment names a change,
	// and tells nothing of how many others garam records.
	out := make([]apigen.SignInChange, len(changes))
	for i, c := range changes {
		out[i] = apigen.SignInChange{Id: strconv.FormatInt(c.At.UnixMicro(), 10), Kind: apigen.SignInKind(c.Kind), Change: apigen.Removed, At: c.At}
		if c.Added {
			out[i].Change = apigen.Added
		}
	}
	return &out, nil
}

// keepAddress has the browser hold the address the person of the sign-in
// token names signed in with, and forget one of an earlier sign-in where
// there is none.
func (s *Server) keepAddress(w http.ResponseWriter, r *http.Request, token, address string) {
	if parsed, err := mail.ParseAddress(address); address != "" && err == nil {
		mailbox := parsed.Mailbox()
		s.setCookie(w, addressCookie, base64.RawURLEncoding.EncodeToString(append(addressSum(token, mailbox), mailbox...)),
			authn.HeldSignInTTL)
		return
	}
	if _, err := r.Cookie(addressCookie); err == nil {
		s.expireCookie(w, addressCookie)
	}
}

// addressSum binds mailbox to the sign-in that token names. Who does not
// hold the token can make none, so the browser is asked nothing garam did
// not write there for this very sign-in.
func addressSum(token, mailbox string) []byte {
	sum := hmac.New(sha256.New, []byte(token))
	sum.Write([]byte(addressCookie + "\x00" + mailbox))
	return sum.Sum(nil)
}

// addressAtHand answers the address r's browser holds for the sign-in that
// token names.
func addressAtHand(r *http.Request, token string) (mail.Address, bool) {
	var none mail.Address
	cookie, err := r.Cookie(addressCookie)
	if err != nil {
		return none, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil || len(raw) <= sha256.Size {
		return none, false
	}
	mailbox := string(raw[sha256.Size:])
	if !hmac.Equal(raw[:sha256.Size], addressSum(token, mailbox)) {
		return none, false
	}
	address, err := mail.ParseAddress(mailbox)
	return address, err == nil
}

// addressOf answers the address at hand for the session r presents, nil
// where there is none.
func addressOf(r *http.Request) *mail.Address {
	token, _, _ := presentedSession(r)
	if address, ok := addressAtHand(r, token); ok {
		return &address
	}
	return nil
}

// tellSignInChange mails address, where there is one, of a way added or
// taken off. The change stands whether or not the mail goes.
func (s *Server) tellSignInChange(r *http.Request, address *mail.Address, kind authn.SignInKind, added bool) {
	if address == nil || s.emailSignUp == nil {
		return
	}
	s.tellByMail(r, *address, func(at time.Time) (mail.Message, error) {
		return signInChangeMessage(*address, kind, added, at)
	})
}
