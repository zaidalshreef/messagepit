package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/coreydaley/messagepit/internal/inboundemail"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/leporo/sqlf"
)

// ErrEmailEventSourceChanged means the capture or its client identity changed
// between building a simulation and committing it to the queue.
var ErrEmailEventSourceChanged = errors.New("email event source changed")

// EmailEventSource is an authorized capture and its opaque comparison snapshot.
type EmailEventSource struct {
	Raw       []byte
	Metadata  Metadata
	Tags      []string
	MessageID string

	environmentID, recordID string
	snapshot                emailRecaptureSnapshot
}

// ReadEmailEventSource reads bounded source data after checking write access.
// The returned snapshot is rechecked under the queue transaction's write lock.
func ReadEmailEventSource(ctx context.Context, environmentID, recordID string) (*EmailEventSource, error) {
	if sqlDriver != "sqlite" || db == nil {
		return nil, ErrEmailCallbackUnavailable
	}
	if environmentID == "" || !validEmailSourceID(recordID) {
		return nil, ErrRecordNotFound
	}
	if err := withEnvironmentWrite(ctx, environmentID, emailRecaptureLock); err != nil {
		return nil, err
	}
	snapshot, err := readEmailSnapshot(ctx, db, environmentID, recordID, "", "", inboundemail.MaxRawBytes)
	if errors.Is(err, ErrEmailBatchTooLarge) {
		return nil, inboundemail.ErrTooLarge
	}
	if err != nil {
		return nil, err
	}
	if err := validEmailEventSourceMetadata(ctx, []byte(snapshot.metadataJSON)); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, unreadableCapture("email")
	}
	raw, err := decodeBoundedStoredEmail(ctx, snapshot.size, snapshot.storedSize, snapshot.compression, snapshot.encoded, inboundemail.MaxRawBytes)
	if err != nil {
		return nil, err
	}
	// An uncompressed decode aliases the private snapshot; detach the public
	// bytes so a caller cannot change what the transaction compares.
	raw = append([]byte(nil), raw...)
	return &EmailEventSource{
		Raw: raw, Metadata: snapshot.metadata, Tags: append([]string(nil), snapshot.tags...), MessageID: snapshot.messageID,
		environmentID: environmentID, recordID: recordID, snapshot: snapshot,
	}, nil
}

// Check only fields consumed by object events; legacy metadata may contain
// unrelated fields that were historically accepted by other capture paths.
func validEmailEventSourceMetadata(ctx context.Context, data []byte) error {
	invalid := errors.New("invalid email event metadata")
	decoder := json.NewDecoder(bytes.NewReader(data))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return invalid
	}
	seen := make(map[string]bool)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return invalid
		}
		name, ok := token.(string)
		if !ok {
			return invalid
		}
		var raw json.RawMessage
		if decoder.Decode(&raw) != nil {
			return invalid
		}
		canonical := ""
		for _, key := range []string{"Username", "EmailStream", "CaptureMetadata", "CaptureMetadataUnavailable", "CaptureTagsUnavailable"} {
			if strings.EqualFold(name, key) {
				canonical = key
				break
			}
		}
		if canonical == "" {
			continue
		}
		if canonical != name || seen[canonical] || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return invalid
		}
		seen[canonical] = true
		switch canonical {
		case "CaptureMetadata":
			// JSON escapes can use up to six bytes for one character.
			if err := qa.ValidateStrictJSON(ctx, raw, 6*MaxCaptureMetadataBytes); err != nil {
				return err
			}
			var values map[string]json.RawMessage
			if json.Unmarshal(raw, &values) != nil || values == nil {
				return invalid
			}
			for _, value := range values {
				var text string
				if bytes.Equal(bytes.TrimSpace(value), []byte("null")) || json.Unmarshal(value, &text) != nil {
					return invalid
				}
			}
		case "Username", "EmailStream":
			var value string
			if json.Unmarshal(raw, &value) != nil || canonical == "EmailStream" && value != "" && !ValidEmailStreamID(value) {
				return invalid
			}
		default:
			var value bool
			if json.Unmarshal(raw, &value) != nil {
				return invalid
			}
		}
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') {
		return invalid
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return invalid
	}
	return ctx.Err()
}

// EmailClientServerID reads the existing synthetic client server ID for a
// workspace environment. The caller must first authorize access to the scope.
func EmailClientServerID(ctx context.Context, environmentID string) (int64, error) {
	if db == nil || environmentID == "" {
		return 0, ErrEnvironmentNotFound
	}
	return emailClientServerID(ctx, db, environmentID)
}

func emailClientServerID(ctx context.Context, reader sqlf.Executor, environmentID string) (int64, error) {
	query := fmt.Sprintf(`SELECT e.ServerID FROM %s p LEFT JOIN %s e ON e.EnvironmentID = p.ID WHERE p.ID = ?`,
		tenant("project_environments"), tenant("template_client_environments"))
	var serverID sql.NullInt64
	err := reader.QueryRowContext(ctx, query, environmentID).Scan(&serverID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrEnvironmentNotFound
	}
	if err != nil {
		return 0, preferContextError(ctx, err)
	}
	if !serverID.Valid || serverID.Int64 <= 0 || serverID.Int64 > maxSafeTemplateClientID {
		return 0, ErrUnreadableEmailTemplate
	}
	return serverID.Int64, ctx.Err()
}
