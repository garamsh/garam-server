package api

import (
	"strings"
	"unicode/utf8"
)

// maxReturnPath bounds a return path in UTF-8 bytes, the measure the
// apps' own rule and the oauth_states column check use.
const maxReturnPath = 2048

// authorizePrefix is what an authorization request of the issuer
// starts with on the site, which the site's sign-in continues to
// (garam ADR 0340): its endpoint under /api, with a query.
const authorizePrefix = "/api/oauth/authorize?"

// methodsPage is the site's page of a person's ways to sign in, where a
// login that proves one to add lands (garam ADR-0462).
const methodsPage = "/sign-in-methods"

// defaultReturnPath is where a sign-in lands without a return path.
const defaultReturnPath = "/console"

// safeReturnPath answers path where a sign-in may land on it: the
// console or a path below it, or an authorization request of the
// issuer, or methodsPage; valid UTF-8 of at most maxReturnPath bytes, with no
// backslash a browser reads as a slash, no control character a browser
// drops, and no dot segment a browser resolves — any of which can carry
// a path to another origin. It is the rule garam's
// `lib/platform-sdk-ts/src/return-path.ts` applies to the password
// sign-in as `safeLandingPath`, held here for the provider sign-in,
// whose redirect this process writes; garam's
// `api/return-path-vectors.json`, read at the version go.mod pins, is
// the table both are tested against.
func safeReturnPath(path string) (string, bool) {
	if len(path) > maxReturnPath || !utf8.ValidString(path) {
		return "", false
	}
	if path != defaultReturnPath && !strings.HasPrefix(path, defaultReturnPath+"/") &&
		!strings.HasPrefix(path, authorizePrefix) &&
		path != methodsPage && !strings.HasPrefix(path, methodsPage+"?") {
		return "", false
	}
	if strings.ContainsFunc(path, func(r rune) bool {
		return r == '\\' || r < 0x20 || r == 0x7f
	}) {
		return "", false
	}
	if hasDotSegment(path) {
		return "", false
	}
	return path, true
}

// loginDestination is where on the site a provider sign-in lands,
// given the return path the form carried: the path where the rule
// takes it, and otherwise the console, or methodsPage for a login that
// proves a way to add.
func loginDestination(next string, add bool) string {
	if path, ok := safeReturnPath(next); ok {
		return path
	}
	if add {
		return methodsPage
	}
	return defaultReturnPath
}

// hasDotSegment reports whether p holds a `.` or `..` segment before
// its query, written plainly or percent-encoded, as a browser's URL
// parser resolves both (WHATWG URL §4.4). A fragment counts as path:
// http.Redirect cleans everything before the `?`, so `#/../..` there
// would walk the Location off the app.
func hasDotSegment(p string) bool {
	if i := strings.IndexByte(p, '?'); i >= 0 {
		p = p[:i]
	}
	for _, segment := range strings.Split(p, "/") {
		switch strings.ReplaceAll(strings.ToLower(segment), "%2e", ".") {
		case ".", "..":
			return true
		}
	}
	return false
}
