package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/mail"
	"time"

	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/scopedevents"
)

var ErrEmailCallbackLeaseLost = errors.New("email callback lease lost")

// EmailCallbackJob is private worker state, including recipient and destination.
type EmailCallbackJob struct {
	ID, RecordID, EnvironmentID, CallbackURL, Recipient, KeyFingerprint string
	Events                                                              []mailevents.PreparedEvent
	Step, Attempt                                                       int
	Delay                                                               time.Duration
	NextAt                                                              time.Time
	LeaseToken                                                          string
}

// EmailCallbackAttempt excludes the destination, recipient and message content.
type EmailCallbackAttempt struct {
	Event      string          `json:"event"`
	Attempt    int             `json:"attempt"`
	Outcome    CallbackOutcome `json:"outcome"`
	HTTPStatus int             `json:"http_status,omitempty"`
}

func validEmailCallbackJob(job *EmailCallbackJob) bool {
	if job == nil || job.ID == "" || job.RecordID == "" || job.EnvironmentID == "" || job.CallbackURL == "" || len(job.CallbackURL) > 2048 || len(job.Events) == 0 || len(job.Events) > 4 || job.Step < 0 || job.Step >= len(job.Events) || job.Attempt < 0 || job.Attempt > 1 || job.Delay < 0 || job.Delay > 10*time.Second {
		return false
	}
	address, err := mail.ParseAddress(job.Recipient)
	if err != nil || address.Name != "" || address.Address != job.Recipient || len(job.Recipient) > 2048 {
		return false
	}
	if job.KeyFingerprint != "" {
		fingerprint, err := hex.DecodeString(job.KeyFingerprint)
		if err != nil || len(fingerprint) != 32 {
			return false
		}
	}
	if len(job.Events) == 1 && job.Events[0].Name == IncomingEmailEventName {
		if job.Events[0].Format != "" {
			return false
		}
		_, ok := ParseIncomingEmailCallback(job)
		return ok
	}
	if job.Events[0].Format == mailevents.FormatObject {
		return len(job.Events) == 1 && job.KeyFingerprint == "" && job.Delay == 0 && validEmailSourceID(job.ID) && validEmailObjectEvent(job.Events[0], job.Recipient)
	}
	seen := map[string]bool{}
	messageID := ""
	for _, event := range job.Events {
		if event.Format != "" || event.Name == IncomingEmailEventName || !validEmailEventName(event.Name) || len(event.Body) == 0 || len(event.Body) > 65536 {
			return false
		}
		var values []struct {
			Email     string `json:"email"`
			Event     string `json:"event"`
			EventID   string `json:"sg_event_id"`
			MessageID string `json:"sg_message_id"`
		}
		if json.Unmarshal(event.Body, &values) != nil || len(values) != 1 || values[0].Email != job.Recipient || values[0].Event != event.Name || values[0].EventID == "" || seen[values[0].EventID] || values[0].MessageID == "" {
			return false
		}
		if messageID == "" {
			messageID = values[0].MessageID
		}
		if messageID != values[0].MessageID {
			return false
		}
		seen[values[0].EventID] = true
	}
	return true
}

func validEmailEventName(name string) bool {
	switch name {
	case "processed", "delivered", "deferred", "bounce", "dropped", "open", "click", "spamreport", "unsubscribe", "group_unsubscribe", "group_resubscribe", IncomingEmailEventName:
		return true
	default:
		return false
	}
}

