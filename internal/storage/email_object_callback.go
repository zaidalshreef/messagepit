package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/coreydaley/messagepit/internal/inboundemail"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/scopedevents"
	"github.com/lithammer/shortuuid/v4"
)

// emailObjectEvent is the bounded, single-recipient simulation payload.
type emailObjectEvent struct {
	RecordType, MessageStream, MessageID, Recipient, Email, Tag, DeliveredAt, Details string
	Type, Name, Description, From, BouncedAt, Subject                                 string
	ReceivedAt, Platform, UserAgent, ClickLocation, OriginalLink                      string
	ChangedAt, Origin, SuppressionReason                                              string
	ServerID, ID                                                                      int64
	Metadata                                                                          map[string]string
	TypeCode                                                                          int
	ReadSeconds                                                                       *int
	FirstOpen, SuppressSending                                                        *bool
	DumpAvailable, Inactive, CanActivate                                              *bool
}

// Reject ambiguous object-job envelopes without changing how old jobs decode.
func validStoredEmailObjectEvent(ctx context.Context, encoded []byte) bool {
	if qa.ValidateStrictJSON(ctx, encoded, 65536) != nil {
		return false
	}
	var events []map[string]json.RawMessage
	if json.Unmarshal(encoded, &events) != nil || len(events) != 1 || len(events[0]) != 3 {
		return false
	}
	for _, key := range []string{"name", "body", "format"} {
		if _, ok := events[0][key]; !ok {
			return false
		}
	}
	return true
}

// Empty synthetic client and location fields avoid fabricating device or IP data.
func emptyEmailObjectFields(raw json.RawMessage, names ...string) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil || len(fields) != len(names) {
		return false
	}
	for _, name := range names {
		field, ok := fields[name]
		var value string
		if !ok || bytes.Equal(bytes.TrimSpace(field), []byte("null")) || json.Unmarshal(field, &value) != nil || value != "" {
			return false
		}
	}
	return true
}

func validEmailObjectEvent(event mailevents.PreparedEvent, recipient string) bool {
	if event.Format != mailevents.FormatObject || len(event.Body) == 0 || len(event.Body) > 65536 || qa.ValidateStrictJSON(context.Background(), event.Body, 65536) != nil {
		return false
	}
	var fields map[string]json.RawMessage
	var value emailObjectEvent
	if json.Unmarshal(event.Body, &fields) != nil || fields == nil || json.Unmarshal(event.Body, &value) != nil {
		return false
	}
	allowed := map[string]bool{"RecordType": true, "MessageStream": true, "MessageID": true, "Tag": true, "Metadata": true}
	var required []string
	switch event.Name {
	case "delivered":
		required = []string{"ServerID", "Details", "Recipient", "DeliveredAt"}
	case "bounce", "spamreport":
		required = []string{"ServerID", "Details", "ID", "Type", "TypeCode", "Name", "Description", "Email", "From", "BouncedAt", "DumpAvailable", "Inactive", "CanActivate", "Subject"}
	case "open":
		required = []string{"Recipient", "ReceivedAt", "FirstOpen", "Client", "OS", "Platform", "UserAgent", "ReadSeconds", "Geo"}
	case "click":
		required = []string{"Recipient", "ReceivedAt", "ClickLocation", "Client", "OS", "Platform", "UserAgent", "OriginalLink", "Geo"}
	case "unsubscribe", "group_resubscribe":
		required = []string{"ServerID", "Recipient", "ChangedAt", "Origin", "SuppressSending", "SuppressionReason"}
	default:
		return false
	}
	for _, key := range required {
		allowed[key] = true
	}
	for key, field := range fields {
		null := bytes.Equal(bytes.TrimSpace(field), []byte("null"))
		nullable := event.Name == "group_resubscribe" && (key == "MessageID" || key == "Tag" || key == "SuppressionReason")
		if !allowed[key] || null != nullable {
			return false
		}
	}
	for key := range allowed {
		if _, ok := fields[key]; !ok {
			return false
		}
	}
	if !ValidEmailStreamID(value.MessageStream) || value.Metadata == nil || !ValidCaptureMetadata(value.Metadata) ||
		(event.Name != "group_resubscribe" && (value.MessageID == "" || len(value.MessageID) > 2048 || strings.ContainsFunc(value.MessageID, unicode.IsControl) || value.Tag != "" && !ValidEmailCaptureTags([]string{value.Tag}))) ||
		(event.Name != "open" && event.Name != "click" && (value.ServerID <= 0 || value.ServerID > maxSafeTemplateClientID)) {
		return false
	}
	var metadataFields map[string]json.RawMessage
	if json.Unmarshal(fields["Metadata"], &metadataFields) != nil || metadataFields == nil {
		return false
	}
	for _, field := range metadataFields {
		if bytes.Equal(bytes.TrimSpace(field), []byte("null")) {
			return false
		}
	}
	var timestamp string
	switch event.Name {
	case "delivered":
		if value.RecordType != "Delivery" || value.Recipient != recipient {
			return false
		}
		timestamp = value.DeliveredAt
	case "bounce", "spamreport":
		if value.Email != recipient || value.ID <= 0 || value.ID > 1<<31-1 || len(value.From) > 2048 || len(value.Subject) > 8192 || value.DumpAvailable == nil || *value.DumpAvailable || value.Inactive == nil || !*value.Inactive || value.CanActivate == nil {
			return false
		}
		if event.Name == "bounce" && (value.RecordType != "Bounce" || value.Type != "HardBounce" || value.TypeCode != 1 || value.Name != "Hard bounce" || !*value.CanActivate) ||
			event.Name == "spamreport" && (value.RecordType != "SpamComplaint" || value.Type != "SpamComplaint" || value.TypeCode != 100001 || value.Name != "Spam complaint" || *value.CanActivate) {
			return false
		}
		timestamp = value.BouncedAt
	case "open", "click":
		if value.Recipient != recipient || value.Platform != "Unknown" || value.UserAgent != "" ||
			!emptyEmailObjectFields(fields["Client"], "Name", "Company", "Family") ||
			!emptyEmailObjectFields(fields["OS"], "Name", "Company", "Family") ||
			!emptyEmailObjectFields(fields["Geo"], "CountryISOCode", "Country", "RegionISOCode", "Region", "City", "Zip", "Coords", "IP") {
			return false
		}
		if event.Name == "open" && (value.RecordType != "Open" || value.FirstOpen == nil || !*value.FirstOpen || value.ReadSeconds == nil || *value.ReadSeconds != 0) ||
			event.Name == "click" && (value.RecordType != "Click" || value.ClickLocation != "HTML" || !mailevents.ValidClickURL(value.OriginalLink)) {
			return false
		}
		timestamp = value.ReceivedAt
	case "unsubscribe", "group_resubscribe":
		if value.RecordType != "SubscriptionChange" || value.Recipient != recipient || value.SuppressSending == nil {
			return false
		}
		if event.Name == "unsubscribe" && (value.Origin != "Recipient" || !*value.SuppressSending || value.SuppressionReason != "ManualSuppression") ||
			event.Name == "group_resubscribe" && (value.Origin != "Admin" || *value.SuppressSending || len(value.Metadata) != 0) {
			return false
		}
		timestamp = value.ChangedAt
	}
	parsed, err := time.Parse(time.RFC3339Nano, timestamp)
	return err == nil && !parsed.IsZero()
}

