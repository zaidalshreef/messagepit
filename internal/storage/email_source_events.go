package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
)

// EmailSourceEvent is a local capture/recipient association, not delivery.
type EmailSourceEvent struct {
	RecordID, MessageID, Recipient string
	CapturedAt                     int64 // Unix milliseconds
	RecipientIndex                 int
}

type emailSourceMetadata struct {
	Username            string
	Source              *EmailCaptureSource
	CapturedAt          *int64
	LocalCopy           bool
	LocalCopyRecipients []string
}

func validEmailSourceID(id string) bool {
	if id == "latest" || !validCapturePositionID(id) {
		return false
	}
	for i := range id {
		c := id[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func emailSourceArguments(environmentID, username, domain string) error {
	if config.WorkspaceEnabled() && environmentID == "" {
		return ErrEnvironmentNotFound
	}
	if username == "" || len(username) > 256 || !utf8.ValidString(username) || !ValidEmailSourceDomain(domain) {
		return ErrInvalidCapturePage
	}
	return nil
}

func decodeEmailSourceMetadata(data []byte) (emailSourceMetadata, error) {
	var metadata emailSourceMetadata
	if len(data) > maxEmailClientPageBytes || !validEmailSourceEnvelope(data) || json.Unmarshal(data, &metadata) != nil || !ValidEmailCaptureSource(metadata.Source) || !validEmailLocalCopy(metadata.LocalCopy, metadata.LocalCopyRecipients, metadata.Source) {
		return emailSourceMetadata{}, unreadableCapture("email")
	}
	if (metadata.Source != nil || metadata.LocalCopy) && (metadata.CapturedAt == nil || *metadata.CapturedAt < minEmailCaptureUnixMillis || *metadata.CapturedAt > maxEmailCaptureUnixMillis) {
		return emailSourceMetadata{}, unreadableCapture("email")
	}
	return metadata, nil
}

// ReadEmailCaptureSource returns only provenance for an extant, scoped capture.
// The caller must authenticate and recheck its credential around this read.
func ReadEmailCaptureSource(ctx context.Context, environmentID, username, domain, id string) (*EmailCaptureSource, error) {
	if err := emailSourceArguments(environmentID, username, domain); err != nil {
		return nil, err
	}
	if !validEmailSourceID(id) {
		return nil, ErrRecordNotFound
	}
	safe := `CASE WHEN json_valid(m.Metadata) THEN m.Metadata ELSE '{}' END`
	query := fmt.Sprintf(`SELECT CASE WHEN length(CAST(m.Metadata AS BLOB)) <= ? THEN m.Metadata ELSE NULL END FROM %s m JOIN %s d ON d.ID = m.ID
		WHERE m.ID = ? AND d.Email IS NOT NULL AND length(CAST(d.Email AS BLOB)) > 0 AND d.Compressed IN (0, 1)
		AND (d.Compressed = 1 OR length(CAST(d.Email AS BLOB)) = m.Size)
		AND json_extract(%s, '$.Username') = ? AND json_extract(%s, '$.Source.Domain') = ?`, tenant("mailbox"), tenant("mailbox_data"), safe, safe)
	args := []any{maxEmailClientPageBytes, id, username, domain}
	if environmentID != "" {
		query += ` AND ` + ownershipPredicate("m.ID")
		args = append(args, "email", LegacyEnvironmentID, environmentID)
	}
	var raw sql.NullString
	err := db.QueryRowContext(ctx, query, args...).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRecordNotFound
	}
	if err != nil {
		return nil, preferContextError(ctx, err)
	}
	if !raw.Valid {
		return nil, unreadableCapture("email")
	}
	metadata, err := decodeEmailSourceMetadata([]byte(raw.String))
	if err != nil {
		return nil, err
	}
	if metadata.Username != username || metadata.Source == nil || metadata.Source.Domain != domain {
		return nil, ErrRecordNotFound
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &EmailCaptureSource{Domain: metadata.Source.Domain, Recipients: append([]string(nil), metadata.Source.Recipients...)}, nil
}

// EmailSourceMatches rechecks a capture's current provenance and ownership.
func EmailSourceMatches(ctx context.Context, environmentID, username, domain, id string) (bool, error) {
	_, err := ReadEmailCaptureSource(ctx, environmentID, username, domain, id)
	if errors.Is(err, ErrRecordNotFound) {
		return false, nil
	}
	return err == nil, err
}

// ListEmailSourceEvents lists bounded, stable per-recipient capture references.
// An empty afterID and afterIndex -1 start a page; later pages use the last pair.
// The caller must authenticate and recheck access before returning results.
func ListEmailSourceEvents(ctx context.Context, environmentID, username, domain, messageID, afterID string, afterIndex, limit int) ([]EmailSourceEvent, error) {
	if err := emailSourceArguments(environmentID, username, domain); err != nil {
		return nil, err
	}
	if limit < 1 || limit > 301 || len(messageID) > 2048 || !utf8.ValidString(messageID) || strings.ContainsAny(messageID, "\r\n\x00") ||
		(afterID == "" && afterIndex != -1) || (afterID != "" && (!validEmailSourceID(afterID) || afterIndex < 0 || afterIndex >= MaxEmailBatchMessages)) {
		return nil, ErrInvalidCapturePage
	}
	// Query only capture metadata, never message bodies. json_each skips a cursor's
	// exhausted record, making the record limit sufficient for an event page.
	safe := `CASE WHEN json_valid(m.Metadata) THEN m.Metadata ELSE '{}' END`
	query := fmt.Sprintf(`SELECT m.ID, m.MessageID, CASE WHEN length(CAST(m.Metadata AS BLOB)) <= ? THEN m.Metadata ELSE NULL END
		FROM %s m JOIN %s d ON d.ID = m.ID
		WHERE d.Email IS NOT NULL AND length(CAST(d.Email AS BLOB)) > 0 AND d.Compressed IN (0, 1)
		AND (d.Compressed = 1 OR length(CAST(d.Email AS BLOB)) = m.Size)
		AND json_extract(%s, '$.Username') = ? AND json_extract(%s, '$.Source.Domain') = ?
		AND (? = '' OR m.MessageID = ?)
		AND EXISTS (SELECT 1 FROM json_each(%s, '$.Source.Recipients') r
			WHERE ? = '' OR m.ID > ? COLLATE BINARY OR (m.ID = ? AND CAST(r.key AS INTEGER) > ?))`, tenant("mailbox"), tenant("mailbox_data"), safe, safe, safe)
	args := []any{maxEmailClientPageBytes, username, domain, messageID, messageID, afterID, afterID, afterID, afterIndex}
	if environmentID != "" {
		query += ` AND ` + ownershipPredicate("m.ID")
		args = append(args, "email", LegacyEnvironmentID, environmentID)
	}
	query += ` ORDER BY m.ID COLLATE BINARY LIMIT ?`
	args = append(args, limit)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, preferContextError(ctx, err)
	}
	defer rows.Close()
	items := make([]EmailSourceEvent, 0, limit)
	totalBytes := 0
	for rows.Next() {
		var id, msgID string
		var raw sql.NullString
		if err := rows.Scan(&id, &msgID, &raw); err != nil || !raw.Valid || !validEmailSourceID(id) || len(msgID) > 2048 || !utf8.ValidString(msgID) {
			return nil, unreadableCapture("email")
		}
		totalBytes += len(raw.String)
		if totalBytes > maxEmailClientPageBytes {
			return nil, ErrEmailClientPageTooLarge
		}
		metadata, err := decodeEmailSourceMetadata([]byte(raw.String))
		if err != nil || metadata.Source == nil || metadata.Username != username || metadata.Source.Domain != domain || metadata.CapturedAt == nil {
			return nil, unreadableCapture("email")
		}
		for index, recipient := range metadata.Source.Recipients {
			if id == afterID && index <= afterIndex {
				continue
			}
			items = append(items, EmailSourceEvent{RecordID: id, MessageID: msgID, Recipient: recipient, CapturedAt: *metadata.CapturedAt, RecipientIndex: index})
			if len(items) == limit {
				return items, ctx.Err()
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, preferContextError(ctx, err)
	}
	return items, ctx.Err()
}
