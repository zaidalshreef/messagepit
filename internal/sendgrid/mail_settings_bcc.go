package sendgrid

import (
	"encoding/json"
	"errors"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/mailaddress"
	"github.com/coreydaley/messagepit/internal/qa"
)

// parseMailBCC recognizes an explicit per-request blind-copy setting. It does
// not invent account defaults or modify MIME headers.
func parseMailBCC(raw json.RawMessage) (*mail.Address, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var settings struct {
		BCC json.RawMessage `json:"bcc"`
	}
	if json.Unmarshal(raw, &settings) != nil {
		return nil, errors.New("invalid mail_settings")
	}
	if len(settings.BCC) == 0 {
		return nil, nil
	}
	invalid := errors.New("invalid mail_settings.bcc")
	if !utf8.Valid(settings.BCC) || !qa.ValidJSONSurrogates(settings.BCC) || !uniqueRequestObject(settings.BCC) {
		return nil, invalid
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(settings.BCC, &fields) != nil {
		return nil, invalid
	}
	var enabled bool
	var recipient *mail.Address
	for name, value := range fields {
		switch strings.ToLower(name) {
		case "enable":
			var flag *bool
			if json.Unmarshal(value, &flag) != nil || flag == nil {
				return nil, invalid
			}
			enabled = *flag
		case "email":
			var email *string
			if json.Unmarshal(value, &email) != nil || email == nil || *email == "" || len(*email) > 998 || strings.TrimSpace(*email) != *email || strings.ContainsFunc(*email, unicode.IsControl) {
				return nil, invalid
			}
			parsed, err := mail.ParseAddress(*email)
			if err != nil || parsed.Name != "" {
				return nil, invalid
			}
			recipient = parsed
		default:
			return nil, invalid
		}
	}
	if !enabled {
		return nil, nil
	}
	if recipient == nil {
		return nil, invalid
	}
	return recipient, nil
}

// addMailBCC applies the selected address to the first personalization only.
func addMailBCC(msg *mailSendRequest, recipient *mail.Address) error {
	if recipient == nil || len(msg.Personalizations) == 0 {
		return nil
	}
	first := &msg.Personalizations[0]
	for _, group := range [][]address{first.To, first.CC, first.BCC} {
		for _, existing := range group {
			parsed, err := mail.ParseAddress(existing.Email)
			if err == nil && mailaddress.Key(parsed.Address) == mailaddress.Key(recipient.Address) {
				return errors.New("mail_settings.bcc recipient duplicates the first personalization")
			}
		}
	}
	first.BCC = append(first.BCC, address{Email: mailaddress.Spec(recipient.Address)})
	return nil
}
