// Package mailgun captures a subset of Mailgun's send API for local testing.
package mailgun

import (
	"bytes"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/mimeparser"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/lithammer/shortuuid/v4"
	"golang.org/x/net/http/httpguts"
)

const (
	maxFormParts    = 2100
	maxRecipients   = 1000
	maxFiles        = mimeparser.MaxParts - 3
	maxAddressBytes = 512 << 10
)

type attachment struct {
	filename, contentType string
	inline                bool
	data                  []byte
}

type message struct {
	from        *mail.Address
	to, cc, bcc []*mail.Address
	replyTo     []*mail.Address
	subject     string
	text, html  string
	files       []attachment
}

func jsonError(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": message})
}

// CreateMessage captures the supported multipart Mailgun send fields.
func CreateMessage(w http.ResponseWriter, r *http.Request) {
	captureMessage(w, r, func(r *http.Request, correlation string) (storage.EmailCapture, string, error) {
		msg, err := readMessage(r)
		if err != nil {
			return storage.EmailCapture{}, "", err
		}
		messageID := shortuuid.New() + "@devlab.invalid"
		blind := make([]mail.Address, len(msg.bcc))
		for i, address := range msg.bcc {
			blind[i] = *address
		}
		return storage.EmailCapture{Body: buildMIME(msg, messageID, correlation), BlindCopies: blind}, messageID, nil
	})
}

// CreateMIMEMessage captures a prebuilt MIME message and its envelope recipients.
func CreateMIMEMessage(w http.ResponseWriter, r *http.Request) {
	captureMessage(w, r, readMIMEMessage)
}

func captureMessage(w http.ResponseWriter, r *http.Request, read func(*http.Request, string) (storage.EmailCapture, string, error)) {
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
	correlation := ""
	if config.WorkspaceEnabled() {
		correlation = r.Header.Get(storage.CorrelationHeader)
		if !storage.ValidCorrelationID(correlation) {
			jsonError(w, http.StatusBadRequest, "invalid correlation ID")
			return
		}
	}
	mailadapter.LimitBody(w, r)
	capture, messageID, err := read(r, correlation)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			jsonError(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			jsonError(w, http.StatusBadRequest, "invalid or unsupported message")
		}
		return
	}
	if storage.EmailCaptureWeight(capture) > storage.MaxEmailBatchBytes {
		jsonError(w, http.StatusRequestEntityTooLarge, "message too large")
		return
	}
	username := "mailgun"
	if config.OpenWorkspace {
		_, err = storage.StoreEmailCapturesInEnvironment(r.Context(), token.EnvironmentID, []storage.EmailCapture{capture}, &username)
	} else if config.WorkspaceEnabled() {
		_, err = storage.StoreServiceEmailCaptures(r.Context(), token, []storage.EmailCapture{capture}, &username)
	} else {
		var id string
		id, err = storage.StoreStandaloneEmailCapture(capture, &username)
		if err == nil && id == "" {
			err = errors.New("capture was not stored")
		}
	}
	if err != nil {
		switch {
		case errors.Is(err, storage.ErrInvalidToken):
			jsonError(w, http.StatusUnauthorized, "invalid service credential")
		case errors.Is(err, storage.ErrEmailBatchTooLarge):
			jsonError(w, http.StatusRequestEntityTooLarge, "message too large")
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
	_ = json.NewEncoder(w).Encode(map[string]string{"id": "<" + messageID + ">", "message": "Queued. Thank you."})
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
	var files []attachment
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
			files = append(files, attachment{filename: filename, contentType: mime.FormatMediaType(mediaType, params), inline: name == "inline", data: data})
			continue
		}
		if part.FileName() != "" || !utf8.Valid(data) {
			return nil, errors.New("invalid form field")
		}
		switch name {
		case "from", "to", "cc", "bcc", "subject", "text", "html", "h:Reply-To":
			fields[name] = append(fields[name], string(data))
		default:
			return nil, errors.New("unsupported form field")
		}
	}
	// Multipart permits an epilogue after its final boundary. Consume it so a
	// streamed request cannot bypass MaxBytesReader with an oversized suffix.
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		return nil, err
	}
	for _, name := range []string{"from", "subject", "text", "html", "h:Reply-To"} {
		if len(fields[name]) > 1 {
			return nil, errors.New("duplicate field")
		}
	}
	if len(fields["from"]) != 1 || len(fields["subject"]) != 1 || !validHeader(fields["from"][0]) ||
		!validHeader(fields["subject"][0]) || strings.TrimSpace(fields["subject"][0]) == "" {
		return nil, errors.New("missing or invalid sender or subject")
	}
	from, err := mail.ParseAddress(fields["from"][0])
	if err != nil {
		return nil, err
	}
	msg := &message{from: from, subject: fields["subject"][0], files: files}
	if len(fields["text"]) == 1 {
		msg.text = fields["text"][0]
	}
	if len(fields["html"]) == 1 {
		msg.html = fields["html"][0]
	}
	if msg.text == "" && msg.html == "" {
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
				if group.name != "h:Reply-To" {
					recipientCount++
					if recipientCount > maxRecipients {
						return nil, errors.New("too many recipients")
					}
				}
				key := strings.ToLower(address.Address)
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
	return msg, nil
}

