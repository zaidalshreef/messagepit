package smtpd

import (
	"net"
	"net/netip"
	"strings"
	"unicode"
	"unicode/utf8"
)

type xclientFields struct {
	address, name       string
	hasAddress, hasName bool
}

// parseXCLIENT validates the whole command before any connection state changes.
func parseXCLIENT(args string) (xclientFields, bool) {
	var result xclientFields
	fields := strings.Fields(args)
	if len(fields) == 0 {
		return result, false
	}
	for _, field := range fields {
		name, value, ok := strings.Cut(field, "=")
		if !ok || name == "" || value == "" || len(value) > 255 || !utf8.ValidString(value) || strings.ContainsFunc(value, unicode.IsControl) {
			return xclientFields{}, false
		}
		switch strings.ToUpper(name) {
		case "ADDR":
			if result.hasAddress {
				return xclientFields{}, false
			}
			result.hasAddress = true
			if strings.EqualFold(value, "[UNAVAILABLE]") {
				continue
			}
			addressText := value
			prefixed := len(value) >= 5 && strings.EqualFold(value[:5], "IPV6:")
			if prefixed {
				addressText = value[5:]
			}
			address, err := netip.ParseAddr(addressText)
			if err != nil || address.Zone() != "" || prefixed && !address.Is6() {
				return xclientFields{}, false
			}
			result.address = address.String()
		case "NAME":
			if result.hasName {
				return xclientFields{}, false
			}
			result.hasName = true
			if strings.EqualFold(value, "[UNAVAILABLE]") || strings.EqualFold(value, "[TEMPUNAVAIL]") {
				result.name = "[UNAVAILABLE]"
				continue
			}
			for _, r := range value {
				if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '.' && r != '_' {
					return xclientFields{}, false
				}
			}
			result.name = value
		default:
			// Preserve the existing no-op behavior for other proxy attributes.
			for _, r := range name {
				if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
					return xclientFields{}, false
				}
			}
		}
	}
	return result, true
}

// applyXCLIENT updates the visible peer only after validation succeeds.
func (s *session) applyXCLIENT(args string, fields xclientFields) {
	address, name := s.xClientADDR, s.xClientNAME
	if fields.hasAddress {
		address = fields.address
	}
	if fields.hasName {
		name = fields.name
	}
	remoteIP, remoteHost := s.peerIP, s.peerHost
	if address != "" {
		remoteIP = address
		switch {
		case name == "[UNAVAILABLE]":
			remoteHost = "unknown"
		case name != "":
			remoteHost = name
		case s.srv.DisableReverseDNS:
			remoteHost = "unknown"
		default:
			remoteHost = "unknown"
			if names, err := net.LookupAddr(remoteIP); err == nil && len(names) > 0 {
				remoteHost = names[0]
			}
		}
	}
	s.xClient, s.xClientADDR, s.xClientNAME = args, address, name
	s.remoteIP, s.remoteHost = remoteIP, remoteHost
}
