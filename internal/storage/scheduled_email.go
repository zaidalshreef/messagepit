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
	"github.com/rqlite/gorqlite"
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
	ID          string    `json:"id"`
	Subject     string    `json:"subject"`
	MessageID   string    `json:"message_id"`
	Count       int       `json:"count"`
	Created     time.Time `json:"created_at"`
	Due         time.Time `json:"due_at"`
	Attempts    int       `json:"attempts"`
	BatchID     string    `json:"batch_id,omitempty"`
	BatchStatus string    `json:"batch_status,omitempty"`
}

type scheduledPayload struct {
	Captures      []EmailCapture         `json:"captures"`
	Username      *string                `json:"username,omitempty"`
	UniqueCapture *EmailCapture          `json:"unique_capture,omitempty"`
	SMTPTimed     *scheduledSMTPTimed    `json:"smtp_timed,omitempty"`
	Batch         *scheduledBatchPayload `json:"batch,omitempty"`
}

// Old workers ignore this field and reject the empty Captures list, leaving
// controlled work queued rather than releasing it without the batch policy.
type scheduledBatchPayload struct {
	ID        string              `json:"id"`
	Captures  []EmailCapture      `json:"captures"`
	SMTPTimed *scheduledSMTPTimed `json:"smtp_timed,omitempty"`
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
	return newScheduledEmailInsertForBatch(environmentID, "", captures, first, username, due, now, ignoreExistingMessageID)
}

func newScheduledEmailInsertForBatch(environmentID, batchID string, captures []EmailCapture, first *preparedEmail, username *string, due, now time.Time, ignoreExistingMessageID bool) (scheduledEmailInsert, error) {
	var empty scheduledEmailInsert
	if first == nil || len(captures) == 0 || !validScheduledEmailDue(due, now) || ignoreExistingMessageID && (batchID != "" || environmentID != "" || len(captures) != 1 || first.messageID == "") {
		return empty, ErrInvalidScheduledEmail
	}
	payload := scheduledPayload{Captures: captures, Username: username}
	if batchID != "" {
		payload.Captures = nil
		payload.Batch = &scheduledBatchPayload{ID: batchID, Captures: captures}
	}
	if ignoreExistingMessageID {
		// Older workers reject an empty capture list instead of bypassing this policy.
		payload.Captures = nil
		payload.UniqueCapture = &captures[0]
	}
	encoded, err := json.Marshal(payload)
	if err != nil || len(encoded) > maxScheduledPayloadBytes {
		return empty, ErrEmailBatchTooLarge
	}
	return scheduledEmailInsertFromPayloadForBatch(environmentID, batchID, first, len(captures), encoded, due, now)
}

func scheduledEmailInsertFromPayload(environmentID string, first *preparedEmail, count int, encoded []byte, due, now time.Time) (scheduledEmailInsert, error) {
	return scheduledEmailInsertFromPayloadForBatch(environmentID, "", first, count, encoded, due, now)
}

func scheduledEmailInsertFromPayloadForBatch(environmentID, batchID string, first *preparedEmail, count int, encoded []byte, due, now time.Time) (scheduledEmailInsert, error) {
	var empty scheduledEmailInsert
	if first == nil || count == 0 || count > MaxEmailBatchMessages || len(encoded) > maxScheduledPayloadBytes || !validScheduledEmailDue(due, now) {
		return empty, ErrInvalidScheduledEmail
	}
	subject := strings.ToValidUTF8(first.subject, "�")
	if utf8.RuneCountInString(subject) > 256 {
		subject = string([]rune(subject)[:256])
	}
	item := ScheduledEmail{ID: shortuuid.New(), Subject: subject, MessageID: first.messageID, Count: count, Created: now.Truncate(time.Millisecond), Due: due.UTC().Truncate(time.Millisecond), BatchID: batchID}
	query := fmt.Sprintf(`INSERT INTO %s (ID, EnvironmentID, Created, Due, Subject, MessageID, Count, Payload, Size, BatchID)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE
		(SELECT COUNT(*) FROM %s WHERE EnvironmentID = ?) < ? AND
		COALESCE((SELECT SUM(Size) FROM %s WHERE EnvironmentID = ?), 0) <= ?`, tenant("scheduled_emails"), tenant("scheduled_emails"), tenant("scheduled_emails"))
	args := []any{item.ID, environmentID, item.Created.UnixMilli(), item.Due.UnixMilli(), item.Subject, item.MessageID, item.Count, string(encoded), len(encoded), batchID, environmentID, MaxScheduledEmails, environmentID, MaxScheduledEmailBytes - len(encoded)}
	return scheduledEmailInsert{item: item, query: query, args: args}, nil
}

