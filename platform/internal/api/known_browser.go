package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/garamsh/garam-server/platform/internal/authn"
)

// browserCookie keeps the token a browser is known by. It outlives the
// session and signing out, and opens nothing (garam ADR-0421 decision 12).
const browserCookie = "garam_known"

// WithKnownBrowsers counts wrong passwords and codes from a browser its
// person signed in on apart from a stranger's. Without it no browser is
// known.
func (s *Server) WithKnownBrowsers(store authn.KnownBrowserStore) *Server {
	s.knownBrowsers = store
	return s
}

// knownBrowser answers what the browser r came from is counted by where it
// is known for signIn. A store that does not answer leaves it a stranger's.
func (s *Server) knownBrowser(r *http.Request, signIn authn.SignIn) (string, bool) {
	return s.knownToken(r.Context(), browserToken(r), signIn)
}

// browserToken is what the browser r came from holds to be known by.
func browserToken(r *http.Request) string {
	cookie, err := r.Cookie(browserCookie)
	if err != nil {
		return ""
	}
	return cookie.Value
}

// knownToken answers token where it is known for signIn.
func (s *Server) knownToken(ctx context.Context, token string, signIn authn.SignIn) (string, bool) {
	if s.knownBrowsers == nil || token == "" {
		return "", false
	}
	known, err := s.knownBrowsers.Known(ctx, token, signIn)
	if err != nil {
		slog.WarnContext(ctx, "known browser not read", slog.String("error", err.Error()))
		return "", false
	}
	return token, known
}

// keepBrowser makes the browser r came from known for signIn, on a sign-in
// that succeeded. One known for it already keeps its token, and any other
// is given a new one, so a token a stranger planted is never made known.
func (s *Server) keepBrowser(w http.ResponseWriter, r *http.Request, signIn authn.SignIn) {
	if token := s.keepToken(r.Context(), browserToken(r), signIn); token != "" {
		s.setCookie(w, browserCookie, token, authn.KnownBrowserTTL)
	}
}

// keepToken makes the holder of token known for signIn and answers what
// it is to hold from now on, empty where nothing was kept.
func (s *Server) keepToken(ctx context.Context, held string, signIn authn.SignIn) string {
	if s.knownBrowsers == nil {
		return ""
	}
	token, known := s.knownToken(ctx, held, signIn)
	var err error
	if !known {
		token, err = authn.NewToken()
	}
	if err == nil {
		err = s.knownBrowsers.Keep(ctx, token, signIn)
	}
	if err != nil {
		slog.WarnContext(ctx, "browser not kept as known", slog.String("error", err.Error()))
		return ""
	}
	return token
}
