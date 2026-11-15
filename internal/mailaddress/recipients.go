package mailaddress

import (
	"errors"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxRecipientEntries = 1000
	maxRecipientBytes   = 512 << 10
	maxRecipientSpec    = 2048
)

// ErrInvalidRecipients indicates an invalid, empty or oversized address list.
var ErrInvalidRecipients = errors.New("invalid recipients")

// ParseRecipientFields parses address lists without retaining display names.
// Duplicates retain the first addr-spec and use Key's mailbox identity rules.
func ParseRecipientFields(fields []string) ([]string, error) {
	if len(fields) == 0 || len(fields) > maxRecipientEntries {
		return nil, ErrInvalidRecipients
	}
	seen := make(map[string]bool)
	var result []string
	inputBytes, outputBytes, entries := 0, 0, 0
	for _, field := range fields {
		inputBytes += len(field)
		if inputBytes > maxRecipientBytes || !utf8.ValidString(field) || strings.TrimSpace(field) == "" || strings.ContainsFunc(field, unicode.IsControl) {
			return nil, ErrInvalidRecipients
		}
		addresses, err := mail.ParseAddressList(field)
		if err != nil || len(addresses) == 0 {
			return nil, ErrInvalidRecipients
		}
		entries += len(addresses)
		if entries > maxRecipientEntries {
			return nil, ErrInvalidRecipients
		}
		for _, address := range addresses {
			spec := Spec(address.Address)
			if len(spec) == 0 || len(spec) > maxRecipientSpec || !utf8.ValidString(spec) || strings.ContainsFunc(spec, unicode.IsControl) {
				return nil, ErrInvalidRecipients
			}
			parsed, err := mail.ParseAddress(spec)
			if err != nil || parsed.Name != "" || parsed.Address != address.Address {
				return nil, ErrInvalidRecipients
			}
			key := Key(address.Address)
			if !seen[key] {
				outputBytes += len(spec)
				if outputBytes > maxRecipientBytes {
					return nil, ErrInvalidRecipients
				}
				seen[key] = true
				result = append(result, spec)
			}
		}
	}
	return result, nil
}
