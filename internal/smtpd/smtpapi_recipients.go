package smtpd

import (
	"context"
	"net/mail"
	"strings"

	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/tools"
)

func smtpAPIRecipientCaptures(raw []byte, headers mail.Header, options smtpAPIOptions) ([]storage.TimedEmailCapture, error) {
	private := make(map[string]bool, len(options.recipients))
	for _, recipient := range options.recipients {
		private[strings.ToLower(recipient.Address)] = true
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
			if private[strings.ToLower(address.Address)] {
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
			key := strings.ToLower(address.Address)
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
	if len(options.recipients) == 0 || options.replacers == nil && len(base) > storage.MaxEmailBatchBytes/len(options.recipients) {
		return nil, storage.ErrEmailBatchTooLarge
	}
	metadata, unavailable := smtpApplicationMetadata(headers)
	tags, tagsUnavailable := smtpApplicationTags(headers)
	captures := make([]storage.TimedEmailCapture, 0, len(options.recipients))
	total, remaining := 0, storage.MaxEmailBatchBytes
	for i, recipient := range options.recipients {
		body, err := smtpAPIPersonalize(context.Background(), base, headers, options, i, &remaining, storage.MaxEmailBatchBytes-total)
		if err != nil {
			return nil, err
		}
		body, err = tools.SetMessageHeader(body, "To", recipient.String())
		if err != nil {
			return nil, errSMTPAPI
		}
		capture := storage.EmailCapture{Body: body, BlindCopies: blind, CaptureMetadata: metadata, CaptureMetadataUnavailable: unavailable, Tags: tags, CaptureTagsUnavailable: tagsUnavailable}
		weight := storage.EmailCaptureWeight(capture)
		if weight > storage.MaxEmailBatchBytes-total {
			return nil, storage.ErrEmailBatchTooLarge
		}
		total += weight
		captures = append(captures, storage.TimedEmailCapture{Capture: capture, Due: options.due[i]})
	}
	return captures, nil
}
