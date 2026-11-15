// Package sendgrid implements a SendGrid v3 Mail Send API stub for local development.
package sendgrid

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/mailaddress"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/mailtemplate"
	"github.com/coreydaley/messagepit/internal/mimeparser"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/lithammer/shortuuid/v4"
	"golang.org/x/net/http/httpguts"
)

const (
	maxPersonalizations = 1000
	maxRecipients       = 1000
)

// address mirrors SendGrid's {"email":"...","name":"..."} shape.
type address struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

type content struct {
	Type  string `json:"type"`
	Value string `json:"value"`

	transferBase64 bool
}

type attachment struct {
	Content      string  `json:"content"`
	Filename     string  `json:"filename"`
	Type         *string `json:"type"`
	Disposition  *string `json:"disposition"`
	ContentID    *string `json:"content_id"`
	SDKContentID *string `json:"contentId"`

	mediaType   string
	disposition string
	contentID   string
}

// Optional fields may be omitted, but an explicit null is invalid.
type optional[T any] struct {
	value   T
	present bool
}

func (s *optional[T]) UnmarshalJSON(data []byte) error {
	s.present = true
	if string(data) == "null" {
		return errors.New("optional value cannot be null")
	}
	return json.Unmarshal(data, &s.value)
}

type customHeaders map[string]string

func (headers *customHeaders) UnmarshalJSON(data []byte) error {
	if !bytes.Equal(bytes.TrimSpace(data), []byte("null")) && !uniqueRequestObject(data) {
		return errors.New("headers must contain unique string values")
	}
	var values map[string]*string
	if err := json.Unmarshal(data, &values); err != nil {
		return errors.New("headers must contain string values")
	}
	if values == nil {
		*headers = nil
		return nil
	}
	result := make(customHeaders, len(values))
	for name, value := range values {
		if value == nil {
			return errors.New("headers must contain string values")
		}
		result[name] = *value
	}
	*headers = result
	return nil
}

type personalization struct {
	To                  []address         `json:"to"`
	CC                  []address         `json:"cc"`
	BCC                 []address         `json:"bcc"`
	From                optional[address] `json:"from"`
	Subject             optional[string]  `json:"subject"`
	CustomArgs          map[string]string `json:"custom_args"`
	Headers             customHeaders     `json:"headers"`
	TemplateID          json.RawMessage   `json:"template_id"`
	SendAt              json.RawMessage   `json:"send_at"`
	SendEachAt          json.RawMessage   `json:"send_each_at"`
	Substitutions       json.RawMessage   `json:"substitutions"`
	DynamicTemplateData json.RawMessage   `json:"dynamic_template_data"`
	blindCopies         []mail.Address
}

type mailSendRequest struct {
	From                address             `json:"from"`
	Subject             optional[string]    `json:"subject"`
	ReplyTo             optional[address]   `json:"reply_to"`
	ReplyToList         optional[[]address] `json:"reply_to_list"`
	Personalizations    []personalization   `json:"personalizations"`
	Content             []content           `json:"content"`
	Attachments         []attachment        `json:"attachments"`
	CustomArgs          map[string]string   `json:"custom_args"`
	Categories          []string            `json:"categories"`
	Headers             customHeaders       `json:"headers"`
	TemplateID          json.RawMessage     `json:"template_id"`
	SendAt              json.RawMessage     `json:"send_at"`
	SendEachAt          json.RawMessage     `json:"send_each_at"`
	BatchID             json.RawMessage     `json:"batch_id"`
	ASM                 json.RawMessage     `json:"asm"`
	IPPoolName          json.RawMessage     `json:"ip_pool_name"`
	Sections            json.RawMessage     `json:"sections"`
	Substitutions       json.RawMessage     `json:"substitutions"`
	DynamicTemplateData json.RawMessage     `json:"dynamic_template_data"`
	MailSettings        json.RawMessage     `json:"mail_settings"`
	TrackingSettings    json.RawMessage     `json:"tracking_settings"`
}

type unsupportedJSONField struct {
	name  string
	value json.RawMessage
}

func unsupportedSendGridField(fields []unsupportedJSONField) string {
	for _, field := range fields {
		if len(field.value) != 0 {
			return field.name
		}
	}
	return ""
}

