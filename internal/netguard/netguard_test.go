package netguard

import (
	"net/netip"
	"testing"
)

func TestIsPublicAddr(t *testing.T) {
	blocked := []string{
		"0.0.0.0", "0.1.2.3", "10.0.0.1", "100.64.0.1", "100.100.100.100",
		"127.0.0.1", "169.254.169.254", "172.16.0.1", "192.0.0.192",
		"192.0.2.1", "192.168.1.1", "198.18.0.1", "198.51.100.1", "203.0.113.1",
		"224.0.0.1", "240.0.0.1", "255.255.255.255",
		"::", "::1", "fe80::1", "fd00::1", "fc00::1", "ff02::1",
		"2001:db8::1", "2002:7f00:1::", "::ffff:127.0.0.1", "::ffff:10.0.0.1",
		"2002:7f00:1::1%eth0", "64:ff9b:1::1%lo", "2001:db8::1%eth0",
		"64:ff9b::169.254.169.254", "64:ff9b::10.0.0.1",
		"::127.0.0.1", "::ffff:0:10.0.0.1", "fec0::1", "3fff::1",
		"2606:4700:4700::1111%eth0",
	}
	for _, raw := range blocked {
		if IsPublicAddr(netip.MustParseAddr(raw)) {
			t.Errorf("%s must not be treated as public", raw)
		}
	}
	allowed := []string{"1.1.1.1", "93.184.216.34", "8.8.8.8", "2606:4700:4700::1111"}
	for _, raw := range allowed {
		if !IsPublicAddr(netip.MustParseAddr(raw)) {
			t.Errorf("%s should be public", raw)
		}
	}
	if IsPublicAddr(netip.Addr{}) {
		t.Error("zero Addr must not be public")
	}
}
