// Package mailaddress contains mailbox operations shared by email capture paths.
package mailaddress

import (
	"net/mail"
	"strings"
)

// Key identifies an already parsed net/mail Address.Address. The local part is
// preserved exactly; only ASCII letters in the domain are case-insensitive. A
// parsed quoted local part can itself contain @, so the final @ is the separator.
func Key(address string) string {
	at := strings.LastIndexByte(address, '@')
	if at < 0 {
		return address
	}
	var key strings.Builder
	key.Grow(len(address))
	key.WriteString(address[:at+1])
	for i := at + 1; i < len(address); i++ {
		c := address[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		key.WriteByte(c)
	}
	return key.String()
}

// Spec formats an already parsed Address.Address as an addr-spec without a
// display name. It restores syntax quotes for decoded special local parts.
func Spec(address string) string {
	formatted := (&mail.Address{Address: address}).String()
	return strings.TrimSuffix(strings.TrimPrefix(formatted, "<"), ">")
}
