package api

import (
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
	cookie, err := r.Cookie(browserCookie)
	if s.knownBrowsers == nil || err != nil || cookie.Value == "" {
		return "", false
	}
	known, err := s.knownBrowsers.Known(r.Context(), cookie.Value, signIn)
	if err != nil {
		slog.WarnContext(r.Context(), "known browser not read", slog.String("error", err.Error()))
		return "", false
	}
	return cookie.Value, known
}

// keepBrowser makes the browser r came from known for signIn, on a sign-in
// that succeeded. One known for it already keeps its token, and any other
// is given a new one, so a token a stranger planted is never made known.
func (s *Server) keepBrowser(w http.ResponseWriter, r *http.Request, signIn authn.SignIn) {
	if s.knownBrowsers == nil {
		return
	}
	token, known := s.knownBrowser(r, signIn)
	var err error
	if !known {
		token, err = authn.NewToken()
	}
	if err == nil {
		err = s.knownBrowsers.Keep(r.Context(), token, signIn)
	}
	if err != nil {
		slog.WarnContext(r.Context(), "browser not kept as known", slog.String("error", err.Error()))
		return
	}
	s.setCookie(w, browserCookie, token, authn.KnownBrowserTTL)
}
