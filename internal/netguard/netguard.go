// Package netguard classifies IP addresses for outbound requests issued on
// behalf of the server (catalog imports, image update checks). Only globally
// routable unicast addresses are considered public; every IANA special-purpose
// range is rejected, not just loopback/RFC1918.
package netguard

import "net/netip"

var blockedV4 = mustPrefixes(
	"0.0.0.0/8",       // "this network"
	"10.0.0.0/8",      // private
	"100.64.0.0/10",   // CGNAT / Tailscale
	"127.0.0.0/8",     // loopback
	"169.254.0.0/16",  // link-local + cloud metadata
	"172.16.0.0/12",   // private
	"192.0.0.0/24",    // IETF protocol assignments (incl. Oracle metadata 192.0.0.192)
	"192.0.2.0/24",    // TEST-NET-1
	"192.88.99.0/24",  // 6to4 relay anycast (deprecated)
	"192.168.0.0/16",  // private
	"198.18.0.0/15",   // benchmarking
	"198.51.100.0/24", // TEST-NET-2
	"203.0.113.0/24",  // TEST-NET-3
	"224.0.0.0/4",     // multicast
	"240.0.0.0/4",     // reserved + broadcast
	"255.255.255.255/32",
)

var blockedV6 = mustPrefixes(
	"::/128",         // unspecified
	"::1/128",        // loopback
	"::ffff:0:0/96",  // IPv4-mapped
	"64:ff9b:1::/48", // local-use NAT64
	"100::/64",       // discard-only
	"2001::/23",      // IETF protocol assignments (incl. Teredo)
	"2001:db8::/32",  // documentation
	"2002::/16",      // 6to4 (embeds arbitrary IPv4)
	"fc00::/7",       // unique local
	"fe80::/10",      // link-local
	"ff00::/8",       // multicast
)

func mustPrefixes(cidrs ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		p, err := netip.ParsePrefix(c)
		if err != nil {
			panic(err)
		}
		out = append(out, p)
	}
	return out
}

// IsPublicAddr reports whether addr is a globally routable unicast address
// that is not part of any IANA special-purpose range.
func IsPublicAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	if addr.IsUnspecified() || addr.IsLoopback() || addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() || addr.IsInterfaceLocalMulticast() {
		return false
	}
	if !addr.IsGlobalUnicast() {
		return false
	}
	ranges := blockedV6
	if addr.Is4() {
		ranges = blockedV4
	}
	for _, p := range ranges {
		if p.Contains(addr) {
			return false
		}
	}
	return true
}
