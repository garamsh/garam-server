package operator

import (
	"net/url"
	"slices"
)

// TokenEndpointPath is the token endpoint's path on the machine
// listener.
const TokenEndpointPath = "/oauth/token"

// TokenEndpoint names the machine listener's token endpoint to those
// who reach it: the configured URL, and the same endpoint under the
// listener's issuer identifier, which a caller outside the cluster
// reaches where the configured URL is an in-cluster name (ADR-0214).
// The zero value, and one with no configured URL, names nothing.
type TokenEndpoint struct {
	configured string
	issuer     string
}

// NewTokenEndpoint is the endpoint configured as [ParseTokenEndpoint]
// read it, on a listener whose issuer identifier is issuer, an https
// origin or empty.
func NewTokenEndpoint(configured, issuer string) TokenEndpoint {
	return TokenEndpoint{configured: configured, issuer: issuer}
}

// Configured reports whether a token endpoint URL is configured.
func (e TokenEndpoint) Configured() bool { return e.configured != "" }

// URLs are the absolute URLs the endpoint is posted to: the configured
// one first, then the issuer's where it differs. None where no URL is
// configured.
func (e TokenEndpoint) URLs() []string {
	if !e.Configured() {
		return nil
	}
	urls := []string{e.configured}
	if public := e.issuer + TokenEndpointPath; e.issuer != "" && public != e.configured {
		urls = append(urls, public)
	}
	return urls
}

// Accepts reports whether an assertion's aud names this authorization
// server, byte for byte: one of [TokenEndpoint.URLs], or the issuer
// identifier itself (RFC 7523 §3).
func (e TokenEndpoint) Accepts(aud string) bool {
	if !e.Configured() || aud == "" {
		return false
	}
	return aud == e.issuer || slices.Contains(e.URLs(), aud)
}

// Registration is the URL a caller that registers is answered: the
// issuer's where an issuer is set whose host, port included, is not
// the configured URL's, and the configured URL otherwise.
func (e TokenEndpoint) Registration() string {
	if !e.Configured() || e.issuer == "" || host(e.issuer) == host(e.configured) {
		return e.configured
	}
	return e.issuer + TokenEndpointPath
}

// host is raw's host and port, or empty where raw is not a URL.
func host(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Host
}
