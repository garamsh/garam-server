package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// errSignUpUnconfigured refuses a sign-up without an invitation on a
// server given no store to bound it: an unbounded one is never served.
var errSignUpUnconfigured = errorx.New(errorx.KindUnavailable, "sign-up without an invitation is not configured")

// WithSignUps gives the server the store that bounds sign-ups without
// an invitation (ADR-0353). Without it they are refused.
func (s *Server) WithSignUps(store authn.SignUpAttemptStore) *Server {
	s.signUps = store
	return s
}

// errSignInsUnconfigured refuses a sign-in on a server given no store
// that says which account it leads to.
var errSignInsUnconfigured = errorx.New(errorx.KindUnavailable, "signing in is not configured")

// WithSignIns gives the server the store of which account each way to
// sign in leads to (garam ADR-0421). Without it nobody signs in and no
// account is made.
func (s *Server) WithSignIns(store authn.SignInStore) *Server {
	s.signIns = store
	return s
}

// RegisterPassword creates a password account and signs it in. Anyone
// may register; joining an organization stays by invitation (ADR-0353).
// With an invitation the token is the unguessable possession proof
// that admits the account to its organization, and it gates the hash
// registerClaimed derives. Without one the account joins nothing, and
// the sign-up takes a slot in the sign-ups' own bounds before anything
// is hashed or written (registerOpen). An account is made only for a
// person who confirmed their age.
func (s *Server) RegisterPassword(w http.ResponseWriter, r *http.Request) {
	var body apigen.PasswordRegistration
	if err := decodeCredentials(r, &body); err != nil {
		writeError(w, err)
		return
	}
	signIn, err := s.checkRegistration(body)
	if err != nil {
		writeError(w, err)
		return
	}
	if body.InvitationToken == nil {
		s.registerOpen(w, r, signIn, body)
		return
	}
	// The claim spends the invitation before anything is created, so
	// of two registrations on one token the second creates nothing
	// (#1381).
	inv, err := s.orgs.ClaimInvitation(r.Context(), *body.InvitationToken)
	if err != nil {
		writeError(w, err)
		return
	}
	u, m, err := s.registerClaimed(r, inv, signIn, body)
	if err != nil {
		writeError(w, err)
		return
	}
	identify(r, u)
	if err := s.startSession(w, r, u, signIn.Kind); err != nil {
		writeError(w, err)
		return
	}
	s.keepBrowser(w, r, signIn)
	// The wait is the last of the request's own work: the invitation
	// is spent and the person is signed in whatever it answers, so an
	// answer at the bound carries the session and names the
	// organization.
	// The user's own entity is marked by its creation and again by the
	// membership, and a registration is the one request that stored
	// both; the membership's role link is the other mark.
	if err := s.awaitMarks(r.Context(), m.Organization.String(),
		roleLinkMark(m.Organization.String(), u.GRN.String()),
		policyfeed.Entity{Type: policyfeed.UserType, ID: u.GRN.String()}); err != nil {
		writeError(w, err)
		return
	}
	nickname := u.Nickname
	member := memberToAPI(m, &nickname)
	writeJSON(w, http.StatusCreated, apigen.PasswordRegistrationResult{
		User:       apigen.User{Grn: u.GRN.String(), Nickname: u.Nickname},
		Membership: &member,
	})
}

// checkRegistration is what a registration says by itself, refused
// before the claim, so a request that cannot register never holds the
// invitation a valid one could have spent. It answers the way the account
// is to sign in.
func (s *Server) checkRegistration(body apigen.PasswordRegistration) (authn.SignIn, error) {
	var none authn.SignIn
	if s.signIns == nil {
		return none, errSignInsUnconfigured
	}
	if s.emailSignUp != nil {
		return none, authn.ErrEmailRequired
	}
	if body.AgeConfirmed == nil || !*body.AgeConfirmed {
		return none, authn.ErrAgeUnconfirmed
	}
	signIn, err := authn.UsernameSignIn(body.Username)
	if err != nil {
		return none, err
	}
	return signIn, authn.CheckNewPassword(authn.Password(body.Password))
}

