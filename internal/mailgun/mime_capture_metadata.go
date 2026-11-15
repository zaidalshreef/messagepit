package mailgun

import (
	"net/mail"

	"github.com/coreydaley/messagepit/internal/storage"
)

// Extracted tags are optional; keep an otherwise in-budget MIME capture and
// make its incomplete metadata explicit when the derived map exceeds the cap.
func omitOversizedMIMEHeaderMetadata(capture *storage.EmailCapture, headers mail.Header, available int) {
	if _, present := headers["X-Ses-Message-Tags"]; present && len(capture.CaptureMetadata) != 0 && storage.EmailCaptureWeight(*capture) > available {
		capture.CaptureMetadata = nil
		capture.CaptureMetadataUnavailable = true
	}
}
