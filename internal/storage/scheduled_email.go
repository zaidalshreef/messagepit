package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/scopedevents"
	"github.com/lithammer/shortuuid/v4"
)

const (
	MaxScheduledEmails       = 100
	MaxScheduledEmailBytes   = 128 << 20
	maxScheduledPayloadBytes = 48 << 20
	scheduledRetryDelay      = 30 * time.Second
)

var (
	ErrScheduledEmailLimit    = errors.New("scheduled email queue is full")
	ErrScheduledEmailNotFound = errors.New("scheduled email not found")
	ErrInvalidScheduledEmail  = errors.New("invalid scheduled email")
)

// ScheduledEmail is safe to show to readers of its owning environment.
type ScheduledEmail struct {
	ID        string    `json:"id"`
	Subject   string    `json:"subject"`
	MessageID string    `json:"message_id"`
	Count     int       `json:"count"`
	Created   time.Time `json:"created_at"`
	Due       time.Time `json:"due_at"`
	Attempts  int       `json:"attempts"`
}

type scheduledPayload struct {
	Captures      []EmailCapture      `json:"captures"`
	Username      *string             `json:"username,omitempty"`
	UniqueCapture *EmailCapture       `json:"unique_capture,omitempty"`
	SMTPTimed     *scheduledSMTPTimed `json:"smtp_timed,omitempty"`
}

type scheduledSMTPTimed struct {
	Items            []scheduledSMTPItem `json:"items"`
	MessageID        string              `json:"message_id,omitempty"`
	IgnoreDuplicate  bool                `json:"ignore_duplicate,omitempty"`
	DuplicateChecked bool                `json:"duplicate_checked,omitempty"`
}

type scheduledSMTPItem struct {
	Capture EmailCapture `json:"capture"`
	Due     int64        `json:"due"`
}

type scheduledEmailInsert struct {
	item  ScheduledEmail
	query string
	args  []any
}

// QueueEmailCaptures validates a batch and persists it without capturing it yet.
// tokenID is an authenticated service token, or empty for open/standalone mode.
func QueueEmailCaptures(ctx context.Context, environmentID, tokenID string, captures []EmailCapture, username *string, due time.Time) (ScheduledEmail, error) {
	return queueEmailCaptures(ctx, environmentID, tokenID, captures, username, due, false, false)
}

// QueueEmailCapturesRejectingSuppressions checks the complete envelope at
// submission time, atomically with inserting the scheduled batch.
func QueueEmailCapturesRejectingSuppressions(ctx context.Context, environmentID, tokenID string, captures []EmailCapture, username *string, due time.Time) (ScheduledEmail, error) {
	if err := validateSuppressionWriteScope(environmentID, tokenID); err != nil {
		return ScheduledEmail{}, err
	}
	return queueEmailCaptures(ctx, environmentID, tokenID, captures, username, due, false, true)
}

// QueueStandaloneUniqueEmailCapture preserves SMTP's configured duplicate-ID policy.
func QueueStandaloneUniqueEmailCapture(ctx context.Context, capture EmailCapture, username *string, due time.Time) (ScheduledEmail, error) {
	return queueEmailCaptures(ctx, "", "", []EmailCapture{capture}, username, due, true, false)
}