func validHeader(value string) bool {
	return utf8.ValidString(value) && httpguts.ValidHeaderFieldValue(value) && !strings.ContainsFunc(value, unicode.IsControl)
}

func buildMIME(msg *message, messageID, correlation string) []byte {
	var body bytes.Buffer
	fmt.Fprintf(&body, "Date: %s\r\nMessage-ID: <%s>\r\n", time.Now().UTC().Format(time.RFC1123Z), messageID)
	fmt.Fprintf(&body, "From: %s\r\nTo: %s\r\n", msg.from.String(), formatAddresses(msg.to))
	if len(msg.cc) > 0 {
		fmt.Fprintf(&body, "Cc: %s\r\n", formatAddresses(msg.cc))
	}
	if len(msg.replyTo) > 0 {
		fmt.Fprintf(&body, "Reply-To: %s\r\n", formatAddresses(msg.replyTo))
	}
	fmt.Fprintf(&body, "Subject: %s\r\nMIME-Version: 1.0\r\n", mime.QEncoding.Encode("utf-8", msg.subject))
	if correlation != "" {
		fmt.Fprintf(&body, "%s: %s\r\n", storage.CorrelationHeader, correlation)
	}
	var parts [][]byte
	if msg.text != "" {
		parts = append(parts, mimePart("text/plain; charset=utf-8", "", "", []byte(msg.text)))
	}
	if msg.html != "" {
		parts = append(parts, mimePart("text/html; charset=utf-8", "", "", []byte(msg.html)))
	}
	content := parts[0]
	if len(parts) == 2 {
		content = multipartBody("alternative", parts)
	}
	if len(msg.files) > 0 {
		parts = [][]byte{content}
		for _, file := range msg.files {
			disposition := "attachment"
			contentID := ""
			if file.inline {
				disposition = "inline"
				contentID = file.filename
			}
			parts = append(parts, mimePart(file.contentType, mime.FormatMediaType(disposition, map[string]string{"filename": file.filename}), contentID, file.data))
		}
		content = multipartBody("mixed", parts)
	}
	body.Write(content)
	return body.Bytes()
}

func formatAddresses(addresses []*mail.Address) string {
	formatted := make([]string, len(addresses))
	for i, address := range addresses {
		formatted[i] = address.String()
	}
	return strings.Join(formatted, ", ")
}

func mimePart(contentType, disposition, contentID string, data []byte) []byte {
	var body bytes.Buffer
	fmt.Fprintf(&body, "Content-Type: %s\r\n", contentType)
	if disposition != "" {
		fmt.Fprintf(&body, "Content-Disposition: %s\r\n", disposition)
	}
	if contentID != "" {
		fmt.Fprintf(&body, "Content-ID: <%s>\r\n", contentID)
	}
	body.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
	encoded := base64.StdEncoding.EncodeToString(data)
	for len(encoded) > 76 {
		body.WriteString(encoded[:76] + "\r\n")
		encoded = encoded[76:]
	}
	body.WriteString(encoded + "\r\n")
	return body.Bytes()
}

func multipartBody(kind string, parts [][]byte) []byte {
	boundary := "MP" + shortuuid.New()
	var body bytes.Buffer
	fmt.Fprintf(&body, "Content-Type: multipart/%s; boundary=%q\r\n\r\n", kind, boundary)
	for _, part := range parts {
		fmt.Fprintf(&body, "--%s\r\n", boundary)
		body.Write(part)
	}
	fmt.Fprintf(&body, "--%s--\r\n", boundary)
	return body.Bytes()
}
