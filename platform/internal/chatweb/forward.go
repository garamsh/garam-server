package chatweb

import (
	"log/slog"
	"net/http"
	"net/http/httputil"
	"strings"
)

// sessionCookie holds the chat session's token. The API reads no cookie
// of this origin: the token reaches it as a bearer.
const sessionCookie = "__Host-garam_chat"

// forwarded is every route a browser reaches the API by here: those of
// a person's devices and the leavings, the person's own record and the
// sign-out. A route the API gains is reached only once it is named.
var forwarded = []string{
	"GET /v1/me",
	logoutRoute,
	"/v1/me/remote",
	"/v1/me/remote/",
	"/v1/remote/leavings",
	"/v1/remote/leavings/",
}

const logoutRoute = "POST /v1/auth/logout"

// The headers of a browser's request the API is sent. No cookie,
// authorization or origin of the browser's is one.
var requestHeaders = []string{
	"Accept", "Accept-Language", "Content-Type", "Last-Event-Id", "User-Agent", "X-Forwarded-For",
}

// maxBody bounds a forwarded request's body, as the API bounds it.
const maxBody = 1 << 20

func (s *server) forward() http.Handler {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(s.cfg.API)
			p.Out.Header = http.Header{}
			for _, name := range requestHeaders {
				if values := p.In.Header.Values(name); len(values) > 0 {
					p.Out.Header[name] = values
				}
			}
			// The address this server was reached from, after the
			// chain it was told of, which the API reads from its
			// trusted proxies on.
			p.SetXForwarded()
			if cookie, err := p.In.Cookie(sessionCookie); err == nil {
				p.Out.Header.Set("Authorization", "Bearer "+cookie.Value)
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			// The origin's answers carry its own policy and set its
			// own cookies.
			for name := range resp.Header {
				if _, ours := policy[name]; ours || name == "Set-Cookie" ||
					strings.HasPrefix(name, "Access-Control-") {
					resp.Header.Del(name)
				}
			}
			resp.Header.Set("Cache-Control", "no-store")
			// The page's own sign-out leaves the browser as one from
			// another screen does, also where the session had ended
			// already: the person asked to be out.
			if resp.Request.Pattern == logoutRoute &&
				(resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusUnauthorized) {
				signOutBrowser(resp.Header)
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			// The route, never the path, which names a device.
			slog.WarnContext(r.Context(), "request not forwarded",
				slog.String("operation", r.Pattern), slog.String("error", err.Error()))
			w.WriteHeader(http.StatusBadGateway)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.fromHere(r) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		// An escaped separator would name one path here and may name
		// another to whatever reads it next.
		if r.URL.EscapedPath() != r.URL.Path {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		proxy.ServeHTTP(w, r)
	})
}

// fromHere says whether the browser tells that r comes from this
// origin's own pages, by Sec-Fetch-Site, or by Origin where it sends
// none.
func (s *server) fromHere(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin"
	}
	return r.Header.Get("Origin") == s.origin
}
