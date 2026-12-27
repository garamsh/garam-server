package chatweb

import "net/http"

// policy is what every answer of the origin carries (ADR-0460 decision
// 4). Nothing is allowed that is not named here.
var policy = map[string]string{
	"Content-Security-Policy": "default-src 'none'; script-src 'self'; style-src 'self'; " +
		"img-src 'self'; font-src 'self'; connect-src 'self'; " +
		"require-trusted-types-for 'script'; worker-src 'none'; frame-src 'none'; " +
		"frame-ancestors 'none'; form-action 'none'; base-uri 'none'",
	"Cross-Origin-Opener-Policy":   "same-origin",
	"Cross-Origin-Resource-Policy": "same-origin",
	"Integrity-Policy":             "blocked-destinations=(script)",
	"Referrer-Policy":              "no-referrer",
	"Strict-Transport-Security":    "max-age=31536000",
	"X-Content-Type-Options":       "nosniff",
}

// securityHeaders sets policy on every answer, a refusal and a path
// nothing serves among them.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for name, value := range policy {
			w.Header().Set(name, value)
		}
		next.ServeHTTP(w, r)
	})
}
