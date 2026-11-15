// Package mailgun captures a subset of Mailgun's send API for local testing.
package mailgun

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/mail"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/mailaddress"
	"github.com/coreydaley/messagepit/internal/mimeparser"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
	"github.com/lithammer/shortuuid/v4"
	"golang.org/x/net/http/httpguts"
)

const (
	maxFormParts    = 2100
	maxRecipients   = 1000
	maxFiles        = mimeparser.MaxParts - 3
	maxAddressBytes = 512 << 10
	// A single JSON pair must fit on one MIME header line.
	maxVariablePairBytes = 950
)

type message struct {
	from                *mail.Address
	to, cc, bcc         []*mail.Address
	replyTo             []*mail.Address
	subject             string
	text, ampHTML, html string
	files               []mailadapter.MIMEFile
	variables           map[string]string
	variablesHeader     string
	headers             []mailadapter.MIMEHeader
	tags                []string
	template            string
	templateVersion     int64
	templateData        json.RawMessage
	generateText        bool
	recipients          map[string]recipientVariables
	scheduled           time.Time
	tracking            *storage.EmailTracking
	deliverySecurity    *storage.EmailDeliverySecurity
}

func jsonError(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": message})
}

// Every capture is already local; this option does not change delivery behavior.
func validTestMode(values []string) bool {
	return len(values) == 0 || len(values) == 1 && (values[0] == "yes" || values[0] == "true" || values[0] == "no")
}

// CreateMessage captures the supported multipart Mailgun send fields.
func CreateMessage(w http.ResponseWriter, r *http.Request) {
	captureMessage(w, r, func(r *http.Request, correlation, environmentID, domain string) ([]storage.EmailCapture, string, time.Time, error) {
		msg, err := readMessage(r)
		if err != nil {
			return nil, "", time.Time{}, err
		}
		if msg.template != "" {
			generateText := msg.generateText
			if msg.recipients != nil {
				msg.generateText = false
			}
			if err := renderMessageTemplate(r.Context(), environmentID, msg); err != nil {
				return nil, "", time.Time{}, err
			}
			msg.generateText = generateText
		}
		messageID := shortuuid.New() + "@devlab.invalid"
		captures, err := buildMessageCaptures(r.Context(), msg, correlation, messageID, domain)
		return captures, messageID, msg.scheduled, err
	})
}

// CreateMIMEMessage captures a prebuilt MIME message and its envelope recipients.
func CreateMIMEMessage(w http.ResponseWriter, r *http.Request) {
	captureMessage(w, r, func(r *http.Request, correlation, environmentID, domain string) ([]storage.EmailCapture, string, time.Time, error) {
		var due time.Time
		captures, id, err := readMIMEMessage(r, correlation, environmentID, domain, &due)
		return captures, id, due, err
	})
}

