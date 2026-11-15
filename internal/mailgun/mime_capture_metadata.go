package mailgun

import (
	"net/mail"

	"github.com/coreydaley/messagepit/internal/storage"
)

type heldMIMEHeaderMetadata struct {
	index  int
	fields map[string]string
}

// Keep optional tag-derived metadata out of the required batch budget until
// every recipient's MIME and envelope has been accounted for.
type mimeHeaderMetadataReservations []heldMIMEHeaderMetadata

func (held *mimeHeaderMetadataReservations) hold(index int, capture *storage.EmailCapture, headers mail.Header) {
	if _, present := headers["X-Ses-Message-Tags"]; !present || len(capture.CaptureMetadata) == 0 {
		return
	}
	*held = append(*held, heldMIMEHeaderMetadata{index: index, fields: capture.CaptureMetadata})
	capture.CaptureMetadata = nil
}

func (held mimeHeaderMetadataReservations) restore(captures []storage.EmailCapture, available int) {
	for _, item := range held {
		capture := &captures[item.index]
		before := storage.EmailCaptureWeight(*capture)
		capture.CaptureMetadata = item.fields
		weight := storage.EmailCaptureWeight(*capture) - before
		if weight > available {
			capture.CaptureMetadata = nil
			capture.CaptureMetadataUnavailable = true
			continue
		}
		available -= weight
	}
}

// Extracted tags are optional; keep an otherwise in-budget MIME capture and
// make its incomplete metadata explicit when the derived map exceeds the cap.
func omitOversizedMIMEHeaderMetadata(capture *storage.EmailCapture, headers mail.Header, available int) {
	if _, present := headers["X-Ses-Message-Tags"]; present && len(capture.CaptureMetadata) != 0 && storage.EmailCaptureWeight(*capture) > available {
		capture.CaptureMetadata = nil
		capture.CaptureMetadataUnavailable = true
	}
}
