package mailgun

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/mailaddress"
	"github.com/coreydaley/messagepit/internal/mimeparser"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/tools"
	"github.com/lithammer/shortuuid/v4"
)

func readMIMEMessage(r *http.Request, correlation, environmentID, domain string, due *time.Time) ([]storage.EmailCapture, string, error) {
	var empty []storage.EmailCapture
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		return empty, "", errors.New("multipart form data required")
	}
	reader, err := r.MultipartReader()
	if err != nil {
		return empty, "", err
	}
	var raw []byte
	var recipientData []byte
	recipientDataPresent := false
	var recipients []string
	var headers formHeaders
	variables := make(map[string]string)
	var variableBytes int
	var tagValues []string
	var testMode []string
	trackingFields := make(map[string][]string)
	securityFields := make(map[string][]string)
	var optionBytes int
	var schedule string
	var hasSchedule bool
	for parts := 0; ; parts++ {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return empty, "", err
		}
		if parts >= maxFormParts {
			return empty, "", errors.New("too many form parts")
		}
		data, err := io.ReadAll(part)
		if err != nil {
			return empty, "", err
		}
		name := part.FormName()
		switch name {
		case "to":
			if part.FileName() != "" || !utf8.Valid(data) {
				return empty, "", errors.New("invalid recipient field")
			}
			recipients = append(recipients, string(data))
		case "message":
			if raw != nil || len(data) == 0 {
				return empty, "", errors.New("invalid MIME field")
			}
			raw = data
		case "o:tag":
			if part.FileName() != "" || !utf8.Valid(data) {
				return empty, "", errors.New("invalid tag field")
			}
			tagValues = append(tagValues, string(data))
			optionBytes += len(name) + len(data)
		case "recipient-variables":
			if recipientDataPresent || part.FileName() != "" || !utf8.Valid(data) {
				return empty, "", errors.New("invalid recipient variables")
			}
			recipientData, recipientDataPresent = data, true
		case "o:deliverytime":
			if hasSchedule || part.FileName() != "" || !utf8.Valid(data) {
				return empty, "", errors.New("invalid scheduled time")
			}
			hasSchedule, schedule = true, string(data)
			optionBytes += len(name) + len(data)
		case "o:testmode":
			if part.FileName() != "" || !utf8.Valid(data) {
				return empty, "", errors.New("invalid test mode option")
			}
			testMode = append(testMode, string(data))
			optionBytes += len(name) + len(data)
		case "o:tracking", "o:tracking-opens", "o:tracking-clicks":
			if part.FileName() != "" || !utf8.Valid(data) {
				return empty, "", errors.New("invalid tracking option")
			}
			trackingFields[name] = append(trackingFields[name], string(data))
			optionBytes += len(name) + len(data)
		case "o:dkim", "o:require-tls", "o:skip-verification":
			if part.FileName() != "" || !utf8.Valid(data) {
				return empty, "", errors.New("invalid delivery security option")
			}
			securityFields[name] = append(securityFields[name], string(data))
			optionBytes += len(name) + len(data)
		default:
			if strings.HasPrefix(name, "v:") {
				key := strings.TrimPrefix(name, "v:")
				if part.FileName() != "" || !utf8.Valid(data) {
					return empty, "", errors.New("invalid variable field")
				}
				if _, duplicate := variables[key]; duplicate {
					return empty, "", errors.New("duplicate variable")
				}
				variables[key] = string(data)
				variableBytes += len(name) + len(data)
				continue
			}
			if err := headers.add(name, data, part.FileName(), true); err != nil {
				return empty, "", err
			}
		}
	}
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		return empty, "", err
	}
	if len(recipients) == 0 || raw == nil {
		return empty, "", errors.New("recipients and MIME required")
	}
	if headers.bytes+optionBytes+variableBytes > maxCustomHeaderBytes {
		return empty, "", errors.New("custom options too large")
	}
	if !validTestMode(testMode) {
		return empty, "", errors.New("invalid test mode option")
	}
	tracking, err := CaptureTrackingOptions(trackingFields)
	if err != nil {
		return empty, "", err
	}
	formTracking := len(trackingFields) > 0
	security, err := CaptureDeliverySecurityOptions(securityFields)
	if err != nil {
		return empty, "", err
	}
	formSecurity := len(securityFields) > 0
	if hasSchedule {
		*due, err = mailadapter.ParseScheduledTime(schedule, time.Now())
		if err != nil {
			return empty, "", err
		}
	}
	variableHeader, err := encodeVariableHeader(variables)
	if err != nil {
		return empty, "", err
	}
	tags, err := FormTags(tagValues)
	if err != nil {
		return empty, "", err
	}
	raw, containerData, containerPresent, err := UnwrapRecipientVariableContainer(raw)
	if err != nil {
		return empty, "", err
	}
	message, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return empty, "", err
	}
	if kind, _, parseErr := mime.ParseMediaType(message.Header.Get("Content-Type")); parseErr == nil && (kind == "multipart/mailgun-variables" || kind == "multipart/mailgun-recipient-variables") {
		return empty, "", errors.New("unsupported MIME variable container")
	}
	if headers.hasReplyTo && len(message.Header["Reply-To"]) != 0 {
		return empty, "", errors.New("duplicate reply-to")
	}
	if len(headers.items) > 0 || variableHeader != "" {
		ending := "\n"
		if firstNewline := bytes.IndexByte(raw, '\n'); firstNewline > 0 && raw[firstNewline-1] == '\r' {
			ending = "\r\n"
		}
		var prefix bytes.Buffer
		for _, header := range headers.items {
			prefix.WriteString(header.Name + ": " + header.Value + ending)
		}
		if variableHeader != "" {
			prefix.WriteString("X-Mailgun-Variables: " + strings.ReplaceAll(variableHeader, "\r\n", ending) + ending)
		}
		raw = append(prefix.Bytes(), raw...)
	}
	from := message.Header["From"]
	if len(from) != 1 || len(from[0]) > maxAddressBytes || !validHeader(from[0]) {
		return empty, "", errors.New("invalid MIME sender")
	}
	if _, err := mail.ParseAddress(from[0]); err != nil {
		return empty, "", err
	}
	variableHeaders := message.Header[http.CanonicalHeaderKey("X-Mailgun-Recipient-Variables")]
	if recipientDataPresent || len(variableHeaders) > 0 || containerPresent {
		captures, messageID, err := buildPersonalizedMIMECaptures(r.Context(), environmentID, raw, message, recipients, tags, correlation, recipientData, recipientDataPresent, variableHeaders, containerData, domain)
		if err != nil {
			return empty, "", err
		}
		remaining := storage.MaxEmailBatchBytes
		var heldMetadata mimeHeaderMetadataReservations
		for i := range captures {
			captures[i].Tracking = tracking
			captures[i].DeliverySecurity = security
			message, err := mail.ReadMessage(bytes.NewReader(captures[i].Body))
			if err != nil {
				if !formTracking {
					captures[i].TrackingUnavailable = true
				}
				captures[i].DeliverySecurity, captures[i].DeliverySecurityUnavailable = nil, true
			} else {
				heldMetadata.hold(i, &captures[i], message.Header)
				if !formTracking {
					captures[i].Tracking, captures[i].TrackingUnavailable = MIMEHeaderTracking(message.Header)
				}
				captures[i].DeliverySecurity, captures[i].DeliverySecurityUnavailable = mergeDeliverySecurity(message.Header, security)
			}
			weight := storage.EmailCaptureWeight(captures[i])
			if !formSecurity && weight > remaining && captures[i].DeliverySecurity != nil {
				captures[i].DeliverySecurity, captures[i].DeliverySecurityUnavailable = nil, true
				weight = storage.EmailCaptureWeight(captures[i])
			}
			if !formTracking && weight > remaining && captures[i].Tracking != nil {
				captures[i].Tracking, captures[i].TrackingUnavailable = nil, true
				weight = storage.EmailCaptureWeight(captures[i])
			}
			if weight > remaining {
				return empty, "", storage.ErrEmailBatchTooLarge
			}
			remaining -= weight
		}
		heldMetadata.restore(captures, remaining)
		return captures, messageID, nil
	}
	raw, rendered, err := RenderMIMETemplate(r.Context(), environmentID, raw)
	if err != nil {
		return empty, "", err
	}
	if rendered {
		message, err = mail.ReadMessage(bytes.NewReader(raw))
		if err != nil {
			return empty, "", ErrMIMETemplateInvalid
		}
	}

	// The form's To fields are envelope recipients. Preserve recipients absent
	// from visible headers as blind metadata, and never expose Bcc in raw MIME.
	visible := make(map[string]bool)
	blind := make(map[string]bool)
	var blindCopies []mail.Address
	addressBytes, addressCount := 0, 0
	parse := func(values []string, collect func(*mail.Address)) error {
		for _, value := range values {
			addressBytes += len(value)
			if addressBytes > maxAddressBytes || !validHeader(value) {
				return errors.New("invalid or oversized address field")
			}
			if strings.TrimSpace(value) == "" {
				continue
			}
			addresses, err := mail.ParseAddressList(value)
			if err != nil {
				return err
			}
			for _, address := range addresses {
				addressCount++
				if addressCount > 3*maxRecipients {
					return errors.New("too many addresses")
				}
				collect(address)
			}
		}
		return nil
	}
	addVisible := func(address *mail.Address) { visible[mailaddress.Key(address.Address)] = true }
	for _, name := range []string{"To", "Cc", "Resent-To", "Resent-Cc"} {
		if err := parse(message.Header[name], addVisible); err != nil {
			return empty, "", err
		}
	}
	addBlind := func(address *mail.Address) {
		key := mailaddress.Key(address.Address)
		if !visible[key] && !blind[key] {
			blind[key] = true
			blindCopies = append(blindCopies, *address)
		}
	}
	for _, name := range []string{"Bcc", "Resent-Bcc"} {
		if err := parse(message.Header[name], addBlind); err != nil {
			return empty, "", err
		}
	}
	var envelope []string
	if err := parse(recipients, func(address *mail.Address) {
		envelope = append(envelope, mailaddress.Spec(address.Address))
		addBlind(address)
	}); err != nil {
		return empty, "", err
	}
	if len(envelope) == 0 || len(envelope) > maxRecipients || len(blindCopies) > maxRecipients {
		return empty, "", errors.New("invalid recipient count")
	}
	raw, messageID, err := prepareMIMEHeaders(raw, message, correlation)
	if err != nil {
		return empty, "", err
	}
	if _, err := mimeparser.New().ReadEnvelope(bytes.NewReader(raw)); err != nil {
		return empty, "", err
	}
	updated, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return empty, "", err
	}
	metadata, metadataErr := mailadapter.MIMEHeaderMetadata(r.Context(), updated.Header)
	capture := storage.EmailCapture{Body: raw, BlindCopies: blindCopies, CaptureMetadata: metadata, CaptureMetadataUnavailable: metadataErr != nil, Tags: tags, Tracking: tracking, DeliverySecurity: security}
	capture.Source = captureSource(domain, envelope)
	if config.WorkspaceEnabled() {
		capture.CallbackRecipients = envelope
	}
	if !formTracking {
		capture.Tracking, capture.TrackingUnavailable = MIMEHeaderTracking(updated.Header)
		omitOversizedMIMEHeaderMetadata(&capture, updated.Header, storage.MaxEmailBatchBytes)
		if storage.EmailCaptureWeight(capture) > storage.MaxEmailBatchBytes && capture.Tracking != nil {
			capture.Tracking, capture.TrackingUnavailable = nil, true
		}
	}
	capture.DeliverySecurity, capture.DeliverySecurityUnavailable = mergeDeliverySecurity(updated.Header, security)
	omitOversizedMIMEHeaderMetadata(&capture, updated.Header, storage.MaxEmailBatchBytes)
	if !formSecurity && storage.EmailCaptureWeight(capture) > storage.MaxEmailBatchBytes && capture.DeliverySecurity != nil {
		capture.DeliverySecurity, capture.DeliverySecurityUnavailable = nil, true
	}
	addMIMEHeaderTags(&capture, updated.Header, storage.MaxEmailBatchBytes)
	omitOversizedMIMEHeaderMetadata(&capture, updated.Header, storage.MaxEmailBatchBytes)
	return []storage.EmailCapture{capture}, messageID, nil
}