func queueEmailCaptures(ctx context.Context, environmentID, tokenID string, captures []EmailCapture, username *string, due time.Time, ignoreExistingMessageID, rejectSuppressed bool) (ScheduledEmail, error) {
	var empty ScheduledEmail
	if len(captures) == 0 || len(captures) > MaxEmailBatchMessages || due.IsZero() {
		return empty, ErrInvalidScheduledEmail
	}
	if config.WorkspaceEnabled() {
		if environmentID == "" {
			return empty, ErrEnvironmentNotFound
		}
		if !config.OpenWorkspace && tokenID == "" {
			return empty, ErrInvalidToken
		}
	} else if environmentID != "" || tokenID != "" {
		return empty, ErrEnvironmentNotFound
	}
	if sqlDriver == "rqlite" && environmentID != "" {
		return empty, errors.New("scoped queue requires transactional SQLite")
	}
	now := time.Now().UTC()
	if !validScheduledEmailDue(due, now) {
		return empty, ErrInvalidScheduledEmail
	}
	total := 0
	var first *preparedEmail
	// Do not alter a caller's batch when recording the scheduled payload version.
	captures = append([]EmailCapture(nil), captures...)
	for i, capture := range captures {
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		weight := EmailCaptureWeight(capture)
		if weight > MaxEmailBatchBytes-total {
			return empty, ErrEmailBatchTooLarge
		}
		total += weight
		prepared, err := prepareEmail(ctx, environmentID, capture, username)
		if err != nil {
			return empty, err
		}
		if prepared == nil {
			return empty, ErrInvalidScheduledEmail
		}
		if first == nil {
			first = prepared
		}
		if environmentID != "" {
			captures[i].CallbackRecipientSelectionKnown = true
		}
	}
	var recipientKeys [][]string
	if rejectSuppressed {
		var err error
		if len(captures) == 1 {
			recipientKeys, err = emailSingleSuppressionKeys(captures[0])
		} else {
			recipientKeys, err = emailSuppressionKeys(captures)
		}
		if err != nil {
			return empty, err
		}
	}
	entry, err := newScheduledEmailInsert(environmentID, captures, first, username, due, now, ignoreExistingMessageID)
	if err != nil {
		return empty, err
	}
	if sqlDriver == "rqlite" {
		result, err := db.ExecContext(ctx, entry.query, entry.args...)
		if err != nil {
			return empty, err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return empty, err
		}
		if count != 1 {
			return empty, ErrScheduledEmailLimit
		}
		return entry.item, nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return empty, err
	}
	defer func() { _ = tx.Rollback() }()
	if rejectSuppressed {
		// Lock before reading the list so a concurrent mutation cannot race the
		// acceptance decision and insertion of the scheduled entry.
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+tenant("email_suppressions")+` WHERE 0`); err != nil {
			return empty, err
		}
		if err := checkSuppressionCaptureScope(ctx, tx, environmentID, tokenID); err != nil {
			return empty, err
		}
		suppressed, err := emailSuppressedCaptures(ctx, tx, environmentID, recipientKeys)
		if err != nil {
			return empty, err
		}
		for _, blocked := range suppressed {
			if blocked {
				if err := checkSuppressionCaptureScope(ctx, tx, environmentID, tokenID); err != nil {
					return empty, err
				}
				return empty, ErrEmailRecipientSuppressed
			}
		}
	}
	result, err := tx.ExecContext(ctx, entry.query, entry.args...)
	if err != nil {
		return empty, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return empty, err
	}
	if count != 1 {
		return empty, ErrScheduledEmailLimit
	}
	if environmentID != "" {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("project_environments")+` WHERE ID = ?)`, environmentID).Scan(&exists); err != nil {
			return empty, err
		}
		if !exists {
			return empty, ErrEnvironmentNotFound
		}
		if err := checkCaptureToken(ctx, tx, environmentID, tokenID); err != nil {
			return empty, err
		}
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if err := tx.Commit(); err != nil {
		return empty, err
	}
	return entry.item, nil
}

// The caller has validated and prepared every capture before building this row.
func newScheduledEmailInsert(environmentID string, captures []EmailCapture, first *preparedEmail, username *string, due, now time.Time, ignoreExistingMessageID bool) (scheduledEmailInsert, error) {
	var empty scheduledEmailInsert
	if first == nil || len(captures) == 0 || !validScheduledEmailDue(due, now) || ignoreExistingMessageID && (environmentID != "" || len(captures) != 1 || first.messageID == "") {
		return empty, ErrInvalidScheduledEmail
	}
	payload := scheduledPayload{Captures: captures, Username: username}
	if ignoreExistingMessageID {
		// Older workers reject an empty capture list instead of bypassing this policy.
		payload.Captures = nil
		payload.UniqueCapture = &captures[0]
	}
	encoded, err := json.Marshal(payload)
	if err != nil || len(encoded) > maxScheduledPayloadBytes {
		return empty, ErrEmailBatchTooLarge
	}
	return scheduledEmailInsertFromPayload(environmentID, first, len(captures), encoded, due, now)
}

