package smtpd

import (
	"bytes"
	"context"
	"errors"
	"net/mail"
	"strings"

	"github.com/coreydaley/messagepit/internal/mailaddress"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/mailgun"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/tools"
)

func smtpAPIRecipientCaptures(raw []byte, headers mail.Header, options smtpAPIOptions, environmentID string) ([]storage.TimedEmailCapture, error) {
	if options.substitutions != nil && len(options.substitutions) != len(options.recipients) {
		return nil, errSMTPAPI
	}
	private := make(map[string]bool, len(options.recipients))
	for _, recipient := range options.recipients {
		private[mailaddress.Key(recipient.Address)] = true
	}
	for _, name := range []string{"Resent-To", "Resent-Cc", "Resent-Bcc"} {
		if len(headers[name]) != 0 {
			return nil, errSMTPAPI
		}
	}
	for _, value := range headers["Cc"] {
		if strings.TrimSpace(value) == "" {
			continue
		}
		addresses, err := mail.ParseAddressList(value)
		if err != nil {
			return nil, errSMTPAPI
		}
		for _, address := range addresses {
			if private[mailaddress.Key(address.Address)] {
				return nil, errSMTPAPI
			}
		}
	}
	var blind []mail.Address
	seen := make(map[string]bool)
	for _, value := range headers["Bcc"] {
		if strings.TrimSpace(value) == "" {
			continue
		}
		addresses, err := mail.ParseAddressList(value)
		if err != nil {
			return nil, errSMTPAPI
		}
		for _, address := range addresses {
			key := mailaddress.Key(address.Address)
			if !private[key] && !seen[key] {
				seen[key] = true
				blind = append(blind, *address)
			}
		}
	}
	base, err := tools.RemoveMessageHeaders(raw, []string{"To", "Bcc", mailevents.SMTPAPIHeader})
	if err != nil {
		return nil, errSMTPAPI
	}
	if len(options.recipients) == 0 || options.substitutions == nil && len(base) > storage.MaxEmailBatchBytes/len(options.recipients) {
		return nil, storage.ErrEmailBatchTooLarge
	}
	metadata, unavailable := smtpBaseApplicationMetadata(headers)
	tags, tagsUnavailable := smtpApplicationTags(headers)
	captures := make([]storage.TimedEmailCapture, 0, len(options.recipients))
	type metadataResult struct {
		fields      map[string]string
		unavailable bool
	}
	results := make([]metadataResult, 0, len(options.recipients))
	total, remaining := 0, storage.MaxEmailBatchBytes
	var templates mailgun.MIMETemplateBatch
	for i, recipient := range options.recipients {
		body, err := smtpAPIPersonalize(context.Background(), base, headers, options, i, &remaining, storage.MaxEmailBatchBytes-total)
		if err != nil {
			return nil, err
		}
		var substitutions map[string]string
		if options.substitutions != nil {
			substitutions = options.substitutions[i].values
		}
		body, _, err = templates.RenderSMTP(context.Background(), environmentID, body, storage.MaxEmailBatchBytes-total, substitutions, &remaining)
		if err != nil {
			if errors.Is(err, mailgun.ErrMIMETemplateInvalid) {
				return nil, errSMTPAPI
			}
			return nil, err
		}
		body, err = tools.SetMessageHeader(body, "To", recipient.String())
		if err != nil {
			return nil, errSMTPAPI
		}
		parsed, err := mail.ReadMessage(bytes.NewReader(body))
		var tracking *storage.EmailTracking
		var security *storage.EmailDeliverySecurity
		trackingUnavailable, securityUnavailable := true, true
		if err == nil {
			tracking, trackingUnavailable = smtpTracking(parsed.Header)
			security, securityUnavailable = mailgun.MIMEHeaderDeliverySecurity(parsed.Header)
		}
		capture := storage.EmailCapture{Body: body, BlindCopies: blind, CaptureMetadata: metadata, CaptureMetadataUnavailable: unavailable, Tags: tags, CaptureTagsUnavailable: tagsUnavailable, Tracking: tracking, TrackingUnavailable: trackingUnavailable, DeliverySecurity: security, DeliverySecurityUnavailable: securityUnavailable}
		weight := storage.EmailCaptureWeight(capture)
		if weight > storage.MaxEmailBatchBytes-total {
			return nil, storage.ErrEmailBatchTooLarge
		}
		total += weight
		captures = append(captures, storage.TimedEmailCapture{Capture: capture, Due: options.due[i]})
		if err != nil {
			results = append(results, metadataResult{unavailable: true})
		} else {
			fields, missing := smtpApplicationMetadata(parsed.Header)
			results = append(results, metadataResult{fields: fields, unavailable: missing})
		}
	}
	// Clear incomplete maps first, then allocate any remaining capacity to
	// optional event arguments without displacing an existing capture.
	for i, result := range results {
		if result.unavailable {
			capture := &captures[i].Capture
			before := storage.EmailCaptureWeight(*capture)
			capture.CaptureMetadata, capture.CaptureMetadataUnavailable = nil, true
			total += storage.EmailCaptureWeight(*capture) - before
		}
	}
	for i, result := range results {
		if result.unavailable {
			continue
		}
		capture := &captures[i].Capture
		before := storage.EmailCaptureWeight(*capture)
		candidate := *capture
		candidate.CaptureMetadata, candidate.CaptureMetadataUnavailable = result.fields, false
		after := storage.EmailCaptureWeight(candidate)
		if after-before > storage.MaxEmailBatchBytes-total {
			candidate.CaptureMetadata, candidate.CaptureMetadataUnavailable = nil, true
			after = storage.EmailCaptureWeight(candidate)
		}
		*capture = candidate
		total += after - before
	}
	return captures, nil
}