// registerOpen creates an account no invitation admits, signs it in and
// answers it with no membership (ADR-0353). Nothing gates the request,
// so it records a sign-up from the client's address before the verifier
// is derived and the user written, and keeps it for the sign-up window:
// the users and hashes an unauthenticated caller can make are bounded
// for the deployment and per address, by the statement that writes
// (ADR-0030's shape), in a table of the sign-ups' own so filling it
// sheds no password sign-in.
func (s *Server) registerOpen(w http.ResponseWriter, r *http.Request, signIn authn.SignIn, body apigen.PasswordRegistration) {
	u, err := s.signUpOpen(r, signIn, body)
	if err != nil {
		writeError(w, err)
		return
	}
	identify(r, u)
	// Like a provider's first sign-in, an account in no organization
	// waits for no mark: no decision here reads it until it joins one.
	if err := s.startSession(w, r, u, signIn.Kind); err != nil {
		writeError(w, err)
		return
	}
	s.keepBrowser(w, r, signIn)
	writeJSON(w, http.StatusCreated, apigen.PasswordRegistrationResult{
		User: apigen.User{Grn: u.GRN.String(), Nickname: u.Nickname},
	})
}

// signUpOpen records a sign-up from r's client in the sign-ups' own
// bounds and then makes the account.
func (s *Server) signUpOpen(r *http.Request, signIn authn.SignIn, body apigen.PasswordRegistration) (*user.User, error) {
	ctx := r.Context()
	if s.signUps == nil {
		return nil, errSignUpUnconfigured
	}
	attempt, err := randomHex(16)
	if err != nil {
		return nil, err
	}
	if err := s.signUps.Record(ctx, attempt, s.cfg.Proxies.clientOf(r)); err != nil {
		return nil, err
	}
	return s.createPasswordAccount(ctx, signIn, body)
}

// createPasswordAccount makes the account signIn is to lead to, with its
// user, its way to sign in and its password in one transaction, or
// authn.ErrSignInTaken where the username leads to one. The verifier is
// derived here, once what gates the request let it through.
func (s *Server) createPasswordAccount(ctx context.Context, signIn authn.SignIn, body apigen.PasswordRegistration) (*user.User, error) {
	verifier, err := authn.NewVerifier(authn.Password(body.Password))
	if err != nil {
		return nil, err
	}
	g, err := user.NewGRN()
	if err != nil {
		return nil, err
	}
	u := user.New(g, body.Username)
	if err := s.signIns.CreateAccount(ctx, authn.Account{User: u, SignIn: signIn, Verifier: verifier}); err != nil {
		return nil, err
	}
	return u, nil
}

// registerClaimed creates the account a claimed invitation admits and
// its membership, then names the user on the claim. A failure deletes
// the user, which takes the sign-in, the credential and the membership
// with it, and then releases the claim, so a retry with the same
// username and token finds neither taken.
//
// A process that dies before that cleanup leaves the invitation spent
// with no acceptor named, which fails closed: an admin issues a new
// one. If it dies after the user was created, an account, possibly
// with a password, and no membership remains. It reaches no
// organization, and its username stays taken.
func (s *Server) registerClaimed(r *http.Request, inv *org.Invitation, signIn authn.SignIn, body apigen.PasswordRegistration) (*user.User, *org.Membership, error) {
	ctx := r.Context()
	u, err := s.createPasswordAccount(ctx, signIn, body)
	if err != nil {
		s.releaseClaim(r, inv)
		return nil, nil, err
	}
	g := u.GRN
	// The membership is the new account's own act.
	orgchange.By(ctx, orgchange.Person, g.String(), "")
	m := org.NewMembership(inv.Organization, g, inv.Role)
	err = s.orgs.AddMember(ctx, m)
	if err == nil {
		err = s.orgs.CompleteInvitationClaim(ctx, inv, g)
	}
	if err != nil {
		s.abandonAccount(r, g)
		s.releaseClaim(r, inv)
		return nil, nil, err
	}
	return u, m, nil
}

// abandonAccount deletes a user a registration created and could not
// finish. The sign-in, credential and membership go with it by cascade.
func (s *Server) abandonAccount(r *http.Request, g grn.GRN) {
	ctx := context.WithoutCancel(r.Context())
	if err := s.users.Delete(ctx, g); err != nil {
		slog.WarnContext(ctx, "abandoned registration not deleted",
			slog.String("error", err.Error()),
			slog.String("user_id", g.String()))
	}
}

// releaseClaim returns the invitation a registration claimed to
// pending. It never logs the token, which is the invitation itself.
func (s *Server) releaseClaim(r *http.Request, inv *org.Invitation) {
	ctx := context.WithoutCancel(r.Context())
	err := s.orgs.ReleaseInvitationClaim(ctx, inv)
	organization := slog.String("org", inv.Organization.String())
	if err != nil {
		slog.WarnContext(ctx, "invitation claim not released", organization, slog.String("error", err.Error()))
		return
	}
	slog.InfoContext(ctx, "invitation claim released", organization)
}

