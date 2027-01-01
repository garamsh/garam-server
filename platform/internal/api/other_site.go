package api

import (
	"net/http"

	"github.com/garamsh/garam-server/platform/internal/mail/sns"
	"github.com/garamsh/garam/lib/errorx"
)

// ReasonOtherSite is the code a request refused for where it came from
// carries.
const ReasonOtherSite = "other_site"

// errOtherSite refuses a request a page of another site made.
var errOtherSite = errorx.NewWithReason(errorx.KindPermissionDenied,
	errorx.Reason{Code: ReasonOtherSite}, "the request came from another site")

// crossSiteWrites are the routes a sender elsewhere posts to and that
// read no session: the start of a sign-in, Apple's sign-in callback, the
// mail service's events, Slack's, a webhook and the token endpoint.
var crossSiteWrites = []string{
	"POST /v1/auth/login/{provider}",
	"POST /v1/auth/callback/{provider}",
	sns.Route,
	SlackEventsRoute,
	"POST /v1/webhooks/{webhook}",
	"POST /oauth/token",
}

var (
	// ownOrigin judges every route, and originCheck all but crossSiteWrites.
	ownOrigin   = http.NewCrossOriginProtection()
	originCheck = func() *http.CrossOriginProtection {
		p := http.NewCrossOriginProtection()
		for _, pattern := range crossSiteWrites {
			p.AddInsecureBypassPattern(pattern)
		}
		return p
	}()
)

// RefuseOtherSites answers next with every write a session cookie
// authenticates taken from the same origin alone (ADR-0435). It wraps
// the whole listener, so a route is held to it by being added. A
// request read by its Authorization header carries no cookie's
// authority (ADR-0120) and passes.
func RefuseOtherSites(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, bearer, ok := presentedSession(r); ok && !bearer && fromOtherSite(r) {
			writeError(w, errOtherSite)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// fromOtherSite reports whether r is an unsafe request a page of
// another origin made. A browser that sends no Sec-Fetch-Site is judged
// by Origin against the host it asked, which behind a web app's proxy
// is X-Forwarded-Host: a page of another origin cannot set that header
// without a preflight, and none is answered.
func fromOtherSite(r *http.Request) bool { return originCheck.Check(asAsked(r)) != nil }

// fromOwnPage reports whether a page of this origin made r and says so, on
// a route of crossSiteWrites too.
func fromOwnPage(r *http.Request) bool {
	return r.Header.Get("Origin") != "" && ownOrigin.Check(asAsked(r)) == nil
}

// asAsked is r with the host its browser asked.
func asAsked(r *http.Request) *http.Request {
	if forwarded := r.Header.Get("X-Forwarded-Host"); forwarded != "" && r.Header.Get("Sec-Fetch-Site") == "" {
		asked := r.Clone(r.Context())
		asked.Host = forwarded
		return asked
	}
	return r
}