// ClaimEmailCallbackJob leases the next ready event sequence.
func ClaimEmailCallbackJob(ctx context.Context, now time.Time) (*EmailCallbackJob, error) {
	var id string
	err := db.QueryRowContext(ctx, `SELECT ID FROM `+tenant("email_callback_jobs")+` WHERE NextAt <= ? AND LeaseUntil <= ? ORDER BY NextAt, ID LIMIT 1`, now.UnixMilli(), now.UnixMilli()).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, err
	}
	lease := hex.EncodeToString(random[:])
	result, err := db.ExecContext(ctx, `UPDATE `+tenant("email_callback_jobs")+` SET LeaseToken = ?, LeaseUntil = ? WHERE ID = ? AND NextAt <= ? AND LeaseUntil <= ?`, lease, now.Add(30*time.Second).UnixMilli(), id, now.UnixMilli(), now.UnixMilli())
	if err != nil {
		return nil, err
	}
	count, err := result.RowsAffected()
	if err != nil || count == 0 {
		return nil, err
	}
	var job EmailCallbackJob
	var encoded string
	var delay, next int64
	err = db.QueryRowContext(ctx, `SELECT ID, RecordID, EnvironmentID, CallbackURL, Recipient, KeyFingerprint, Events, Step, Attempt, DelayMS, NextAt FROM `+tenant("email_callback_jobs")+` WHERE ID = ? AND LeaseToken = ?`, id, lease).Scan(&job.ID, &job.RecordID, &job.EnvironmentID, &job.CallbackURL, &job.Recipient, &job.KeyFingerprint, &encoded, &job.Step, &job.Attempt, &delay, &next)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	job.Delay, job.NextAt, job.LeaseToken = time.Duration(delay)*time.Millisecond, time.UnixMilli(next), lease
	if len(encoded) > 65536 || json.Unmarshal([]byte(encoded), &job.Events) != nil ||
		len(job.Events) == 1 && job.Events[0].Format == mailevents.FormatObject && !validStoredEmailObjectEvent(ctx, []byte(encoded)) || !validEmailCallbackJob(&job) {
		return nil, errEmailCallbackInvalid
	}
	return &job, nil
}

// RenewEmailCallbackLease prevents concurrent workers from advancing this sequence.
func RenewEmailCallbackLease(ctx context.Context, job *EmailCallbackJob, now time.Time) error {
	result, err := db.ExecContext(ctx, `UPDATE `+tenant("email_callback_jobs")+` SET LeaseUntil = ? WHERE ID = ? AND LeaseToken = ?`, now.Add(30*time.Second).UnixMilli(), job.ID, job.LeaseToken)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrEmailCallbackLeaseLost
	}
	return nil
}

// EmailCallbackLeaseActive rechecks ownership before sending or connecting.
func EmailCallbackLeaseActive(ctx context.Context, job *EmailCallbackJob, now time.Time) (bool, error) {
	var active bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("email_callback_jobs")+` WHERE ID = ? AND EnvironmentID = ? AND LeaseToken = ? AND LeaseUntil > ? AND Step = ? AND Attempt = ?)`, job.ID, job.EnvironmentID, job.LeaseToken, now.UnixMilli(), job.Step, job.Attempt).Scan(&active)
	return active, err
}

// ReleaseEmailCallbackLease makes unfinished work available after retryAt.
func ReleaseEmailCallbackLease(ctx context.Context, job *EmailCallbackJob, retryAt time.Time) error {
	_, err := db.ExecContext(ctx, `UPDATE `+tenant("email_callback_jobs")+` SET LeaseToken = '', LeaseUntil = 0, NextAt = MAX(NextAt, ?) WHERE ID = ? AND LeaseToken = ?`, retryAt.UnixMilli(), job.ID, job.LeaseToken)
	return err
}

// MarkEmailCallbackRunning changes the activity state only while this worker owns it.
func MarkEmailCallbackRunning(ctx context.Context, job *EmailCallbackJob) error {
	result, err := db.ExecContext(ctx, `UPDATE `+tenant("email_callback_reports")+` SET State = ?, Updated = ? WHERE ID = ? AND EnvironmentID = ? AND State IN (?, ?) AND EXISTS (SELECT 1 FROM `+tenant("email_callback_jobs")+` WHERE ID = ? AND LeaseToken = ?)`, CallbackRunning, time.Now().UnixMilli(), job.ID, job.EnvironmentID, CallbackPending, CallbackRunning, job.ID, job.LeaseToken)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrEmailCallbackLeaseLost
	}
	scopedevents.Notify(job.EnvironmentID)
	return nil
}

func validEmailCallbackAttempt(attempt EmailCallbackAttempt) bool {
	if !validEmailEventName(attempt.Event) || attempt.Attempt < 1 || attempt.Attempt > 2 {
		return false
	}
	switch attempt.Outcome {
	case CallbackAccepted:
		return attempt.HTTPStatus >= 200 && attempt.HTTPStatus < 300
	case CallbackHTTPError:
		return attempt.HTTPStatus >= 100 && attempt.HTTPStatus <= 599 && (attempt.HTTPStatus < 200 || attempt.HTTPStatus >= 300)
	case CallbackNetworkError, CallbackTimeout, CallbackBlocked:
		return attempt.HTTPStatus == 0
	default:
		return false
	}
}

