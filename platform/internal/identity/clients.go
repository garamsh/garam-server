package identity

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"github.com/garamsh/garam/lib/errorx"
)

// ClientKind says what a registered client is (garam ADR 0340).
type ClientKind string

const (
	// ClientWeb is an app with a server of its own: its redirect URIs
	// are https and match byte for byte, and the session a code opens
	// for it ends with the sign-in it came from.
	ClientWeb ClientKind = "web"
	// ClientNative is the desktop app: its redirect URIs are loopback
	// addresses that match on any port (RFC 8252 §7.3), and a code opens
	// it a session of the CLI's kind with a refresh token.
	ClientNative ClientKind = "native"
	// ClientChat is the server of the chat's origin (ADR-0460): a web
	// client whose session is of the chat's kind.
	ClientChat ClientKind = "chat"
)

// Client is one public client a deployment registered in
// GARAM_IDENTITY_CLIENTS. It has no secret: every client is public, and
// PKCE is what binds a code to the client that asked for it.
type Client struct {
	ID           string     `json:"id"`
	Kind         ClientKind `json:"kind"`
	RedirectURIs []string   `json:"redirectUris"`
	// InApp lets the client's own screens sign a person in (ADR-0452). A
	// native client's alone, which then needs no redirect URI.
	InApp bool `json:"inApp"`
}

// clientID is what a client's id may be: what fits in a URL's query
// and a token's `aud` without escaping, and is never a URL itself.
var clientID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

// ParseClients reads GARAM_IDENTITY_CLIENTS: a JSON list of clients,
// each an id, a kind and at least one redirect URI. It refuses a
// duplicate id, an unknown kind or field, and a redirect URI its
// kind cannot register, so a deployment learns at start what the
// authorization endpoint would otherwise refuse on every request.
func ParseClients(raw []byte) ([]Client, error) {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	var clients []Client
	if err := decoder.Decode(&clients); err != nil {
		return nil, errorx.Wrap(err, "clients: a JSON list of {id, kind, redirectUris}", errorx.KindInvalidArgument)
	}
	seen := map[string]bool{}
	for _, c := range clients {
		if !clientID.MatchString(c.ID) {
			return nil, errorx.New(errorx.KindInvalidArgument,
				"clients: an id is lowercase letters, digits and hyphens, starting with a letter")
		}
		if seen[c.ID] {
			return nil, errorx.New(errorx.KindInvalidArgument, "clients: "+c.ID+" is registered twice")
		}
		seen[c.ID] = true
		if c.Kind != ClientWeb && c.Kind != ClientNative && c.Kind != ClientChat {
			return nil, errorx.New(errorx.KindInvalidArgument, "clients: "+c.ID+"'s kind is web, native or chat")
		}
		if c.InApp && c.Kind != ClientNative {
			return nil, errorx.New(errorx.KindInvalidArgument, "clients: "+c.ID+" is inApp and not native")
		}
		if len(c.RedirectURIs) == 0 && !c.InApp {
			return nil, errorx.New(errorx.KindInvalidArgument, "clients: "+c.ID+" registers no redirect URI")
		}
		for _, uri := range c.RedirectURIs {
			if !registrable(c.Kind, uri) {
				return nil, errorx.New(errorx.KindInvalidArgument, "clients: "+c.ID+" cannot register "+uri+
					": a web client's is https (or http on a localhost name), a native client's http on 127.0.0.1 or [::1]")
			}
		}
	}
	return clients, nil
}

// registrable reports whether a client of kind may register uri: an
// absolute URL with a path and no user information or fragment; for a
// web client https, or http on a localhost name a development
// deployment serves; for a native client http on a loopback IP
// literal, never the name localhost (RFC 8252 §8.3).
func registrable(kind ClientKind, uri string) bool {
	u, err := url.Parse(uri)
	if err != nil || u.User != nil || u.Fragment != "" || u.Host == "" || u.Path == "" || u.Opaque != "" {
		return false
	}
	host := u.Hostname()
	switch kind {
	case ClientWeb, ClientChat:
		return u.Scheme == "https" || (u.Scheme == "http" && localhostName(host))
	case ClientNative:
		return u.Scheme == "http" && loopback(host)
	}
	return false
}

// localhostName reports whether host is localhost or a name under it,
// which RFC 6761 §6.3 has resolve to loopback: what a development
// stack serves on over http.
func localhostName(host string) bool {
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}

// loopback reports whether host is a loopback IP literal RFC 8252 §7.3
// names.
func loopback(host string) bool { return host == "127.0.0.1" || host == "::1" }

// allows reports whether redirect is one of the client's redirect URIs:
// byte for byte, or, for a native client, a registered loopback URI on
// any port.
func (c Client) allows(redirect string) bool {
	for _, registered := range c.RedirectURIs {
		if redirect == registered {
			return true
		}
		if c.Kind == ClientNative && samePortless(registered, redirect) {
			return true
		}
	}
	return false
}

// samePortless reports whether redirect is the loopback URI registered
// but for its port, which is all digits where present.
func samePortless(registered, redirect string) bool {
	r, err := url.Parse(registered)
	if err != nil {
		return false
	}
	u, err := url.Parse(redirect)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Fragment != "" || u.Opaque != "" ||
		!loopback(u.Hostname()) || u.Hostname() != r.Hostname() {
		return false
	}
	for _, d := range u.Port() {
		if d < '0' || d > '9' {
			return false
		}
	}
	return withoutPort(u) == withoutPort(r)
}

// withoutPort is u with its host's port dropped.
func withoutPort(u *url.URL) string {
	bare := *u
	bare.Host = u.Hostname()
	if strings.Contains(bare.Host, ":") {
		bare.Host = "[" + bare.Host + "]"
	}
	return bare.String()
}
