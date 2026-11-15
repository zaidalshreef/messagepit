package storage

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/scopedevents"
)

const MaxScheduledSMS = 100

var (
	ErrInvalidScheduledSMS     = errors.New("invalid scheduled SMS")
	ErrScheduledSMSUnavailable = errors.New("scheduled SMS service unavailable")
	ErrScheduledSMSNotPending  = errors.New("scheduled SMS cannot be canceled")
	ErrScheduledSMSAfterExpiry = errors.New("scheduled time must precede the service token expiration")
)

// ScheduledSMSCallback contains pre-signed events, never the signing credential.
type ScheduledSMSCallback struct {
	Job      SMSCallbackJob    `json:"job"`
	Canceled SMSCallbackEvent  `json:"canceled"`
	Expired  *SMSCallbackEvent `json:"expired,omitempty"`
}

// scheduledSMSWork is private durable state, not an API response.
type scheduledSMSWork struct {
	EnvironmentID string                `json:"environment_id"`
	TokenID       string                `json:"token_id,omitempty"`
	Callback      *ScheduledSMSCallback `json:"callback,omitempty"`
	ReleasedAt    int64                 `json:"released_at,omitempty"`
	StoppedAt     int64                 `json:"stopped_at,omitempty"`
	Step          int                   `json:"step,omitempty"`
	LeaseToken    string                `json:"lease_token,omitempty"`
	LeaseUntil    int64                 `json:"lease_until,omitempty"`
}

type scheduledSMSInsert struct {
	due       int64
	work      string
	immediate bool
	direct    bool
	queue     string
	options   *SMSQueueOptions
}

// StoreScheduledTwilioSMS persists the resource and its pending release together.
func StoreScheduledTwilioSMS(ctx context.Context, environmentID string, token *ServiceToken, correlationID string, message SMSMessage, id string, due time.Time, callback *ScheduledSMSCallback) (string, error) {
	if config.WorkspaceEnabled() {
		if environmentID == "" {
			return "", ErrEnvironmentNotFound
		}
		if !config.OpenWorkspace && token == nil {
			return "", ErrInvalidToken
		}
	} else if environmentID != "" || token != nil {
		return "", ErrEnvironmentNotFound
	}
	if len(id) != 34 || (!strings.HasPrefix(id, "SM") && !strings.HasPrefix(id, "MM")) || (message.ForcedMMS && !strings.HasPrefix(id, "MM")) || message.MessagingServiceSID == "" || due.UnixMilli() <= time.Now().UnixMilli() || (message.Direction != "" && message.Direction != "outbound") {
		return "", ErrInvalidScheduledSMS
	}
	if token != nil && due.UnixMilli() >= token.Expires.UnixMilli() {
		return "", ErrScheduledSMSAfterExpiry
	}
	if _, err := hex.DecodeString(id[2:]); err != nil {
		return "", ErrInvalidScheduledSMS
	}
	tokenID := ""
	if token != nil {
		tokenID = token.ID
	}
	if callback != nil && !validScheduledSMSCallback(*callback, environmentID, tokenID, id, message) {
		return "", ErrInvalidScheduledSMS
	}
	work, err := json.Marshal(scheduledSMSWork{EnvironmentID: environmentID, TokenID: tokenID, Callback: callback})
	// Leave space for a later lease and release timestamp in the same bounded field.
	if err != nil || len(work) > 32000 {
		return "", ErrInvalidScheduledSMS
	}
	schedule := &scheduledSMSInsert{due: due.UnixMilli(), work: string(work)}
	if message.QueueOptions != nil && message.QueueOptions.ValiditySeconds > 0 {
		schedule.queue, err = initialSMSQueue(message.QueueOptions)
		if err != nil {
			return "", err
		}
		schedule.options = message.QueueOptions
	}
	return storeTwilioSMS(ctx, environmentID, token, correlationID, environmentID != "" && callback != nil, message, id, nil, schedule)
}

// StoreQueuedTwilioSMS commits an immediate capture and its durable queue work.
func StoreQueuedTwilioSMS(ctx context.Context, environmentID string, token *ServiceToken, correlationID string, message SMSMessage, id string, callback *ScheduledSMSCallback) (string, error) {
	if config.WorkspaceEnabled() {
		if environmentID == "" {
			return "", ErrEnvironmentNotFound
		}
		if !config.OpenWorkspace && token == nil {
			return "", ErrInvalidToken
		}
	} else if environmentID != "" || token != nil {
		return "", ErrEnvironmentNotFound
	}
	if len(id) != 34 || (!strings.HasPrefix(id, "SM") && !strings.HasPrefix(id, "MM")) || (message.ForcedMMS && !strings.HasPrefix(id, "MM")) || (message.Direction != "" && message.Direction != "outbound") {
		return "", ErrInvalidScheduledSMS
	}
	if _, err := hex.DecodeString(id[2:]); err != nil {
		return "", ErrInvalidScheduledSMS
	}
	queue, err := initialSMSQueue(message.QueueOptions)
	if err != nil {
		return "", err
	}
	tokenID := ""
	if token != nil {
		tokenID = token.ID
	}
	if callback != nil && !validScheduledSMSCallback(*callback, environmentID, tokenID, id, message) {
		return "", ErrInvalidScheduledSMS
	}
	work, err := json.Marshal(scheduledSMSWork{EnvironmentID: environmentID, TokenID: tokenID, Callback: callback})
	if err != nil || len(work) > 32000 {
		return "", ErrInvalidScheduledSMS
	}
	schedule := &scheduledSMSInsert{work: string(work), immediate: true, direct: callback == nil && message.QueueOptions.HoldMilliseconds == 0, queue: queue, options: message.QueueOptions}
	return storeTwilioSMS(ctx, environmentID, token, correlationID, environmentID != "" && callback != nil, message, id, nil, schedule)
}

