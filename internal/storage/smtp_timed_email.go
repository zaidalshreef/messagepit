package storage

import (
	"context"
	"encoding/json"
	"sort"
	"time"
)

// StoreSMTPTimedCaptures accepts one expanded SMTP transaction atomically.
// Future recipients share one cancelable queue item whose next due time advances.
func StoreSMTPTimedCaptures(ctx context.Context, environmentID, tokenID string, captures []TimedEmailCapture, username *string, ignoreDuplicate bool) (string, error) {
	return storeSMTPTimedCaptures(ctx, environmentID, tokenID, captures, username, ignoreDuplicate, false)
}

// StoreSMTPTimedCapturesRejectingSuppressions applies the local recipient list
// to an entire scoped SMTP transaction before any immediate or future capture.
func StoreSMTPTimedCapturesRejectingSuppressions(ctx context.Context, environmentID, tokenID string, captures []TimedEmailCapture, username *string) (string, error) {
	if err := validateSuppressionWriteScope(environmentID, tokenID); err != nil {
		return "", err
	}
	return storeSMTPTimedCaptures(ctx, environmentID, tokenID, captures, username, false, true)
}

func storeSMTPTimedCaptures(ctx context.Context, environmentID, tokenID string, captures []TimedEmailCapture, username *string, ignoreDuplicate, rejectSuppressed bool) (string, error) {
	if err := validateTimedEmailScope(environmentID, tokenID); err != nil {
		return "", err
	}
	if len(captures) == 0 || len(captures) > MaxEmailBatchMessages || ignoreDuplicate && environmentID != "" {
		return "", ErrInvalidScheduledEmail
	}
	now := time.Now().UTC()
	total := 0
	var messageID string
	var immediate []*preparedEmail
	var immediateCaptures []EmailCapture
	var future []scheduledSMTPItem
	var firstFuture *preparedEmail
	for _, timed := range captures {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		weight := EmailCaptureWeight(timed.Capture)
		if weight > MaxEmailBatchBytes-total {
			return "", ErrEmailBatchTooLarge
		}
		total += weight
		prepared, err := prepareEmail(ctx, environmentID, timed.Capture, username)
		if err != nil {
			return "", err
		}
		if prepared == nil {
			return "", ErrInvalidScheduledEmail
		}
		if ignoreDuplicate {
			if prepared.messageID == "" || messageID != "" && prepared.messageID != messageID {
				return "", ErrInvalidScheduledEmail
			}
			messageID = prepared.messageID
		}
		if timed.Due.IsZero() || !timed.Due.After(now) {
			immediate = append(immediate, prepared)
			immediateCaptures = append(immediateCaptures, timed.Capture)
			continue
		}
		if !validScheduledEmailDue(timed.Due, now) {
			return "", ErrInvalidScheduledEmail
		}
		if environmentID != "" {
			timed.Capture.CallbackRecipientSelectionKnown = true
		}
		if firstFuture == nil {
			firstFuture = prepared
		}
		future = append(future, scheduledSMTPItem{Capture: timed.Capture, Due: timed.Due.UnixMilli()})
	}
	var queued []scheduledEmailInsert
	if len(future) > 0 {
		sort.SliceStable(future, func(i, j int) bool { return future[i].Due < future[j].Due })
		// Captures stays empty so a previous worker retains this new payload.
		payload := scheduledPayload{Username: username, SMTPTimed: &scheduledSMTPTimed{
			Items: future, MessageID: messageID, IgnoreDuplicate: ignoreDuplicate, DuplicateChecked: ignoreDuplicate && len(immediate) > 0,
		}}
		encoded, err := json.Marshal(payload)
		if err != nil || len(encoded) > maxScheduledPayloadBytes {
			return "", ErrEmailBatchTooLarge
		}
		entry, err := scheduledEmailInsertFromPayload(environmentID, firstFuture, len(future), encoded, time.UnixMilli(future[0].Due), now)
		if err != nil {
			return "", err
		}
		queued = append(queued, entry)
	}
	duplicateMessageID := ""
	var suppression *timedEmailSuppression
	if rejectSuppressed {
		var err error
		suppression, err = prepareTimedEmailSuppression(ctx, environmentID, captures)
		if err != nil {
			return "", err
		}
	} else if err := prepareEmailCallbackJobs(ctx, environmentID, immediate); err != nil {
		return "", err
	}
	if ignoreDuplicate && len(immediate) > 0 {
		duplicateMessageID = messageID
	}
	var accepted bool
	var err error
	if sqlDriver == "rqlite" {
		accepted, err = storeRqliteTimedEmailBatch(ctx, immediate, queued, duplicateMessageID, "")
	} else {
		accepted, err = storeSQLiteTimedEmailBatch(ctx, environmentID, tokenID, immediate, queued, duplicateMessageID, suppression, "")
	}
	if err != nil || !accepted {
		return "", err
	}
	finishTimedEmailCaptures(ctx, environmentID, immediate, immediateCaptures, username)
	if len(queued) != 0 {
		return queued[0].item.ID, nil
	}
	return immediate[0].id, nil
}