func validateAttachment(a *attachment) error {
	if a.Content == "" {
		return errors.New("content is required")
	}
	decoded, err := base64.StdEncoding.Strict().DecodeString(a.Content)
	if err != nil || len(decoded) == 0 {
		return errors.New("content must be valid base64")
	}
	a.Content = base64.StdEncoding.EncodeToString(decoded)
	if a.Filename == "" || !validAttachmentText(a.Filename) || mime.FormatMediaType("attachment", map[string]string{"filename": a.Filename}) == "" {
		return errors.New("filename is invalid")
	}
	a.mediaType = "application/octet-stream"
	if a.Type != nil {
		if !validAttachmentText(*a.Type) {
			return errors.New("type is invalid")
		}
		mediaType, params, err := mime.ParseMediaType(*a.Type)
		if err != nil || strings.Count(mediaType, "/") != 1 || len(params) != 0 {
			return errors.New("type is invalid")
		}
		a.mediaType = mediaType
	}
	a.disposition = "attachment"
	if a.Disposition != nil {
		if *a.Disposition != "attachment" && *a.Disposition != "inline" {
			return errors.New("disposition is invalid")
		}
		a.disposition = *a.Disposition
	}
	if a.ContentID != nil && a.SDKContentID != nil && *a.ContentID != *a.SDKContentID {
		return errors.New("content_id values conflict")
	}
	if a.ContentID != nil {
		a.contentID = *a.ContentID
	} else if a.SDKContentID != nil {
		a.contentID = *a.SDKContentID
	}
	if !validAttachmentText(a.contentID) || strings.ContainsAny(a.contentID, " <>") {
		return errors.New("content_id is invalid")
	}
	return nil
}

func validAttachmentText(value string) bool {
	return utf8.ValidString(value) && !strings.ContainsFunc(value, unicode.IsControl)
}

func replyAddresses(msg *mailSendRequest) ([]address, error) {
	if msg.ReplyTo.present && msg.ReplyToList.present {
		return nil, errors.New("reply_to and reply_to_list cannot both be set")
	}
	replies := msg.ReplyToList.value
	if msg.ReplyTo.present {
		replies = []address{msg.ReplyTo.value}
	}
	if len(replies) > maxRecipients {
		return nil, errors.New("too many reply-to addresses")
	}
	return replies, nil
}

func parseNamedAddress(value address) (*mail.Address, error) {
	parsed, err := mail.ParseAddress(value.Email)
	if err != nil {
		return nil, err
	}
	if value.Name != "" {
		parsed.Name = value.Name
	}
	if !httpguts.ValidHeaderFieldValue(parsed.Name) {
		return nil, errors.New("invalid display name")
	}
	return parsed, nil
}

func validateReplyAddresses(replies []address) error {
	seen := make(map[string]struct{}, len(replies))
	for _, reply := range replies {
		parsed, err := parseNamedAddress(reply)
		if err != nil {
			return errors.New("invalid reply-to address")
		}
		key := mailaddress.Key(parsed.Address)
		if _, exists := seen[key]; exists {
			return errors.New("duplicate reply-to address")
		}
		seen[key] = struct{}{}
	}
	return nil
}

// jsonError writes an error response in SendGrid's {"errors":[{"message":"..."}]} shape.
func jsonError(w http.ResponseWriter, status int, msg string) {
	type item struct {
		Message string `json:"message"`
	}
	type body struct {
		Errors []item `json:"errors"`
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body{Errors: []item{{Message: msg}}})
}

func validGeneratedHeaderValue(value string) bool {
	return httpguts.ValidHeaderFieldValue(mailadapter.SanitizeHeaderValue(value))
}

func validCustomArgs(args map[string]string) bool {
	return validGeneratedHeaderValue(args["notification_id"]) && validGeneratedHeaderValue(args["mp_scenario"])
}

// validateCustomHeaders prevents malformed or conflicting MIME fields.
// The reserved fields include the headers that SendGrid does not allow callers
// to override and fields generated by this adapter.
func validateCustomHeaders(headers map[string]string) error {
	seen := make(map[string]struct{}, len(headers))
	for name, value := range headers {
		if !httpguts.ValidHeaderFieldName(name) {
			return errors.New("invalid custom header name")
		}
		// Keep the existing CR/LF sanitization while rejecting other controls.
		if !validGeneratedHeaderValue(value) {
			return errors.New("invalid custom header value")
		}
		key := strings.ToLower(name)
		if _, ok := seen[key]; ok {
			return errors.New("duplicate custom header name")
		}
		seen[key] = struct{}{}
		switch key {
		case "x-sg-id", "x-sg-eid", "received", "dkim-signature", "content-type", "content-transfer-encoding", "to", "from", "subject", "reply-to", "cc", "bcc", "date", "mime-version":
			return errors.New("reserved custom header name")
		}
	}
	return nil
}