func prepareMIMEHeaders(raw []byte, message *mail.Message, correlation string) ([]byte, string, error) {
	ids := message.Header["Message-Id"]
	if len(ids) > 1 {
		return nil, "", errors.New("duplicate message ID")
	}
	messageID := shortuuid.New() + "@devlab.invalid"
	if len(ids) == 1 {
		id := strings.TrimSpace(ids[0])
		if len(id) < 3 || len(id) > 998 || id[0] != '<' || id[len(id)-1] != '>' || !validHeader(id) || strings.ContainsAny(id[1:len(id)-1], " <>\t") {
			return nil, "", errors.New("invalid message ID")
		}
		messageID = id[1 : len(id)-1]
	} else {
		var err error
		raw, err = tools.SetMessageHeader(raw, "Message-ID", "<"+messageID+">")
		if err != nil {
			return nil, "", err
		}
	}
	raw, err := tools.RemoveMessageHeaders(raw, []string{"Bcc", "Resent-Bcc"})
	if err != nil {
		return nil, "", err
	}
	if config.WorkspaceEnabled() {
		if correlation == "" {
			values := message.Header[http.CanonicalHeaderKey(storage.CorrelationHeader)]
			if len(values) > 1 || len(values) == 1 && !storage.ValidCorrelationID(values[0]) {
				return nil, "", errors.New("invalid MIME correlation ID")
			}
		} else {
			raw, err = tools.RemoveMessageHeaders(raw, []string{storage.CorrelationHeader})
			if err == nil {
				raw, err = tools.SetMessageHeader(raw, storage.CorrelationHeader, correlation)
			}
			if err != nil {
				return nil, "", err
			}
		}
	}
	return raw, messageID, nil
}
