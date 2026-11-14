package spamassassin

import (
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// Destination describes the configured connection without exposing socket paths
// or unrecognized configuration values.
type Destination struct {
	Kind    string
	Address string
}

// DescribeService returns display-safe configuration, not a connectivity test.
func DescribeService(configured string) Destination {
	switch {
	case configured == "":
		return Destination{}
	case configured == externalService:
		return Destination{Kind: "external"}
	case strings.HasPrefix(configured, "unix:"):
		return Destination{Kind: "socket"}
	}
	host, port, err := net.SplitHostPort(configured)
	if err != nil || host == "" || len(host) > 253 || !safeHost(host) || !safePort(port) {
		return Destination{Kind: "unknown"}
	}
	return Destination{Kind: "network", Address: net.JoinHostPort(host, port)}
}

func safeHost(host string) bool {
	if address, err := netip.ParseAddr(host); err == nil {
		return address.Zone() == "" || safeLabel(address.Zone())
	}
	return safeLabel(host)
}

func safePort(port string) bool {
	if port == "" || len(port) > 15 {
		return false
	}
	if n, err := strconv.Atoi(port); err == nil {
		return n > 0 && n <= 65535
	}
	return safeLabel(port)
}

func safeLabel(value string) bool {
	if value == "" {
		return false
	}
	for _, c := range value {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
