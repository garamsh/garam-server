package authn

import "github.com/garamsh/garam/lib/grn"

// Opening is the session a sign-in stores: a browser's, or a device's in
// garam's own app (ADR-0452). Exactly one of Browser and Device is set.
type Opening struct {
	User    grn.GRN
	Browser *BrowserOpening
	Device  *DeviceOpening
}

// BrowserOpening is a session held by the cookie Token.
type BrowserOpening struct {
	Token   string
	Session *Session
}

// DeviceOpening is a session of the CLI's kind bound to Key, holding
// Tokens, for the native client named Client.
type DeviceOpening struct {
	// SignedInBy is as Session has it.
	SignedInBy SignInKind
	Client     string
	Key        string
	// Name is what the device calls itself, empty where it said nothing.
	Name   string
	Tokens CLITokens
}

// OpenBrowser is the browser session s, held by token.
func OpenBrowser(token string, s *Session) Opening {
	return Opening{User: s.User, Browser: &BrowserOpening{Token: token, Session: s}}
}