// CreateMessage handles POST /v3/mail/send (SendGrid v3 Mail Send API).
// It stores the email in the MessagePit mailbox; the storage layer then replays
// the SendGrid event lifecycle to the configured event webhook. Categories and
// custom_args are handed over via the X-SMTPAPI header, the same mechanism real
// SendGrid uses to carry them across an SMTP hop.
func CreateMessage(w http.ResponseWriter, r *http.Request) {
	mailadapter.LimitBody(w, r)

	environmentID := ""
	var captureToken storage.ServiceToken
	if config.WorkspaceEnabled() {
		token, err := serviceauth.Bearer(r)
		if err != nil {
			status, message := serviceauth.CaptureError(err)
			jsonError(w, status, message)
			return
		}
		captureToken = token
		environmentID = token.EnvironmentID
	} else if !mailadapter.BearerAuth(w, r, config.SendGridAPIKey, "[sendgrid]") {
		return
	}
	requested, err := mailadapter.ValidationOnly(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}

	b, err := readMailSendBody(r)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) || errors.Is(err, errMailSendBodyTooLarge) {
			jsonError(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else if errors.Is(err, errMailSendEncoding) {
			jsonError(w, http.StatusBadRequest, "unsupported content encoding")
		} else {
			jsonError(w, http.StatusBadRequest, "failed to read request body")
		}
		return
	}

	// encoding/json otherwise replaces malformed Unicode with U+FFFD silently.
	if !utf8.Valid(b) || !qa.ValidJSONSurrogates(b) {
		jsonError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	var msg mailSendRequest
	if err := json.Unmarshal(b, &msg); err != nil {
		logger.Log().Warnf("[sendgrid] invalid JSON: %s", err)
		jsonError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if !uniqueRequestFields(b) {
		jsonError(w, http.StatusBadRequest, "duplicate or invalid request fields")
		return
	}
	if len(r.Header.Values("On-Behalf-Of")) != 0 {
		jsonError(w, http.StatusBadRequest, "delegated accounts are not supported")
		return
	}
	if field := unsupportedSendGridField([]unsupportedJSONField{
		{"asm", msg.ASM},
		{"ip_pool_name", msg.IPPoolName},
		{"sections", msg.Sections},
	}); field != "" {
		jsonError(w, http.StatusBadRequest, field+" is not supported")
		return
	}
	validationOnly, err := validationOnlyMailSettings(msg.MailSettings, requested)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	bypassSuppressions := false
	if config.WorkspaceEnabled() {
		bypassSuppressions, err = parseSuppressionBypass(msg.MailSettings)
		if err != nil {
			jsonError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	footer, err := parseMailFooter(msg.MailSettings)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	blindCopy, err := parseMailBCC(msg.MailSettings)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	tracking, err := parseTrackingSettings(msg.TrackingSettings)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	batchID, err := scheduledBatchID(msg.BatchID)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	dueTimes, hasSchedule, err := scheduleTimes(&msg, time.Now())
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	// A batch ID must be verified atomically even when every capture is due now.
	hasSchedule = hasSchedule || batchID != ""
	if field := unsupportedSendGridField([]unsupportedJSONField{
		{"substitutions", msg.Substitutions},
		{"dynamic_template_data", msg.DynamicTemplateData},
	}); field != "" {
		jsonError(w, http.StatusBadRequest, field+" is not supported")
		return
	}
	var selectedTemplate *storage.EmailTemplate
	var selectedLayout *mailtemplate.Definition
	if len(msg.TemplateID) != 0 {
		var id string
		if environmentID == "" || json.Unmarshal(msg.TemplateID, &id) != nil || !validDynamicTemplateID(id) {
			jsonError(w, http.StatusBadRequest, "template_id is invalid or unavailable")
			return
		}
		item, err := storage.GetEmailTemplate(r.Context(), environmentID, id)
		if err != nil {
			if errors.Is(err, storage.ErrEmailTemplateNotFound) {
				jsonError(w, http.StatusBadRequest, "template_id is invalid or unavailable")
			} else {
				jsonError(w, http.StatusInternalServerError, "unable to read template")
			}
			return
		}
		selectedTemplate = &item
		selectedLayout, err = storage.ResolveEmailTemplateLayout(r.Context(), environmentID, item)
		if err != nil {
			if errors.Is(err, storage.ErrInvalidEmailTemplate) || errors.Is(err, storage.ErrEmailTemplateChanged) {
				jsonError(w, http.StatusBadRequest, "template_id is invalid or unavailable")
			} else {
				jsonError(w, http.StatusInternalServerError, "unable to read template")
			}
			return
		}
	}
	if selectedTemplate == nil && len(msg.Content) == 0 {
		jsonError(w, http.StatusBadRequest, "content is required without a template")
		return
	}
	if err := validateCustomHeaders(msg.Headers); err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !validCustomArgs(msg.CustomArgs) {
		jsonError(w, http.StatusBadRequest, "invalid custom argument")
		return
	}
	if environmentID != "" {
		correlationID := r.Header.Get(storage.CorrelationHeader)
		if !storage.ValidCorrelationID(correlationID) {
			jsonError(w, http.StatusBadRequest, "invalid correlation ID")
			return
		}
		for name, value := range msg.Headers {
			if strings.EqualFold(name, storage.CorrelationHeader) {
				if !storage.ValidCorrelationID(value) {
					jsonError(w, http.StatusBadRequest, "invalid correlation ID")
					return
				}
				if correlationID != "" {
					delete(msg.Headers, name)
				}
			}
		}
		if correlationID != "" {
			if msg.Headers == nil {
				msg.Headers = make(map[string]string)
			}
			msg.Headers[storage.CorrelationHeader] = correlationID
		}
	}

	if msg.From.Email == "" || len(msg.Personalizations) == 0 {
		jsonError(w, http.StatusBadRequest, "from and personalizations are required")
		return
	}
	if msg.Subject.present && (msg.Subject.value == "" || !httpguts.ValidHeaderFieldValue(msg.Subject.value)) {
		jsonError(w, http.StatusBadRequest, "subject is invalid")
		return
	}
	if len(msg.Personalizations) > maxPersonalizations {
		jsonError(w, http.StatusBadRequest, "too many personalizations")
		return
	}
	if err := addMailBCC(&msg, blindCopy); err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(msg.Content) > mimeparser.MaxParts {
		jsonError(w, http.StatusBadRequest, "too many content parts")
		return
	}
	if len(msg.Attachments) > mimeparser.MaxParts {
		jsonError(w, http.StatusBadRequest, "too many attachments")
		return
	}
	for i := range msg.Attachments {
		if err := validateAttachment(&msg.Attachments[i]); err != nil {
			jsonError(w, http.StatusBadRequest, fmt.Sprintf("attachments[%d].%s", i, err))
			return
		}
	}

	if _, err := parseNamedAddress(msg.From); err != nil {
		jsonError(w, http.StatusBadRequest, "invalid from address")
		return
	}
	replies, err := replyAddresses(&msg)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}

	recipientCount := 0
	blindCopyBytes := 0
	for i, p := range msg.Personalizations {
		if field := unsupportedSendGridField([]unsupportedJSONField{
			{"template_id", p.TemplateID},
		}); field != "" {
			jsonError(w, http.StatusBadRequest, fmt.Sprintf("personalizations[%d].%s is not supported", i, field))
			return
		}
		if selectedTemplate == nil && len(p.DynamicTemplateData) != 0 {
			jsonError(w, http.StatusBadRequest, fmt.Sprintf("personalizations[%d].dynamic_template_data is not supported without a template", i))
			return
		}
		if selectedTemplate != nil && len(p.Substitutions) != 0 {
			jsonError(w, http.StatusBadRequest, fmt.Sprintf("personalizations[%d].substitutions cannot be combined with a template", i))
			return
		}
		if err := validateCustomHeaders(p.Headers); err != nil {
			jsonError(w, http.StatusBadRequest, fmt.Sprintf("personalizations[%d].headers: %s", i, err))
			return
		}
		if environmentID != "" {
			for name, value := range p.Headers {
				if strings.EqualFold(name, storage.CorrelationHeader) {
					if !storage.ValidCorrelationID(value) {
						jsonError(w, http.StatusBadRequest, "invalid correlation ID")
						return
					}
					if r.Header.Get(storage.CorrelationHeader) != "" {
						delete(p.Headers, name)
					}
				}
			}
		}
		if p.From.present {
			if _, err := parseNamedAddress(p.From.value); err != nil {
				jsonError(w, http.StatusBadRequest, fmt.Sprintf("personalizations[%d].from is invalid", i))
				return
			}
		}
		if p.Subject.present && (p.Subject.value == "" || !httpguts.ValidHeaderFieldValue(p.Subject.value)) {
			jsonError(w, http.StatusBadRequest, fmt.Sprintf("personalizations[%d].subject is invalid", i))
			return
		}
		if selectedTemplate == nil && !p.Subject.present && !msg.Subject.present {
			jsonError(w, http.StatusBadRequest, fmt.Sprintf("personalizations[%d].subject is required", i))
			return
		}
		if !validCustomArgs(p.CustomArgs) {
			jsonError(w, http.StatusBadRequest, fmt.Sprintf("personalizations[%d].custom_args is invalid", i))
			return
		}
		if len(p.To) == 0 {
			jsonError(w, http.StatusBadRequest, fmt.Sprintf("personalizations[%d].to is required", i))
			return
		}
		seenRecipients := make(map[string]struct{})
		for _, recipients := range []struct {
			name      string
			addresses []address
		}{
			{"to", p.To}, {"cc", p.CC}, {"bcc", p.BCC},
		} {
			if len(recipients.addresses) > maxRecipients-recipientCount {
				jsonError(w, http.StatusBadRequest, "too many recipients")
				return
			}
			recipientCount += len(recipients.addresses)
			for j, recipient := range recipients.addresses {
				parsed, err := parseNamedAddress(recipient)
				if err != nil {
					jsonError(w, http.StatusBadRequest, fmt.Sprintf("personalizations[%d].%s[%d] is invalid", i, recipients.name, j))
					return
				}
				key := mailaddress.Key(parsed.Address)
				if _, exists := seenRecipients[key]; exists {
					jsonError(w, http.StatusBadRequest, fmt.Sprintf("personalizations[%d] contains duplicate recipients", i))
					return
				}
				seenRecipients[key] = struct{}{}
				if recipients.name == "bcc" {
					msg.Personalizations[i].blindCopies = append(msg.Personalizations[i].blindCopies, *parsed)
				}
			}
		}
		weight := storage.EmailCaptureWeight(storage.EmailCapture{BlindCopies: msg.Personalizations[i].blindCopies})
		if weight > 0 && weight > (storage.MaxEmailBatchBytes-blindCopyBytes)/len(p.To) {
			jsonError(w, http.StatusRequestEntityTooLarge, "expanded blind-recipient data too large")
			return
		}
		blindCopyBytes += weight * len(p.To)
	}

	for i, c := range msg.Content {
		if c.Type == "" {
			jsonError(w, http.StatusBadRequest, fmt.Sprintf("content[%d].type is required (minLength=1)", i))
			return
		}
		if c.Value == "" {
			jsonError(w, http.StatusBadRequest, fmt.Sprintf("content[%d].value is required (minLength=1)", i))
			return
		}
		mediaType, params, err := mime.ParseMediaType(c.Type)
		if err != nil || strings.Count(mediaType, "/") != 1 {
			jsonError(w, http.StatusBadRequest, fmt.Sprintf("content[%d].type is invalid", i))
			return
		}
		if _, exists := params["charset"]; !exists {
			params["charset"] = "UTF-8"
		}
		msg.Content[i].Type = mime.FormatMediaType(mediaType, params)
		if msg.Content[i].Type == "" {
			jsonError(w, http.StatusBadRequest, fmt.Sprintf("content[%d].type is invalid", i))
			return
		}
	}

	var prepared []preparedPersonalization
	if selectedTemplate != nil {
		prepared, err = prepareDynamicPersonalizations(&msg, replies, selectedTemplate, selectedLayout)
	} else {
		prepared, err = preparePersonalizations(&msg, replies)
	}
	if err == nil {
		err = applyMailFooter(&msg, prepared, footer)
	}
	if err == nil {
		err = encodeTextContent(&msg, prepared)
	}
	if err != nil {
		if errors.Is(err, errTextCharsetWorkLimit) {
			jsonError(w, http.StatusRequestEntityTooLarge, "too many non-UTF-8 text parts")
		} else if errors.Is(err, errExpandedPersonalization) {
			jsonError(w, http.StatusRequestEntityTooLarge, "expanded email batch too large")
		} else {
			jsonError(w, http.StatusBadRequest, err.Error())
		}
		return
	}

	username := "sendgrid"
	var batchCaptures []storage.EmailCapture
	var captureDueTimes []time.Time
	batchBytes := 0
	var tags []string
	tagsUnavailable := false
	if len(msg.Categories) > 0 {
		if storage.ValidEmailCaptureTags(msg.Categories) {
			tags = msg.Categories
		} else {
			tagsUnavailable = true
		}
	}

	for i, p := range msg.Personalizations {
		// Merge custom_args: message-level first, personalization overrides.
		merged := make(map[string]string, len(msg.CustomArgs)+len(p.CustomArgs))
		for k, v := range msg.CustomArgs {
			merged[k] = v
		}
		for k, v := range p.CustomArgs {
			merged[k] = v
		}
		metadataValid := len(merged) == 0 || storage.ValidCaptureMetadata(merged)
		for recipientIndex, to := range p.To {
			mimeBytes := buildMIME(&msg, &p, to, merged, prepared[i])
			if validationOnly {
				if err := mailadapter.ValidateMIME(mimeBytes); err != nil {
					if mimeparser.IsPartLimitError(err) {
						jsonError(w, http.StatusBadRequest, "too many MIME parts")
					} else {
						jsonError(w, http.StatusBadRequest, "invalid MIME content")
					}
					return
				}
			}
			capture := storage.EmailCapture{Body: mimeBytes, BlindCopies: p.blindCopies, Tags: tags, CaptureTagsUnavailable: tagsUnavailable, Tracking: tracking}
			if environmentID != "" {
				parsed, err := parseNamedAddress(to)
				if err != nil {
					jsonError(w, http.StatusBadRequest, "invalid recipient address")
					return
				}
				capture.CallbackRecipients = []string{mailaddress.Spec(parsed.Address)}
				if recipientIndex == 0 {
					for _, addresses := range [][]address{p.CC, p.BCC} {
						for _, recipient := range addresses {
							parsed, err := parseNamedAddress(recipient)
							if err != nil {
								jsonError(w, http.StatusBadRequest, "invalid recipient address")
								return
							}
							capture.CallbackRecipients = append(capture.CallbackRecipients, mailaddress.Spec(parsed.Address))
						}
					}
				}
			}
			if len(merged) > 0 {
				if metadataValid {
					capture.CaptureMetadata = merged
				} else {
					capture.CaptureMetadataUnavailable = true
				}
			}
			if environmentID != "" || hasSchedule {
				callbackWeight := storage.EmailCaptureWeight(storage.EmailCapture{CallbackRecipients: capture.CallbackRecipients})
				trackingWeight := storage.EmailCaptureWeight(storage.EmailCapture{Tracking: capture.Tracking})
				if len(mimeBytes)+callbackWeight+trackingWeight > storage.MaxEmailBatchBytes-batchBytes {
					jsonError(w, http.StatusRequestEntityTooLarge, "expanded email batch too large")
					return
				}
				batchBytes += len(mimeBytes) + callbackWeight + trackingWeight
				batchCaptures = append(batchCaptures, capture)
				if hasSchedule {
					captureDueTimes = append(captureDueTimes, dueTimes[i])
				}
				continue
			}
			if validationOnly {
				continue
			}
			id, err := storage.StoreStandaloneEmailCapture(capture, &username)
			if err != nil {
				if mimeparser.IsPartLimitError(err) {
					jsonError(w, http.StatusBadRequest, "too many MIME parts")
					return
				}
				logger.Log().Errorf("[sendgrid] failed to store email for %s: %s", to.Email, err)
				jsonError(w, http.StatusInternalServerError, "failed to store email")
				return
			}
			logger.Log().Debugf("[sendgrid] stored email %s for %s", id, to.Email)
		}
	}
	if environmentID != "" || hasSchedule {
		// Preserve the existing batch acceptance limit. The original fields are
		// retained in X-SMTPAPI, so omit index copies that exceed the limit.
		if blindCopyBytes > storage.MaxEmailBatchBytes-batchBytes {
			jsonError(w, http.StatusRequestEntityTooLarge, "expanded email batch too large")
			return
		}
		remaining := storage.MaxEmailBatchBytes - batchBytes - blindCopyBytes
		for i := range batchCaptures {
			capture := &batchCaptures[i]
			extra := storage.EmailCaptureWeight(storage.EmailCapture{CaptureMetadata: capture.CaptureMetadata})
			if extra > remaining {
				capture.CaptureMetadata = nil
				capture.CaptureMetadataUnavailable = true
			} else {
				remaining -= extra
			}
		}
		// Reserve the existing metadata index before adding optional tag copies.
		for i := range batchCaptures {
			capture := &batchCaptures[i]
			extra := storage.EmailCaptureWeight(storage.EmailCapture{Tags: capture.Tags})
			if extra > remaining {
				capture.Tags = nil
				capture.CaptureTagsUnavailable = true
			} else {
				remaining -= extra
			}
		}
		if validationOnly {
			if batchID != "" {
				tokenID := ""
				if environmentID != "" && !config.OpenWorkspace {
					tokenID = captureToken.ID
				}
				batch, err := storage.ReadScheduledEmailBatch(r.Context(), environmentID, tokenID, batchID)
				if err != nil {
					scheduledBatchError(w, err, http.StatusBadRequest, http.StatusTooManyRequests)
					return
				}
				if !time.Now().Before(batch.Expires) {
					jsonError(w, http.StatusBadRequest, "batch_id is invalid or unavailable")
					return
				}
			}
			if bypassSuppressions {
				w.Header().Set("X-MIM-DevLab-Simulation", "true")
			}
			respondValidationOnly(w, r, captureToken)
			return
		}
		var ids []string
		tokenID := ""
		if environmentID != "" && !config.OpenWorkspace {
			tokenID = captureToken.ID
		}
		if hasSchedule {
			timed := make([]storage.TimedEmailCapture, len(batchCaptures))
			for i, capture := range batchCaptures {
				timed[i] = storage.TimedEmailCapture{Capture: capture, Due: captureDueTimes[i]}
			}
			if batchID != "" {
				err = storage.StoreTimedEmailCapturesInBatch(r.Context(), environmentID, tokenID, batchID, timed, &username, environmentID != "" && !bypassSuppressions)
			} else if environmentID != "" && !bypassSuppressions {
				err = storage.StoreTimedEmailCapturesRejectingSuppressions(r.Context(), environmentID, tokenID, timed, &username)
			} else {
				err = storage.StoreTimedEmailCaptures(r.Context(), environmentID, tokenID, timed, &username)
			}
		} else if !bypassSuppressions {
			err = storage.StoreEmailCapturesRejectingSuppressions(r.Context(), environmentID, tokenID, batchCaptures, &username)
		} else if config.OpenWorkspace {
			ids, err = storage.StoreEmailCapturesInEnvironment(r.Context(), environmentID, batchCaptures, &username)
		} else {
			ids, err = storage.StoreServiceEmailCaptures(r.Context(), captureToken, batchCaptures, &username)
		}
		if err != nil {
			switch {
			case errors.Is(err, storage.ErrEmailRecipientSuppressed):
				w.Header().Set("X-MIM-DevLab-Simulation", "true")
				w.Header().Set("Cache-Control", "no-store")
				jsonError(w, http.StatusUnprocessableEntity, "a recipient is suppressed in this local environment")
			case errors.Is(err, storage.ErrInvalidToken):
				status, message := serviceauth.CaptureError(serviceauth.ErrUnauthorized)
				jsonError(w, status, message)
			case errors.Is(err, storage.ErrEnvironmentNotFound):
				status, message := serviceauth.CaptureError(serviceauth.ErrUnauthorized)
				jsonError(w, status, message)
			case errors.Is(err, storage.ErrEmailSuppressionsUnavailable):
				jsonError(w, http.StatusNotImplemented, "suppression store is unavailable")
			case errors.Is(err, storage.ErrEmailBatchTooLarge), errors.Is(err, storage.ErrEmailCallbackTooLarge):
				jsonError(w, http.StatusRequestEntityTooLarge, "expanded email batch too large")
			case errors.Is(err, storage.ErrScheduledEmailLimit):
				jsonError(w, http.StatusTooManyRequests, "scheduled email queue is full")
			case errors.Is(err, storage.ErrScheduledEmailBatchNotFound), errors.Is(err, storage.ErrScheduledEmailBatchExpired), errors.Is(err, storage.ErrScheduledEmailBatchConflict), errors.Is(err, storage.ErrScheduledEmailBatchTooLate):
				jsonError(w, http.StatusBadRequest, "batch_id is invalid or unavailable")
			case errors.Is(err, storage.ErrScheduledEmailBatchLimit):
				jsonError(w, http.StatusTooManyRequests, "scheduled email batch limit reached")
			case errors.Is(err, storage.ErrEmailCallbackQueueFull), errors.Is(err, storage.ErrEmailCallbackUnavailable):
				jsonError(w, http.StatusServiceUnavailable, "email callback service is unavailable")
			case mimeparser.IsPartLimitError(err):
				jsonError(w, http.StatusBadRequest, "too many MIME parts")
			default:
				logger.Log().Error("[sendgrid] failed to store email batch")
				jsonError(w, http.StatusInternalServerError, "failed to store email")
			}
			return
		}
		for _, id := range ids {
			logger.Log().Debugf("[sendgrid] stored scoped email %s", id)
		}
	}
	if validationOnly {
		respondValidationOnly(w, r, captureToken)
		return
	}

	// 202 Accepted — no body, matching real SendGrid.
	if bypassSuppressions || batchID != "" {
		w.Header().Set("X-MIM-DevLab-Simulation", "true")
	}
	w.WriteHeader(http.StatusAccepted)
}

// buildMIME constructs a minimal RFC 2822 MIME message from a v3 API payload.
// Categories and custom_args are serialised into X-SMTPAPI so the storage layer
// can attach them to the event webhook; X-Notification-Id is still emitted for
// backwards compatibility with existing integrations.
func buildMIME(msg *mailSendRequest, p *personalization, to address, customArgs map[string]string, rendered preparedPersonalization) []byte {
	var buf bytes.Buffer

	from := msg.From
	if p.From.present {
		from = p.From.value
	}
	fromStr, _ := mailadapter.FormatAddress(from.Email, from.Name)
	toStr, _ := mailadapter.FormatAddress(to.Email, to.Name)

	fmt.Fprintf(&buf, "Date: %s\r\n", time.Now().UTC().Format("Mon, 02 Jan 2006 15:04:05 +0000"))
	fmt.Fprintf(&buf, "From: %s\r\n", fromStr)
	fmt.Fprintf(&buf, "To: %s\r\n", toStr)
	if len(rendered.replies) > 0 {
		addresses := make([]string, len(rendered.replies))
		for i, reply := range rendered.replies {
			addresses[i], _ = mailadapter.FormatAddress(reply.Email, reply.Name)
		}
		fmt.Fprintf(&buf, "Reply-To: %s\r\n", strings.Join(addresses, ", "))
	}

	if len(p.CC) > 0 {
		addrs := make([]string, len(p.CC))
		for i, a := range p.CC {
			addrs[i], _ = mailadapter.FormatAddress(a.Email, a.Name)
		}
		fmt.Fprintf(&buf, "Cc: %s\r\n", strings.Join(addrs, ", "))
	}

	fmt.Fprintf(&buf, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", rendered.subject))
	fmt.Fprintf(&buf, "MIME-Version: 1.0\r\n")

	type header struct{ name, value string }
	headers := make(map[string]header, len(msg.Headers)+len(p.Headers))
	for name, value := range msg.Headers {
		headers[strings.ToLower(name)] = header{name, value}
	}
	for name, value := range p.Headers {
		headers[strings.ToLower(name)] = header{name, value}
	}
	for _, item := range headers {
		fmt.Fprintf(&buf, "%s: %s\r\n", item.name, mailadapter.SanitizeHeaderValue(item.value))
	}

	if notificationID := customArgs["notification_id"]; notificationID != "" {
		fmt.Fprintf(&buf, "X-Notification-Id: %s\r\n", mailadapter.SanitizeHeaderValue(notificationID))
	}

	if scenario := customArgs["mp_scenario"]; scenario != "" {
		fmt.Fprintf(&buf, "%s: %s\r\n", mailevents.ScenarioHeader, mailadapter.SanitizeHeaderValue(scenario))
	}

	if smtpAPI := mailevents.BuildSMTPAPI(msg.Categories, customArgs); smtpAPI != "" {
		fmt.Fprintf(&buf, "%s: %s\r\n", mailevents.SMTPAPIHeader, smtpAPI)
	}

	if len(msg.Attachments) == 0 {
		writeContent(&buf, rendered.content)
		return buf.Bytes()
	}

	boundary := "MP" + shortuuid.New()
	fmt.Fprintf(&buf, "Content-Type: multipart/mixed; boundary=%q\r\n\r\n", boundary)
	fmt.Fprintf(&buf, "--%s\r\n", boundary)
	writeContent(&buf, rendered.content)
	for _, a := range msg.Attachments {
		fmt.Fprintf(&buf, "--%s\r\n", boundary)
		fmt.Fprintf(&buf, "Content-Type: %s\r\n", a.mediaType)
		fmt.Fprintf(&buf, "Content-Disposition: %s\r\n", mime.FormatMediaType(a.disposition, map[string]string{"filename": a.Filename}))
		if a.contentID != "" {
			fmt.Fprintf(&buf, "Content-ID: <%s>\r\n", a.contentID)
		}
		buf.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
		encoded := a.Content
		for len(encoded) > 76 {
			buf.WriteString(encoded[:76] + "\r\n")
			encoded = encoded[76:]
		}
		buf.WriteString(encoded + "\r\n")
	}
	fmt.Fprintf(&buf, "--%s--\r\n", boundary)
	return buf.Bytes()
}

func writeContent(buf *bytes.Buffer, parts []content) {
	switch len(parts) {
	case 0:
		fmt.Fprintf(buf, "Content-Type: text/plain; charset=UTF-8\r\n\r\n\r\n")
	case 1:
		writeContentPart(buf, parts[0])
	default:
		boundary := "MP" + shortuuid.New()
		fmt.Fprintf(buf, "Content-Type: multipart/alternative; boundary=%q\r\n\r\n", boundary)
		for _, c := range parts {
			fmt.Fprintf(buf, "--%s\r\n", boundary)
			writeContentPart(buf, c)
		}
		fmt.Fprintf(buf, "--%s--\r\n", boundary)
	}
}

func writeContentPart(buf *bytes.Buffer, part content) {
	fmt.Fprintf(buf, "Content-Type: %s\r\n", part.Type)
	if part.transferBase64 {
		buf.WriteString("Content-Transfer-Encoding: base64\r\n")
	}
	fmt.Fprintf(buf, "\r\n%s\r\n", part.Value)
}
