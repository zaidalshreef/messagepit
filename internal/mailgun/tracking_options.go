package mailgun

import (
	"errors"
	"net/mail"
	"net/textproto"
	"strings"

	"github.com/coreydaley/messagepit/internal/storage"
)

// MIMEHeaderTracking interprets supported headers without changing the MIME.
// The second result reports ambiguous or unsupported values.
func MIMEHeaderTracking(headers mail.Header) (*storage.EmailTracking, bool) {
	fields := make(map[string][]string)
	passed := make(map[string]bool)
	for _, entry := range []struct{ header, option string }{
		{"X-Mailgun-Track", "o:tracking"},
		{"X-Mailgun-Track-Opens", "o:tracking-opens"},
		{"X-Mailgun-Track-Clicks", "o:tracking-clicks"},
	} {
		values := textproto.MIMEHeader(headers).Values(entry.header)
		if len(values) > 1 {
			return nil, true
		}
		if len(values) == 0 {
			continue
		}
		value := strings.ToLower(strings.TrimSpace(values[0]))
		if value == "pass" {
			passed[entry.option] = true
			continue
		}
		if value != "yes" && value != "no" && !(entry.option == "o:tracking-clicks" && value == "htmlonly") {
			return nil, true
		}
		fields[entry.option] = []string{value}
	}
	tracking, err := CaptureTrackingOptions(fields)
	if tracking != nil {
		// Pass is explicit, so do not infer an individual value from an
		// overall request when the sender asked to leave that option open.
		if passed["o:tracking-opens"] {
			tracking.Opens = nil
		}
		if passed["o:tracking-clicks"] {
			tracking.Links = ""
		}
	}
	return tracking, err != nil
}

// parseTrackingOptions retains the requested settings separately; it does not
// assume account defaults or infer which option takes precedence.
func parseTrackingOptions(fields map[string][]string) (string, *bool, string, error) {
	for _, name := range []string{"o:tracking", "o:tracking-opens", "o:tracking-clicks"} {
		if len(fields[name]) > 1 {
			return "", nil, "", errors.New("duplicate tracking option")
		}
	}
	var global, links string
	var opens *bool
	if values := fields["o:tracking"]; len(values) == 1 {
		switch values[0] {
		case "yes", "true":
			global = "enabled"
		case "no", "false":
			global = "disabled"
		case "htmlonly":
			global = "html-only"
		default:
			return "", nil, "", errors.New("invalid tracking option")
		}
	}
	if values := fields["o:tracking-opens"]; len(values) == 1 {
		var value bool
		switch values[0] {
		case "yes", "true":
			value = true
		case "no", "false":
		default:
			return "", nil, "", errors.New("invalid open tracking option")
		}
		opens = &value
	}
	if values := fields["o:tracking-clicks"]; len(values) == 1 {
		switch values[0] {
		case "yes", "true":
			links = "html-and-text"
		case "no", "false":
			links = "none"
		case "htmlonly":
			links = "html-only"
		default:
			return "", nil, "", errors.New("invalid click tracking option")
		}
	}
	return global, opens, links, nil
}

// CaptureTrackingOptions translates supported request values to shared settings.
func CaptureTrackingOptions(fields map[string][]string) (*storage.EmailTracking, error) {
	global, opens, links, err := parseTrackingOptions(fields)
	if err != nil {
		return nil, err
	}
	if global == "" && opens == nil && links == "" {
		return nil, nil
	}
	// Global requests supply missing individual settings while preserving any
	// explicitly supplied values. No actual tracking or account defaults apply.
	if opens == nil && (global == "enabled" || global == "disabled") {
		enabled := global == "enabled"
		opens = &enabled
	}
	if links == "" {
		switch global {
		case "enabled":
			links = "html-and-text"
		case "disabled":
			links = "none"
		case "html-only":
			links = "html-only"
		}
	}
	return &storage.EmailTracking{Global: global, Opens: opens, Links: links}, nil
}
