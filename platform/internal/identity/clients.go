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
	// ClientNative is an app on the person's own device, and a code opens
	// it a session of the CLI's kind with a refresh token. A redirect URI
	// of it is a loopback address that matches on any port (RFC 8252
	// §7.3), an https one, or one of a scheme of its own (§7.1), and the
	// last two match byte for byte.
	ClientNative ClientKind = "native"
)

// Client is one public client a deployment registered in
// GARAM_IDENTITY_CLIENTS. It has no secret: every client is public, and
// PKCE is what binds a code to the client that asked for it.
type Client struct {
	ID           string     `json:"id"`
	Kind         ClientKind `json:"kind"`
	RedirectURIs []string   `json:"redirectUris"`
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
		if c.Kind != ClientWeb && c.Kind != ClientNative {
			return nil, errorx.New(errorx.KindInvalidArgument, "clients: "+c.ID+"'s kind is web or native")
		}
		if len(c.RedirectURIs) == 0 {
			return nil, errorx.New(errorx.KindInvalidArgument, "clients: "+c.ID+" registers no redirect URI")
		}
		for _, uri := range c.RedirectURIs {
			if !registrable(c.Kind, uri) {
				return nil, errorx.New(errorx.KindInvalidArgument, "clients: "+c.ID+" cannot register "+uri+
					": a web client's is https (or http on a localhost name), a native client's https, "+
					"http on 127.0.0.1 or [::1], or a scheme with a dot and one slash")
			}
		}
	}
	return clients, nil
}

// registrable reports whether a client of kind may register uri: an
// absolute URL with a path and no user information or fragment; for a
// web client https, or http on a localhost name a development
// deployment serves; for a native client https, http on a loopback IP
// literal, never the name localhost (RFC 8252 §8.3), or a scheme of
// its own.
func registrable(kind ClientKind, uri string) bool {
	u, err := url.Parse(uri)
	if err != nil || u.User != nil || u.Fragment != "" || u.Path == "" || u.Opaque != "" {
		return false
	}
	if kind == ClientNative && ownScheme(uri, u) {
		return true
	}
	host := u.Hostname()
	if host == "" {
		return false
	}
	switch kind {
	case ClientWeb:
		return u.Scheme == "https" || (u.Scheme == "http" && localhostName(host))
	case ClientNative:
		return u.Scheme == "https" || (u.Scheme == "http" && loopback(host))
	}
	return false
}

// ownScheme reports whether uri is of a scheme an app owns: a name with
// a dot, as a reversed domain is (RFC 8252 §7.1), followed by one slash
// and no authority. No scheme a browser acts on itself has a dot.
func ownScheme(uri string, u *url.URL) bool {
	rest, ok := strings.CutPrefix(uri, u.Scheme+":")
	return ok && strings.Contains(u.Scheme, ".") && u.Host == "" && u.RawQuery == "" &&
		strings.HasPrefix(rest, "/") && !strings.HasPrefix(rest, "//")
}

// confirms reports whether a sign-in to redirect waits for the person
// to say so each time. Only a loopback address of a native client is
// its own without asking: another app on the device may register the
// same scheme and start a sign-in with a verifier of its own (RFC 8252
// §8.6), which PKCE cannot tell from the client's.
func (c Client) confirms(redirect string) bool {
	if c.Kind != ClientNative {
		return false
	}
	u, err := url.Parse(redirect)
	return err != nil || !loopback(u.Hostname())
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
