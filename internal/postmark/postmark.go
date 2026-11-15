// Package postmark simulates selected Postmark email API operations locally.
package postmark

import (
	"bytes"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/mailaddress"
	"github.com/coreydaley/messagepit/internal/mimeparser"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/google/uuid"
	"golang.org/x/net/http/httpguts"
)

const (
	tokenHeader   = "X-Postmark-Server-Token"
	testToken     = "POSTMARK_API_TEST"
	maxBatch      = 500
	maxRecipients = 50
	maxBodyBytes  = 5 << 20
	maxMIMEBytes  = 10 << 20
)

var errUnavailableStream = errors.New("Message stream is not available in this local environment")

type header struct{ Name, Value string }

type attachment struct{ Name, Content, ContentType, ContentID string }

type email struct {
	From, To, Cc, Bcc, ReplyTo, Subject, TextBody, HtmlBody, MessageStream string
	Headers                                                                []header
	Attachments                                                            []attachment
	TrackOpens                                                             *bool
	TrackLinks                                                             string
	Tag                                                                    string
	Metadata                                                               json.RawMessage
}

type result struct {
	To          string `json:"To,omitempty"`
	SubmittedAt string `json:"SubmittedAt,omitempty"`
	MessageID   string `json:"MessageID,omitempty"`
	ErrorCode   int    `json:"ErrorCode"`
	Message     string `json:"Message"`
}

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-MIM-DevLab-Simulation", "true")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func reject(w http.ResponseWriter, status, code int, message string) {
	w.Header().Set("X-PM-ApiErrorCode", strconv.Itoa(code))
	respond(w, status, result{ErrorCode: code, Message: message})
}

// CreateMessage captures a selected Postmark single-email request.
func CreateMessage(w http.ResponseWriter, r *http.Request) { capture(w, r, false, false) }

// CreateBatch captures valid messages and returns ordered per-message results.
func CreateBatch(w http.ResponseWriter, r *http.Request) { capture(w, r, true, false) }

// CreateTemplateMessage renders and captures one locally configured template.
func CreateTemplateMessage(w http.ResponseWriter, r *http.Request) { capture(w, r, false, true) }

// CreateTemplateBatch renders template messages and returns ordered results.
func CreateTemplateBatch(w http.ResponseWriter, r *http.Request) { capture(w, r, true, true) }

func validTokenHeaders(values []string) bool {
	if len(values) > 1 {
		return false
	}
	if len(values) == 1 && strings.Contains(values[0], ",") {
		for _, part := range strings.Split(values[0], ",") {
			if strings.EqualFold(strings.TrimSpace(part), testToken) {
				return false
			}
		}
	}
	return true
}

