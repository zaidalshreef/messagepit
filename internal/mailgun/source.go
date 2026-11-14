package mailgun

import (
	"net/mail"
	"strings"

	"github.com/coreydaley/messagepit/internal/mailaddress"
	"github.com/coreydaley/messagepit/internal/storage"
)

func normalizeSourceDomain(domain string) (string, bool) {
	for i := 0; i < len(domain); i++ {
		if domain[i] >= 0x80 {
			return "", false
		}
	}
	domain = strings.ToLower(domain)
	return domain, storage.ValidEmailSourceDomain(domain)
}

// captureSource keeps the submitted envelope, not addresses inferred from MIME.
func captureSource(domain string, addresses []string) *storage.EmailCaptureSource {
	seen := make(map[string]bool, len(addresses))
	recipients := make([]string, 0, len(addresses))
	for _, value := range addresses {
		address, err := mail.ParseAddress(value)
		if err != nil {
			return nil
		}
		key := mailaddress.Key(address.Address)
		if !seen[key] {
			seen[key] = true
			recipients = append(recipients, mailaddress.Spec(address.Address))
		}
	}
	return &storage.EmailCaptureSource{Domain: domain, Recipients: recipients}
}