func validScheduledEmailDue(due, now time.Time) bool {
	return !due.IsZero() && due.UnixMilli() > 0 && !due.After(now.Add(7*24*time.Hour))
}

// ListScheduledEmails returns pending summaries from exactly one environment.
func ListScheduledEmails(ctx context.Context, environmentID string) ([]ScheduledEmail, error) {
	query := fmt.Sprintf(`SELECT s.ID, s.Subject, s.MessageID, s.Count, s.Created, s.Due, s.Attempts, s.BatchID, b.Status, CAST(b.Created AS TEXT), CAST(b.Expires AS TEXT) FROM %s AS s LEFT JOIN %s AS b ON b.ID = s.BatchID AND b.EnvironmentID = s.EnvironmentID WHERE s.EnvironmentID = ? ORDER BY s.Due, s.ID LIMIT ?`, tenant("scheduled_emails"), tenant("scheduled_email_batches"))
	rows, err := db.QueryContext(ctx, query, environmentID, MaxScheduledEmails)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ScheduledEmail{}
	for rows.Next() {
		var item ScheduledEmail
		var created, due float64 // rqlite returns numeric columns as float64.
		var status sql.NullString
		var batchCreated, batchExpires sql.NullString
		if err := rows.Scan(&item.ID, &item.Subject, &item.MessageID, &item.Count, &created, &due, &item.Attempts, &item.BatchID, &status, &batchCreated, &batchExpires); err != nil {
			return nil, err
		}
		if item.ID == "" || item.Count < 1 || item.Count > MaxEmailBatchMessages || item.Attempts < 0 || created <= 0 || due <= 0 || created >= 1<<52 || due >= 1<<52 || math.Trunc(created) != created || math.Trunc(due) != due || item.BatchID != "" && (!status.Valid || !validScheduledEmailBatchStatus(status.String) || !validScheduledBatchTimeFields(batchCreated, batchExpires)) {
			return nil, ErrInvalidScheduledEmail
		}
		item.BatchStatus = status.String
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
		var id, environmentID, encoded, batchID string
		var batchStatus sql.NullString
		var batchCreated, batchExpires sql.NullString
		query := fmt.Sprintf(`SELECT s.ID, s.EnvironmentID, s.Payload, s.BatchID, b.Status, CAST(b.Created AS TEXT), CAST(b.Expires AS TEXT) FROM %s AS s LEFT JOIN %s AS b ON b.ID = s.BatchID AND b.EnvironmentID = s.EnvironmentID WHERE s.Due <= ? AND s.RetryAfter <= ? AND (s.BatchID = '' OR b.ID IS NULL OR b.Status IS NULL OR NOT (%s) OR b.Status IN ('', 'cancel') OR (b.Status = 'pause' AND s.Due <= ?)) ORDER BY s.Due, s.ID LIMIT 1`, tenant("scheduled_emails"), tenant("scheduled_email_batches"), scheduledBatchIntegritySQL("b"))
		err := db.QueryRowContext(ctx, query, now.UnixMilli(), now.UnixMilli(), now.Add(-scheduledEmailPauseExpiry).UnixMilli()).Scan(&id, &environmentID, &encoded, &batchID, &batchStatus, &batchCreated, &batchExpires)
		if errors.Is(err, sql.ErrNoRows) {
			return firstErr
		}
		if err != nil {
			return err
		}
		if batchID != "" {
			if !batchStatus.Valid || !validScheduledEmailBatchStatus(batchStatus.String) || !validScheduledBatchTimeFields(batchCreated, batchExpires) {
				err = ErrInvalidScheduledEmail
			} else {
				var discarded bool
				discarded, err = discardScheduledBatchEmail(ctx, id, environmentID, batchID, now)
				if err == nil && discarded {
					continue
				}
			}
		}
		if err == nil {
			err = releaseScheduledEmail(ctx, id, environmentID, batchID, encoded, now)
		}
		if err != nil {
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

// Discard a due cancellation or an expired pause under the same write that
// checks its current control, so a concurrent resume cannot resurrect it.
func discardScheduledBatchEmail(ctx context.Context, id, environmentID, batchID string, now time.Time) (bool, error) {
	batch, err := scheduledBatchRow(ctx, db, environmentID, batchID)
	if err != nil {
		return false, err
	}
	plans, _, _, err := scheduledBatchDiscardPlans(ctx, db, environmentID, batchID, batch.Status, id, now)
	if err != nil {
		return false, err
	}
	if len(plans) == 0 {
		return false, nil
	}
	if len(plans) != 1 {
		return false, ErrInvalidScheduledEmail
	}
	if sqlDriver == "rqlite" {
		statements := []gorqlite.ParameterizedStatement{
			plans[0],
			{Query: `SELECT CASE WHEN changes() = 1 THEN 1 ELSE json('scheduled batch changed') END`},
			scheduledBatchStatusGuard(environmentID, batchID, batch.Status),
		}
		results, err := rqliteBatch(ctx, statements)
		if err != nil {
			if len(results) > 1 && results[1].Err != nil || len(results) > 2 && results[2].Err != nil {
				return false, nil
			}
			return false, err
		}
		if len(results) != 3 || results[0].Write == nil || results[0].Write.RowsAffected != 1 || results[1].Query == nil || results[2].Query == nil {
			return false, errors.New("invalid batch discard response")
		}
	} else {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return false, err
		}
		defer func() { _ = tx.Rollback() }()
		if err := applySQLiteBatchDiscards(ctx, tx, plans); errors.Is(err, ErrScheduledEmailBatchConflict) {
			return false, nil
		} else if err != nil {
			return false, err
		}
		var unchanged bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("scheduled_email_batches")+` WHERE ID = ? AND EnvironmentID = ? AND `+scheduledBatchIntegritySQL("")+` AND Status = ?)`, batchID, environmentID, batch.Status).Scan(&unchanged); err != nil {
			return false, err
		}
		if !unchanged {
			return false, nil
		}
		if err := tx.Commit(); err != nil {
			return false, err
		}
	}
	if environmentID != "" {
		scopedevents.Notify(environmentID)
	}
	return true, nil
}

// Older scheduled payloads cannot reconstruct an SMTP or MIME envelope.
func scheduledCaptureForRelease(environmentID string, capture EmailCapture) EmailCapture {
	if environmentID != "" && !capture.CallbackRecipientSelectionKnown && capture.CallbackRecipients == nil {
		capture.CallbackRecipients = []string{}
	}
	return capture
}

func releaseScheduledEmail(ctx context.Context, id, environmentID, batchID, encoded string, now time.Time) error {
	var payload scheduledPayload
	if len(encoded) > maxScheduledPayloadBytes || json.Unmarshal([]byte(encoded), &payload) != nil {
		return ErrInvalidScheduledEmail
	}
	if batchID != "" {
		if payload.Batch == nil || payload.Batch.ID != batchID || payload.SMTPTimed != nil || payload.UniqueCapture != nil || len(payload.Captures) != 0 || payload.Batch.SMTPTimed != nil && len(payload.Batch.Captures) != 0 {
			return ErrInvalidScheduledEmail
		}
		payload.Captures = payload.Batch.Captures
		payload.SMTPTimed = payload.Batch.SMTPTimed
	} else if payload.Batch != nil {
		return ErrInvalidScheduledEmail
	}
	if payload.SMTPTimed != nil {
		return releaseSMTPTimedEmail(ctx, id, environmentID, batchID, encoded, now, payload)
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
		released, err = releaseRqliteScheduledEmail(ctx, id, environmentID, batchID, now, prepared, unique)
	} else {
		released, err = releaseSQLiteScheduledEmail(ctx, id, environmentID, batchID, now, prepared, unique)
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

func releaseSQLiteScheduledEmail(ctx context.Context, id, environmentID, batchID string, now time.Time, prepared []*preparedEmail, ignoreExistingMessageID bool) (bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	queue := tenant("scheduled_emails")
	query := `DELETE FROM ` + queue + ` WHERE ID = ? AND EnvironmentID = ? AND BatchID = ? AND Due <= ? AND RetryAfter <= ? AND (BatchID = '' OR EXISTS (SELECT 1 FROM ` + tenant("scheduled_email_batches") + ` AS b WHERE b.ID = ` + queue + `.BatchID AND b.EnvironmentID = ` + queue + `.EnvironmentID AND ` + scheduledBatchIntegritySQL("b") + ` AND b.Status = ''))`
	result, err := tx.ExecContext(ctx, query, id, environmentID, batchID, now.UnixMilli(), now.UnixMilli())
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
	if batchID != "" {
		var active bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("scheduled_email_batches")+` WHERE ID = ? AND EnvironmentID = ? AND `+scheduledBatchIntegritySQL("")+` AND Status = '')`, batchID, environmentID).Scan(&active); err != nil {
			return false, err
		}
		if !active {
			return false, ErrScheduledEmailBatchConflict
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
