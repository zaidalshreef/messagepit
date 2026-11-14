package smtpd

import (
	"net/mail"

	"github.com/coreydaley/messagepit/internal/mailgun"
)

// HasDeliverySecurityHeaders reports any supported or unrepresentable delivery
// security request. It does not imply that the request was or can be enforced.
func HasDeliverySecurityHeaders(headers mail.Header) bool {
	settings, unavailable := mailgun.MIMEHeaderDeliverySecurity(headers)
	return settings != nil || unavailable
}