func scheduledEmailInsertFromPayload(environmentID string, first *preparedEmail, count int, encoded []byte, due, now time.Time) (scheduledEmailInsert, error) {
	var empty scheduledEmailInsert
	if first == nil || count == 0 || count > MaxEmailBatchMessages || len(encoded) > maxScheduledPayloadBytes || !validScheduledEmailDue(due, now) {
		return empty, ErrInvalidScheduledEmail
	}
	subject := strings.ToValidUTF8(first.subject, "�")
	if utf8.RuneCountInString(subject) > 256 {
		subject = string([]rune(subject)[:256])
	}
	item := ScheduledEmail{ID: shortuuid.New(), Subject: subject, MessageID: first.messageID, Count: count, Created: now.Truncate(time.Millisecond), Due: due.UTC().Truncate(time.Millisecond)}
	query := fmt.Sprintf(`INSERT INTO %s (ID, EnvironmentID, Created, Due, Subject, MessageID, Count, Payload, Size)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE
		(SELECT COUNT(*) FROM %s WHERE EnvironmentID = ?) < ? AND
		COALESCE((SELECT SUM(Size) FROM %s WHERE EnvironmentID = ?), 0) <= ?`, tenant("scheduled_emails"), tenant("scheduled_emails"), tenant("scheduled_emails"))
	args := []any{item.ID, environmentID, item.Created.UnixMilli(), item.Due.UnixMilli(), item.Subject, item.MessageID, item.Count, string(encoded), len(encoded), environmentID, MaxScheduledEmails, environmentID, MaxScheduledEmailBytes - len(encoded)}
	return scheduledEmailInsert{item: item, query: query, args: args}, nil
}

func validScheduledEmailDue(due, now time.Time) bool {
	return !due.IsZero() && due.UnixMilli() > 0 && !due.After(now.Add(7*24*time.Hour))
}

// ListScheduledEmails returns pending summaries from exactly one environment.
func ListScheduledEmails(ctx context.Context, environmentID string) ([]ScheduledEmail, error) {
	query := fmt.Sprintf(`SELECT ID, Subject, MessageID, Count, Created, Due, Attempts FROM %s WHERE EnvironmentID = ? ORDER BY Due, ID LIMIT ?`, tenant("scheduled_emails"))
	rows, err := db.QueryContext(ctx, query, environmentID, MaxScheduledEmails)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ScheduledEmail{}
	for rows.Next() {
		var item ScheduledEmail
		var created, due float64 // rqlite returns numeric columns as float64.
		if err := rows.Scan(&item.ID, &item.Subject, &item.MessageID, &item.Count, &created, &due, &item.Attempts); err != nil {
			return nil, err
		}
		if item.ID == "" || item.Count < 1 || item.Count > MaxEmailBatchMessages || item.Attempts < 0 || created <= 0 || due <= 0 || created >= 1<<52 || due >= 1<<52 || math.Trunc(created) != created || math.Trunc(due) != due {
			return nil, ErrInvalidScheduledEmail
		}
		item.Created, item.Due = time.UnixMilli(int64(created)).UTC(), time.UnixMilli(int64(due)).UTC()
		items = append(items, item)
	}
	return items, rows.Err()
}

// CancelScheduledEmail deletes a pending batch if the writer still has access.
func CancelScheduledEmail(ctx context.Context, environmentID, id string) error {
	if id == "" {
		return ErrScheduledEmailNotFound
	}
	query := `DELETE FROM ` + tenant("scheduled_emails") + ` WHERE ID = ? AND EnvironmentID = ?`
	remove := func(writeCtx context.Context, exec interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
	}) error {
		result, err := exec.ExecContext(writeCtx, query, id, environmentID)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrScheduledEmailNotFound
		}
		return nil
	}
	if environmentID == "" {
		return remove(ctx, db)
	}
	return withEnvironmentWrite(ctx, environmentID, func(writeCtx context.Context, tx *sql.Tx) error { return remove(writeCtx, tx) })
}