// LoginPassword signs in with a username, or the address of an account
// made with one, and a password. The session is made only where the
// password that was checked is still the account's.
func (s *Server) LoginPassword(w http.ResponseWriter, r *http.Request) {
	var body apigen.PasswordLogin
	if err := decodeCredentials(r, &body); err != nil {
		writeError(w, err)
		return
	}
	signedIn, err := s.verifyPassword(r, browserToken(r), body.Username, authn.Password(body.Password))
	if err != nil {
		writeError(w, err)
		return
	}
	u := signedIn.user
	identify(r, u)
	token, err := authn.NewToken()
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.sessions.CreateByPassword(r.Context(), token, s.newSession(u.GRN, signedIn.signIn.Kind), signedIn.held); err != nil {
		writeError(w, err)
		return
	}
	if err := s.signBrowserIn(w, r, token); err != nil {
		writeError(w, err)
		return
	}
	s.keepBrowser(w, r, signedIn.signIn)
	address := ""
	if signedIn.signIn.Kind == authn.SignInEmail {
		address = body.Username
	}
	s.keepAddress(w, r, token, address)
	writeJSON(w, http.StatusOK, apigen.User{Grn: u.GRN.String(), Nickname: u.Nickname})
}

// errNotABrowserSession refuses a password change on a CLI's or a
// desktop's session (ADR-0378).
var errNotABrowserSession = errorx.New(errorx.KindPermissionDenied, "a password is changed from a browser session")

