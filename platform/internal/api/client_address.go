package api

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// clientAddress answers the address a request came from, for a bound
// kept per client (ADR-0353). The connection's peer is the client
// unless it is one of trusted, the proxies the deployment lists in
// front of this process: then `X-Forwarded-For` is read from its right
// end, each trusted hop skipped, and the first address no trusted proxy
// holds is the client. Every entry left of it is whatever the client
// sent, so none of them is read. A chain that holds no such address,
// or one that does not parse, answers the peer.
func clientAddress(r *http.Request, trusted []netip.Prefix) string {
	peer := peerAddress(r)
	if !within(peer, trusted) {
		return peer.String()
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			return peer.String()
		}
		hop = hop.Unmap()
		if !within(hop, trusted) {
			return hop.String()
		}
	}
	return peer.String()
}

// peerAddress is the connection's remote address without its port.
func peerAddress(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return addr.Unmap()
}

// within reports whether addr falls in one of prefixes.
func within(addr netip.Addr, prefixes []netip.Prefix) bool {
	if !addr.IsValid() {
		return false
	}
	for _, p := range prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}
