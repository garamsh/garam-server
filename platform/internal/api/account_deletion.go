package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/account"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
)

// revocationsWithin is how long the answer to a request for deletion
// waits for the providers of the apps the person connected.
const revocationsWithin = 5 * time.Second

var (
	errAccountsUnconfigured = errorx.New(errorx.KindUnavailable, "deleting an account is not configured")
	errDeletionHere         = errorx.New(errorx.KindPermissionDenied,
		"an account is deleted from a browser or garam's phone app")
	errDeletionOff = errorx.New(errorx.KindPermissionDenied, "this deployment takes no request to delete an account")
)

// WithAccounts gives the server the store that asks for the deletion of
// accounts (garam ADR-0420). Without it no account is deleted.
func (s *Server) WithAccounts(store account.Store) *Server {
	s.accounts = store
	return s
}

// WithAccountDeletion says whether the deletion of an account may be
// asked for. One that was is read, taken back and carried out either
// way.
func (s *Server) WithAccountDeletion(on bool) *Server {
	s.accountDeletion = on
	return s
}

// deletingSession answers the session a request about the deletion of
// its account is made on: a browser's, or one garam's phone app signed
// in itself (ADR-0461). These requests alone, with signing out, are open
// to an account being deleted.
func (s *Server) deletingSession(r *http.Request) (signedIn, error) {
	if s.accounts == nil {
		return signedIn{}, errAccountsUnconfigured
	}
	current, err := s.sessionBy(r, s.sessions.GetClosing)
	if err == nil && current.session.Kind != authn.SessionBrowser && !s.inAppSession(current.session) {
		err = errDeletionHere
	}
	return current, err
}

// inAppSession reports whether sess is a device's session of a client
// that signs a person in from its own screens. A CLI's session holds no
// key, and a desktop's client signs in through the browser.
func (s *Server) inAppSession(sess *authn.Session) bool {
	return sess.Key != "" && s.issuer != nil && s.issuer.SignsInApp(sess.Name)
}

// GetMyDeletion answers what deleting the caller's account does and when
// it is due.
func (s *Server) GetMyDeletion(w http.ResponseWriter, r *http.Request) {
	current, err := s.deletingSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	standing, err := s.accounts.Standing(r.Context(), current.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.AccountDeletion{
		Nickname: current.user.Nickname, HandOver: ownedToAPI(standing.HandOver), Connections: standing.Connections,
		Offered: s.accountDeletion,
	}
	if standing.Deletion.Requested() {
		due := standing.Deletion.DueAt
		out.DueAt = &due
	}
	if out.AppleByHand, err = s.appleByHand(r.Context(), current); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// appleByHand answers true where the account signs in with Apple and this
// sign-in keeps nothing to have Apple end garam's access with, and nil
// where it does not sign in with Apple.
func (s *Server) appleByHand(ctx context.Context, current signedIn) (*bool, error) {
	if s.signIns == nil {
		return nil, nil
	}
	ways, err := s.signIns.List(ctx, current.user.GRN)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(ways, func(way authn.AccountSignIn) bool { return way.Kind == authn.SignInApple }) {
		return nil, nil
	}
	grant, err := s.grantOf(ctx, current.session)
	byHand := grant == ""
	return &byHand, err
}

// grantOf answers what sess keeps to revoke garam's access with, or empty.
func (s *Server) grantOf(ctx context.Context, sess *authn.Session) (string, error) {
	if s.grants == nil {
		return "", nil
	}
	grant, err := s.grants.Grant(ctx, sess.SignIn)
	if errors.Is(err, authn.ErrSignInGrantNotFound) {
		return "", nil
	}
	return grant, err
}

// revokeGrant has the provider of sess end garam's access. The deletion
// stands whether or not it does.
func (s *Server) revokeGrant(ctx context.Context, sess *authn.Session, grant string) {
	provider, ok := s.providers[string(sess.SignedInBy)].(authn.RevokingProvider)
	if grant == "" || !ok {
		return
	}
	if err := provider.Revoke(ctx, grant); err != nil {
		slog.WarnContext(ctx, "garam's access not revoked at the sign-in provider", slog.String("error", err.Error()))
	}
}

// RequestMyDeletion cuts the caller's account off, to be erased
// user.DeletionWait later. It stands once stored: the policy service is
// waited for, and the providers of the apps the person connected, and of
// this sign-in, are asked to end garam's access, and neither takes it back.
func (s *Server) RequestMyDeletion(w http.ResponseWriter, r *http.Request) {
	current, err := s.deletingSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if !s.accountDeletion {
		writeError(w, errDeletionOff)
		return
	}
	if time.Since(current.session.SignedInAt) > user.FreshSignIn {
		writeError(w, user.ErrSignInAgain)
		return
	}
	// Read first: what is kept with a sign-in goes with it.
	grant, err := s.grantOf(r.Context(), current.session)
	if err != nil {
		slog.WarnContext(r.Context(), "sign-in grant not read", slog.String("error", err.Error()))
	}
	ctx, raised := s.recording(r.Context())
	deletion, taken, err := s.accounts.Request(ctx, current.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	// The person may close the page; the tokens are to end all the same.
	revoking, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), revocationsWithin)
	defer cancel()
	var all sync.WaitGroup
	if s.connections != nil {
		all.Go(func() { s.connections.RevokeTaken(revoking, taken) })
	}
	all.Go(func() { s.revokeGrant(revoking, current.session, grant) })
	s.awaitSuspension(r, raised, current.user)
	all.Wait()
	s.expireCookie(w, sessionCookie)
	writeJSON(w, http.StatusOK, apigen.AccountDeletionDue{DueAt: deletion.DueAt})
}

// CancelMyDeletion keeps the caller's account.
func (s *Server) CancelMyDeletion(w http.ResponseWriter, r *http.Request) {
	current, err := s.deletingSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	ctx, raised := s.recording(r.Context())
	if err := s.accounts.Cancel(ctx, current.user.GRN, current.session.ID); err != nil {
		writeError(w, err)
		return
	}
	s.awaitSuspension(r, raised, current.user)
	w.WriteHeader(http.StatusNoContent)
}

// awaitSuspension waits for the policy service to hold what a deletion,
// or taking one back, changed. The change is stored, and reaches the
// service later where it does not now.
func (s *Server) awaitSuspension(r *http.Request, raised *policyfeed.Raised, u *user.User) {
	if err := s.awaitRaised(r.Context(), raised, ""); err != nil {
		slog.WarnContext(r.Context(), "account deletion answered with its policy marks pending",
			slog.String("user_id", u.GRN.String()), slog.String("error", err.Error()))
	}
}

func ownedToAPI(owned []account.Owned) []apigen.OwnedOrganization {
	out := make([]apigen.OwnedOrganization, 0, len(owned))
	for _, o := range owned {
		out = append(out, apigen.OwnedOrganization{Slug: o.GRN.Identifier, Name: o.Name})
	}
	return out
}