// ChangeMyPassword replaces the signed-in account's password, given the
// current one, and ends the account's other sign-ins (ADR-0378). Only a
// person's browser session reaches it: a bot's, a delegated and a
// connection token name no session row, so they are refused as no
// session.
func (s *Server) ChangeMyPassword(w http.ResponseWriter, r *http.Request) {
	current, err := s.currentSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if current.session.Kind != authn.SessionBrowser {
		writeError(w, errNotABrowserSession)
		return
	}
	var body apigen.PasswordChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if err := s.changePassword(r, current, authn.Password(body.CurrentPassword), authn.Password(body.NewPassword)); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// changePassword checks the current password, a few times for one
// sign-in, and writes the new one.
func (s *Server) changePassword(r *http.Request, current signedIn, old, next authn.Password) error {
	// Refused before an attempt is spent: neither needs a hash.
	if err := authn.CheckNewPassword(next); err != nil {
		return err
	}
	g := current.user.GRN
	held, err := s.credentials.Get(r.Context(), g)
	if errorx.IsKind(err, errorx.KindNotFound) {
		return authn.ErrNoPassword
	}
	if err != nil {
		return err
	}
	attempt, err := randomHex(16)
	if err != nil {
		return err
	}
	if err := s.attempts.Record(r.Context(), authn.NewChangeAttempt(attempt, current.session.SignIn, g.String())); err != nil {
		return err
	}
	if err := held.Match(old); err != nil {
		return err
	}
	s.releaseAttempt(r, g, attempt)
	fresh, err := authn.NewVerifier(next)
	if err != nil {
		return err
	}
	return s.credentials.Change(r.Context(), g, held, fresh, current.session.ID)
}

// releaseAttempt frees the slot of a verification that succeeded, so
// what accumulates against the bound is failures.
func (s *Server) releaseAttempt(r *http.Request, g grn.GRN, attempt string) {
	if err := s.attempts.Release(r.Context(), attempt); err != nil {
		slog.WarnContext(r.Context(), "password attempt not released",
			slog.String("error", err.Error()),
			slog.String("user_id", g.String()))
	}
}

// verified is an account whose password was checked.
type verified struct {
	user   *user.User
	signIn authn.SignIn
	// held is the account's verifier as the check left it.
	held authn.Verifier
}

// verifyPassword resolves the username or the address to the user its
// password authenticates, or refuses. A wrong password and a name no
// credential belongs to leave by the same return with the same error:
// they are one answer, because telling them apart publishes the
// account list (ADR-0041).
func (s *Server) verifyPassword(r *http.Request, held, typed string, p authn.Password) (*verified, error) {
	if s.signIns == nil {
		return nil, errSignInsUnconfigured
	}
	signIn, name, err := authn.PasswordSignIn(typed)
	if err != nil {
		// A name that cannot name an account is refused as one
		// that names none. What this does reveal is whether a string
		// is a well-formed username or address, which the API
		// specification already states.
		return nil, authn.ErrPasswordRejected
	}
	attempt, err := randomHex(16)
	if err != nil {
		return nil, err
	}
	// Recorded before anything is hashed, so the bound is what decides
	// whether the computation happens at all (ADR-0041). An absent
	// account is counted as one that is there.
	counted := authn.NewSignInAttempt(attempt, s.cfg.Proxies.clientOf(r), name)
	if browser, known := s.knownToken(r.Context(), held, signIn); known {
		counted = authn.NewKnownAttempt(attempt, browser, name)
	}
	if err := s.attempts.Record(r.Context(), counted); err != nil {
		return nil, err
	}
	// A username no account has goes on to ask for the password of none,
	// so it costs the reads one that names an account costs.
	g, err := s.signIns.Find(r.Context(), signIn)
	if err != nil && !errors.Is(err, authn.ErrSignInNotFound) {
		return nil, err
	}
	verifier, err := s.credentials.Get(r.Context(), g)
	if err != nil {
		if errorx.IsKind(err, errorx.KindNotFound) {
			// Spends the computation a stored credential would have
			// spent, so the two refusals cost alike as well as read
			// alike.
			return nil, authn.RejectAbsent(p)
		}
		return nil, err
	}
	if err := verifier.Match(p); err != nil {
		return nil, err
	}
	u, err := s.users.Get(r.Context(), g)
	if err != nil {
		return nil, err
	}
	if verifier, err = s.upgradeVerifier(r, g, verifier, p); err != nil {
		return nil, err
	}
	s.releaseAttempt(r, g, attempt)
	if u.Deletion.Started() {
		return nil, user.ErrAccountErasing
	}
	return &verified{user: u, signIn: signIn, held: verifier}, nil
}

// upgradeVerifier re-hashes a verified password when what is stored
// was computed under parameters other than the current policy, which
// is what converges the stored population onto one setting without
// asking anyone to reset (ADR-0041). The sign-in has already
// succeeded, so a failure here is reported and not raised: the upgrade
// is maintenance, and refusing a valid sign-in over it would be worse
// than carrying the old parameters one login longer. It answers the
// verifier the account is left with, and checks p against one that took
// held's place meanwhile: another sign-in's upgrade, or another password,
// which is authn.ErrPasswordRejected.
func (s *Server) upgradeVerifier(r *http.Request, g grn.GRN, held authn.Verifier, p authn.Password) (authn.Verifier, error) {
	if held.AtCurrentPolicy() {
		return held, nil
	}
	fresh, err := authn.NewVerifier(p)
	if err != nil {
		slog.WarnContext(r.Context(), "password verifier not upgraded",
			slog.String("error", err.Error()),
			slog.String("user_id", g.String()))
		return held, nil
	}
	err = s.credentials.Replace(r.Context(), g, held, fresh)
	if errors.Is(err, authn.ErrPasswordRejected) {
		current, err := s.credentials.Get(r.Context(), g)
		if errors.Is(err, authn.ErrPasswordCredentialNotFound) {
			return "", authn.ErrPasswordRejected
		}
		if err != nil {
			return "", err
		}
		return current, current.Match(p)
	}
	if err != nil {
		slog.WarnContext(r.Context(), "password verifier not upgraded",
			slog.String("error", err.Error()),
			slog.String("user_id", g.String()))
		return held, nil
	}
	return fresh, nil
}

// startSession issues a session for u, who signed in by by, and sets the
// session cookie. It is what a password sign-in shares with the OAuth
// callback: a password authenticates and does not become a session
// mechanism of its own (ADR-0005).
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, u *user.User, by authn.SignInKind) error {
	token, err := authn.NewToken()
	if err != nil {
		return err
	}
	if err := s.sessions.Create(r.Context(), token, s.newSession(u.GRN, by)); err != nil {
		return err
	}
	if err := s.signBrowserIn(w, r, token); err != nil {
		return err
	}
	s.keepAddress(w, r, token, "")
	return nil
}

// providerSubjectPrefixes names the providers whose subjects open with
// a prefix of their own, and the prefix (ADR-0235). Such a provider
// asserts only subjects under it, and no other provider asserts one.
var providerSubjectPrefixes = map[string]string{
	"apple": authn.AppleSubjectPrefix,
}

// reservedSubject reports whether provider asserted a subject outside
// the space it holds. A subject in the space garam mints local accounts
// from is refused rather than adopted: honouring it would hand the
// provider's caller a local account's row (ADR-0041). So is one under
// another provider's prefix, which would hand it that provider's
// account, and one outside the provider's own prefix where it has one.
func reservedSubject(provider, subject string) bool {
	if strings.HasPrefix(subject, authn.LocalPrefix) {
		return true
	}
	for owner, prefix := range providerSubjectPrefixes {
		if owner != provider && strings.HasPrefix(subject, prefix) {
			return true
		}
	}
	if prefix, ok := providerSubjectPrefixes[provider]; ok && !strings.HasPrefix(subject, prefix) {
		return true
	}
	return false
}
