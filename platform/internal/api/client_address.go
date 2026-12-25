package api

import (
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/garamsh/garam-server/platform/internal/authn"
)

// clientBits and networkBits are how much of an IPv6 address names one
// client and the network it is of: a network hands each of its customers
// at least a /64, all of whose addresses are theirs to use, and may hand
// them a /48 (ADR-0415).
const (
	clientBits  = 64
	networkBits = 48
)

// Proxies are the addresses a request passes on its way to this process
// (ADR-0415).
type Proxies struct {
	// Own are the deployment's own proxies: the site, the console and what
	// fronts them. Nobody else sends from one.
	Own []netip.Prefix
	// Edge are those of a service in front of them, whose addresses others
	// send from too. A request passes one of them once.
	Edge []netip.Prefix
}

// clientOf answers the client a request came from, for the bounds kept
// per client (ADR-0353).
func (p Proxies) clientOf(r *http.Request) authn.Client {
	addr := p.addressOf(r)
	if !addr.Is6() {
		return authn.Client{Address: addr.String()}
	}
	return authn.Client{Address: prefixOf(addr, clientBits), Network: prefixOf(addr, networkBits)}
}

func prefixOf(addr netip.Addr, bits int) string {
	return netip.PrefixFrom(addr.WithZone(""), bits).Masked().String()
}

// addressOf answers the address a request came from. The hops are the
// connection's peer and then `X-Forwarded-For` from its right end, each
// entry written by the hop after it. Own proxies are passed, however
// many. The first hop that is not one is the client, unless it is an edge
// proxy: that is passed too, and the entry left of it is the client
// whatever list holds it, since an edge address there is of somebody who
// sends through the edge. What is left of the client is the client's own
// word and is not read. An entry that does not parse answers the peer,
// and a chain that ends answers its last hop.
func (p Proxies) addressOf(r *http.Request) netip.Addr {
	peer := peerAddress(r)
	var hops []string
	if sent := r.Header.Values("X-Forwarded-For"); len(sent) > 0 {
		hops = strings.Split(strings.Join(sent, ","), ",")
	}
	hop, passedEdge := peer, false
	for i := len(hops) - 1; i >= 0 && !passedEdge; i-- {
		// A range both lists hold is the edge's, which passes less.
		passedEdge = within(hop, p.Edge)
		if !passedEdge && !within(hop, p.Own) {
			return hop
		}
		next, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			return peer
		}
		hop = next.Unmap()
	}
	return hop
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