func captureMessage(w http.ResponseWriter, r *http.Request, read func(*http.Request, string, string, string) ([]storage.EmailCapture, string, time.Time, error)) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var token storage.ServiceToken
	if config.WorkspaceEnabled() {
		if !config.OpenWorkspace && len(r.Header.Values("Authorization")) != 1 {
			jsonError(w, http.StatusUnauthorized, "invalid service credential")
			return
		}
		var err error
		token, err = serviceauth.Basic(r, "api")
		if err != nil {
			code, message := serviceauth.CaptureError(err)
			jsonError(w, code, message)
			return
		}
	} else if config.SendGridAPIKey != "" {
		username, password, ok := r.BasicAuth()
		if len(r.Header.Values("Authorization")) != 1 || !ok || username != "api" || subtle.ConstantTimeCompare([]byte(password), []byte(config.SendGridAPIKey)) != 1 {
			jsonError(w, http.StatusUnauthorized, "invalid API key")
			return
		}
	}
	domain := mux.Vars(r)["domain"]
	if domain == "" {
		// Direct handler fixtures do not pass through the router.
		parts := strings.Split(r.URL.Path, "/")
		if len(parts) == 4 && parts[1] == "v3" && (parts[3] == "messages" || parts[3] == "messages.mime") {
			domain = parts[2]
		}
	}
	domain, validDomain := normalizeSourceDomain(domain)
	if !validDomain {
		jsonError(w, http.StatusBadRequest, "invalid source domain")
		return
	}
	validationOnly, err := mailadapter.ValidationOnly(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	correlation := ""
	if config.WorkspaceEnabled() {
		correlation = r.Header.Get(storage.CorrelationHeader)
		if !storage.ValidCorrelationID(correlation) {
			jsonError(w, http.StatusBadRequest, "invalid correlation ID")
			return
		}
	}
	mailadapter.LimitBody(w, r)
	captures, messageID, due, err := read(r, correlation, token.EnvironmentID, domain)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.Is(err, errTemplateStorage) {
			jsonError(w, http.StatusInternalServerError, "unable to read template")
		} else if errors.Is(err, storage.ErrEmailBatchTooLarge) {
			jsonError(w, http.StatusRequestEntityTooLarge, "expanded email batch too large")
		} else if errors.As(err, &tooLarge) {
			jsonError(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			jsonError(w, http.StatusBadRequest, "invalid or unsupported message")
		}
		return
	}
	for _, capture := range captures {
		if capture.Source == nil || !storage.ValidEmailCaptureSource(capture.Source) {
			jsonError(w, http.StatusBadRequest, "invalid source recipients")
			return
		}
	}
	username := "mailgun"
	scheduledID := ""
	if validationOnly {
		total := 0
		for _, capture := range captures {
			weight := storage.EmailCaptureWeight(capture)
			if weight > storage.MaxEmailBatchBytes-total {
				jsonError(w, http.StatusRequestEntityTooLarge, "message too large")
				return
			}
			total += weight
			if err := mailadapter.ValidateMIME(capture.Body); err != nil {
				if mimeparser.IsPartLimitError(err) {
					jsonError(w, http.StatusBadRequest, "too many MIME parts")
				} else {
					jsonError(w, http.StatusBadRequest, "invalid MIME content")
				}
				return
			}
		}
		if config.WorkspaceEnabled() {
			current, err := serviceauth.Basic(r, "api")
			if err == nil && (current.ID != token.ID || current.EnvironmentID != token.EnvironmentID) {
				err = serviceauth.ErrUnauthorized
			}
			if err != nil {
				code, message := serviceauth.CaptureError(err)
				jsonError(w, code, message)
				return
			}
		}
		w.Header().Set(mailadapter.ValidatedHeader, "true")
	} else if !due.IsZero() && due.After(time.Now()) {
		var item storage.ScheduledEmail
		if config.WorkspaceEnabled() {
			item, err = storage.QueueEmailCapturesRejectingSuppressions(r.Context(), token.EnvironmentID, token.ID, captures, &username, due)
		} else {
			item, err = storage.QueueEmailCaptures(r.Context(), token.EnvironmentID, token.ID, captures, &username, due)
		}
		if err == nil {
			scheduledID = item.ID
		}
	} else if config.WorkspaceEnabled() {
		err = storage.StoreEmailCapturesRejectingSuppressions(r.Context(), token.EnvironmentID, token.ID, captures, &username)
	} else {
		total := 0
		for _, capture := range captures {
			weight := storage.EmailCaptureWeight(capture)
			if weight > storage.MaxEmailBatchBytes-total {
				err = storage.ErrEmailBatchTooLarge
				break
			}
			total += weight
		}
		if err == nil {
			for _, capture := range captures {
				var id string
				id, err = storage.StoreStandaloneEmailCapture(capture, &username)
				if err == nil && id == "" {
					err = errors.New("capture was not stored")
				}
				if err != nil {
					break
				}
			}
		}
	}
	if err != nil {
		switch {
		case errors.Is(err, storage.ErrEmailRecipientSuppressed):
			w.Header().Set("X-MIM-DevLab-Simulation", "true")
			w.Header().Set("Cache-Control", "no-store")
			jsonError(w, http.StatusUnprocessableEntity, "a recipient is suppressed in this local environment")
		case errors.Is(err, storage.ErrInvalidToken):
			jsonError(w, http.StatusUnauthorized, "invalid service credential")
		case errors.Is(err, storage.ErrEnvironmentNotFound):
			code, message := serviceauth.CaptureError(serviceauth.ErrUnauthorized)
			jsonError(w, code, message)
		case errors.Is(err, storage.ErrEmailSuppressionsUnavailable):
			jsonError(w, http.StatusNotImplemented, "suppression store is unavailable")
		case errors.Is(err, storage.ErrEmailBatchTooLarge), errors.Is(err, storage.ErrEmailCallbackTooLarge):
			jsonError(w, http.StatusRequestEntityTooLarge, "message too large")
		case errors.Is(err, storage.ErrScheduledEmailLimit):
			jsonError(w, http.StatusTooManyRequests, "scheduled email queue is full")
		case errors.Is(err, storage.ErrEmailCallbackQueueFull), errors.Is(err, storage.ErrEmailCallbackUnavailable):
			jsonError(w, http.StatusServiceUnavailable, "email callback service is unavailable")
		case errors.Is(err, storage.ErrInvalidScheduledEmail):
			jsonError(w, http.StatusBadRequest, "invalid scheduled message")
		case mimeparser.IsPartLimitError(err):
			jsonError(w, http.StatusBadRequest, "too many MIME parts")
		default:
			jsonError(w, http.StatusInternalServerError, "unable to capture message")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-MIM-DevLab-Simulation", "true")
	if scheduledID != "" {
		w.Header().Set("X-MIM-DevLab-Scheduled-ID", scheduledID)
	}
	message := "Queued. Thank you."
	if validationOnly {
		message = "Validated. No message captured."
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"id": "<" + messageID + ">", "message": message})
}

func readMessage(r *http.Request) (*message, error) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		return nil, errors.New("multipart form data required")
	}
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, err
	}
	fields := make(map[string][]string)
	variables := make(map[string]string)
	var headers formHeaders
	var optionBytes int
	var files []mailadapter.MIMEFile
	for parts := 0; ; parts++ {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if parts >= maxFormParts {
			return nil, errors.New("too many form parts")
		}
		name := part.FormName()
		data, err := io.ReadAll(part)
		if err != nil {
			return nil, err
		}
		if name == "attachment" || name == "inline" {
			filename := part.FileName()
			if len(files) >= maxFiles || filename == "" || !validHeader(filename) || strings.ContainsAny(filename, `/\`) {
				return nil, errors.New("invalid attachment")
			}
			if name == "inline" && strings.ContainsAny(filename, " <>") {
				return nil, errors.New("invalid content ID")
			}
			contentType := part.Header.Get("Content-Type")
			if contentType == "" {
				contentType = "application/octet-stream"
			}
			mediaType, params, err := mime.ParseMediaType(contentType)
			if err != nil || !strings.Contains(mediaType, "/") || !validHeader(contentType) {
				return nil, errors.New("invalid attachment type")
			}
			file := mailadapter.MIMEFile{Filename: filename, ContentType: mime.FormatMediaType(mediaType, params), Inline: name == "inline", Data: data}
			if file.Inline {
				file.ContentID = filename
			}
			files = append(files, file)
			continue
		}
		if part.FileName() != "" || !utf8.Valid(data) {
			return nil, errors.New("invalid form field")
		}
		if strings.HasPrefix(name, "h:") || strings.HasPrefix(name, "v:") || strings.HasPrefix(name, "t:") || name == "o:tag" || name == "o:deliverytime" || name == "o:testmode" || name == "o:tracking" || name == "o:tracking-opens" || name == "o:tracking-clicks" || name == "o:dkim" || name == "o:require-tls" || name == "o:skip-verification" {
			optionBytes += len(name) + len(data)
		}
		switch {
		case strings.HasPrefix(name, "h:") && strings.EqualFold(name[2:], "Reply-To"):
			fields["h:Reply-To"] = append(fields["h:Reply-To"], string(data))
		case name == "from" || name == "to" || name == "cc" || name == "bcc" || name == "subject" || name == "text" || name == "html" || name == "amp-html" || name == "o:tag" || name == "o:deliverytime" || name == "o:testmode" || name == "o:tracking" || name == "o:tracking-opens" || name == "o:tracking-clicks" || name == "o:dkim" || name == "o:require-tls" || name == "o:skip-verification" || name == "template" || name == "t:variables" || name == "t:text" || name == "t:version" || name == "recipient-variables":
			fields[name] = append(fields[name], string(data))
		case strings.HasPrefix(name, "h:"):
			if err := headers.add(name, data, part.FileName(), false); err != nil {
				return nil, err
			}
		case strings.HasPrefix(name, "v:"):
			key := strings.TrimPrefix(name, "v:")
			if _, duplicate := variables[key]; duplicate {
				return nil, errors.New("duplicate variable")
			}
			variables[key] = string(data)
		default:
			return nil, errors.New("unsupported form field")
		}
	}
	// Multipart permits an epilogue after its final boundary. Consume it so a
	// streamed request cannot bypass MaxBytesReader with an oversized suffix.
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		return nil, err
	}
	// Preserve the existing variable-only and Reply-To behavior. Requests using
	// custom headers or tags must also fit the combined option budget.
	if (len(headers.items) > 0 || len(fields["o:tag"]) > 0 || len(fields["o:deliverytime"]) > 0 || len(fields["o:testmode"]) > 0 || len(fields["o:tracking"]) > 0 || len(fields["o:tracking-opens"]) > 0 || len(fields["o:tracking-clicks"]) > 0 || len(fields["o:dkim"]) > 0 || len(fields["o:require-tls"]) > 0 || len(fields["o:skip-verification"]) > 0 || len(fields["template"]) > 0 || len(fields["t:variables"]) > 0 || len(fields["t:text"]) > 0 || len(fields["t:version"]) > 0) && optionBytes > maxCustomHeaderBytes {
		return nil, errors.New("custom options too large")
	}
	if !validTestMode(fields["o:testmode"]) {
		return nil, errors.New("invalid test mode option")
	}
	tracking, err := CaptureTrackingOptions(fields)
	if err != nil {
		return nil, err
	}
	deliverySecurity, err := CaptureDeliverySecurityOptions(fields)
	if err != nil {
		return nil, err
	}
	tags, err := FormTags(fields["o:tag"])
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"from", "subject", "text", "html", "amp-html", "h:Reply-To", "template", "t:variables", "t:text", "t:version", "recipient-variables", "o:deliverytime"} {
		if len(fields[name]) > 1 {
			return nil, errors.New("duplicate field")
		}
	}
	if len(fields["from"]) != 1 || !validHeader(fields["from"][0]) {
		return nil, errors.New("missing or invalid sender or subject")
	}
	template := ""
	if len(fields["template"]) == 1 {
		template = fields["template"][0]
		if template == "" || len(template) > 256 || !validHeader(template) {
			return nil, errors.New("invalid template")
		}
	}
	if len(fields["subject"]) == 0 && template == "" || len(fields["subject"]) == 1 && (!validHeader(fields["subject"][0]) || strings.TrimSpace(fields["subject"][0]) == "") {
		return nil, errors.New("missing or invalid sender or subject")
	}
	if template == "" && (len(fields["t:variables"]) != 0 || len(fields["t:text"]) != 0 || len(fields["t:version"]) != 0) {
		return nil, errors.New("template options require a template")
	}
	if len(fields["t:variables"]) == 1 && fields["t:variables"][0] == "" {
		return nil, errors.New("invalid template data")
	}
	if len(fields["t:text"]) == 1 && fields["t:text"][0] != "yes" && fields["t:text"][0] != "no" {
		return nil, errors.New("invalid text option")
	}
	from, err := mail.ParseAddress(fields["from"][0])
	if err != nil {
		return nil, err
	}
	if !validHeader(from.Name) {
		return nil, errors.New("invalid sender name")
	}
	variableHeader, err := encodeVariableHeader(variables)
	if err != nil {
		return nil, err
	}
	msg := &message{from: from, files: files, variables: variables, variablesHeader: variableHeader, headers: headers.items, tags: tags, template: template, tracking: tracking, deliverySecurity: deliverySecurity}
	if len(fields["t:version"]) == 1 {
		msg.templateVersion, err = parseTemplateVersion(fields["t:version"][0])
		if err != nil {
			return nil, err
		}
	}
	if len(fields["o:deliverytime"]) == 1 {
		msg.scheduled, err = mailadapter.ParseScheduledTime(fields["o:deliverytime"][0], time.Now())
		if err != nil {
			return nil, err
		}
	}
	if len(fields["recipient-variables"]) == 1 {
		msg.recipients, err = parseRecipientVariables(r.Context(), []byte(fields["recipient-variables"][0]))
		if err != nil {
			return nil, err
		}
	}
	if err := expandRecipientAddressField(fields, msg.recipients); err != nil {
		return nil, err
	}
	if len(fields["subject"]) == 1 {
		msg.subject = fields["subject"][0]
	}
	if len(fields["t:variables"]) == 1 {
		msg.templateData = json.RawMessage(fields["t:variables"][0])
	}
	msg.generateText = len(fields["t:text"]) == 1 && fields["t:text"][0] == "yes"
	if len(fields["text"]) == 1 {
		msg.text = fields["text"][0]
	}
	if len(fields["html"]) == 1 {
		msg.html = fields["html"][0]
	}
	if len(fields["amp-html"]) == 1 {
		msg.ampHTML = fields["amp-html"][0]
	}
	// Three alternative body parts need one additional MIME part.
	if msg.ampHTML != "" && len(files) > maxFiles-1 {
		return nil, errors.New("too many attachments for AMP")
	}
	if msg.text == "" && msg.ampHTML == "" && msg.html == "" && msg.template == "" {
		return nil, errors.New("message body required")
	}
	seen := make(map[string]bool)
	addressBytes, recipientCount := 0, 0
	for _, group := range []struct {
		name   string
		target *[]*mail.Address
	}{{"to", &msg.to}, {"cc", &msg.cc}, {"bcc", &msg.bcc}, {"h:Reply-To", &msg.replyTo}} {
		for _, value := range fields[group.name] {
			addressBytes += len(value)
			if addressBytes > maxAddressBytes {
				return nil, errors.New("address fields too large")
			}
			if !validHeader(value) {
				return nil, errors.New("invalid address")
			}
			addresses, err := mail.ParseAddressList(value)
			if err != nil {
				return nil, err
			}
			for _, address := range addresses {
				if !validHeader(address.Name) {
					return nil, errors.New("invalid address name")
				}
				if group.name != "h:Reply-To" {
					recipientCount++
					if recipientCount > maxRecipients {
						return nil, errors.New("too many recipients")
					}
				}
				key := mailaddress.Key(address.Address)
				if group.name != "h:Reply-To" && seen[key] {
					continue
				}
				if group.name != "h:Reply-To" {
					seen[key] = true
				}
				*group.target = append(*group.target, address)
			}
		}
	}
	if len(msg.to) == 0 || len(msg.replyTo) > maxRecipients {
		return nil, errors.New("recipient required")
	}
	if msg.recipients != nil {
		to := make(map[string]bool, len(msg.to))
		for _, address := range msg.to {
			to[mailaddress.Key(address.Address)] = true
		}
		for address := range msg.recipients {
			if !to[address] {
				return nil, errors.New("recipient variables do not match To addresses")
			}
		}
	}
	return msg, nil
}

func validHeader(value string) bool {
	return utf8.ValidString(value) && httpguts.ValidHeaderFieldValue(value) && !strings.ContainsFunc(value, unicode.IsControl)
}

// encodeVariableHeader folds only between JSON pairs, so unfolding preserves
// the object and user-supplied values cannot introduce header lines.
func encodeVariableHeader(variables map[string]string) (string, error) {
	if len(variables) == 0 {
		return "", nil
	}
	if !storage.ValidCaptureMetadata(variables) {
		return "", errors.New("invalid variables")
	}
	keys := make([]string, 0, len(variables))
	for key := range variables {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var value strings.Builder
	value.WriteByte('{')
	lineBytes := len("X-Mailgun-Variables: {")
	for i, key := range keys {
		name, _ := json.Marshal(key)
		item, _ := json.Marshal(variables[key])
		pair := string(name) + ":" + string(item)
		if len(pair) > maxVariablePairBytes {
			return "", errors.New("variable too large")
		}
		if i > 0 {
			if lineBytes+1+len(pair)+1 > 998 {
				value.WriteString(",\r\n ")
				lineBytes = 1
			} else {
				value.WriteByte(',')
				lineBytes++
			}
		}
		value.WriteString(pair)
		lineBytes += len(pair)
	}
	value.WriteByte('}')
	return value.String(), nil
}
