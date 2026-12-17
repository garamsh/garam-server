package api

import (
	"strings"
	"unicode/utf8"
)

// maxReturnPath bounds a return path in UTF-8 bytes, the measure the
// apps' own rule and the oauth_states column check use.
const maxReturnPath = 2048

// The apps the site hands a sign-in to (ADR-0135), as the login form
// names them. A form naming none is the console's.
const appConsole = "console"

// safeReturnPath answers path where it is one a login for app may land
// on: an absolute path with no host, inside the console for the
// console, valid UTF-8 of at most maxReturnPath bytes, with no
// backslash a browser reads as a slash, no control character a browser
// drops, and no dot segment a browser resolves — any of which can carry
// a path off its app or to another origin. It is the rule
// garam's `lib/platform-sdk-ts/src/return-path.ts` applies to the
// password sign-in, held here for the provider sign-in, whose redirect
// this process writes; garam's `api/return-path-vectors.json`, read at
// the version go.mod pins, is the table both are tested against.
func safeReturnPath(app, path string) (string, bool) {
	if len(path) > maxReturnPath || !utf8.ValidString(path) {
		return "", false
	}
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return "", false
	}
	switch app {
	case appConsole:
		if path != "/console" && !strings.HasPrefix(path, "/console/") {
			return "", false
		}
	default:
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

// loginDestination is where on the site a provider sign-in for app
// lands, given the return path the form carried, and false for an app
// not on the list. The console's is the path itself, which the site
// sends on to the console. A path the rule drops lands on the app's
// default.
func loginDestination(app, next string) (string, bool) {
	if app != appConsole {
		return "", false
	}
	if path, ok := safeReturnPath(app, next); ok {
		return path, true
	}
	return defaultReturnPath, true
}

// defaultReturnPath is where a sign-in lands without a return path.
const defaultReturnPath = "/console"

// safeDestination answers stored where it is a destination
// loginDestination writes, so a row written by anything else cannot
// redirect off the apps: a console path.
func safeDestination(stored string) (string, bool) {
	return safeReturnPath(appConsole, stored)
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
