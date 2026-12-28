package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// EmailSignUp is what signing up with an address, and replacing a
// forgotten password, need (garam ADR-0421): the codes, the Sender that
// mails them and the addresses nothing is sent to again.
type EmailSignUp struct {
	Codes        authn.EmailCodeStore
	Sender       mail.Sender
	Suppressions mail.SuppressionStore
	// Asked is told what became of each code asked for.
	Asked func(EmailCodeResult)
}

// EmailCodeResult is what became of a code asked for.
type EmailCodeResult string

const (
	EmailCodeSent       EmailCodeResult = "sent"
	EmailCodeLimited    EmailCodeResult = "limited"
	EmailCodeSuppressed EmailCodeResult = "suppressed"
	EmailCodeUnsent     EmailCodeResult = "unsent"
)

// emailProvider is the name ListProviders answers where codes are mailed.
const emailProvider = "email"

// WithEmailSignUp mails codes, and refuses a new account with a username
// as 409 email_required. Without it a code is refused as 409
// mail_unconfigured.
func (s *Server) WithEmailSignUp(e EmailSignUp) *Server {
	s.emailSignUp = &e
	return s
}

const (
	// emailCodeMailTimeout bounds the mail service's part of the request
	// for a code.
	emailCodeMailTimeout = 20 * time.Second
	// changeMailTimeout bounds it for a mail that tells of a change that is
	// made already.
	changeMailTimeout = 5 * time.Second
)

// RequestEmailCode mails a code to an address. It reads nothing of
// whether the address has an account, so neither the answer nor the time
// it takes says.
func (s *Server) RequestEmailCode(w http.ResponseWriter, r *http.Request) {
	var body apigen.EmailCodeRequest
	if err := decodeCredentials(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if s.emailSignUp == nil {
		writeError(w, authn.ErrEmailCodeUnconfigured)
		return
	}
	address, err := mail.ParseAddress(body.Email)
	if err != nil {
		writeError(w, err)
		return
	}
	// The app keeps no cookie and sends the token in the body.
	held := browserToken(r)
	if body.Known != nil {
		held = *body.Known
	}
	_, known := s.knownToken(r.Context(), held, authn.EmailSignIn(address))
	asked, err := authn.NewEmailCodeRequest(address, s.cfg.Proxies.clientOf(r), known)
	if err != nil {
		writeError(w, err)
		return
	}
	at := time.Now().UTC()
	if err := s.emailSignUp.Codes.Issue(r.Context(), asked); err != nil {
		if errors.Is(err, authn.ErrEmailCodeRateLimited) {
			s.emailSignUp.Asked(EmailCodeLimited)
		}
		writeError(w, err)
		return
	}
	if err := s.mailCode(r, asked, at); err != nil {
		s.abandonCode(r, asked.Flow)
		writeError(w, err)
		return
	}
	s.emailSignUp.Asked(EmailCodeSent)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusAccepted, apigen.EmailCodeSent{Flow: string(asked.Flow), ExpiresAt: at.Add(authn.EmailCodeTTL)})
}

// mailCode mails asked's code, unless its address is one nothing is sent
// to again.
func (s *Server) mailCode(r *http.Request, asked authn.EmailCodeRequest, at time.Time) error {
	suppressed, err := s.emailSignUp.Suppressions.Suppressed(r.Context(), mail.HashOf(asked.Address))
	if err != nil {
		return err
	}
	if suppressed {
		s.emailSignUp.Asked(EmailCodeSuppressed)
		return authn.ErrEmailCodeSuppressed
	}
	m, err := codeMessage(asked.Address, asked.Code, at)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), emailCodeMailTimeout)
	defer cancel()
	if err := s.emailSignUp.Sender.Send(ctx, m); err != nil {
		slog.WarnContext(ctx, "code mail not sent", slog.String("error", err.Error()))
		s.emailSignUp.Asked(EmailCodeUnsent)
		return authn.ErrEmailCodeUnsent
	}
	return nil
}

func (s *Server) abandonCode(r *http.Request, flow authn.EmailFlow) {
	ctx := context.WithoutCancel(r.Context())
	if err := s.emailSignUp.Codes.Abandon(ctx, flow); err != nil {
		slog.WarnContext(ctx, "unsent code not ended", slog.String("error", err.Error()))
	}
}

