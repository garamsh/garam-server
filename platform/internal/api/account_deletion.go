package api

import (
	"context"
	"log/slog"
	"net/http"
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
	}
	if standing.Deletion.Requested() {
		due := standing.Deletion.DueAt
		out.DueAt = &due
	}
	writeJSON(w, http.StatusOK, out)
}

// RequestMyDeletion cuts the caller's account off, to be erased
// user.DeletionWait later. It stands once stored: the policy service is
// waited for, and the providers of the apps the person connected are
// asked to revoke them, and neither takes it back.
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
	ctx, raised := s.recording(r.Context())
	deletion, taken, err := s.accounts.Request(ctx, current.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	var both sync.WaitGroup
	if s.connections != nil {
		both.Go(func() {
			// The person may close the page; the tokens are to end all the same.
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), revocationsWithin)
			defer cancel()
			s.connections.RevokeTaken(ctx, taken)
		})
	}
	s.awaitSuspension(r, raised, current.user)
	both.Wait()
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