func capture(w http.ResponseWriter, r *http.Request, batch, templated bool) {
	if r.Method != http.MethodPost {
		reject(w, http.StatusMethodNotAllowed, 403, "Method not allowed")
		return
	}
	values := r.Header.Values(tokenHeader)
	if !validTokenHeaders(values) {
		reject(w, http.StatusUnauthorized, 10, "Invalid server token")
		return
	}
	isTestToken := len(values) == 1 && strings.EqualFold(values[0], testToken)
	var token storage.ServiceToken
	if config.WorkspaceEnabled() {
		var err error
		token, err = serviceauth.Header(r, tokenHeader)
		if err != nil {
			status, _ := serviceauth.CaptureError(err)
			reject(w, status, 10, "Invalid service credential or environment")
			return
		}
	} else if config.SendGridAPIKey != "" {
		if len(values) != 1 || subtle.ConstantTimeCompare([]byte(values[0]), []byte(config.SendGridAPIKey)) != 1 {
			reject(w, http.StatusUnauthorized, 10, "Invalid server token")
			return
		}
	}
	requested, err := mailadapter.ValidationOnly(r)
	if err != nil {
		reject(w, http.StatusUnprocessableEntity, 300, err.Error())
		return
	}
	if isTestToken && templated {
		reject(w, http.StatusUnprocessableEntity, 300, "The test token cannot be used with a template")
		return
	}
	validationOnly := requested || isTestToken
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		reject(w, http.StatusUnsupportedMediaType, 403, "Content-Type must be application/json")
		return
	}
	limit := int64(10 << 20)
	if batch {
		limit = 50 << 20
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			reject(w, http.StatusRequestEntityTooLarge, 300, "Request body too large")
		} else {
			reject(w, http.StatusBadRequest, 402, "Unable to read request")
		}
		return
	}
	if !utf8.Valid(data) || !json.Valid(data) || !qa.ValidJSONSurrogates(data) {
		reject(w, http.StatusUnprocessableEntity, 402, "Invalid JSON")
		return
	}
	var payloads []json.RawMessage
	if batch {
		if templated {
			payloads, err = templateBatchPayloads(data)
		} else {
			err = json.Unmarshal(data, &payloads)
		}
		if err != nil || len(payloads) == 0 {
			reject(w, http.StatusUnprocessableEntity, 300, "A nonempty batch is required")
			return
		}
		if len(payloads) > maxBatch {
			reject(w, http.StatusUnprocessableEntity, 410, "Batch exceeds 500 messages")
			return
		}
	} else {
		payloads = []json.RawMessage{data}
	}
	correlation := ""
	if config.WorkspaceEnabled() {
		correlation = r.Header.Get(storage.CorrelationHeader)
		if !storage.ValidCorrelationID(correlation) {
			reject(w, http.StatusUnprocessableEntity, 300, "Invalid correlation ID")
			return
		}
	}
	results := make([]result, len(payloads))
	captures := make([]storage.EmailCapture, 0, len(payloads))
	captureIndices := make([]int, 0, len(payloads))
	total := 0
	for i, payload := range payloads {
		var capture storage.EmailCapture
		var response result
		if templated {
			capture, response, err = prepareTemplate(r.Context(), payload, token.EnvironmentID, correlation)
		} else {
			capture, response, err = prepare(payload, correlation)
		}
		if err != nil {
			code, message := 300, err.Error()
			if errors.Is(err, errUnavailableStream) {
				code = 1235
			} else if templated {
				var validation *templateValidationError
				if !errors.As(err, &validation) {
					reject(w, http.StatusInternalServerError, 101, "Unable to read template")
					return
				}
				code, message = validation.code, validation.message
			}
			results[i] = result{ErrorCode: code, Message: message}
			if !batch {
				reject(w, http.StatusUnprocessableEntity, code, message)
				return
			}
			continue
		}
		weight := storage.EmailCaptureWeight(capture)
		if weight > storage.MaxEmailBatchBytes-total {
			reject(w, http.StatusRequestEntityTooLarge, 300, "Expanded messages exceed capture limit")
			return
		}
		total += weight
		if validationOnly {
			if err := mailadapter.ValidateMIME(capture.Body); err != nil {
				reject(w, http.StatusUnprocessableEntity, 300, "Invalid or oversized MIME content")
				return
			}
		}
		captures = append(captures, capture)
		captureIndices = append(captureIndices, i)
		results[i] = response
	}
	// Validation-only requests do not enter the capture transaction, so check
	// stream availability explicitly and revalidate the credential afterward.
	var unavailableSingle bool
	var streamReadErr error
	if validationOnly || !config.WorkspaceEnabled() {
		validCaptures := make([]storage.EmailCapture, 0, len(captures))
		validIndices := make([]int, 0, len(captures))
		for i, capture := range captures {
			available := capture.EmailStream == storage.DefaultEmailStream
			if config.WorkspaceEnabled() {
				stream, readErr := storage.GetEmailStream(r.Context(), token.EnvironmentID, capture.EmailStream)
				if readErr != nil && !errors.Is(readErr, storage.ErrEmailStreamNotFound) {
					streamReadErr = readErr
					break
				}
				available = readErr == nil && !stream.Archived
			}
			if !available {
				if !batch {
					unavailableSingle = true
				}
				results[captureIndices[i]] = result{ErrorCode: 1235, Message: errUnavailableStream.Error()}
				continue
			}
			validCaptures = append(validCaptures, capture)
			validIndices = append(validIndices, captureIndices[i])
		}
		captures, captureIndices = validCaptures, validIndices
	}
	if validationOnly && config.WorkspaceEnabled() {
		current, err := serviceauth.Header(r, tokenHeader)
		if err == nil && (current.ID != token.ID || current.EnvironmentID != token.EnvironmentID) {
			err = serviceauth.ErrUnauthorized
		}
		if err != nil {
			status, _ := serviceauth.CaptureError(err)
			reject(w, status, 10, "Invalid service credential or environment")
			return
		}
	}
	if streamReadErr != nil {
		reject(w, http.StatusInternalServerError, 101, "Unable to read message stream")
		return
	}
	if unavailableSingle {
		reject(w, http.StatusUnprocessableEntity, 1235, errUnavailableStream.Error())
		return
	}
	if validationOnly {
		w.Header().Set(mailadapter.ValidatedHeader, "true")
	} else if len(captures) > 0 {
		username := "postmark"
		var outcomes []storage.EmailCaptureSuppressionResult
		if config.OpenWorkspace {
			outcomes, err = storage.StoreEmailCapturesInEnvironmentWithSuppressions(r.Context(), token.EnvironmentID, captures, &username)
		} else if config.WorkspaceEnabled() {
			outcomes, err = storage.StoreServiceEmailCapturesWithSuppressions(r.Context(), token, captures, &username)
		} else {
			for _, item := range captures {
				var id string
				id, err = storage.StoreStandaloneEmailCapture(item, &username)
				if err != nil || id == "" {
					if err == nil {
						err = errors.New("capture was not stored")
					}
					break
				}
			}
		}
		if err != nil {
			if errors.Is(err, storage.ErrInvalidToken) {
				reject(w, http.StatusUnauthorized, 10, "Invalid service credential")
			} else if errors.Is(err, storage.ErrEnvironmentNotFound) {
				status, _ := serviceauth.CaptureError(serviceauth.ErrUnauthorized)
				reject(w, status, 10, "Invalid service credential or environment")
			} else if errors.Is(err, storage.ErrEmailSuppressionsUnavailable) {
				reject(w, http.StatusNotImplemented, 101, "Suppression store is unavailable")
			} else if errors.Is(err, storage.ErrEmailBatchTooLarge) || errors.Is(err, storage.ErrEmailCallbackTooLarge) {
				reject(w, http.StatusRequestEntityTooLarge, 300, "Expanded messages exceed capture limit")
			} else if errors.Is(err, storage.ErrEmailCallbackQueueFull) || errors.Is(err, storage.ErrEmailCallbackUnavailable) {
				reject(w, http.StatusServiceUnavailable, 101, "Email callback service is unavailable")
			} else if mimeparser.IsPartLimitError(err) {
				reject(w, http.StatusUnprocessableEntity, 300, "Too many MIME parts")
			} else {
				reject(w, http.StatusInternalServerError, 101, "Unable to capture message")
			}
			return
		}
		if config.WorkspaceEnabled() {
			if len(outcomes) != len(captures) {
				reject(w, http.StatusInternalServerError, 101, "Unable to capture message")
				return
			}
			for i, outcome := range outcomes {
				if outcome.StreamUnavailable {
					if !batch {
						reject(w, http.StatusUnprocessableEntity, 1235, errUnavailableStream.Error())
						return
					}
					results[captureIndices[i]] = result{ErrorCode: 1235, Message: errUnavailableStream.Error()}
					continue
				}
				if !outcome.Suppressed {
					continue
				}
				const message = "A recipient is suppressed in this local environment"
				if !batch {
					reject(w, http.StatusUnprocessableEntity, 406, message)
					return
				}
				results[captureIndices[i]] = result{ErrorCode: 406, Message: message}
			}
		}
	}
	if batch {
		respond(w, http.StatusOK, results)
	} else {
		respond(w, http.StatusOK, results[0])
	}
}