// VerifyEmailCode makes the account of an address, or replaces the
// password of the one there is, for whoever holds the code mailed to it,
// and signs them in. What the request says by itself is refused before a
// try is spent.
func (s *Server) VerifyEmailCode(w http.ResponseWriter, r *http.Request) {
	var body apigen.EmailCodeVerification
	if err := decodeCredentials(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if s.emailSignUp == nil {
		writeError(w, authn.ErrEmailCodeUnconfigured)
		return
	}
	if s.signIns == nil {
		writeError(w, errSignInsUnconfigured)
		return
	}
	v, err := readVerification(body)
	if err != nil {
		writeError(w, err)
		return
	}
	token, err := authn.NewToken()
	if err != nil {
		writeError(w, err)
		return
	}
	u, err := s.useCode(r, v, body.Code, func(g grn.GRN) authn.Opening {
		return authn.OpenBrowser(token, s.newSession(g, authn.SignInEmail))
	})
	if err != nil {
		writeError(w, err)
		return
	}
	identify(r, u)
	if err := s.signBrowserIn(w, r, token); err != nil {
		writeError(w, err)
		return
	}
	s.keepBrowser(w, r, authn.EmailSignIn(v.address))
	s.keepAddress(w, r, token, v.address.Mailbox())
	status := http.StatusCreated
	if v.nickname == "" {
		status = http.StatusOK
		s.tellPasswordReset(r, v.address)
	}
	writeJSON(w, status, apigen.User{Grn: u.GRN.String(), Nickname: u.Nickname})
}

// useCode spends a try on code and, where it is right, makes v's account
// or replaces its password, with the session open answers.
func (s *Server) useCode(r *http.Request, v verification, code string,
	open func(grn.GRN) authn.Opening) (*user.User, error) {
	if err := s.emailSignUp.Codes.Try(r.Context(), v.flow, v.address, authn.ParseEmailCode(code)); err != nil {
		return nil, err
	}
	do := s.signUpWithEmail
	if v.nickname == "" {
		do = s.resetPassword
	}
	u, err := do(r.Context(), v, open)
	var elsewhere *authn.ErrAccountElsewhere
	if err != nil && (errors.As(err, &elsewhere) || errors.Is(err, authn.ErrAccountExists) || errors.Is(err, authn.ErrAccountAbsent) ||
		errors.Is(err, authn.ErrAddressAddedRecently) || errors.Is(err, user.ErrAccountErasing)) {
		s.giveBackTry(r, v.flow)
	}
	return u, err
}

// verification is a request to use a code, read.
type verification struct {
	address  mail.Address
	flow     authn.EmailFlow
	password authn.Password
	// nickname names the account to make, and is empty where the password
	// of the one there is is replaced.
	nickname string
	// separate says the person wants an account of its own though others
	// have the address.
	separate bool
}

func readVerification(body apigen.EmailCodeVerification) (verification, error) {
	v := verification{flow: authn.EmailFlow(body.Flow), password: authn.Password(body.Password),
		separate: body.Separate != nil && *body.Separate}
	var err error
	if v.address, err = mail.ParseAddress(body.Email); err != nil {
		return v, err
	}
	if err := authn.CheckNewPassword(v.password); err != nil {
		return v, err
	}
	if body.Nickname == nil {
		return v, nil
	}
	if v.nickname, err = user.ParseNickname(*body.Nickname); err != nil {
		return v, err
	}
	if body.AgeConfirmed == nil || !*body.AgeConfirmed {
		return v, authn.ErrAgeUnconfirmed
	}
	return v, nil
}

// elsewhere refuses v with *authn.ErrAccountElsewhere where accounts that
// are signed in to another way have its address. Its code was right, so
// its person is told how.
func (s *Server) elsewhere(ctx context.Context, v verification) error {
	kinds, err := s.signIns.KindsOf(ctx, mail.HashOf(v.address))
	if err != nil || len(kinds) == 0 {
		return err
	}
	return &authn.ErrAccountElsewhere{Kinds: kinds}
}

// signUpWithEmail makes v's account and the session of open, or answers
// authn.ErrAccountExists, or *authn.ErrAccountElsewhere. The address is
// verified, so an invitation mailed to it admits the account.
func (s *Server) signUpWithEmail(ctx context.Context, v verification,
	open func(grn.GRN) authn.Opening) (*user.User, error) {
	signIn := authn.EmailSignIn(v.address)
	// Looked for before the verifier is derived, so an answer that changes
	// nothing costs no hash.
	if _, err := s.accountToOpen(ctx, signIn); !errors.Is(err, authn.ErrSignInNotFound) {
		if err == nil {
			err = authn.ErrAccountExists
		}
		return nil, err
	}
	if !v.separate {
		if err := s.elsewhere(ctx, v); err != nil {
			return nil, err
		}
	}
	verifier, err := authn.NewVerifier(v.password)
	if err != nil {
		return nil, err
	}
	g, err := user.NewGRN()
	if err != nil {
		return nil, err
	}
	u, verified := user.New(g, v.nickname), authn.VerifiedAddress{Hash: mail.HashOf(v.address), Vouched: true}
	err = s.emailSignUp.Codes.SignUp(ctx, v.flow, v.address,
		authn.Account{User: u, SignIn: signIn, Verifier: verifier, Address: &verified}, open(g))
	if errors.Is(err, authn.ErrSignInTaken) {
		return nil, authn.ErrAccountExists
	}
	return u, err
}

// resetPassword replaces the password of the account v's address has and
// makes the session of open, or answers authn.ErrAccountAbsent, or
// *authn.ErrAccountElsewhere where the accounts that have the address have
// no password for it, or authn.ErrAddressAddedRecently.
func (s *Server) resetPassword(ctx context.Context, v verification,
	open func(grn.GRN) authn.Opening) (*user.User, error) {
	u, err := s.accountToOpen(ctx, authn.EmailSignIn(v.address))
	if errors.Is(err, authn.ErrSignInNotFound) {
		if err := s.elsewhere(ctx, v); err != nil {
			return nil, err
		}
		return nil, authn.ErrAccountAbsent
	}
	if err != nil {
		return nil, err
	}
	// Before the verifier is derived, as in signUpWithEmail. Reset decides.
	ways, err := s.signIns.List(ctx, u.GRN)
	if err != nil {
		return nil, err
	}
	if err := authn.CheckReset(ways, time.Now()); err != nil {
		return nil, err
	}
	fresh, err := authn.NewVerifier(v.password)
	if err != nil {
		return nil, err
	}
	return u, s.emailSignUp.Codes.Reset(ctx, v.flow, v.address, fresh, open(u.GRN))
}

// accountToOpen answers the account signIn leads to, or
// authn.ErrSignInNotFound, or user.ErrAccountErasing where its erasing has
// begun.
func (s *Server) accountToOpen(ctx context.Context, signIn authn.SignIn) (*user.User, error) {
	g, err := s.signIns.Find(ctx, signIn)
	if err != nil {
		return nil, err
	}
	u, err := s.users.Get(ctx, g)
	if err == nil && u.Deletion.Started() {
		err = user.ErrAccountErasing
	}
	return u, err
}

func (s *Server) giveBackTry(r *http.Request, flow authn.EmailFlow) {
	ctx := context.WithoutCancel(r.Context())
	if err := s.emailSignUp.Codes.GiveBack(ctx, flow); err != nil {
		slog.WarnContext(ctx, "try of a right code not given back", slog.String("error", err.Error()))
	}
}

// tellPasswordReset mails address that its account's password was
// replaced.
func (s *Server) tellPasswordReset(r *http.Request, address mail.Address) {
	s.tellByMail(r, address, func(at time.Time) (mail.Message, error) { return passwordResetMessage(address, at) })
}

// tellByMail mails address of a change that was made just now, which
// stands whether or not the mail goes. An address nothing is sent to again
// is not mailed.
func (s *Server) tellByMail(r *http.Request, address mail.Address, message func(at time.Time) (mail.Message, error)) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), changeMailTimeout)
	defer cancel()
	err := func() error {
		suppressed, err := s.emailSignUp.Suppressions.Suppressed(ctx, mail.HashOf(address))
		if err != nil || suppressed {
			return err
		}
		m, err := message(time.Now().UTC())
		if err != nil {
			return err
		}
		return s.emailSignUp.Sender.Send(ctx, m)
	}()
	if err != nil {
		slog.WarnContext(ctx, "mail of an account's change not sent", slog.String("error", err.Error()))
	}
}
