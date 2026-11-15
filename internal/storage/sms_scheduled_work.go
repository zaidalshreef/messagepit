package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/scopedevents"
)

const scheduledSMSLease = 30 * time.Second

var ErrScheduledSMSLeaseLost = errors.New("scheduled SMS lease lost")

// ClaimedScheduledSMSWork is private worker state for one bounded release.
type ClaimedScheduledSMSWork struct {
	ID            string
	EnvironmentID string
	Canceled      bool
	ReleasedNow   bool
	Callback      *ScheduledSMSCallback
	Step          int
	Queue         *SMSQueue
	work          scheduledSMSWork
	encoded       string
	next          int64
}

func decodeScheduledSMSWork(encoded string, message SMSMessage) (scheduledSMSWork, error) {
	var work scheduledSMSWork
	if encoded == "" || len(encoded) > 32768 || json.Unmarshal([]byte(encoded), &work) != nil ||
		work.ReleasedAt != message.ReleasedAt || work.StoppedAt != message.StoppedAt || work.Step < 0 || work.LeaseUntil < 0 ||
		(work.LeaseToken == "") != (work.LeaseUntil == 0) ||
		work.EnvironmentID == "" && work.TokenID != "" {
		return scheduledSMSWork{}, ErrInvalidScheduledSMS
	}
	if work.Callback == nil {
		if work.Step != 0 {
			return scheduledSMSWork{}, ErrInvalidScheduledSMS
		}
	} else if !validScheduledSMSCallback(*work.Callback, work.EnvironmentID, work.TokenID, message.ID, message) || work.Step >= len(work.Callback.Job.Events) {
		return scheduledSMSWork{}, ErrInvalidScheduledSMS
	}
	return work, nil
}

// scheduledReleaseAuthorization is evaluated in the same statement that releases work.
func scheduledReleaseAuthorization(environmentID, tokenID string) (string, []any) {
	if environmentID == "" {
		if !config.WorkspaceEnabled() && tokenID == "" {
			return "1", nil
		}
		return "0", nil
	}
	if !config.WorkspaceEnabled() || (config.OpenWorkspace && tokenID != "") || (!config.OpenWorkspace && tokenID == "") {
		return "0", nil
	}
	query := fmt.Sprintf(`EXISTS (SELECT 1 FROM %s WHERE ID = ?) AND %s`, tenant("project_environments"), ownershipPredicate("m.ID"))
	args := []any{environmentID, "sms", LegacyEnvironmentID, environmentID}
	if tokenID != "" {
		query += fmt.Sprintf(` AND EXISTS (SELECT 1 FROM %s WHERE ID = ? AND EnvironmentID = ? AND Role = ? AND Revoked = 0 AND Expires > CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER))`, tenant("service_tokens"))
		args = append(args, tokenID, environmentID, string(access.Developer))
	}
	return query, args
}

