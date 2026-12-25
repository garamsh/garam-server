package api

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// clientBits is how much of an IPv6 address names one client: a network
// hands each of its customers at least a /64, all of whose addresses are
// theirs to use (ADR-0415).
const clientBits = 64

// clientAddress answers the client a request came from, for a bound kept
// per client (ADR-0353): its IPv4 address, or the /64 of its IPv6 one.
func clientAddress(r *http.Request, trusted []netip.Prefix) string {
	addr := clientAddr(r, trusted)
	if !addr.Is6() {
		return addr.String()
	}
	network, err := addr.Prefix(clientBits)
	if err != nil {
		return addr.String()
	}
	return network.String()
}

// clientAddr answers the address a request came from. The connection's peer is the client
// unless it is one of trusted, the proxies the deployment lists in
// front of this process: then `X-Forwarded-For` is read from its right
// end, each trusted hop skipped, and the first address no trusted proxy
// holds is the client. Every entry left of it is whatever the client
// sent, so none of them is read. A chain that holds no such address,
// or one that does not parse, answers the peer.
func clientAddr(r *http.Request, trusted []netip.Prefix) netip.Addr {
	peer := peerAddress(r)
	if !within(peer, trusted) {
		return peer
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			return peer
		}
		hop = hop.Unmap()
		if !within(hop, trusted) {
			return hop
		}
	}
	return peer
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
