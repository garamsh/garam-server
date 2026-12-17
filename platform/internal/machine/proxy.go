package machine

import (
	"net"
	"net/netip"
	"strings"
	"time"

	proxyproto "github.com/pires/go-proxyproto"

	"github.com/garamsh/garam/lib/errorx"
)

// proxyHeaderTimeout bounds how long a trusted proxy's connection may
// take to send its PROXY header, so one that sends nothing holds no
// accept slot.
const proxyHeaderTimeout = 5 * time.Second

// ParseTrustedProxies reads a comma-separated list of addresses and
// CIDR ranges: the peers a PROXY protocol header is read from
// (ADR-0200). An empty list is no proxy, and an entry that is neither
// an address nor a range is an error, so a typo does not silently
// leave a proxy untrusted.
func ParseTrustedProxies(list string) ([]netip.Prefix, error) {
	var prefixes []netip.Prefix
	for _, entry := range strings.Split(list, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if prefix, err := netip.ParsePrefix(entry); err == nil {
			prefixes = append(prefixes, prefix.Masked())
			continue
		}
		addr, err := netip.ParseAddr(entry)
		if err != nil {
			return nil, errorx.New(errorx.KindInvalidArgument, "not an address or a CIDR range: "+entry)
		}
		prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return prefixes, nil
}

// TrustProxies wraps ln so that a connection from a trusted proxy
// must open with a PROXY protocol header, whose source address
// becomes the connection's remote address, and a connection from any
// other peer must not send one (ADR-0200). The wrapped listener sits
// beneath TLS: the proxy forwards the bytes it was sent, and this
// process still terminates TLS (ADR-0040). With no trusted proxy it
// returns ln unchanged, so a header is read from nobody.
func TrustProxies(ln net.Listener, trusted []netip.Prefix) net.Listener {
	if len(trusted) == 0 {
		return ln
	}
	return &proxyproto.Listener{
		Listener:          ln,
		ConnPolicy:        proxyPolicy(trusted),
		ReadHeaderTimeout: proxyHeaderTimeout,
	}
}

// proxyPolicy requires the header from a trusted peer and refuses it
// from any other, whose claim of a source address nothing vouches for.
func proxyPolicy(trusted []netip.Prefix) proxyproto.ConnPolicyFunc {
	return func(opts proxyproto.ConnPolicyOptions) (proxyproto.Policy, error) {
		tcp, ok := opts.Upstream.(*net.TCPAddr)
		if !ok {
			return proxyproto.REJECT, nil
		}
		peer, ok := netip.AddrFromSlice(tcp.IP)
		if !ok {
			return proxyproto.REJECT, nil
		}
		peer = peer.Unmap()
		for _, prefix := range trusted {
			if prefix.Contains(peer) {
				return proxyproto.REQUIRE, nil
			}
		}
		return proxyproto.REJECT, nil
	}
}