// ClaimScheduledSMSWork leases one due release, atomically checking its authority.
func ClaimScheduledSMSWork(ctx context.Context, now time.Time) (*ClaimedScheduledSMSWork, error) {
	var id, encoded, nextValue string
	query := fmt.Sprintf(`SELECT ID, ScheduledWork, CAST(ScheduledWorkNext AS TEXT) FROM %s WHERE ScheduledWorkNext > 0 AND ScheduledWorkNext <= ? ORDER BY ScheduledWorkNext, ID LIMIT 1`, tenant("sms_mailbox"))
	if err := db.QueryRowContext(ctx, query, now.UnixMilli()).Scan(&id, &encoded, &nextValue); errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, preferContextError(ctx, err)
	}
	next, err := strconv.ParseInt(nextValue, 10, 64)
	if err != nil || next <= 0 {
		return nil, ErrInvalidScheduledSMS
	}
	message, err := GetSMSContext(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return invalidScheduledSnapshot(ctx, id, encoded, next, now, err)
	}
	work, err := decodeScheduledSMSWork(encoded, message)
	if err != nil || message.ScheduledAt == 0 && message.Queue == nil || work.StoppedAt != 0 || work.LeaseUntil != 0 && work.LeaseUntil != next || (message.CanceledAt != 0 && (work.ReleasedAt != 0 || work.Step != 0)) {
		return invalidScheduledSnapshot(ctx, id, encoded, next, now, ErrInvalidScheduledSMS)
	}
	if work.EnvironmentID == "" && config.WorkspaceEnabled() || work.EnvironmentID != "" && !config.WorkspaceEnabled() {
		return invalidScheduledSnapshot(ctx, id, encoded, next, now, ErrScheduledSMSUnavailable)
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, err
	}
	work.LeaseToken = hex.EncodeToString(random[:])
	work.LeaseUntil = 0 // Filled with the database clock after acquiring the write lock.
	leased, err := json.Marshal(work)
	if err != nil || len(leased) > 32768 {
		return nil, ErrInvalidScheduledSMS
	}
	dbNow := `CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)`
	setWork := `json_set(?, '$.lease_until', ` + dbNow + ` + 30000)`
	release := message.ScheduledAt != 0 && message.CanceledAt == 0 && message.ReleasedAt == 0
	if release {
		setWork = `json_set(?, '$.lease_until', ` + dbNow + ` + 30000, '$.released_at', ` + dbNow + `)`
	}
	setQueue := `QueueState`
	queueDecision := message.Queue != nil && message.Queue.State == "queued"
	if release && message.Queue != nil {
		hold := `CAST(json_extract(QueueState, '$.hold_ms') AS INTEGER)`
		setQueue = `json_set(QueueState, '$.entered_at', ` + dbNow + `, '$.deadline', ` + dbNow + ` + CAST(json_extract(QueueState, '$.validity_seconds') AS INTEGER) * 1000, '$.ready_at', ` + dbNow + ` + ` + hold + `, '$.outcome', CASE WHEN ` + hold + ` = 0 THEN 'handed_off' ELSE '' END, '$.resolved_at', CASE WHEN ` + hold + ` = 0 THEN ` + dbNow + ` ELSE 0 END)`
	} else if queueDecision {
		setQueue = `json_set(QueueState, '$.outcome', CASE WHEN ` + dbNow + ` >= CAST(json_extract(QueueState, '$.deadline') AS INTEGER) THEN 'expired' ELSE 'handed_off' END, '$.resolved_at', ` + dbNow + `)`
	}
	query = fmt.Sprintf(`UPDATE %s AS m SET ScheduledWork = %s, ScheduledWorkNext = %s + 30000, QueueState = %s WHERE ID = ? AND ScheduledWork = ? AND ScheduledWorkNext = ? AND ScheduledAt = ? AND CanceledAt = ? AND ScheduledWorkNext <= %s`, tenant("sms_mailbox"), setWork, dbNow, setQueue, dbNow)
	args := []any{string(leased), id, encoded, next, message.ScheduledAt, message.CanceledAt}
	if queueDecision {
		query += ` AND QueueState != '' AND (` + dbNow + ` >= CAST(json_extract(QueueState, '$.ready_at') AS INTEGER) OR ` + dbNow + ` >= CAST(json_extract(QueueState, '$.deadline') AS INTEGER)) AND json_extract(QueueState, '$.outcome') = ''`
	}
	if release {
		authorization, authorizationArgs := scheduledReleaseAuthorization(work.EnvironmentID, work.TokenID)
		query += ` AND ScheduledAt <= ` + dbNow + ` AND (` + authorization + `)`
		args = append(args, authorizationArgs...)
	}
	result, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return nil, preferContextError(ctx, err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if count == 0 {
		if release {
			return nil, stopUnauthorizedScheduledSMS(ctx, id, encoded, next, message, work)
		}
		return nil, nil
	}
	if count != 1 {
		return nil, ErrInvalidScheduledSMS
	}
	query = fmt.Sprintf(`SELECT ScheduledWork, CAST(ScheduledWorkNext AS TEXT) FROM %s WHERE ID = ?`, tenant("sms_mailbox"))
	var claimed, claimNextValue string
	if err := db.QueryRowContext(ctx, query, id).Scan(&claimed, &claimNextValue); errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	claimNext, err := strconv.ParseInt(claimNextValue, 10, 64)
	if err != nil {
		return nil, ErrInvalidScheduledSMS
	}
	var claimedWork scheduledSMSWork
	if json.Unmarshal([]byte(claimed), &claimedWork) != nil || claimedWork.LeaseToken != work.LeaseToken || claimedWork.LeaseUntil != claimNext {
		return nil, ErrInvalidScheduledSMS
	}
	message, err = GetSMSContext(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if queueDecision {
		if work.EnvironmentID != "" {
			scopedevents.Notify(work.EnvironmentID)
		} else {
			broadcast("sms_update", struct {
				ID    string
				Queue *SMSQueue
			}{ID: id, Queue: message.Queue})
			markDatabaseAction()
		}
	}
	callback := claimedWork.Callback
	if message.Queue != nil && message.Queue.State == "expired" && callback != nil {
		if callback.Expired == nil {
			return nil, ErrInvalidScheduledSMS
		}
		selected := *callback
		selected.Job.Events = []SMSCallbackEvent{callback.Job.Events[0], *callback.Expired}
		callback = &selected
	}
	return &ClaimedScheduledSMSWork{ID: id, EnvironmentID: work.EnvironmentID, Canceled: message.CanceledAt != 0, ReleasedNow: release,
		Callback: callback, Step: claimedWork.Step, Queue: message.Queue, work: claimedWork, encoded: claimed, next: claimNext}, nil
}

// DeferScheduledSMSQueue leaves newly entered work for the first queue decision.
func DeferScheduledSMSQueue(ctx context.Context, claim *ClaimedScheduledSMSWork) error {
	if claim == nil || claim.Queue == nil || claim.Queue.State != "queued" || claim.Queue.Deadline == nil {
		return ErrInvalidScheduledSMS
	}
	next := min(claim.Queue.readyAt, claim.Queue.Deadline.UnixMilli())
	return ReleaseScheduledSMSWork(ctx, claim, time.UnixMilli(next))
}

func invalidScheduledSnapshot(ctx context.Context, id, encoded string, next int64, now time.Time, cause error) (*ClaimedScheduledSMSWork, error) {
	query := fmt.Sprintf(`UPDATE %s SET ScheduledWorkNext = ? WHERE ID = ? AND ScheduledWork = ? AND ScheduledWorkNext = ?`, tenant("sms_mailbox"))
	result, err := db.ExecContext(ctx, query, now.Add(30*time.Second).UnixMilli(), id, encoded, next)
	if err != nil {
		return nil, preferContextError(ctx, err)
	}
	count, err := result.RowsAffected()
	if err != nil || count == 0 {
		return nil, err
	}
	return nil, cause
}

func stopUnauthorizedScheduledSMS(ctx context.Context, id, encoded string, next int64, message SMSMessage, work scheduledSMSWork) error {
	if work.EnvironmentID == "" {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	dbNow := `CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)`
	authorization, authorizationArgs := scheduledReleaseAuthorization(work.EnvironmentID, work.TokenID)
	query := fmt.Sprintf(`UPDATE %s AS m SET ScheduledWork = json_object('stopped_at', %s), ScheduledWorkNext = 0 WHERE ID = ? AND ScheduledWork = ? AND ScheduledWorkNext = ? AND ScheduledAt = ? AND CanceledAt = 0 AND ScheduledAt <= %s AND NOT (%s)`, tenant("sms_mailbox"), dbNow, dbNow, authorization)
	args := []any{id, encoded, next, message.ScheduledAt}
	args = append(args, authorizationArgs...)
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil || count == 0 {
		return err
	}
	if count != 1 {
		return ErrInvalidScheduledSMS
	}
	if work.Callback != nil {
		attempt := []SMSCallbackAttempt{{Status: work.Callback.Job.Events[0].Status, Attempt: 1, Outcome: CallbackBlocked}}
		encodedAttempt, err := json.Marshal(attempt)
		if err != nil {
			return err
		}
		query := fmt.Sprintf(`UPDATE %s SET State = ?, Attempts = ?, Updated = %s WHERE RecordID = ? AND EnvironmentID = ? AND State = ?`, tenant("sms_callback_reports"), dbNow)
		result, err := tx.ExecContext(ctx, query, CallbackStopped, string(encodedAttempt), id, work.EnvironmentID, CallbackPending)
		if err != nil {
			return err
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return ErrInvalidScheduledSMS
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	scopedevents.Notify(work.EnvironmentID)
	return nil
}

// NotifyScheduledSMSRelease sends the existing best-effort capture signal only after release.
func NotifyScheduledSMSRelease(ctx context.Context, claim *ClaimedScheduledSMSWork) error {
	if claim == nil || !claim.ReleasedNow || claim.Canceled {
		return nil
	}
	dbNow := `CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)`
	authorization, authArgs := scheduledReleaseAuthorization(claim.EnvironmentID, claim.work.TokenID)
	query := fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s AS m WHERE ID = ? AND ScheduledWork = ? AND ScheduledWorkNext = ? AND ScheduledWorkNext > %s AND (%s))`, tenant("sms_mailbox"), dbNow, authorization)
	args := []any{claim.ID, claim.encoded, claim.next}
	args = append(args, authArgs...)
	var allowed int
	if err := db.QueryRowContext(ctx, query, args...).Scan(&allowed); err != nil {
		return preferContextError(ctx, err)
	}
	if allowed != 1 {
		return ErrScheduledSMSLeaseLost
	}
	if claim.EnvironmentID != "" {
		scopedevents.NotifyCapture(claim.EnvironmentID, "sms", claim.ID)
		return nil
	}
	message, err := GetSMSContext(ctx, claim.ID)
	if err != nil {
		return err
	}
	broadcast("sms_update", struct {
		ID       string
		Schedule *SMSSchedule
		Queue    *SMSQueue
	}{ID: claim.ID, Schedule: message.Schedule, Queue: message.Queue})
	sendWebhook(&SMSMessageSummary{ID: message.ID, From: message.From, To: message.To, Body: message.Body, Direction: message.Direction,
		MediaCount: len(message.MediaURLs), ForcedMMS: message.ForcedMMS, MessagingServiceSID: message.MessagingServiceSID, Schedule: message.Schedule, Queue: message.Queue, Read: message.Read, Created: message.Created})
	return nil
}

// ScheduledSMSClaimActive rechecks a standalone lease immediately before a callback.
func ScheduledSMSClaimActive(ctx context.Context, claim *ClaimedScheduledSMSWork) (bool, error) {
	if claim == nil || claim.EnvironmentID != "" || config.WorkspaceEnabled() {
		return false, nil
	}
	dbNow := `CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)`
	query := fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s WHERE ID = ? AND ScheduledWork = ? AND ScheduledWorkNext = ? AND ScheduledWorkNext > %s)`, tenant("sms_mailbox"), dbNow)
	var active int
	if err := db.QueryRowContext(ctx, query, claim.ID, claim.encoded, claim.next).Scan(&active); err != nil {
		return false, preferContextError(ctx, err)
	}
	return active == 1, nil
}

func finishedScheduledSMSWork(claim *ClaimedScheduledSMSWork) (string, error) {
	if claim.Canceled || claim.work.ReleasedAt == 0 {
		return "", nil
	}
	encoded, err := json.Marshal(scheduledSMSWork{ReleasedAt: claim.work.ReleasedAt})
	return string(encoded), err
}

// TransferScheduledSMSCallback moves scoped due work into the existing callback queue atomically.
func TransferScheduledSMSCallback(ctx context.Context, claim *ClaimedScheduledSMSWork) error {
	if claim == nil || claim.EnvironmentID == "" || claim.Callback == nil {
		return ErrInvalidScheduledSMS
	}
	job := claim.Callback.Job
	if claim.Canceled {
		job.Events = []SMSCallbackEvent{claim.Callback.Canceled}
	}
	finished, err := finishedScheduledSMSWork(claim)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	dbNow := `CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)`
	query := fmt.Sprintf(`UPDATE %s SET ScheduledWork = ?, ScheduledWorkNext = 0 WHERE ID = ? AND ScheduledWork = ? AND ScheduledWorkNext = ? AND ScheduledWorkNext > %s`, tenant("sms_mailbox"), dbNow)
	result, err := tx.ExecContext(ctx, query, finished, claim.ID, claim.encoded, claim.next)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil || count != 1 {
		return ErrScheduledSMSLeaseLost
	}
	var pending int
	query = fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE RecordID = ? AND EnvironmentID = ? AND State = ?`, tenant("sms_callback_reports"))
	if err := tx.QueryRowContext(ctx, query, claim.ID, claim.EnvironmentID, CallbackPending).Scan(&pending); err != nil || pending != 1 {
		return ErrInvalidScheduledSMS
	}
	if err := insertSMSCallbackJob(ctx, tx, job, time.Now()); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	scopedevents.Notify(claim.EnvironmentID)
	return nil
}

// FinishScheduledSMSWork advances one standalone callback or clears a completed release.
func FinishScheduledSMSWork(ctx context.Context, claim *ClaimedScheduledSMSWork, now time.Time) error {
	if claim == nil || claim.EnvironmentID != "" && claim.Callback != nil {
		return ErrInvalidScheduledSMS
	}
	work, next := "", int64(0)
	if claim.Callback != nil && !claim.Canceled && claim.Step+1 < len(claim.Callback.Job.Events) {
		state := claim.work
		state.Step++
		state.LeaseToken, state.LeaseUntil = "", 0
		encoded, err := json.Marshal(state)
		if err != nil || len(encoded) > 32768 {
			return ErrInvalidScheduledSMS
		}
		work, next = string(encoded), now.Add(claim.Callback.Job.Delay).UnixMilli()
	} else {
		var err error
		work, err = finishedScheduledSMSWork(claim)
		if err != nil {
			return err
		}
	}
	return replaceClaimedScheduledSMSWork(ctx, claim, work, next)
}

// ReleaseScheduledSMSWork leaves a failed claim available for retry.
func ReleaseScheduledSMSWork(ctx context.Context, claim *ClaimedScheduledSMSWork, retryAt time.Time) error {
	if claim == nil {
		return ErrInvalidScheduledSMS
	}
	state := claim.work
	state.LeaseToken, state.LeaseUntil = "", 0
	encoded, err := json.Marshal(state)
	if err != nil || len(encoded) > 32768 {
		return ErrInvalidScheduledSMS
	}
	return replaceClaimedScheduledSMSWork(ctx, claim, string(encoded), retryAt.UnixMilli())
}

func replaceClaimedScheduledSMSWork(ctx context.Context, claim *ClaimedScheduledSMSWork, work string, next int64) error {
	dbNow := `CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)`
	query := fmt.Sprintf(`UPDATE %s SET ScheduledWork = ?, ScheduledWorkNext = ? WHERE ID = ? AND ScheduledWork = ? AND ScheduledWorkNext = ? AND ScheduledWorkNext > %s`, tenant("sms_mailbox"), dbNow)
	result, err := db.ExecContext(ctx, query, work, next, claim.ID, claim.encoded, claim.next)
	if err != nil {
		return preferContextError(ctx, err)
	}
	if count, err := result.RowsAffected(); err != nil || count != 1 {
		return ErrScheduledSMSLeaseLost
	}
	return nil
}
