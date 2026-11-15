package smtpd

import (
	"bytes"
	"context"
	"net/mail"
	"time"

	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/mailgun"
	"github.com/coreydaley/messagepit/internal/storage"
)

// smtpVariableRecipientCaptures prepares each recipient before any write.
func smtpVariableRecipientCaptures(environmentID string, raw []byte, envelope []string, due time.Time, containerData []byte) ([]storage.TimedEmailCapture, error) {
	addresses, err := smtpExpandedRecipients(envelope)
	if err != nil {
		return nil, err
	}
	recipients := make([]string, len(addresses))
	for i, address := range addresses {
		recipients[i] = address.String()
	}
	captures, err := mailgun.PrepareSMTPRecipientMIME(context.Background(), environmentID, raw, recipients, containerData)
	if err != nil {
		return nil, err
	}
	result := make([]storage.TimedEmailCapture, 0, len(captures))
	metadataResults := make([]smtpMetadataResult, 0, len(captures))
	total := 0
	for _, capture := range captures {
		message, err := mail.ReadMessage(bytes.NewReader(capture.Body))
		if err != nil {
			return nil, mailadapter.ErrPersonalizedMIME
		}
		metadata, unavailable := smtpApplicationMetadata(message.Header)
		metadataResults = append(metadataResults, smtpMetadataResult{fields: metadata, unavailable: capture.CaptureMetadataUnavailable || unavailable})
		capture.CaptureMetadata, capture.CaptureMetadataUnavailable = smtpApplicationMetadata(smtpHeadersBeforeMessageTags(message.Header))
		capture.Tags, capture.CaptureTagsUnavailable = smtpApplicationTags(message.Header)
		capture.Tracking, capture.TrackingUnavailable = smtpTracking(message.Header)
		capture.DeliverySecurity, capture.DeliverySecurityUnavailable = mailgun.MIMEHeaderDeliverySecurity(message.Header)
		weight := storage.EmailCaptureWeight(capture)
		if weight > storage.MaxEmailBatchBytes-total {
			return nil, storage.ErrEmailBatchTooLarge
		}
		total += weight
		result = append(result, storage.TimedEmailCapture{Capture: capture, Due: due})
	}
	applySMTPMetadata(result, metadataResults, total)
	return result, nil
}
