package smtpd

import (
	"net/mail"

	"github.com/coreydaley/messagepit/internal/mailgun"
	"github.com/coreydaley/messagepit/internal/postmark"
	"github.com/coreydaley/messagepit/internal/storage"
)

// smtpTracking preserves requested settings without assuming precedence when
// both supported header formats specify tracking.
func smtpTracking(headers mail.Header) (*storage.EmailTracking, bool) {
	first, firstInvalid := mailgun.MIMEHeaderTracking(headers)
	second, secondInvalid := postmark.MIMEHeaderTracking(headers)
	if firstInvalid || secondInvalid || first != nil && second != nil {
		return nil, true
	}
	if second != nil {
		return second, false
	}
	return first, false
}
