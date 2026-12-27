package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The codes a refused proof carries, RFC 9449's.
const (
	ReasonUseDPoPNonce     = "use_dpop_nonce"
	ReasonInvalidDPoPProof = "invalid_dpop_proof"
)

var (
	errBrowserSignIn   = errorx.New(errorx.KindPermissionDenied, "a browser does not sign in here")
	errNotInApp        = errorx.New(errorx.KindPermissionDenied, "this client does not sign in here")
	errOneCredential   = errorx.New(errorx.KindInvalidArgument, "exactly one credential is sent")
	errBadDeviceName   = errorx.New(errorx.KindInvalidArgument, "deviceName is 1 to 100 characters")
	errAppNoSuchSignIn = errorx.New(errorx.KindNotFound, "this garam has no such sign-in")
	errUseDPoPNonce    = errorx.NewWithReason(errorx.KindInvalidArgument,
		errorx.Reason{Code: ReasonUseDPoPNonce}, "retry with the nonce in DPoP-Nonce")
	errInvalidDPoPProof = errorx.NewWithReason(errorx.KindInvalidArgument,
		errorx.Reason{Code: ReasonInvalidDPoPProof}, "the DPoP proof is invalid")
)

// WithAppTokens takes the ID tokens of t's provider at the app's sign-in.
// A provider none was given for is not found there.
func (s *Server) WithAppTokens(t *authn.AppTokens) *Server {
	if s.appTokens == nil {
		s.appTokens = map[string]*authn.AppTokens{}
	}
	s.appTokens[t.Provider()] = t
	return s
}

// appSignIn is one app's sign-in being answered.
type appSignIn struct {
	// device is the session to open, its key the proof's.
	device authn.DeviceOpening
	known  string
}

// signedInApp is who signed in, and how the sign-in is known again.
type signedInApp struct {
	user  *user.User
	known string
}

