package tools

import (
	"net"
	"net/netip"
	"net/url"
)

var (
	sharedAddressSpace = netip.MustParsePrefix("100.64.0.0/10")
	wellKnownNAT64     = netip.MustParsePrefix("64:ff9b::/96")
)

// IsInternalIP checks the explicitly blocked ranges and rejects invalid IPs.
// IsLoopback — 127.0.0.0/8, ::1
// IsPrivate — 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, fc00::/7
// IsLinkLocalUnicast — 169.254.0.0/16, fe80::/10 (covers cloud metadata 169.254.169.254)
// IsLinkLocalMulticast — 224.0.0.0/24, ff02::/16
// IsUnspecified — 0.0.0.0, ::
// IsMulticast — 224.0.0.0/4, ff00::/8
// RFC 6598 shared address space — 100.64.0.0/10
// The well-known NAT64 prefix is checked against its embedded IPv4 address.
func IsInternalIP(ip net.IP) bool {
	address, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	address = address.Unmap()
	// Go's IsPrivate does not include RFC 6598 shared address space.
	if sharedAddressSpace.Contains(address) {
		return true
	}
	if wellKnownNAT64.Contains(address) {
		translated := address.As16()
		return IsInternalIP(net.IP(translated[12:]))
	}
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() ||
		ip.IsMulticast()
}

// IsValidLinkURL checks if the provided string is a valid URL with http or https scheme and a non-empty hostname.
func IsValidLinkURL(str string) bool {
	u, err := url.Parse(str)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
}
