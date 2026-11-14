package mailgun

import (
	"errors"
	"net/mail"
	"net/textproto"
	"strings"

	"github.com/coreydaley/messagepit/internal/storage"
)

// MIMEHeaderDeliverySecurity describes requested options, never an actual
// transport or signing result. Ambiguous or unsupported headers are unavailable.
func MIMEHeaderDeliverySecurity(headers mail.Header) (*storage.EmailDeliverySecurity, bool) {
	return mergeDeliverySecurity(headers, nil)
}

// Explicit form values override only the corresponding supported MIME header.
func mergeDeliverySecurity(headers mail.Header, form *storage.EmailDeliverySecurity) (*storage.EmailDeliverySecurity, bool) {
	if hasSecondaryDKIM(headers) {
		return nil, true
	}
	var result storage.EmailDeliverySecurity
	if form != nil {
		result = *form
	}
	fields := make(map[string][]string)
	for _, entry := range []struct {
		header, option string
		specified      *bool
	}{
		{"X-Mailgun-Require-Tls", "o:require-tls", result.RequireTLS},
		{"X-Mailgun-Skip-Verification", "o:skip-verification", result.SkipTLSVerification},
		{"X-Mailgun-Dkim", "o:dkim", result.DKIM},
	} {
		if entry.specified != nil {
			continue
		}
		values := textproto.MIMEHeader(headers).Values(entry.header)
		if len(values) != 0 {
			fields[entry.option] = values
		}
	}
	settings, err := CaptureDeliverySecurityOptions(fields)
	if err != nil {
		return nil, true
	}
	if settings != nil {
		if settings.RequireTLS != nil {
			result.RequireTLS = settings.RequireTLS
		}
		if settings.SkipTLSVerification != nil {
			result.SkipTLSVerification = settings.SkipTLSVerification
		}
		if settings.DKIM != nil {
			result.DKIM = settings.DKIM
		}
	}
	if result.RequireTLS == nil && result.SkipTLSVerification == nil && result.DKIM == nil {
		return nil, false
	}
	return &result, false
}

func hasSecondaryDKIM(headers mail.Header) bool {
	for _, name := range []string{"X-Mailgun-Secondary-Dkim", "X-Mailgun-Secondary-Dkim-Public"} {
		if len(textproto.MIMEHeader(headers).Values(name)) != 0 {
			return true
		}
	}
	return false
}

// CaptureDeliverySecurityOptions translates supported explicit form values.
func CaptureDeliverySecurityOptions(fields map[string][]string) (*storage.EmailDeliverySecurity, error) {
	settings := &storage.EmailDeliverySecurity{}
	for _, entry := range []struct {
		name   string
		target **bool
	}{
		{"o:require-tls", &settings.RequireTLS},
		{"o:skip-verification", &settings.SkipTLSVerification},
		{"o:dkim", &settings.DKIM},
	} {
		values := fields[entry.name]
		if len(values) > 1 {
			return nil, errors.New("duplicate delivery security option")
		}
		if len(values) == 0 {
			continue
		}
		var value bool
		switch strings.ToLower(strings.Trim(values[0], " \t")) {
		case "yes", "true":
			value = true
		case "no", "false":
		default:
			return nil, errors.New("invalid delivery security option")
		}
		*entry.target = &value
	}
	if settings.RequireTLS == nil && settings.SkipTLSVerification == nil && settings.DKIM == nil {
		return nil, nil
	}
	return settings, nil
}
