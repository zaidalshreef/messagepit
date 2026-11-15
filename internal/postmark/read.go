package postmark

import (
	"crypto/subtle"
	"database/sql"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type outboundAddress struct {
	Email string  `json:"Email"`
	Name  *string `json:"Name"`
}

type outboundSummary struct {
	Tag, MessageID, MessageStream string
	To, Cc, Bcc                   []outboundAddress
	Recipients                    []string
	ReceivedAt                    *string
	From, Subject                 string
	Attachments                   []string
	Status                        string
	TrackOpens                    bool
	TrackLinks                    string
	Metadata                      map[string]string
	Sandboxed                     bool
}

// Parsing and returning full email bodies can use substantially more memory
// than the capture itself, so limit simultaneous reads per process.
var outboundReadSlots = make(chan struct{}, 4)

func readCredential(r *http.Request) (storage.ServiceToken, error) {
	values := r.Header.Values(tokenHeader)
	if !validTokenHeaders(values) {
		return storage.ServiceToken{}, serviceauth.ErrUnauthorized
	}
	if config.WorkspaceEnabled() {
		return serviceauth.HeaderRead(r, tokenHeader)
	}
	if config.SendGridAPIKey != "" && (len(values) != 1 || subtle.ConstantTimeCompare([]byte(values[0]), []byte(config.SendGridAPIKey)) != 1) {
		return storage.ServiceToken{}, serviceauth.ErrUnauthorized
	}
	return storage.ServiceToken{}, nil
}

func readStillAllowed(r *http.Request, original storage.ServiceToken, messageID, recordID string) (bool, error) {
	current, err := readCredential(r)
	if err != nil || current.ID != original.ID || current.EnvironmentID != original.EnvironmentID {
		return false, nil
	}
	found, err := storage.FindEmailByMessageID(r.Context(), original.EnvironmentID, messageID, "postmark")
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, storage.ErrAmbiguousMessageID) || err == nil && found != recordID {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	current, err = readCredential(r)
	return err == nil && current.ID == original.ID && current.EnvironmentID == original.EnvironmentID, nil
}

// GetOutboundMessageDetails returns the captured message, not a delivery result.
func GetOutboundMessageDetails(w http.ResponseWriter, r *http.Request) { readOutbound(w, r, false) }

// GetOutboundMessageDump returns the captured raw MIME without marking it read.
func GetOutboundMessageDump(w http.ResponseWriter, r *http.Request) { readOutbound(w, r, true) }

func readOutbound(w http.ResponseWriter, r *http.Request, dumpOnly bool) {
	w.Header().Set("Cache-Control", "no-store")
	token, err := readCredential(r)
	if err != nil {
		status := http.StatusUnauthorized
		if config.WorkspaceEnabled() {
			status, _ = serviceauth.CaptureError(err)
		}
		reject(w, status, 10, "Invalid service credential or environment")
		return
	}
	notFound := func() { reject(w, http.StatusNotFound, 300, "Message not found") }
	requestID := mux.Vars(r)["messageid"]
	parsedID, err := uuid.Parse(requestID)
	if err != nil || parsedID.String() != strings.ToLower(requestID) {
		notFound()
		return
	}
	messageID := parsedID.String() + "@devlab.invalid"
	recordID, err := storage.FindEmailByMessageID(r.Context(), token.EnvironmentID, messageID, "postmark")
	if errors.Is(err, sql.ErrNoRows) {
		notFound()
		return
	}
	if errors.Is(err, storage.ErrAmbiguousMessageID) {
		reject(w, http.StatusConflict, 300, "Message ID is ambiguous")
		return
	}
	if err != nil {
		reject(w, http.StatusInternalServerError, 101, "Unable to read message")
		return
	}
	select {
	case outboundReadSlots <- struct{}{}:
		defer func() { <-outboundReadSlots }()
	default:
		w.Header().Set("Retry-After", "1")
		reject(w, http.StatusServiceUnavailable, 101, "Message read is busy; retry")
		return
	}
	var message *storage.Message
	if !dumpOnly {
		message, err = storage.ReadMessageContext(r.Context(), recordID)
	}
	var raw []byte
	if err == nil {
		raw, err = storage.GetMessageRawContext(r.Context(), recordID)
	}
	if r.Context().Err() != nil {
		return
	}
	allowed, recheckErr := readStillAllowed(r, token, messageID, recordID)
	if r.Context().Err() != nil {
		return
	}
	if recheckErr != nil {
		reject(w, http.StatusInternalServerError, 101, "Unable to read message")
		return
	}
	if !allowed {
		notFound()
		return
	}
	if err != nil || !utf8.Valid(raw) {
		reject(w, http.StatusInternalServerError, 101, "Unable to read message")
		return
	}
	if dumpOnly {
		respond(w, http.StatusOK, struct{ Body string }{Body: string(raw)})
		return
	}
	if message.MessageID != messageID || message.Username != "postmark" {
		notFound()
		return
	}
	text := message.Text
	if message.TextIsGenerated {
		text = ""
	}
	respond(w, http.StatusOK, struct {
		outboundSummary
		TextBody, HtmlBody, Body string
		MessageEvents            []any
	}{summarizeOutbound(message, parsedID.String()), text, message.HTML, string(raw), []any{}})
}

func summarizeOutbound(message *storage.Message, messageID string) outboundSummary {
	to, toRecipients := outboundAddresses(message.To)
	cc, ccRecipients := outboundAddresses(message.Cc)
	bcc, bccRecipients := outboundAddresses(message.Bcc)
	recipients := append(append(toRecipients, ccRecipients...), bccRecipients...)
	attachments := make([]string, 0, len(message.Attachments)+len(message.Inline))
	seenParts := make(map[string]bool)
	for _, parts := range [][]storage.Attachment{message.Attachments, message.Inline} {
		for _, attachment := range parts {
			if attachment.PartID != "" {
				if seenParts[attachment.PartID] {
					continue
				}
				seenParts[attachment.PartID] = true
			}
			attachments = append(attachments, attachment.FileName)
		}
	}
	from, tag := "", ""
	if message.From != nil {
		from = message.From.String()
	}
	if len(message.Tags) == 1 {
		tag = message.Tags[0]
	}
	metadata := message.CaptureMetadata
	if metadata == nil {
		metadata = map[string]string{}
	}
	opens, links := outboundTracking(message.Tracking)
	var receivedAt *string
	if message.CapturedAt != nil {
		formatted := message.CapturedAt.UTC().Format(time.RFC3339Nano)
		receivedAt = &formatted
	}
	stream := message.EmailStream
	if stream == "" {
		stream = storage.DefaultEmailStream
	}
	return outboundSummary{
		Tag: tag, MessageID: messageID, MessageStream: stream,
		To: to, Cc: cc, Bcc: bcc, Recipients: recipients,
		ReceivedAt: receivedAt, From: from, Subject: message.Subject, Attachments: attachments,
		Status: "Processed", TrackOpens: opens, TrackLinks: links, Metadata: metadata, Sandboxed: true,
	}
}

func outboundAddresses(addresses []*mail.Address) ([]outboundAddress, []string) {
	result := make([]outboundAddress, 0, len(addresses))
	recipients := make([]string, 0, len(addresses))
	for _, address := range addresses {
		if address == nil {
			continue
		}
		var name *string
		if address.Name != "" {
			name = &address.Name
		}
		result = append(result, outboundAddress{Email: address.Address, Name: name})
		recipients = append(recipients, address.Address)
	}
	return result, recipients
}