// QueueSimulatedEmailObjectEvent atomically binds a single object-format event
// to its unchanged source capture and existing client environment identity.
func QueueSimulatedEmailObjectEvent(ctx context.Context, environmentID, recordID, target, recipient string, event mailevents.PreparedEvent, source *EmailEventSource, expectedServerID int64) (string, error) {
	if sqlDriver != "sqlite" || db == nil {
		return "", ErrEmailCallbackUnavailable
	}
	if environmentID == "" || source == nil || source.environmentID != environmentID || source.recordID != recordID || !validEmailSourceID(recordID) {
		return "", ErrRecordNotFound
	}
	job := EmailCallbackJob{ID: shortuuid.New(), RecordID: recordID, EnvironmentID: environmentID, CallbackURL: target, Recipient: recipient, Events: []mailevents.PreparedEvent{event}}
	if !validEmailCallbackJob(&job) {
		return "", errEmailCallbackInvalid
	}
	encoded, err := json.Marshal(job.Events)
	if err != nil || len(encoded) > 65536 {
		return "", ErrEmailCallbackTooLarge
	}
	var payload emailObjectEvent
	if json.Unmarshal(event.Body, &payload) != nil {
		return "", errEmailCallbackInvalid
	}
	var outcome error
	checkSource := func(ctx context.Context, tx *sql.Tx) error {
		current, err := readEmailSnapshot(ctx, tx, environmentID, recordID, "", "", inboundemail.MaxRawBytes)
		if err != nil {
			if errors.Is(err, ErrRecordNotFound) {
				return ErrRecordNotFound
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return ErrEmailEventSourceChanged
		}
		serverID, err := emailClientServerID(ctx, tx, environmentID)
		if err != nil || serverID != expectedServerID || (payload.ServerID != 0 && serverID != payload.ServerID) || !sameEmailRecaptureSnapshot(source.snapshot, current) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return ErrEmailEventSourceChanged
		}
		stream := current.metadata.EmailStream
		if stream == "" {
			stream = DefaultEmailStream
		}
		if payload.MessageStream != stream {
			return errEmailCallbackInvalid
		}
		return nil
	}
	err = withEnvironmentWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
		if err := emailRecaptureLock(ctx, tx); err != nil {
			return err
		}
		// Defer source-state errors until withEnvironmentWrite has checked the
		// principal, so revoked callers cannot probe whether a capture exists.
		if outcome = checkSource(ctx, tx); outcome != nil {
			return nil
		}
		if err := insertPreparedEmailCallbacks(ctx, tx, []preparedEmailCallback{{
			id: job.ID, recordID: recordID, environmentID: environmentID,
			target: target, recipient: recipient, events: string(encoded),
		}}); err != nil {
			return err
		}
		// A database trigger can change the source during insertion; roll back
		// the job and its report if the committed snapshot would be stale.
		if err := checkSource(ctx, tx); err != nil {
			if authErr := checkEnvironmentWriter(ctx, tx, environmentID); authErr != nil {
				return authErr
			}
			return err
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if outcome != nil {
		return "", outcome
	}
	scopedevents.Notify(environmentID)
	return job.ID, nil
}
