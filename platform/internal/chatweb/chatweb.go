// Package chatweb is the server of the chat's origin (ADR-0460): it
// serves the chat's built files, signs a browser in as the issuer's
// client of that origin and forwards to the API the routes a chat
// session reads, and no other. It keeps no state of its own.
package chatweb

import (
	"context"
	"io/fs"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/garamsh/garam/lib/errorx"
)

// The paths of the origin that are not files.
const (
	signInPath   = "/auth/sign-in"
	callbackPath = "/auth/callback"
	// SignOutPath is where a sign-out elsewhere sends the browser.
	SignOutPath = "/auth/sign-out"
)

// apiTimeout bounds each call this server makes for itself. A forwarded
// request has no bound here: a stream stays open.
const apiTimeout = 10 * time.Second

// Config is what a deployment gives the server.
type Config struct {
	// Origin is the origin browsers reach this server at, over https
	// but on the loopback host of a local stack.
	Origin *url.URL
	// API is where the API and the issuer are called.
	API *url.URL
	// ClientID is the issuer's registration of this origin, a client
	// of kind chat.
	ClientID string
	// SignInURL is where a browser is sent after a sign-out, and
	// after a sign-in that did not hold.
	SignInURL *url.URL
	// Files is the chat's build.
	Files fs.FS
	// Wrap is put around each route's handler, inside the mux, where
	// the request carries the pattern that names it.
	Wrap func(http.Handler) http.Handler
}

type server struct {
	cfg    Config
	origin string
	client *http.Client
	keys   oidc.KeySet
}

// New answers the origin's handler.
func New(cfg Config) (http.Handler, error) {
	if cfg.Origin == nil || cfg.API == nil || cfg.SignInURL == nil || cfg.Files == nil || cfg.ClientID == "" {
		return nil, errorx.New(errorx.KindInvalidArgument, "the chat server needs its origin, the API, a client id, a sign-in address and files")
	}
	// The cookies are Secure and __Host-, which a browser keeps from
	// plain http on no host but the loopback.
	if cfg.Origin.Scheme != "https" && (cfg.Origin.Scheme != "http" || !loopback(cfg.Origin.Hostname())) {
		return nil, errorx.New(errorx.KindInvalidArgument, "the chat's origin is https")
	}
	client := &http.Client{Timeout: apiTimeout}
	s := &server{
		cfg:    cfg,
		origin: cfg.Origin.Scheme + "://" + strings.ToLower(cfg.Origin.Host),
		client: client,
		keys: oidc.NewRemoteKeySet(oidc.ClientContext(context.Background(), client),
			cfg.API.JoinPath("/oauth/jwks").String()),
	}
	return securityHeaders(s.routes()), nil
}

func loopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func (s *server) routes() *http.ServeMux {
	wrap := s.cfg.Wrap
	if wrap == nil {
		wrap = func(h http.Handler) http.Handler { return h }
	}
	mux := http.NewServeMux()
	handle := func(pattern string, h http.Handler) { mux.Handle(pattern, wrap(h)) }
	handle("GET "+signInPath, http.HandlerFunc(s.signIn))
	handle("GET "+callbackPath, http.HandlerFunc(s.callback))
	handle("GET "+SignOutPath, http.HandlerFunc(s.signOut))
	for _, path := range privacyPaths {
		handle("GET "+path, s.privacy(path))
	}
	forward := s.forward()
	for _, pattern := range forwarded {
		handle(pattern, forward)
	}
	handle("/", s.files())
	return mux
}