// CreateAppSession checks one credential from garam's own app and opens a
// device session bound to the key of the request's proof (ADR-0452). No
// cookie is read or set, so a page of any site is refused outright.
func (s *Server) CreateAppSession(w http.ResponseWriter, r *http.Request, params apigen.CreateAppSessionParams) {
	if s.issuer == nil {
		http.NotFound(w, r)
		return
	}
	if fromBrowser(r) {
		writeError(w, errBrowserSignIn)
		return
	}
	var body apigen.AppSessionRequest
	if err := decodeCredentials(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if !s.issuer.SignsInApp(body.Client) {
		writeError(w, errNotInApp)
		return
	}
	key, err := s.issuer.ProveApp(r.Context(), params.DPoP)
	switch {
	case errors.Is(err, dpop.ErrNonceRequired):
		nonce, nonceErr := s.issuer.Nonce(r.Context())
		if nonceErr != nil {
			writeError(w, nonceErr)
			return
		}
		w.Header().Set(dpop.NonceHeader, nonce)
		writeError(w, errUseDPoPNonce)
		return
	case errors.Is(err, dpop.ErrProofInvalid):
		writeError(w, errInvalidDPoPProof)
		return
	case err != nil:
		writeError(w, err)
		return
	}
	name, ok := identity.DeviceName(body.DeviceName)
	if !ok || name == "" {
		writeError(w, errBadDeviceName)
		return
	}
	tokens, err := authn.NewDeviceTokens(time.Now())
	if err != nil {
		writeError(w, err)
		return
	}
	in := appSignIn{device: authn.DeviceOpening{Client: body.Client, Key: key, Name: name, Tokens: tokens}}
	if body.Known != nil {
		in.known = *body.Known
	}
	signed, err := s.signInApp(r, in, body)
	if err != nil {
		writeError(w, err)
		return
	}
	identify(r, signed.user)
	answer := apigen.AppSession{
		AccessToken:  tokens.Access,
		RefreshToken: tokens.Refresh,
		TokenType:    "Bearer",
		ExpiresIn:    int(authn.CLIAccessTTL / time.Second),
	}
	if signed.known != "" {
		answer.Known = &signed.known
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, answer)
}

// fromBrowser reports whether a page sent r: a browser names where a
// request came from, and garam's app names nothing.
func fromBrowser(r *http.Request) bool {
	for name := range r.Header {
		if name == "Origin" || strings.HasPrefix(name, "Sec-Fetch-") {
			return true
		}
	}
	return false
}

func (s *Server) signInApp(r *http.Request, in appSignIn, body apigen.AppSessionRequest) (signedInApp, error) {
	sent := 0
	for _, given := range []bool{body.Password != nil, body.Register != nil, body.EmailCode != nil,
		body.Google != nil, body.Apple != nil} {
		if given {
			sent++
		}
	}
	switch {
	case sent != 1:
		return signedInApp{}, errOneCredential
	case body.Password != nil:
		return s.appPassword(r, in, *body.Password)
	case body.Register != nil:
		return s.appRegister(r, in, *body.Register)
	case body.EmailCode != nil:
		return s.appEmailCode(r, in, *body.EmailCode)
	case body.Google != nil:
		return s.appProvider(r, in, "google", body.Google.IdToken, "",
			agreedOf(body.Google.AgeConfirmed, body.Google.Separate))
	default:
		name := ""
		if body.Apple.Nickname != nil {
			name = authn.CleanNickname(*body.Apple.Nickname)
		}
		return s.appProvider(r, in, "apple", body.Apple.IdToken, name,
			agreedOf(body.Apple.AgeConfirmed, body.Apple.Separate))
	}
}

func (s *Server) appPassword(r *http.Request, in appSignIn, body apigen.PasswordLogin) (signedInApp, error) {
	checked, err := s.verifyPassword(r, in.known, body.Username, authn.Password(body.Password))
	if err != nil {
		return signedInApp{}, err
	}
	in.device.SignedInBy = checked.signIn.Kind
	if err := s.sessions.CreateDeviceByPassword(r.Context(), checked.user.GRN, in.device, checked.held); err != nil {
		return signedInApp{}, err
	}
	return signedInApp{user: checked.user, known: s.keepToken(r.Context(), in.known, checked.signIn)}, nil
}

func (s *Server) appRegister(r *http.Request, in appSignIn, body apigen.AppSessionRegistration) (signedInApp, error) {
	web := apigen.PasswordRegistration{Username: body.Username, Password: body.Password, AgeConfirmed: body.AgeConfirmed}
	signIn, err := s.checkRegistration(web)
	if err != nil {
		return signedInApp{}, err
	}
	u, err := s.signUpOpen(r, signIn, web)
	if err != nil {
		return signedInApp{}, err
	}
	in.device.SignedInBy = signIn.Kind
	if err := s.sessions.CreateDevice(r.Context(), u.GRN, in.device); err != nil {
		return signedInApp{}, err
	}
	return signedInApp{user: u, known: s.keepToken(r.Context(), in.known, signIn)}, nil
}

func (s *Server) appEmailCode(r *http.Request, in appSignIn, body apigen.EmailCodeVerification) (signedInApp, error) {
	if s.emailSignUp == nil {
		return signedInApp{}, authn.ErrEmailCodeUnconfigured
	}
	if s.signIns == nil {
		return signedInApp{}, errSignInsUnconfigured
	}
	v, err := readVerification(body)
	if err != nil {
		return signedInApp{}, err
	}
	in.device.SignedInBy = authn.SignInEmail
	u, err := s.useCode(r, v, body.Code, func(g grn.GRN) authn.Opening {
		return authn.Opening{User: g, Device: &in.device}
	})
	if err != nil {
		return signedInApp{}, err
	}
	if v.nickname == "" {
		s.tellPasswordReset(r, v.address)
	}
	return signedInApp{user: u, known: s.keepToken(r.Context(), in.known, authn.EmailSignIn(v.address))}, nil
}

func (s *Server) appProvider(r *http.Request, in appSignIn, provider, token, name string,
	agreed agreement) (signedInApp, error) {
	verifier, ok := s.appTokens[provider]
	if !ok {
		return signedInApp{}, errAppNoSuchSignIn
	}
	// Counted with the web's login starts, before anything is verified.
	if err := s.loginStarts.take(s.cfg.Proxies.clientOf(r)); err != nil {
		return signedInApp{}, err
	}
	who, err := verifier.Verify(r.Context(), token, authn.AppNonce(provider, in.device.Key))
	if err != nil {
		return signedInApp{}, err
	}
	if who.Nickname == "" {
		who.Nickname = name
	}
	signIn, err := providerSignIn(provider, who)
	if err != nil {
		return signedInApp{}, err
	}
	u, created, err := s.accountOf(r, signIn, who, agreed)
	if err != nil {
		return signedInApp{}, err
	}
	in.device.SignedInBy = signIn.Kind
	// Before the session is made: a wait that fails leaves none behind.
	if created {
		if err := s.awaitNewUser(r, u); err != nil {
			return signedInApp{}, err
		}
	}
	if err := s.sessions.CreateDevice(r.Context(), u.GRN, in.device); err != nil {
		return signedInApp{}, err
	}
	return signedInApp{user: u}, nil
}
