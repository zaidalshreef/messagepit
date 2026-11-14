package smtpd

import (
	"net/mail"
	"net/textproto"
	"strings"
)

// smtpDropMessage interprets the sending option without changing the capture.
func smtpDropMessage(headers mail.Header) (drop, valid bool) {
	values := textproto.MIMEHeader(headers).Values("X-Mailgun-Drop-Message")
	if len(values) == 0 {
		return false, true
	}
	if len(values) != 1 {
		return false, false
	}
	switch strings.ToLower(strings.Trim(values[0], " \t")) {
	case "yes":
		return true, true
	case "no", "pass":
		return false, true
	default:
		return false, false
	}
}