func scheduledEmailWorker(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if err := processScheduledEmails(ctx, time.Now()); err != nil && ctx.Err() == nil {
			logger.Log().Warn("[db] scheduled email processing failed; retrying")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// processScheduledEmails handles a bounded number of ready jobs per tick.
func processScheduledEmails(ctx context.Context, now time.Time) error {
	var firstErr error
	for i := 0; i < 32; i++ {
		var id, environmentID, encoded string
		query := fmt.Sprintf(`SELECT ID, EnvironmentID, Payload FROM %s WHERE Due <= ? AND RetryAfter <= ? ORDER BY Due, ID LIMIT 1`, tenant("scheduled_emails"))
		err := db.QueryRowContext(ctx, query, now.UnixMilli(), now.UnixMilli()).Scan(&id, &environmentID, &encoded)
		if errors.Is(err, sql.ErrNoRows) {
			return firstErr
		}
		if err != nil {
			return err
		}
		if err := releaseScheduledEmail(ctx, id, environmentID, encoded, now); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			query := `UPDATE ` + tenant("scheduled_emails") + ` SET Attempts = Attempts + 1, RetryAfter = ? WHERE ID = ? AND EnvironmentID = ?`
			if _, updateErr := db.ExecContext(ctx, query, now.Add(scheduledRetryDelay).UnixMilli(), id, environmentID); updateErr != nil {
				return updateErr
			}
		}
	}
	return firstErr
}

// Older scheduled payloads cannot reconstruct an SMTP or MIME envelope.
func scheduledCaptureForRelease(environmentID string, capture EmailCapture) EmailCapture {
	if environmentID != "" && !capture.CallbackRecipientSelectionKnown && capture.CallbackRecipients == nil {
		capture.CallbackRecipients = []string{}
	}
	return capture
}

func releaseScheduledEmail(ctx context.Context, id, environmentID, encoded string, now time.Time) error {
	var payload scheduledPayload
	if len(encoded) > maxScheduledPayloadBytes || json.Unmarshal([]byte(encoded), &payload) != nil {
		return ErrInvalidScheduledEmail
	}
	if payload.SMTPTimed != nil {
		return releaseSMTPTimedEmail(ctx, id, environmentID, encoded, now, payload)
	}
	unique := payload.UniqueCapture != nil
	if unique {
		if environmentID != "" || len(payload.Captures) != 0 {
			return ErrInvalidScheduledEmail
		}
		payload.Captures = []EmailCapture{*payload.UniqueCapture}
	}
	if len(payload.Captures) == 0 || len(payload.Captures) > MaxEmailBatchMessages {
		return ErrInvalidScheduledEmail
	}
	prepared := make([]*preparedEmail, 0, len(payload.Captures))
	total := 0
	for _, capture := range payload.Captures {
		capture = scheduledCaptureForRelease(environmentID, capture)
		weight := EmailCaptureWeight(capture)
		if weight > MaxEmailBatchBytes-total {
			return ErrEmailBatchTooLarge
		}
		total += weight
		item, err := prepareEmail(ctx, environmentID, capture, payload.Username)
		if err != nil {
			return err
		}
		if item == nil {
			return ErrInvalidScheduledEmail
		}
		prepared = append(prepared, item)
	}
	if unique && prepared[0].messageID == "" {
		return ErrInvalidScheduledEmail
	}
	if err := prepareEmailCallbackJobs(ctx, environmentID, prepared); err != nil {
		return err
	}
	var released bool
	var err error
	if sqlDriver == "rqlite" {
		released, err = releaseRqliteScheduledEmail(ctx, id, environmentID, now, prepared, unique)
	} else {
		released, err = releaseSQLiteScheduledEmail(ctx, id, environmentID, now, prepared, unique)
	}
	if err != nil || !released {
		return err
	}
	for i, item := range prepared {
		if environmentID != "" {
			scopedevents.NotifyCapture(environmentID, "email", item.id)
		} else if _, err := finishStandaloneEmail(ctx, item, payload.Captures[i], payload.Username); err != nil {
			logger.Log().Warn("[db] scheduled email post-capture action failed")
		}
	}
	return nil
}

func releaseSQLiteScheduledEmail(ctx context.Context, id, environmentID string, now time.Time, prepared []*preparedEmail, ignoreExistingMessageID bool) (bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `DELETE FROM `+tenant("scheduled_emails")+` WHERE ID = ? AND EnvironmentID = ? AND Due <= ? AND RetryAfter <= ?`, id, environmentID, now.UnixMilli(), now.UnixMilli())
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	if err != nil || count == 0 {
		return false, err
	}
	if ignoreExistingMessageID {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("mailbox")+` WHERE MessageID = ?)`, prepared[0].messageID).Scan(&exists); err != nil {
			return false, err
		}
		if exists {
			if err := tx.Commit(); err != nil {
				return false, err
			}
			return false, nil
		}
	}
	for _, item := range prepared {
		if err := insertPreparedEmail(ctx, tx, environmentID, item); err != nil {
			return false, err
		}
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
