package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	// localPrefix reserves a region of the user identifier space for
	// the accounts garam mints itself. A provider subject may not claim
	// it, so a local account and a provider account can never resolve
	// to one user row — the takeover that a flat subject space would
	// otherwise allow in both directions (ADR-0041).
	localPrefix = "local-"

	// passwordAttemptTTL is how long a recorded attempt holds its slot.
	// It bounds the window a caller who fills the table refuses
	// password logins for, and with it the rate: at most
	// MaxLivePasswordAttempts failed verifications per window, for the
	// whole deployment.
	passwordAttemptTTL = 10 * time.Minute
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

// ErrUsernameInvalid refuses a username that cannot name an account.
// It names the rule and never the value sent.
var ErrUsernameInvalid = errorx.New(errorx.KindInvalidArgument, "username must be lowercase letters, digits or '-'")

// RegisterPassword creates a password account and signs it in. Anyone
// may register; joining an organization stays by invitation (ADR-0353).
// With an invitation the token is the unguessable possession proof
// that admits the account to its organization, and it gates the hash
// registerClaimed derives. Without one the account joins nothing, and
// the sign-up takes a slot in the sign-ups' own bounds before anything
// is hashed or written (registerOpen).
func (s *Server) RegisterPassword(w http.ResponseWriter, r *http.Request) {
	var body apigen.PasswordRegistration
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	g, err := LocalUserGRN(body.Username)
	if err != nil {
		writeError(w, err)
		return
	}
	// Refused before the claim, so a password that cannot register
	// never holds the invitation a valid request could have spent.
	if err := authn.CheckNewPassword(authn.Password(body.Password)); err != nil {
		writeError(w, err)
		return
	}
	if body.InvitationToken == nil {
		s.registerOpen(w, r, g, body)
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
	u, m, err := s.registerClaimed(r, inv, g, body)
	if err != nil {
		writeError(w, err)
		return
	}
	identify(r, u)
	if err := s.startSession(w, r, u); err != nil {
		writeError(w, err)
		return
	}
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

// registerOpen creates an account no invitation admits, signs it in and
// answers it with no membership (ADR-0353). Nothing gates the request,
// so it records a sign-up from the client's address before the verifier
// is derived and the user written, and keeps it for the sign-up window:
// the users and hashes an unauthenticated caller can make are bounded
// for the deployment and per address, by the statement that writes
// (ADR-0030's shape), in a table of the sign-ups' own so filling it
// sheds no password sign-in. A failure after the user was created
// deletes it, which takes the credential with it.
func (s *Server) registerOpen(w http.ResponseWriter, r *http.Request, g grn.GRN, body apigen.PasswordRegistration) {
	ctx := r.Context()
	if s.signUps == nil {
		writeError(w, errSignUpUnconfigured)
		return
	}
	attempt, err := randomHex(16)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.signUps.Record(ctx, attempt, clientAddress(r, s.cfg.TrustedProxies)); err != nil {
		writeError(w, err)
		return
	}
	verifier, err := authn.NewVerifier(authn.Password(body.Password))
	if err != nil {
		writeError(w, err)
		return
	}
	u := user.New(g, body.Username)
	if err := s.users.Create(ctx, u); err != nil {
		writeError(w, err)
		return
	}
	if err := s.credentials.Create(ctx, g, verifier); err != nil {
		s.abandonAccount(r, g)
		writeError(w, err)
		return
	}
	identify(r, u)
	// Like a provider's first sign-in, an account in no organization
	// waits for no mark: no decision here reads it until it joins one.
	if err := s.startSession(w, r, u); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, apigen.PasswordRegistrationResult{
		User: apigen.User{Grn: u.GRN.String(), Nickname: u.Nickname},
	})
}

// registerClaimed creates the account a claimed invitation admits:
// the user, its credential and its membership, then names the user on
// the claim. A failure deletes the user, which takes the credential
// and the membership with it, and then releases the claim, so a retry
// with the same username and token finds neither taken.
//
// A process that dies before that cleanup leaves the invitation spent
// with no acceptor named, which fails closed: an admin issues a new
// one. If it dies after the user was created, an account, possibly
// with a password, and no membership remains. It reaches no
// organization, and its username stays taken.
func (s *Server) registerClaimed(r *http.Request, inv *org.Invitation, g grn.GRN, body apigen.PasswordRegistration) (*user.User, *org.Membership, error) {
	ctx := r.Context()
	// Derived only once the invitation is claimed, so the cost is spent
	// for a caller holding a live one and for nobody else.
	verifier, err := authn.NewVerifier(authn.Password(body.Password))
	if err != nil {
		s.releaseClaim(r, inv, g)
		return nil, nil, err
	}
	u := user.New(g, body.Username)
	if err := s.users.Create(ctx, u); err != nil {
		s.releaseClaim(r, inv, g)
		return nil, nil, err
	}
	m := org.NewMembership(inv.Organization, g, inv.Role)
	err = s.credentials.Create(ctx, g, verifier)
	if err == nil {
		err = s.orgs.AddMember(ctx, m)
	}
	if err == nil {
		err = s.orgs.CompleteInvitationClaim(ctx, inv, g)
	}
	if err != nil {
		s.abandonAccount(r, g)
		s.releaseClaim(r, inv, g)
		return nil, nil, err
	}
	return u, m, nil
}

// abandonAccount deletes a user a registration created and could not
// finish. The credential and membership go with it by cascade.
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
func (s *Server) releaseClaim(r *http.Request, inv *org.Invitation, g grn.GRN) {
	ctx := context.WithoutCancel(r.Context())
	err := s.orgs.ReleaseInvitationClaim(ctx, inv)
	attrs := []any{
		slog.String("org", inv.Organization.String()),
		slog.String("user_id", g.String()),
	}
	if err != nil {
		slog.WarnContext(ctx, "invitation claim not released",
			append(attrs, slog.String("error", err.Error()))...)
		return
	}
	slog.InfoContext(ctx, "invitation claim released", attrs...)
}

// LoginPassword signs in with a username and a password.
func (s *Server) LoginPassword(w http.ResponseWriter, r *http.Request) {
	var body apigen.PasswordLogin
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	u, err := s.verifyPassword(r, body.Username, authn.Password(body.Password))
	if err != nil {
		writeError(w, err)
		return
	}
	identify(r, u)
	if err := s.startSession(w, r, u); err != nil {
		writeError(w, err)
		return
	}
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

// changePassword checks the current password under the sign-in's own
// bound and writes the new one.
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
	if err := s.attempts.Record(r.Context(), attempt, passwordAttemptTTL); err != nil {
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

// verifyPassword resolves the username to the user its password
// authenticates, or refuses. A wrong password and a username no
// credential belongs to leave by the same return with the same error:
// they are one answer, because telling them apart publishes the
// account list (ADR-0041).
func (s *Server) verifyPassword(r *http.Request, username string, p authn.Password) (*user.User, error) {
	g, err := LocalUserGRN(username)
	if err != nil {
		// A username that cannot name an account is refused as one
		// that names none. What this does reveal is whether a string
		// is a well-formed username, which the API specification
		// already states.
		return nil, authn.ErrPasswordRejected
	}
	attempt, err := randomHex(16)
	if err != nil {
		return nil, err
	}
	// Recorded before anything is hashed, so the bound is what decides
	// whether the computation happens at all (ADR-0041).
	if err := s.attempts.Record(r.Context(), attempt, passwordAttemptTTL); err != nil {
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
	s.upgradeVerifier(r, g, verifier, p)
	s.releaseAttempt(r, g, attempt)
	return u, nil
}

// upgradeVerifier re-hashes a verified password when what is stored
// was computed under parameters other than the current policy, which
// is what converges the stored population onto one setting without
// asking anyone to reset (ADR-0041). The sign-in has already
// succeeded, so a failure here is reported and not raised: the upgrade
// is maintenance, and refusing a valid sign-in over it would be worse
// than carrying the old parameters one login longer.
func (s *Server) upgradeVerifier(r *http.Request, g grn.GRN, held authn.Verifier, p authn.Password) {
	if held.AtCurrentPolicy() {
		return
	}
	fresh, err := authn.NewVerifier(p)
	if err != nil {
		slog.WarnContext(r.Context(), "password verifier not upgraded",
			slog.String("error", err.Error()),
			slog.String("user_id", g.String()))
		return
	}
	if err := s.credentials.Replace(r.Context(), g, held, fresh); err != nil {
		slog.WarnContext(r.Context(), "password verifier not upgraded",
			slog.String("error", err.Error()),
			slog.String("user_id", g.String()))
	}
}

// startSession issues a session for u and sets the session cookie. It
// is what a password sign-in shares with the OAuth callback: a
// password authenticates and does not become a session mechanism of
// its own (ADR-0005).
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, u *user.User) error {
	token, err := authn.NewToken()
	if err != nil {
		return err
	}
	if err := s.sessions.Create(r.Context(), token, authn.NewSession(u.GRN, s.cfg.SessionTTL)); err != nil {
		return err
	}
	s.setCookie(w, sessionCookie, token, s.cfg.SessionTTL)
	return nil
}

// LocalUserGRN builds the GRN for the local account a username names,
// or ErrUsernameInvalid when it cannot name one. The reserved prefix is
// what keeps that account and any provider's from ever being the same
// row. The server and `garam bootstrap-owner` both mint accounts
// through it.
func LocalUserGRN(username string) (grn.GRN, error) {
	if username == "" {
		return grn.GRN{}, ErrUsernameInvalid
	}
	g := grn.New(grn.RootOwner, user.ServiceType, localPrefix+username)
	if err := g.Validate(); err != nil {
		return grn.GRN{}, ErrUsernameInvalid
	}
	return g, nil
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
	if strings.HasPrefix(subject, localPrefix) {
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
