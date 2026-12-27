// Package netguard classifies IP addresses for outbound requests issued on
// behalf of the server (catalog imports, image update checks). Only globally
// routable unicast addresses are considered public; every IANA special-purpose
// range is rejected, not just loopback/RFC1918.
package netguard

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"
)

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
	"::/96",           // unspecified + deprecated IPv4-compatible IPv6
	"::1/128",         // loopback
	"::ffff:0:0/96",   // IPv4-mapped
	"::ffff:0:0:0/96", // RFC 2765 IPv4-translated
	"64:ff9b::/96",    // RFC 6052 Well-Known NAT64 prefix
	"64:ff9b:1::/48",  // local-use NAT64
	"100::/64",        // discard-only
	"2001::/23",       // IETF protocol assignments (incl. Teredo)
	"2001:db8::/32",   // documentation
	"2002::/16",       // 6to4 (embeds arbitrary IPv4)
	"3fff::/20",       // RFC 9637 documentation
	"fc00::/7",        // unique local
	"fe80::/10",       // link-local
	"fec0::/10",       // deprecated site-local
	"ff00::/8",        // multicast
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
	if !addr.IsValid() || addr.Zone() != "" {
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

// IsPublicIP reports whether ip is a globally routable public IP address.
func IsPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	return IsPublicAddr(addr)
}

// IsLinkLocalIP reports whether ip is a link-local (or cloud metadata) address.
func IsLinkLocalIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	return addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsUnspecified()
}

// PublicDialContext dials address only if every resolved IP is public (no
// private, loopback, link-local, CGNAT, or special-purpose ranges).
func PublicDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, errors.New("alan adı çözümlenemedi")
	}
	for _, a := range ips {
		if a.Zone != "" || !IsPublicIP(a.IP) {
			return nil, errors.New("özel veya yerel IP adresine bağlantı engellendi")
		}
	}
	dialer := net.Dialer{Timeout: 10 * time.Second}
	var lastErr error
	for _, a := range ips {
		conn, derr := dialer.DialContext(ctx, network, net.JoinHostPort(a.IP.String(), port))
		if derr == nil {
			return conn, nil
		}
		lastErr = derr
	}
	if lastErr == nil {
		lastErr = errors.New("adrese bağlanılamadı")
	}
	return nil, lastErr
}

// NonLinkLocalDialContext dials address while blocking link-local / cloud
// metadata IPs (169.254.0.0/16, fe80::/10, 0.0.0.0, ::). Private LAN and
// loopback targets remain allowed for local homelab services.
func NonLinkLocalDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, errors.New("alan adı çözümlenemedi")
	}
	for _, a := range ips {
		if IsLinkLocalIP(a.IP) {
			return nil, errors.New("bağlantı-yerel (link-local) IP adresi engellendi")
		}
	}
	dialer := net.Dialer{Timeout: 6 * time.Second}
	var lastErr error
	for _, a := range ips {
		conn, derr := dialer.DialContext(ctx, network, net.JoinHostPort(a.IP.String(), port))
		if derr == nil {
			return conn, nil
		}
		lastErr = derr
	}
	if lastErr == nil {
		lastErr = errors.New("adrese bağlanılamadı")
	}
	return nil, lastErr
}
