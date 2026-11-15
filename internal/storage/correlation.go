package storage

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const CorrelationHeader = "X-MessagePit-Correlation-ID"

// A page releases the single database connection before message contents are read.
const correlatedCodePageSize = 100

// CorrelatedCodeCursor is an internal continuation for one code-inspection scan.
type CorrelatedCodeCursor struct {
	created int64
	id      string
}

var (
	ErrInvalidCorrelationID   = errors.New("invalid correlation ID")
	ErrInvalidCorrelationPage = errors.New("invalid correlation page")
	ErrInvalidCorrelationKind = errors.New("invalid correlation kind")
)

// ValidCorrelationID permits a compact, transport-safe optional identifier.
func ValidCorrelationID(value string) bool {
	if len(value) > 128 || value == "." || value == ".." {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.' || r == ':') {
			return false
		}
	}
	return true
}

// ListCorrelatedCodeRecordsPage returns one scoped channel page in stable order.
func ListCorrelatedCodeRecordsPage(ctx context.Context, environmentID, correlationID, kind string, cursor *CorrelatedCodeCursor) ([]string, *CorrelatedCodeCursor, error) {
	if environmentID == "" || correlationID == "" || !ValidCorrelationID(correlationID) {
		return nil, nil, ErrInvalidCorrelationID
	}
	if kind != "email" && kind != "sms" {
		return nil, nil, ErrInvalidCorrelationKind
	}
	query := fmt.Sprintf(`SELECT c.RecordID, c.Created FROM %s c JOIN %s o ON o.Kind = c.Kind AND o.RecordID = c.RecordID WHERE o.EnvironmentID = ? AND c.CorrelationID = ? AND c.Kind = ?`, tenant("capture_correlations"), tenant("message_ownership"))
	args := []any{environmentID, correlationID, kind}
	if cursor != nil {
		query += ` AND (c.Created < ? OR (c.Created = ? AND c.RecordID > ?))`
		args = append(args, cursor.created, cursor.created, cursor.id)
	}
	query += ` ORDER BY c.Created DESC, c.RecordID LIMIT ?`
	args = append(args, correlatedCodePageSize+1)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	ids := []string{}
	var last CorrelatedCodeCursor
	more := false
	for rows.Next() {
		if len(ids) == correlatedCodePageSize {
			more = true
			break
		}
		if err := rows.Scan(&last.id, &last.created); err != nil {
			return nil, nil, err
		}
		ids = append(ids, last.id)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if more {
		return ids, &last, nil
	}
	return ids, nil, nil
}

type CorrelatedRecord struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// CorrelatedRecordsStillOwned rechecks a returned page in a single query.
func CorrelatedRecordsStillOwned(ctx context.Context, environmentID, correlationID string, records []CorrelatedRecord) (bool, error) {
	if environmentID == "" || correlationID == "" || !ValidCorrelationID(correlationID) || len(records) > 100 {
		return false, ErrInvalidCorrelationPage
	}
	if len(records) == 0 {
		return true, ctx.Err()
	}
	pairs := make([]CorrelatedRecord, len(records))
	for i, record := range records {
		switch record.Kind {
		case "messages":
			record.Kind = "email"
		case "webhooks":
			record.Kind = "webhook"
		case "sms":
		default:
			return false, ErrInvalidCorrelationKind
		}
		pairs[i] = record
	}
	encoded, err := json.Marshal(pairs)
	if err != nil {
		return false, err
	}
	query := fmt.Sprintf(`SELECT COUNT(*) FROM json_each(?) p
		JOIN %s c ON c.Kind = json_extract(p.value, '$.kind') AND c.RecordID = json_extract(p.value, '$.id')
		JOIN %s o ON o.Kind = c.Kind AND o.RecordID = c.RecordID
		WHERE o.EnvironmentID = ? AND c.CorrelationID = ?`, tenant("capture_correlations"), tenant("message_ownership"))
	var count int
	if err := db.QueryRowContext(ctx, query, string(encoded), environmentID, correlationID).Scan(&count); err != nil {
		return false, preferContextError(ctx, err)
	}
	return count == len(records), ctx.Err()
}

// CorrelationSummary is a bounded, environment-scoped preview of a capture.
type CorrelationSummary struct {
	ID            string       `json:"id"`
	Kind          string       `json:"kind"`
	Title         string       `json:"title"`
	Snippet       string       `json:"snippet"`
	SnippetIsUTF8 bool         `json:"snippet_is_utf8"`
	Created       time.Time    `json:"created"`
	Schedule      *SMSSchedule `json:"schedule,omitempty"`
	Queue         *SMSQueue    `json:"queue,omitempty"`
}

func correlationAPIKind(kind string) string {
	switch kind {
	case "email":
		return "messages"
	case "webhook":
		return "webhooks"
	default:
		return kind
	}
}

// ListCorrelatedRecords finds up to 100 records in a single environment.
func ListCorrelatedRecords(ctx context.Context, environmentID, correlationID string) ([]CorrelatedRecord, error) {
	if environmentID == "" || correlationID == "" || !ValidCorrelationID(correlationID) {
		return nil, ErrInvalidCorrelationID
	}
	query := fmt.Sprintf(`SELECT c.Kind, c.RecordID FROM %s c JOIN %s o ON o.Kind = c.Kind AND o.RecordID = c.RecordID WHERE o.EnvironmentID = ? AND c.CorrelationID = ? ORDER BY c.Created DESC, c.RecordID LIMIT 100`, tenant("capture_correlations"), tenant("message_ownership"))
	rows, err := db.QueryContext(ctx, query, environmentID, correlationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := []CorrelatedRecord{}
	for rows.Next() {
		var record CorrelatedRecord
		if err := rows.Scan(&record.Kind, &record.ID); err != nil {
			return nil, err
		}
		record.Kind = correlationAPIKind(record.Kind)
		records = append(records, record)
	}
	return records, rows.Err()
}

// ListCorrelatedRecordsPage returns an ID-only page and an opaque continuation cursor.
func ListCorrelatedRecordsPage(ctx context.Context, environmentID, correlationID, cursor string, limit int) ([]CorrelatedRecord, string, error) {
	if environmentID == "" || correlationID == "" || !ValidCorrelationID(correlationID) {
		return nil, "", ErrInvalidCorrelationID
	}
	if limit < 1 || limit > 100 {
		return nil, "", ErrInvalidCorrelationPage
	}
	query := fmt.Sprintf(`SELECT c.Kind, c.RecordID, c.Created FROM %s c JOIN %s o ON o.Kind = c.Kind AND o.RecordID = c.RecordID WHERE o.EnvironmentID = ? AND c.CorrelationID = ?`, tenant("capture_correlations"), tenant("message_ownership"))
	args := []any{environmentID, correlationID}
	if cursor != "" {
		if len(cursor) > 256 || strings.ContainsAny(cursor, "\r\n") {
			return nil, "", ErrInvalidCorrelationPage
		}
		decoded, err := base64.RawURLEncoding.Strict().DecodeString(cursor)
		if err != nil {
			return nil, "", ErrInvalidCorrelationPage
		}
		parts := strings.SplitN(string(decoded), ":", 3)
		if len(parts) != 3 {
			return nil, "", ErrInvalidCorrelationPage
		}
		created, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil || (parts[1] != "email" && parts[1] != "sms" && parts[1] != "webhook") || parts[2] == "" || !ValidCorrelationID(parts[2]) {
			return nil, "", ErrInvalidCorrelationPage
		}
		query += ` AND (c.Created < ? OR (c.Created = ? AND c.Kind > ?) OR (c.Created = ? AND c.Kind = ? AND c.RecordID > ?))`
		args = append(args, created, created, parts[1], created, parts[1], parts[2])
	}
	query += ` ORDER BY c.Created DESC, c.Kind, c.RecordID LIMIT ?`
	args = append(args, limit+1)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	records := []CorrelatedRecord{}
	var lastKind, lastID string
	var lastCreated int64
	hasMore := false
	for rows.Next() {
		if len(records) == limit {
			hasMore = true
			break
		}
		var record CorrelatedRecord
		var created int64
		if err := rows.Scan(&record.Kind, &record.ID, &created); err != nil {
			return nil, "", err
		}
		lastKind, lastID, lastCreated = record.Kind, record.ID, created
		record.Kind = correlationAPIKind(record.Kind)
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	if !hasMore {
		return records, "", nil
	}
	next := fmt.Sprintf("%d:%s:%s", lastCreated, lastKind, lastID)
	return records, base64.RawURLEncoding.EncodeToString([]byte(next)), nil
}

// ListCorrelationTimeline returns an offset page for existing clients.
func ListCorrelationTimeline(ctx context.Context, environmentID, correlationID string, start, limit int) ([]CorrelationSummary, int, error) {
	items, total, _, err := listCorrelationTimeline(ctx, environmentID, correlationID, start, limit, nil, false)
	return items, total, err
}

type timelinePosition struct {
	created  int64
	kind, id string
}

// ListCorrelationTimelinePage returns a scope-bound forward cursor page.
func ListCorrelationTimelinePage(ctx context.Context, environmentID, correlationID, cursor string, limit int) ([]CorrelationSummary, int, string, error) {
	position, err := parseCaptureCursor(cursor, environmentID, "correlation-timeline", correlationID, "")
	if err != nil {
		return nil, 0, "", err
	}
	var after *timelinePosition
	if position != nil {
		kind, id, found := strings.Cut(position.ID, ":")
		if !found || (kind != "email" && kind != "sms" && kind != "webhook") || !validCapturePositionID(id) {
			return nil, 0, "", ErrInvalidCapturePage
		}
		after = &timelinePosition{created: position.Created, kind: kind, id: id}
	}
	return listCorrelationTimeline(ctx, environmentID, correlationID, 0, limit, after, true)
}

func listCorrelationTimeline(ctx context.Context, environmentID, correlationID string, start, limit int, after *timelinePosition, cursorMode bool) ([]CorrelationSummary, int, string, error) {
	if environmentID == "" || correlationID == "" || !ValidCorrelationID(correlationID) {
		return nil, 0, "", ErrInvalidCorrelationID
	}
	if start < 0 || limit < 1 || limit > 50 {
		return nil, 0, "", ErrInvalidCorrelationPage
	}
	base := fmt.Sprintf(` FROM %s c
		JOIN %s o ON o.Kind = c.Kind AND o.RecordID = c.RecordID
		LEFT JOIN %s m ON c.Kind = 'email' AND m.ID = c.RecordID
		LEFT JOIN %s s ON c.Kind = 'sms' AND s.ID = c.RecordID
		LEFT JOIN %s w ON c.Kind = 'webhook' AND w.ID = c.RecordID
		WHERE o.EnvironmentID = ? AND c.CorrelationID = ? AND
		((c.Kind = 'email' AND m.ID IS NOT NULL) OR (c.Kind = 'sms' AND s.ID IS NOT NULL) OR (c.Kind = 'webhook' AND w.ID IS NOT NULL))`,
		tenant("capture_correlations"), tenant("message_ownership"), tenant("mailbox"), tenant("sms_mailbox"), tenant("webhook_requests"))
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, "", err
	}
	defer tx.Rollback()
	var total int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*)`+base, environmentID, correlationID).Scan(&total); err != nil {
		return nil, 0, "", err
	}
	query := `SELECT c.Kind, c.RecordID, c.Created,
		SUBSTR(CASE c.Kind WHEN 'email' THEN COALESCE(NULLIF(m.Subject, ''), '(No subject)')
			WHEN 'sms' THEN s.FromNumber || ' → ' || s.ToNumber
			ELSE w.Method || ' ' || w.Path END, 1, 250),
		SUBSTR(CASE c.Kind WHEN 'email' THEN m.Snippet WHEN 'sms' THEN s.Body ELSE w.Snippet END, 1, 250),
		CASE WHEN c.Kind = 'sms' THEN CAST(s.ScheduledAt AS TEXT) ELSE '0' END,
		CASE WHEN c.Kind = 'sms' THEN CAST(s.CanceledAt AS TEXT) ELSE '0' END,
		CASE WHEN c.Kind = 'sms' THEN ` + scheduledSMSStateSQL("s", "released_at") + ` ELSE '0' END,
		CASE WHEN c.Kind = 'sms' THEN ` + scheduledSMSStateSQL("s", "stopped_at") + ` ELSE '0' END,
		CASE WHEN c.Kind = 'sms' THEN s.Direction ELSE 'outbound' END,
		CASE WHEN c.Kind = 'sms' THEN s.QueueState ELSE '' END` + base
	args := []any{environmentID, correlationID}
	if after != nil {
		query += ` AND (c.Created < ? OR (c.Created = ? AND c.Kind > ?) OR (c.Created = ? AND c.Kind = ? AND c.RecordID > ?))`
		args = append(args, after.created, after.created, after.kind, after.created, after.kind, after.id)
	}
	query += ` ORDER BY c.Created DESC, c.Kind, c.RecordID LIMIT ?`
	if cursorMode {
		args = append(args, limit+1)
	} else {
		query += ` OFFSET ?`
		args = append(args, limit, start)
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, "", err
	}
	items := []CorrelationSummary{}
	var lastKind string
	hasMore := false
	for rows.Next() {
		if cursorMode && len(items) == limit {
			hasMore = true
			break
		}
		var item CorrelationSummary
		var created int64
		var scheduled, canceled, released, stopped, direction, queue string
		if err := rows.Scan(&item.Kind, &item.ID, &created, &item.Title, &item.Snippet, &scheduled, &canceled, &released, &stopped, &direction, &queue); err != nil {
			rows.Close()
			return nil, 0, "", err
		}
		item.Schedule, err = smsScheduleFromValues(scheduled, canceled, released, stopped, direction)
		if err != nil {
			rows.Close()
			return nil, 0, "", err
		}
		item.Queue, err = smsQueueView(queue, direction, item.Schedule)
		if err != nil {
			rows.Close()
			return nil, 0, "", err
		}
		lastKind = item.Kind
		item.Kind = correlationAPIKind(item.Kind)
		item.SnippetIsUTF8 = utf8.ValidString(item.Snippet)
		item.Created = time.UnixMilli(created).UTC()
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, 0, "", err
	}
	if err := rows.Close(); err != nil {
		return nil, 0, "", err
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, "", err
	}
	if hasMore {
		last := items[len(items)-1]
		cursor, err := CaptureCursor(environmentID, "correlation-timeline", correlationID, "", last.Created, lastKind+":"+last.ID)
		if err != nil {
			return nil, 0, "", err
		}
		return items, total, cursor, nil
	}
	return items, total, "", nil
}