func validText(s string) bool {
	return utf8.ValidString(s) && httpguts.ValidHeaderFieldValue(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// Captured MIME parts are base64 encoded and wrapped at 76 characters.
func encodedPartBytes(size int) int {
	if size == 0 {
		return 0
	}
	encoded := base64.StdEncoding.EncodedLen(size)
	return encoded + 2*((encoded+75)/76)
}

// The email API measures these limits in UTF-16 code units.
func fitsUTF16(s string, limit int) bool {
	for _, r := range s {
		limit--
		if r > 0xffff {
			limit--
		}
		if limit < 0 {
			return false
		}
	}
	return true
}

// JSON field matching is case-insensitive in encoding/json. Reject ambiguous
// duplicates before decoding so a later spelling cannot override a value.
func uniqueJSONFields(data []byte) bool {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	nodes := 0
	var value func(int) bool
	value = func(depth int) bool {
		nodes++
		if depth > 32 || nodes > 100000 {
			return false
		}
		token, err := decoder.Token()
		if err != nil {
			return false
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return true
		}
		switch delim {
		case '{':
			seen := make(map[string]bool)
			for decoder.More() {
				key, err := decoder.Token()
				name, ok := key.(string)
				name = mailadapter.FoldCase(name)
				if err != nil || !ok || seen[name] {
					return false
				}
				seen[name] = true
				if !value(depth + 1) {
					return false
				}
			}
		case '[':
			for decoder.More() {
				if !value(depth + 1) {
					return false
				}
			}
		default:
			return false
		}
		end, err := decoder.Token()
		return err == nil && (delim == '{' && end == json.Delim('}') || delim == '[' && end == json.Delim(']'))
	}
	if !value(0) {
		return false
	}
	_, err := decoder.Token()
	return errors.Is(err, io.EOF)
}

func prepare(payload []byte, correlation string) (storage.EmailCapture, result, error) {
	var empty storage.EmailCapture
	invalid := func() (storage.EmailCapture, result, error) {
		return empty, result{}, errors.New("Invalid or unsupported email fields")
	}
	var msg *email
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if !uniqueJSONFields(payload) || decoder.Decode(&msg) != nil || msg == nil {
		return invalid()
	}
	return prepareEmail(msg, correlation)
}

func prepareEmail(msg *email, correlation string) (storage.EmailCapture, result, error) {
	var empty storage.EmailCapture
	invalid := func() (storage.EmailCapture, result, error) {
		return empty, result{}, errors.New("Invalid or unsupported email fields")
	}
	oversized := func() (storage.EmailCapture, result, error) {
		return empty, result{}, errors.New("Encoded message exceeds the local 10 MiB limit")
	}
	if msg.From == "" || !fitsUTF16(msg.From, 255) || !validText(msg.From) || !validText(msg.Subject) || !fitsUTF16(msg.Subject, 2000) || msg.TextBody == "" && msg.HtmlBody == "" {
		return invalid()
	}
	if len(msg.TextBody) > maxBodyBytes || len(msg.HtmlBody) > maxBodyBytes {
		return empty, result{}, errors.New("TextBody or HtmlBody exceeds the local 5 MiB limit")
	}
	payloadBytes := encodedPartBytes(len(msg.TextBody)) + encodedPartBytes(len(msg.HtmlBody))
	if payloadBytes > maxMIMEBytes {
		return oversized()
	}
	from, err := mail.ParseAddress(msg.From)
	if err != nil || len(from.Address) > 254 || !validText(from.Name) {
		return invalid()
	}
	if msg.Tag != "" && !storage.ValidEmailTag(msg.Tag) {
		return invalid()
	}
	stream := msg.MessageStream
	if stream == "" {
		stream = storage.DefaultEmailStream
	}
	if !storage.ValidEmailStreamID(stream) {
		return invalid()
	}
	tracking, err := trackingSettings(msg.TrackOpens, msg.TrackLinks)
	if err != nil {
		return invalid()
	}
	metadata, err := parseMetadata(msg.Metadata)
	if err != nil {
		return invalid()
	}
	count := 0
	parse := func(value string, required, recipient bool) ([]*mail.Address, error) {
		if value == "" && !required {
			return nil, nil
		}
		if len(value) > 512<<10 || !validText(value) {
			return nil, errors.New("invalid addresses")
		}
		addresses, err := mail.ParseAddressList(value)
		if err != nil || len(addresses) == 0 {
			return nil, errors.New("invalid addresses")
		}
		for _, address := range addresses {
			if len(address.Address) > 254 || !validText(address.Name) {
				return nil, errors.New("invalid address")
			}
		}
		if recipient {
			count += len(addresses)
			if count > maxRecipients {
				return nil, errors.New("too many recipients")
			}
		} else if len(addresses) > maxRecipients {
			return nil, errors.New("too many reply addresses")
		}
		return addresses, nil
	}
	to, err := parse(msg.To, true, true)
	if err != nil {
		return invalid()
	}
	cc, err := parse(msg.Cc, false, true)
	if err != nil {
		return invalid()
	}
	bcc, err := parse(msg.Bcc, false, true)
	if err != nil {
		return invalid()
	}
	reply, err := parse(msg.ReplyTo, false, false)
	if err != nil {
		return invalid()
	}
	headers := make([]mailadapter.MIMEHeader, 0, len(msg.Headers)+1)
	seen := make(map[string]bool)
	for _, h := range msg.Headers {
		name := strings.ToLower(h.Name)
		if !httpguts.ValidHeaderFieldName(h.Name) || !validText(h.Value) || seen[name] || reservedHeader(name) {
			return invalid()
		}
		seen[name] = true
		headers = append(headers, mailadapter.MIMEHeader{Name: h.Name, Value: h.Value})
	}
	if correlation != "" {
		headers = append(headers, mailadapter.MIMEHeader{Name: storage.CorrelationHeader, Value: correlation})
	}
	if len(msg.Attachments) > mimeparser.MaxParts-3 {
		return invalid()
	}
	files := make([]mailadapter.MIMEFile, 0, len(msg.Attachments))
	for _, a := range msg.Attachments {
		if a.Name == "" || !validText(a.Name) || strings.ContainsAny(a.Name, `/\`) || a.Content == "" || !validText(a.ContentType) {
			return invalid()
		}
		data, err := base64.StdEncoding.Strict().DecodeString(a.Content)
		if err != nil || len(data) == 0 {
			return invalid()
		}
		payloadBytes += encodedPartBytes(len(data))
		if payloadBytes > maxMIMEBytes {
			return oversized()
		}
		mediaType, params, err := mime.ParseMediaType(a.ContentType)
		if err != nil || !strings.Contains(mediaType, "/") {
			return invalid()
		}
		file := mailadapter.MIMEFile{Filename: a.Name, ContentType: mime.FormatMediaType(mediaType, params), Data: data}
		if a.ContentID != "" {
			id, inline := strings.CutPrefix(a.ContentID, "cid:")
			if !inline {
				id = a.ContentID
			}
			if id == "" || !validText(id) || strings.ContainsAny(id, " <>") || strings.IndexFunc(id, func(r rune) bool { return r > unicode.MaxASCII }) >= 0 {
				return invalid()
			}
			file.Inline, file.ContentID = inline, id
		}
		files = append(files, file)
	}
	messageID := uuid.NewString()
	body := mailadapter.BuildMIME(mailadapter.MIMEMessage{From: from, To: to, Cc: cc, ReplyTo: reply,
		MessageID: messageID + "@devlab.invalid", Subject: msg.Subject, Text: msg.TextBody, HTML: msg.HtmlBody, Headers: headers, Files: files})
	if len(body) > maxMIMEBytes {
		return oversized()
	}
	blind := make([]mail.Address, len(bcc))
	for i, address := range bcc {
		blind[i] = *address
	}
	var tags []string
	if msg.Tag != "" {
		tags = []string{msg.Tag}
	}
	capture := storage.EmailCapture{Body: body, BlindCopies: blind, EmailStream: stream, CaptureMetadata: metadata, Tags: tags, Tracking: tracking}
	if config.WorkspaceEnabled() {
		for _, group := range [][]*mail.Address{to, cc, bcc} {
			for _, address := range group {
				capture.CallbackRecipients = append(capture.CallbackRecipients, mailaddress.Spec(address.Address))
			}
		}
	}
	return capture, result{To: msg.To, SubmittedAt: time.Now().UTC().Format(time.RFC3339Nano), MessageID: messageID, Message: "OK"}, nil
}

func parseMetadata(raw json.RawMessage) (map[string]string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var values map[string]*string
	if err := json.Unmarshal(raw, &values); err != nil || values == nil || len(values) > 10 {
		return nil, errors.New("invalid metadata")
	}
	fields := make(map[string]string, len(values))
	for key, value := range values {
		if key == "" || utf8.RuneCountInString(key) > 20 || !validText(key) || value == nil || utf8.RuneCountInString(*value) > 80 || !validText(*value) {
			return nil, errors.New("invalid metadata")
		}
		fields[key] = *value
	}
	return fields, nil
}

func reservedHeader(name string) bool {
	return mailadapter.ReservedMIMEHeader(name) || strings.HasPrefix(name, "x-pm-")
}
