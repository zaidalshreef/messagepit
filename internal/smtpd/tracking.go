package smtpd

import (
	"net/mail"
	"net/textproto"
	"strings"

	"github.com/coreydaley/messagepit/internal/mailgun"
	"github.com/coreydaley/messagepit/internal/storage"
)

// smtpTracking keeps invalid or ambiguous sender headers in the capture while
// reporting that their requested settings could not be interpreted.
func smtpTracking(headers mail.Header) (*storage.EmailTracking, bool) {
	fields := make(map[string][]string)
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
			continue
		}
		if value != "yes" && value != "no" && !(entry.option == "o:tracking-clicks" && value == "htmlonly") {
			return nil, true
		}
		fields[entry.option] = []string{value}
	}
	tracking, err := mailgun.CaptureTrackingOptions(fields)
	return tracking, err != nil
}