func validEmailCallbackReport(state CallbackState, attempts []EmailCallbackAttempt) bool {
	if attempts == nil || len(attempts) > 8 || state == CallbackPending && len(attempts) != 0 {
		return false
	}
	switch state {
	case CallbackPending, CallbackRunning:
	case CallbackCompleted, CallbackFailed, CallbackStopped:
		if len(attempts) == 0 {
			return false
		}
		last := attempts[len(attempts)-1].Outcome
		if state == CallbackCompleted && last != CallbackAccepted || state == CallbackFailed && (last == CallbackAccepted || last == CallbackBlocked) || state == CallbackStopped && last != CallbackBlocked {
			return false
		}
	default:
		return false
	}
	for _, attempt := range attempts {
		if !validEmailCallbackAttempt(attempt) {
			return false
		}
	}
	return true
}

// RecordEmailCallbackAttempt atomically records an outcome and advances or removes work.
func RecordEmailCallbackAttempt(ctx context.Context, job *EmailCallbackJob, attempt EmailCallbackAttempt, retry bool, now time.Time) (bool, error) {
	if !validEmailCallbackJob(job) || !validEmailCallbackAttempt(attempt) || attempt.Event != job.Events[job.Step].Name || attempt.Attempt != job.Attempt+1 {
		return false, errEmailCallbackInvalid
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	var step, currentAttempt int
	err = tx.QueryRowContext(ctx, `SELECT Step, Attempt FROM `+tenant("email_callback_jobs")+` WHERE ID = ? AND EnvironmentID = ? AND LeaseToken = ?`, job.ID, job.EnvironmentID, job.LeaseToken).Scan(&step, &currentAttempt)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (step != job.Step || currentAttempt != job.Attempt) {
		return false, ErrEmailCallbackLeaseLost
	}
	if err != nil {
		return false, err
	}
	var encoded string
	var state CallbackState
	if err := tx.QueryRowContext(ctx, `SELECT State, Attempts FROM `+tenant("email_callback_reports")+` WHERE ID = ? AND EnvironmentID = ?`, job.ID, job.EnvironmentID).Scan(&state, &encoded); err != nil {
		return false, err
	}
	var attempts []EmailCallbackAttempt
	if json.Unmarshal([]byte(encoded), &attempts) != nil || !validEmailCallbackReport(state, attempts) || len(attempts) >= 8 || state != CallbackRunning && state != CallbackPending {
		return false, errEmailCallbackInvalid
	}
	attempts = append(attempts, attempt)
	nextStep, nextAttempt, nextAt := job.Step, job.Attempt, now
	state, finished := CallbackRunning, false
	switch {
	case attempt.Outcome == CallbackBlocked:
		state, finished = CallbackStopped, true
	case attempt.Outcome == CallbackAccepted && job.Step == len(job.Events)-1:
		state, finished = CallbackCompleted, true
	case attempt.Outcome == CallbackAccepted:
		nextStep, nextAttempt, nextAt = job.Step+1, 0, now.Add(job.Delay)
	case !retry || attempt.Attempt >= 2:
		state, finished = CallbackFailed, true
	default:
		nextAttempt, nextAt = job.Attempt+1, now.Add(150*time.Millisecond)
	}
	if !validEmailCallbackReport(state, attempts) {
		return false, errEmailCallbackInvalid
	}
	data, err := json.Marshal(attempts)
	if err != nil {
		return false, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE `+tenant("email_callback_reports")+` SET State = ?, Attempts = ?, Updated = ? WHERE ID = ? AND EnvironmentID = ?`, state, string(data), now.UnixMilli(), job.ID, job.EnvironmentID)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if count != 1 {
		return false, errEmailCallbackInvalid
	}
	if finished {
		result, err = tx.ExecContext(ctx, `DELETE FROM `+tenant("email_callback_jobs")+` WHERE ID = ? AND EnvironmentID = ? AND LeaseToken = ?`, job.ID, job.EnvironmentID, job.LeaseToken)
	} else {
		result, err = tx.ExecContext(ctx, `UPDATE `+tenant("email_callback_jobs")+` SET Step = ?, Attempt = ?, NextAt = ? WHERE ID = ? AND EnvironmentID = ? AND LeaseToken = ?`, nextStep, nextAttempt, nextAt.UnixMilli(), job.ID, job.EnvironmentID, job.LeaseToken)
	}
	if err != nil {
		return false, err
	}
	count, err = result.RowsAffected()
	if err != nil {
		return false, err
	}
	if count != 1 {
		return false, ErrEmailCallbackLeaseLost
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	job.Step, job.Attempt, job.NextAt = nextStep, nextAttempt, nextAt
	scopedevents.Notify(job.EnvironmentID)
	return finished, nil
}
