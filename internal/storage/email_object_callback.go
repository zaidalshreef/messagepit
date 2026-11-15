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
	ServerID                                                                          int64
	Metadata                                                                          map[string]string
	ID                                                                                int64
	Type, Name, Description, From, BouncedAt, Subject                                 string
	TypeCode                                                                          int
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

func validEmailObjectEvent(event mailevents.PreparedEvent, recipient string) bool {
	if event.Format != mailevents.FormatObject || len(event.Body) == 0 || len(event.Body) > 65536 || qa.ValidateStrictJSON(context.Background(), event.Body, 65536) != nil {
		return false
	}
	var fields map[string]json.RawMessage
	var value emailObjectEvent
	if json.Unmarshal(event.Body, &fields) != nil || fields == nil || json.Unmarshal(event.Body, &value) != nil {
		return false
	}
	allowed := map[string]bool{"RecordType": true, "MessageStream": true, "ServerID": true, "MessageID": true, "Tag": true, "Details": true, "Metadata": true}
	var required []string
	switch event.Name {
	case "delivered":
		required = []string{"Recipient", "DeliveredAt"}
	case "bounce":
		required = []string{"ID", "Type", "TypeCode", "Name", "Description", "Email", "From", "BouncedAt", "DumpAvailable", "Inactive", "CanActivate", "Subject"}
	default:
		return false
	}
	for _, key := range required {
		allowed[key] = true
	}
	for key := range fields {
		if !allowed[key] || bytes.Equal(bytes.TrimSpace(fields[key]), []byte("null")) {
			return false
		}
	}
	for key := range allowed {
		if _, ok := fields[key]; !ok {
			return false
		}
	}
	if value.ServerID <= 0 || value.ServerID > maxSafeTemplateClientID || value.MessageStream != "outbound" || value.MessageID == "" || len(value.MessageID) > 2048 || strings.ContainsFunc(value.MessageID, unicode.IsControl) || value.Metadata == nil || !ValidCaptureMetadata(value.Metadata) || value.Tag != "" && !ValidEmailCaptureTags([]string{value.Tag}) {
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
	case "bounce":
		if value.RecordType != "Bounce" || value.Email != recipient || value.ID <= 0 || value.ID > 1<<31-1 || value.Type != "HardBounce" || value.TypeCode != 1 || value.Name != "Hard bounce" || len(value.From) > 2048 || len(value.Subject) > 8192 || value.DumpAvailable == nil || *value.DumpAvailable || value.Inactive == nil || !*value.Inactive || value.CanActivate == nil || !*value.CanActivate {
			return false
		}
		timestamp = value.BouncedAt
	}
	parsed, err := time.Parse(time.RFC3339Nano, timestamp)
	return err == nil && !parsed.IsZero()
}

// QueueSimulatedEmailObjectEvent atomically binds a single object-format event
// to its unchanged source capture and existing client environment identity.
func QueueSimulatedEmailObjectEvent(ctx context.Context, environmentID, recordID, target, recipient string, event mailevents.PreparedEvent, source *EmailEventSource) (string, error) {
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
		if err != nil || serverID != payload.ServerID || !sameEmailRecaptureSnapshot(source.snapshot, current) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return ErrEmailEventSourceChanged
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