func validScheduledSMSCallback(callback ScheduledSMSCallback, environmentID, tokenID, id string, message SMSMessage) bool {
	job := callback.Job
	if job.RecordID != id || job.EnvironmentID != environmentID || job.TokenID != tokenID {
		return false
	}
	allowStandalone := environmentID == ""
	if !validSMSCallbackJobForMode(job, allowStandalone) || job.Events[0].Origin != "" || job.Events[0].Status == "canceled" || callback.Canceled.Status != "canceled" {
		return false
	}
	all := append(append([]SMSCallbackEvent(nil), job.Events...), callback.Canceled)
	if message.Queue != nil || message.QueueOptions != nil && message.QueueOptions.ValiditySeconds > 0 {
		if callback.Expired == nil || callback.Expired.Status != "failed" {
			return false
		}
		expired := job
		expired.Events = []SMSCallbackEvent{job.Events[0], *callback.Expired}
		params, err := url.ParseQuery(callback.Expired.Body)
		if err != nil || params.Get("ErrorCode") != "30036" || !validSMSCallbackJobForMode(expired, allowStandalone) {
			return false
		}
		all = append(all, *callback.Expired)
	} else if callback.Expired != nil {
		return false
	}
	if !smsCallbackServiceMatches(all, message.MessagingServiceSID) || !smsCallbackMMSMatches(all, message.ForcedMMS) {
		return false
	}
	canceled := job
	canceled.Events = []SMSCallbackEvent{callback.Canceled}
	if !validSMSCallbackJobForMode(canceled, allowStandalone) || callback.Canceled.Origin != job.Events[0].Origin {
		return false
	}
	for _, event := range all {
		params, err := url.ParseQuery(event.Body)
		if err != nil || params.Get("From") != message.From || params.Get("To") != message.To || params.Get("AccountSid") != message.AccountSID {
			return false
		}
	}
	return true
}

// CancelScheduledTwilioSMS updates only an authorized resource still before its due time.
func CancelScheduledTwilioSMS(ctx context.Context, token ServiceToken, account, id string) error {
	if config.WorkspaceEnabled() {
		if token.EnvironmentID == "" || (!config.OpenWorkspace && token.ID == "") {
			return ErrRecordNotFound
		}
	} else if token.EnvironmentID != "" || token.ID != "" {
		return ErrRecordNotFound
	}
	predicate, args := twilioSMSPredicate(token, account, id)
	query := fmt.Sprintf(`SELECT ScheduledWork, CAST(ScheduledWorkNext AS TEXT) FROM %s AS m WHERE %s`, tenant("sms_mailbox"), predicate)
	var encoded, nextValue string
	if err := db.QueryRowContext(ctx, query, args...).Scan(&encoded, &nextValue); errors.Is(err, sql.ErrNoRows) {
		return ErrRecordNotFound
	} else if err != nil {
		return preferContextError(ctx, err)
	}
	message, err := GetSMSContext(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRecordNotFound
	}
	if err != nil {
		return err
	}
	if message.ScheduledAt == 0 || message.CanceledAt != 0 || message.ReleasedAt != 0 || message.StoppedAt != 0 {
		return ErrScheduledSMSNotPending
	}
	next, err := strconv.ParseInt(nextValue, 10, 64)
	work, workErr := decodeScheduledSMSWork(encoded, message)
	if err != nil || next <= 0 || workErr != nil || work.EnvironmentID != token.EnvironmentID {
		return ErrInvalidScheduledSMS
	}
	now := `CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)`
	query = fmt.Sprintf(`UPDATE %s AS m SET CanceledAt = %s, ScheduledWorkNext = %s WHERE %s AND ScheduledAt > %s AND CanceledAt = 0 AND ScheduledWork = ? AND ScheduledWorkNext = ?`, tenant("sms_mailbox"), now, now, predicate, now)
	writeArgs := append(append([]any(nil), args...), encoded, next)
	result, err := db.ExecContext(ctx, query, writeArgs...)
	if err != nil {
		return preferContextError(ctx, err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 1 {
		if token.EnvironmentID != "" {
			scopedevents.Notify(token.EnvironmentID)
		} else {
			if message, err := GetSMSContext(ctx, id); err == nil {
				broadcast("sms_update", struct {
					ID       string
					Schedule *SMSSchedule
					Queue    *SMSQueue
				}{ID: id, Schedule: message.Schedule, Queue: message.Queue})
			}
			markDatabaseAction()
		}
		return nil
	}
	if count != 0 {
		return ErrInvalidScheduledSMS
	}
	query = fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s AS m WHERE %s)`, tenant("sms_mailbox"), predicate)
	var exists int
	if err := db.QueryRowContext(ctx, query, args...).Scan(&exists); err != nil {
		return preferContextError(ctx, err)
	}
	if exists == 0 {
		return ErrRecordNotFound
	}
	if exists != 1 {
		return ErrInvalidScheduledSMS
	}
	return ErrScheduledSMSNotPending
}
