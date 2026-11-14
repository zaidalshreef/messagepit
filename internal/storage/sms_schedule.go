package storage

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/internal/scopedevents"
)

const MaxScheduledSMS = 100

var (
	ErrInvalidScheduledSMS     = errors.New("invalid scheduled SMS")
	ErrScheduledSMSUnavailable = errors.New("scheduled SMS service unavailable")
	ErrScheduledSMSNotPending  = errors.New("scheduled SMS cannot be canceled")
)

// ScheduledSMSCallback contains pre-signed events, never the signing credential.
type ScheduledSMSCallback struct {
	Job      SMSCallbackJob   `json:"job"`
	Canceled SMSCallbackEvent `json:"canceled"`
}

// scheduledSMSWork is private durable state, not an API response.
type scheduledSMSWork struct {
	EnvironmentID string                `json:"environment_id"`
	Callback      *ScheduledSMSCallback `json:"callback,omitempty"`
	Released      bool                  `json:"released,omitempty"`
	Step          int                   `json:"step,omitempty"`
	LeaseToken    string                `json:"lease_token,omitempty"`
	LeaseUntil    int64                 `json:"lease_until,omitempty"`
}

type scheduledSMSInsert struct {
	due  int64
	work string
}

// StoreScheduledTwilioSMS persists the resource and its pending release together.
func StoreScheduledTwilioSMS(ctx context.Context, environmentID string, token *ServiceToken, correlationID string, message SMSMessage, id string, due time.Time, callback *ScheduledSMSCallback) (string, error) {
	if len(id) != 34 || (!strings.HasPrefix(id, "SM") && !strings.HasPrefix(id, "MM")) || message.MessagingServiceSID == "" || due.UnixMilli() <= time.Now().UnixMilli() || (message.Direction != "" && message.Direction != "outbound") {
		return "", ErrInvalidScheduledSMS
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
	work, err := json.Marshal(scheduledSMSWork{EnvironmentID: environmentID, Callback: callback})
	if err != nil || len(work) > 32768 {
		return "", ErrInvalidScheduledSMS
	}
	schedule := &scheduledSMSInsert{due: due.UnixMilli(), work: string(work)}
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
	predicate, args := twilioSMSPredicate(token, account, id)
	now := `CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)`
	query := fmt.Sprintf(`UPDATE %s AS m SET CanceledAt = %s, ScheduledWorkNext = %s WHERE %s AND ScheduledAt > %s AND CanceledAt = 0`, tenant("sms_mailbox"), now, now, predicate, now)
	result, err := db.ExecContext(ctx, query, args...)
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
