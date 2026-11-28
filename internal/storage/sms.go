package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/scopedevents"
	"github.com/leporo/sqlf"
	"github.com/lithammer/shortuuid/v4"
)

// SearchSMS returns SMS messages matching their ID, From, To, or Body fields.
// Returns the matching page and total match count.
func SearchSMS(query string, start, limit int) ([]SMSMessageSummary, int, error) {
	return searchSMS(context.Background(), "", query, "", start, limit, nil, captureOrdering{})
}

// SearchEnvironmentSMS searches SMS within one environment.
func SearchEnvironmentSMS(environmentID, query string, start, limit int) ([]SMSMessageSummary, int, error) {
	return SearchEnvironmentSMSContext(context.Background(), environmentID, query, start, limit)
}

// SearchEnvironmentSMSContext searches SMS until ctx is canceled.
func SearchEnvironmentSMSContext(ctx context.Context, environmentID, query string, start, limit int) ([]SMSMessageSummary, int, error) {
	if environmentID == "" {
		return nil, 0, ErrEnvironmentNotFound
	}
	return searchSMS(ctx, environmentID, query, "", start, limit, nil, captureOrdering{})
}

func searchSMS(ctx context.Context, environmentID, query, timezone string, start, limit int, after *capturePosition, ordering captureOrdering) ([]SMSMessageSummary, int, error) {
	var results []SMSMessageSummary
	var total int
	err := withSearchReader(ctx, environmentID, func(reader sqlf.Executor) error {
		var err error
		results, total, err = searchSMSWithReader(ctx, reader, environmentID, query, timezone, start, limit, after, ordering)
		return err
	})
	if err != nil {
		return nil, 0, err
	}
	return results, total, nil
}

func searchSMSWithReader(ctx context.Context, reader sqlf.Executor, environmentID, query, timezone string, start, limit int, after *capturePosition, ordering captureOrdering) ([]SMSMessageSummary, int, error) {
	like := "%" + query + "%"
	condition := `(m.ID LIKE ? OR FromNumber LIKE ? OR ToNumber LIKE ? OR Body LIKE ?)`
	args := []any{like, like, like, like}
	if environmentID != "" {
		condition, args = scopedSMSSearchCondition(query, timezone)
	}
	results := []SMSMessageSummary{}

	q := sqlf.From(tenant("sms_mailbox")+" m").
		Select(smsSummaryColumns()+", "+smsBodyLengthSQL).
		Where(condition, args...).
		OrderBy(ordering.orderBy(environmentID != "")).
		Limit(limit).
		Offset(start)
	if environmentID != "" {
		q = q.Where(ownershipPredicate("m.ID"), "sms", LegacyEnvironmentID, environmentID)
	}
	ordering.applyPosition(q, after)

	var scanErr error
	if err := q.QueryAndClose(ctx, reader, func(row *sql.Rows) {
		if scanErr != nil {
			return
		}
		var msg SMSMessageSummary
		var created, bodyLength float64
		var read int
		var mediaJSON, forcedMMS, queue, mediaOrdinals string
		var scheduled, canceled, released, stopped string
		if err := row.Scan(&msg.ID, &msg.From, &msg.To, &msg.Body, &read, &created, &mediaJSON, &msg.MessagingServiceSID, &msg.Direction, &scheduled, &canceled, &released, &stopped, &forcedMMS, &queue, &mediaOrdinals, &bodyLength); err != nil || !validSMSDirection(msg.Direction) || !validForcedMMS(forcedMMS, msg.Direction) {
			scanErr = unreadableCapture("SMS")
			return
		}
		if msg.Schedule, scanErr = smsScheduleFromValues(scheduled, canceled, released, stopped, msg.Direction); scanErr != nil {
			return
		}
		if msg.Queue, scanErr = smsQueueView(queue, msg.Direction, msg.Schedule); scanErr != nil {
			return
		}
		media, err := decodeSMSMedia(mediaJSON)
		if err != nil {
			scanErr = err
			return
		}
		if _, scanErr = decodeSMSMediaOrdinals(mediaOrdinals, len(media)); scanErr != nil {
			return
		}
		msg.MediaCount = len(media)
		msg.ForcedMMS = forcedMMS == "1"
		msg.Read = read == 1
		msg.Created = time.UnixMilli(int64(created))
		msg.bodyLength = int64(bodyLength)
		results = append(results, msg)
	}); err != nil {
		return nil, 0, preferContextError(ctx, err)
	}
	if scanErr != nil {
		return nil, 0, scanErr
	}

	var count int
	countQuery := fmt.Sprintf(`SELECT COUNT(*) FROM %s m WHERE %s`, tenant("sms_mailbox"), condition)
	args = slices.Clone(args)
	if environmentID != "" {
		countQuery += ` AND ` + ownershipPredicate("m.ID")
		args = append(args, "sms", LegacyEnvironmentID, environmentID)
	}
	if err := reader.QueryRowContext(ctx, countQuery, args...).Scan(&count); err != nil { // #nosec
		return nil, 0, preferContextError(ctx, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}

	return results, count, nil
}

// StoreSMS saves an inbound SMS message to the database.
// Returns the database ID of the saved message.
func StoreSMS(from, to, body, accountSID string, mediaURLs ...string) (string, error) {
	return storeSMS(context.Background(), "", "", "", from, to, body, accountSID, "", false, false, false, mediaURLs, "", nil, nil, nil)
}

// StoreSMSInEnvironment atomically saves an SMS and its environment ownership.
func StoreSMSInEnvironment(ctx context.Context, environmentID, from, to, body, accountSID, correlationID string, mediaURLs ...string) (string, error) {
	if environmentID == "" {
		return "", ErrEnvironmentNotFound
	}
	return storeSMS(ctx, environmentID, "", correlationID, from, to, body, accountSID, "", false, false, false, mediaURLs, "", nil, nil, nil)
}

// StoreSMSWithCallbackInEnvironment atomically saves a capture and its pending callback report.
func StoreSMSWithCallbackInEnvironment(ctx context.Context, environmentID, from, to, body, accountSID, correlationID string, mediaURLs ...string) (string, error) {
	if environmentID == "" {
		return "", ErrEnvironmentNotFound
	}
	return storeSMS(ctx, environmentID, "", correlationID, from, to, body, accountSID, "", true, false, false, mediaURLs, "", nil, nil, nil)
}

// StoreServiceSMS saves using a previously authenticated service identity.
// The token and any pending callback report share the capture transaction.
func StoreServiceSMS(ctx context.Context, token ServiceToken, from, to, body, accountSID, correlationID string, callback bool, mediaURLs ...string) (string, error) {
	if token.ID == "" || token.EnvironmentID == "" {
		return "", ErrInvalidToken
	}
	return storeSMS(ctx, token.EnvironmentID, token.ID, correlationID, from, to, body, accountSID, "", callback, false, false, mediaURLs, "", nil, nil, nil)
}

// NewTwilioSMSID makes the ID available before signing its callback events.
func NewTwilioSMSID(hasMedia bool) (string, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	prefix := "SM"
	if hasMedia {
		prefix = "MM"
	}
	return prefix + hex.EncodeToString(random[:]), nil
}

// StoreTwilioSMS saves the submitted provider fields without choosing a sender.
// A service identity, when present, is rechecked inside the capture transaction.
func StoreTwilioSMS(ctx context.Context, environmentID string, token *ServiceToken, correlationID string, callback bool, message SMSMessage) (string, error) {
	id, err := NewTwilioSMSID(message.ForcedMMS || len(message.MediaURLs) != 0)
	if err != nil {
		return "", err
	}
	return storeTwilioSMS(ctx, environmentID, token, correlationID, callback, message, id, nil, nil)
}

// StoreTwilioSMSWithCallback commits a capture and its prepared callback together.
func StoreTwilioSMSWithCallback(ctx context.Context, environmentID string, token *ServiceToken, correlationID string, message SMSMessage, job SMSCallbackJob) (string, error) {
	if environmentID == "" || job.RecordID == "" || job.EnvironmentID != environmentID {
		return "", ErrInvalidSMSCallbackJob
	}
	return storeTwilioSMS(ctx, environmentID, token, correlationID, true, message, job.RecordID, &job, nil)
}

func storeTwilioSMS(ctx context.Context, environmentID string, token *ServiceToken, correlationID string, callback bool, message SMSMessage, id string, job *SMSCallbackJob, schedule *scheduledSMSInsert) (string, error) {
	tokenID := ""
	if token != nil {
		if token.ID == "" || token.EnvironmentID == "" || token.EnvironmentID != environmentID {
			return "", ErrInvalidToken
		}
		tokenID = token.ID
	}
	if job != nil && job.TokenID != tokenID {
		return "", ErrInvalidSMSCallbackJob
	}
	if job != nil && (!smsCallbackServiceMatches(job.Events, message.MessagingServiceSID) || !smsCallbackMMSMatches(job.Events, message.ForcedMMS)) {
		return "", ErrInvalidSMSCallbackJob
	}
	if message.Feedback != "" && message.Feedback != "unconfirmed" {
		return "", errors.New("invalid initial SMS feedback")
	}
	return storeSMS(ctx, environmentID, tokenID, correlationID, message.From, message.To, message.Body, message.AccountSID, message.MessagingServiceSID, callback, message.Feedback == "unconfirmed", message.ForcedMMS, message.MediaURLs, id, job, schedule, message.QueueOptions)
}

func storeSMS(ctx context.Context, environmentID, tokenID, correlationID, from, to, body, accountSID, messagingServiceSID string, callback, feedback, forcedMMS bool, mediaURLs []string, id string, job *SMSCallbackJob, schedule *scheduledSMSInsert, options *SMSQueueOptions) (string, error) {
	if id == "" {
		id = shortuuid.New()
	}
	created := time.Now()

	err := saveRecordWithNotification(ctx, environmentID, tokenID, "sms", id, correlationID, schedule == nil || schedule.immediate, func(execer recordExecer) error {
		if err := insertSMSWithSchedule(ctx, execer, id, from, to, body, accountSID, messagingServiceSID, created.UnixMilli(), feedback, forcedMMS, schedule, mediaURLs...); err != nil {
			return err
		}
		if err := checkSMSQueueSettingsSnapshot(ctx, execer, environmentID, options); err != nil {
			return err
		}
		if callback {
			if err := insertSMSCallbackReport(ctx, execer, environmentID, id, created); err != nil {
				return err
			}
			if job != nil {
				return insertSMSCallbackJob(ctx, execer, *job, created)
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if environmentID != "" {
		return id, nil
	}

	c := &SMSMessageSummary{
		ID:                  id,
		From:                from,
		To:                  to,
		Body:                body,
		Direction:           "outbound",
		MediaCount:          len(mediaURLs),
		ForcedMMS:           forcedMMS,
		MessagingServiceSID: messagingServiceSID,
		Read:                false,
		Created:             created,
	}
	if schedule != nil && !schedule.immediate {
		c.Schedule = &SMSSchedule{State: "scheduled", Due: time.UnixMilli(schedule.due)}
	}
	if schedule != nil && schedule.queue != "" {
		if saved, err := GetSMSContext(ctx, id); err == nil {
			c.Queue = saved.Queue
		}
	}

	broadcast("sms", c)
	if schedule == nil || schedule.immediate {
		sendWebhook(c)
	}

	markDatabaseAction()

	logger.Log().Debugf("[db] saved SMS %s from %s", id, from)

	return id, nil
}

// ListSMS returns a subset of SMS messages, sorted latest to oldest.
func ListSMS(start, limit int) ([]SMSMessageSummary, error) {
	return listSMS(context.Background(), "", start, limit, nil, captureOrdering{})
}

// ListEnvironmentSMS returns SMS messages belonging to one environment.
func ListEnvironmentSMS(environmentID string, start, limit int) ([]SMSMessageSummary, error) {
	return ListEnvironmentSMSContext(context.Background(), environmentID, start, limit)
}

// ListEnvironmentSMSContext stops reading when the context is canceled.
func ListEnvironmentSMSContext(ctx context.Context, environmentID string, start, limit int) ([]SMSMessageSummary, error) {
	if environmentID == "" {
		return nil, ErrEnvironmentNotFound
	}
	return listSMS(ctx, environmentID, start, limit, nil, captureOrdering{})
}

func listSMS(ctx context.Context, environmentID string, start, limit int, after *capturePosition, ordering captureOrdering) ([]SMSMessageSummary, error) {
	results := []SMSMessageSummary{}

	q := sqlf.From(tenant("sms_mailbox") + " m").
		Select(smsSummaryColumns() + ", " + smsBodyLengthSQL).
		OrderBy(ordering.orderBy(environmentID != "")).
		Limit(limit).
		Offset(start)
	if environmentID != "" {
		q = q.Where(ownershipPredicate("m.ID"), "sms", LegacyEnvironmentID, environmentID)
	}
	ordering.applyPosition(q, after)

	var scanErr error
	if err := q.QueryAndClose(ctx, db, func(row *sql.Rows) {
		if scanErr != nil {
			return
		}
		var msg SMSMessageSummary
		var created, bodyLength float64
		var read int
		var mediaJSON, forcedMMS, queue, mediaOrdinals string
		var scheduled, canceled, released, stopped string

		if err := row.Scan(&msg.ID, &msg.From, &msg.To, &msg.Body, &read, &created, &mediaJSON, &msg.MessagingServiceSID, &msg.Direction, &scheduled, &canceled, &released, &stopped, &forcedMMS, &queue, &mediaOrdinals, &bodyLength); err != nil || !validSMSDirection(msg.Direction) || !validForcedMMS(forcedMMS, msg.Direction) {
			scanErr = unreadableCapture("SMS")
			return
		}
		if msg.Schedule, scanErr = smsScheduleFromValues(scheduled, canceled, released, stopped, msg.Direction); scanErr != nil {
			return
		}
		if msg.Queue, scanErr = smsQueueView(queue, msg.Direction, msg.Schedule); scanErr != nil {
			return
		}
		media, err := decodeSMSMedia(mediaJSON)
		if err != nil {
			scanErr = err
			return
		}
		if _, scanErr = decodeSMSMediaOrdinals(mediaOrdinals, len(media)); scanErr != nil {
			return
		}
		msg.MediaCount = len(media)
		msg.ForcedMMS = forcedMMS == "1"

		msg.Read = read == 1
		msg.Created = time.UnixMilli(int64(created))
		msg.bodyLength = int64(bodyLength)
		results = append(results, msg)
	}); err != nil {
		return nil, preferContextError(ctx, err)
	}
	if scanErr != nil {
		return nil, scanErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return results, nil
}

// GetSMS returns a single SMS message by ID.
func GetSMS(id string) (SMSMessage, error) {
	return GetSMSContext(context.Background(), id)
}

// GetSMSContext stops waiting for the database when the context is canceled.
func GetSMSContext(ctx context.Context, id string) (SMSMessage, error) {
	var msg SMSMessage
	var created float64
	var read int
	var mediaJSON, mediaTypesJSON, mediaOrdinals, forcedMMS, queue string
	var feedbackTimestamp, scheduledTimestamp, canceledTimestamp, releasedTimestamp, stoppedTimestamp string

	err := db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT ID, FromNumber, ToNumber, Body, AccountSID, Read, Created, MediaURLs, MessagingServiceSID, Direction, OriginalSegments, CAST(FeedbackConfirmedAt AS TEXT), CAST(ScheduledAt AS TEXT), CAST(CanceledAt AS TEXT), %s, %s, DeclaredMediaContentTypes, COALESCE(CAST(ForcedMMS AS TEXT), ''), QueueState, MediaOrdinals FROM %s AS m WHERE ID = ?`, scheduledSMSStateSQL("m", "released_at"), scheduledSMSStateSQL("m", "stopped_at"), tenant("sms_mailbox")), // #nosec
		id,
	).Scan(&msg.ID, &msg.From, &msg.To, &msg.Body, &msg.AccountSID, &read, &created, &mediaJSON, &msg.MessagingServiceSID, &msg.Direction, &msg.OriginalSegments, &feedbackTimestamp, &scheduledTimestamp, &canceledTimestamp, &releasedTimestamp, &stoppedTimestamp, &mediaTypesJSON, &forcedMMS, &queue, &mediaOrdinals)
	if err != nil {
		return msg, err
	}
	if err := ctx.Err(); err != nil {
		return SMSMessage{}, err
	}
	if !validSMSDirection(msg.Direction) || !validForcedMMS(forcedMMS, msg.Direction) {
		return SMSMessage{}, unreadableCapture("SMS")
	}
	msg.ScheduledAt, msg.CanceledAt, msg.ReleasedAt, msg.StoppedAt, err = parseScheduledSMSTimes(scheduledTimestamp, canceledTimestamp, releasedTimestamp, stoppedTimestamp, msg.Direction)
	if err != nil {
		return SMSMessage{}, err
	}
	msg.Schedule = smsScheduleView(msg.ScheduledAt, msg.CanceledAt, msg.ReleasedAt, msg.StoppedAt)
	msg.Queue, err = smsQueueView(queue, msg.Direction, msg.Schedule)
	if err != nil {
		return SMSMessage{}, err
	}
	msg.FeedbackConfirmedAt, err = strconv.ParseInt(feedbackTimestamp, 10, 64)
	if err != nil || msg.FeedbackConfirmedAt < -1 {
		return SMSMessage{}, unreadableCapture("SMS")
	}
	if msg.FeedbackConfirmedAt == 0 {
		msg.Feedback = "unconfirmed"
	} else if msg.FeedbackConfirmedAt > 0 {
		msg.Feedback = "confirmed"
	}
	msg.MediaURLs, err = decodeSMSMedia(mediaJSON)
	if err != nil {
		return SMSMessage{}, err
	}
	msg.DeclaredMediaContentTypes, err = decodeDeclaredSMSMediaTypes(mediaTypesJSON, msg.Direction, len(msg.MediaURLs))
	if err != nil {
		return SMSMessage{}, err
	}
	msg.MediaOrdinals, err = decodeSMSMediaOrdinals(mediaOrdinals, len(msg.MediaURLs))
	if err != nil {
		return SMSMessage{}, err
	}
	msg.mediaSnapshotID, msg.mediaURLsSnapshot, msg.mediaTypesSnapshot, msg.mediaOrdinalsSnapshot = msg.ID, mediaJSON, mediaTypesJSON, mediaOrdinals
	msg.mediaSnapshotValid = true

	msg.Read = read == 1
	msg.ForcedMMS = forcedMMS == "1"
	msg.Created = time.UnixMilli(int64(created))

	return msg, nil
}

func scheduledSMSStateSQL(alias, field string) string {
	return fmt.Sprintf(`CASE WHEN %[1]s.ScheduledWork = '' THEN '0' WHEN json_valid(%[1]s.ScheduledWork) THEN COALESCE(CAST(json_extract(%[1]s.ScheduledWork, '$.%[2]s') AS TEXT), '0') END`, alias, field)
}

func validForcedMMS(value, direction string) bool {
	return value == "0" || (value == "1" && direction == "outbound")
}

func smsSummaryColumns() string {
	return fmt.Sprintf(`m.ID, m.FromNumber, m.ToNumber, m.Body, m.Read, m.Created, m.MediaURLs, m.MessagingServiceSID, m.Direction, CAST(m.ScheduledAt AS TEXT), CAST(m.CanceledAt AS TEXT), %s, %s, COALESCE(CAST(m.ForcedMMS AS TEXT), ''), m.QueueState, m.MediaOrdinals`, scheduledSMSStateSQL("m", "released_at"), scheduledSMSStateSQL("m", "stopped_at"))
}

func smsScheduleFromValues(scheduledValue, canceledValue, releasedValue, stoppedValue, direction string) (*SMSSchedule, error) {
	scheduled, canceled, released, stopped, err := parseScheduledSMSTimes(scheduledValue, canceledValue, releasedValue, stoppedValue, direction)
	if err != nil {
		return nil, err
	}
	return smsScheduleView(scheduled, canceled, released, stopped), nil
}

func smsScheduleView(scheduled, canceled, released, stopped int64) *SMSSchedule {
	if scheduled == 0 {
		return nil
	}
	state := "scheduled"
	switch {
	case canceled != 0:
		state = "canceled"
	case stopped != 0:
		state = "failed"
	case released != 0:
		state = "released"
	}
	return &SMSSchedule{State: state, Due: time.UnixMilli(scheduled)}
}

func parseScheduledSMSTimes(scheduledValue, canceledValue, releasedValue, stoppedValue, direction string) (int64, int64, int64, int64, error) {
	scheduled, scheduledErr := strconv.ParseInt(scheduledValue, 10, 64)
	canceled, canceledErr := strconv.ParseInt(canceledValue, 10, 64)
	released, releasedErr := strconv.ParseInt(releasedValue, 10, 64)
	stopped, stoppedErr := strconv.ParseInt(stoppedValue, 10, 64)
	if scheduledErr != nil || canceledErr != nil || releasedErr != nil || stoppedErr != nil || scheduled < 0 || canceled < 0 || released < 0 || stopped < 0 ||
		scheduled == 0 && (canceled != 0 || released != 0 || stopped != 0) || scheduled != 0 && direction != "outbound" ||
		canceled != 0 && (canceled >= scheduled || released != 0 || stopped != 0) ||
		released != 0 && (released < scheduled || stopped != 0) || stopped != 0 && stopped < scheduled {
		return 0, 0, 0, 0, unreadableCapture("SMS")
	}
	return scheduled, canceled, released, stopped, nil
}

func validSMSDirection(direction string) bool {
	return direction == "outbound" || direction == "inbound"
}

// MarkSMSRead marks one or more SMS messages as read.
func MarkSMSRead(ids []string) error {
	for _, id := range ids {
		if _, err := db.Exec(
			fmt.Sprintf(`UPDATE %s SET Read = 1 WHERE ID = ?`, tenant("sms_mailbox")), // #nosec
			id,
		); err != nil {
			return err
		}

		d := struct {
			ID   string
			Read bool
		}{ID: id, Read: true}
		broadcast("update", d)
	}

	return nil
}

// DeleteSMS deletes a single SMS message by ID.
func DeleteSMS(id string) error {
	_, err := db.Exec(
		fmt.Sprintf(`DELETE FROM %s WHERE ID = ?`, tenant("sms_mailbox")), // #nosec
		id,
	)
	if err != nil {
		return err
	}

	broadcast("sms_delete", id)
	markDatabaseAction()

	return nil
}

// DeleteAllSMS deletes all SMS messages.
func DeleteAllSMS() error {
	_, err := db.Exec(fmt.Sprintf(`DELETE FROM %s`, tenant("sms_mailbox"))) // #nosec
	if err != nil {
		return err
	}

	broadcast("sms_truncate", nil)
	markDatabaseAction()

	return nil
}

// GetSMSMailboxStats returns total and unread SMS counts.
func GetSMSMailboxStats() (SMSMailboxStats, error) {
	var stats SMSMailboxStats

	if err := db.QueryRow(
		fmt.Sprintf(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN Read = 0 THEN 1 ELSE 0 END), 0) FROM %s`, tenant("sms_mailbox")), // #nosec
	).Scan(&stats.Total, &stats.Unread); err != nil {
		return stats, err
	}

	return stats, nil
}

// StoreSMSBatchInEnvironment atomically captures one message per destination.
// Capture notifications are emitted only after the entire batch commits.
func StoreSMSBatchInEnvironment(ctx context.Context, environmentID, from string, recipients []string, body, correlationID string) ([]string, error) {
	if environmentID == "" {
		return nil, ErrEnvironmentNotFound
	}
	return storeSMSBatch(ctx, environmentID, "", from, recipients, body, correlationID)
}

// StoreServiceSMSBatch saves a batch for a previously authenticated service
// identity, rechecking its token in the transaction before the batch commits.
func StoreServiceSMSBatch(ctx context.Context, token ServiceToken, from string, recipients []string, body, correlationID string) ([]string, error) {
	if token.ID == "" || token.EnvironmentID == "" {
		return nil, ErrInvalidToken
	}
	return storeSMSBatch(ctx, token.EnvironmentID, token.ID, from, recipients, body, correlationID)
}

func storeSMSBatch(ctx context.Context, environmentID, tokenID, from string, recipients []string, body, correlationID string) ([]string, error) {
	if len(recipients) == 0 {
		return nil, errors.New("at least one recipient is required")
	}
	if !ValidCorrelationID(correlationID) {
		return nil, ErrInvalidCorrelationID
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	ids := make([]string, 0, len(recipients))
	created := time.Now().UnixMilli()
	for _, recipient := range recipients {
		id := shortuuid.New()
		if err := insertSMS(ctx, tx, id, from, recipient, body, "", "", created, false); err != nil {
			return nil, err
		}
		if err := addOwnership(ctx, tx, "sms", id, environmentID, correlationID); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := checkCaptureToken(ctx, tx, environmentID, tokenID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		scopedevents.NotifyCapture(environmentID, "sms", id)
	}
	return ids, nil
}

func insertSMS(ctx context.Context, execer recordExecer, id, from, to, body, accountSID, messagingServiceSID string, created int64, feedback bool, mediaURLs ...string) error {
	return insertSMSWithSchedule(ctx, execer, id, from, to, body, accountSID, messagingServiceSID, created, feedback, false, nil, mediaURLs...)
}

func insertSMSWithSchedule(ctx context.Context, execer recordExecer, id, from, to, body, accountSID, messagingServiceSID string, created int64, feedback, forcedMMS bool, schedule *scheduledSMSInsert, mediaURLs ...string) error {
	if err := ValidateSMSMediaURLs(mediaURLs); err != nil {
		return err
	}
	if mediaURLs == nil {
		mediaURLs = []string{}
	}
	mediaJSON, err := json.Marshal(mediaURLs)
	if err != nil {
		return err
	}
	confirmedAt := int64(-1)
	if feedback {
		confirmedAt = 0
	}
	forceValue := 0
	if forcedMMS {
		forceValue = 1
	}
	query := fmt.Sprintf(`INSERT INTO %s (ID, FromNumber, ToNumber, Body, AccountSID, Read, Created, MediaURLs, MessagingServiceSID, FeedbackConfirmedAt, ForcedMMS`, tenant("sms_mailbox"))
	args := []any{id, from, to, body, accountSID, created, string(mediaJSON), messagingServiceSID, confirmedAt, forceValue}
	if schedule == nil {
		_, err = execer.ExecContext(ctx, query+`) VALUES (?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?)`, args...)
		return err
	}
	if schedule.queue != "" {
		now := `CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)`
		if schedule.immediate {
			ready := schedule.options.HoldMilliseconds
			validity := int64(schedule.options.ValiditySeconds) * 1000
			queueExpr := `json_set(?, '$.entered_at', ` + now + `, '$.deadline', ` + now + ` + ?, '$.ready_at', ` + now + ` + ?`
			if ready == 0 {
				queueExpr += `, '$.outcome', 'handed_off', '$.resolved_at', ` + now
			}
			queueExpr += `)`
			if schedule.direct {
				query += `, QueueState) VALUES (?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ` + queueExpr + `)`
				args = append(args, schedule.queue, validity, ready)
				_, err := execer.ExecContext(ctx, query, args...)
				return err
			}
			query += fmt.Sprintf(`, ScheduledAt, ScheduledWork, ScheduledWorkNext, QueueState) SELECT ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, 0, ?, %s + ?, %s WHERE (SELECT COUNT(*) FROM %s WHERE ScheduledAt = 0 AND ScheduledWorkNext > 0) < ?`, now, queueExpr, tenant("sms_mailbox"))
			args = append(args, schedule.work, min(ready, validity), schedule.queue, validity, ready, MaxScheduledSMS)
		} else {
			query += fmt.Sprintf(`, ScheduledAt, ScheduledWork, ScheduledWorkNext, QueueState) SELECT ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE ? > %s AND (SELECT COUNT(*) FROM %s WHERE ScheduledAt > 0 AND ScheduledWorkNext > 0) < ?`, now, tenant("sms_mailbox"))
			args = append(args, schedule.due, schedule.work, schedule.due, schedule.queue, schedule.due, MaxScheduledSMS)
		}
		result, err := execer.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrScheduledSMSUnavailable
		}
		return nil
	}
	query += fmt.Sprintf(`, ScheduledAt, ScheduledWork, ScheduledWorkNext) SELECT ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?, ?, ? WHERE ? > CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER) AND (SELECT COUNT(*) FROM %s WHERE ScheduledAt > 0 AND ScheduledWorkNext > 0) < ?`, tenant("sms_mailbox"))
	args = append(args, schedule.due, schedule.work, schedule.due, schedule.due, MaxScheduledSMS)
	result, err := execer.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrScheduledSMSUnavailable
	}
	return nil
}

func decodeSMSMedia(value string) ([]string, error) {
	var media []string
	if err := json.Unmarshal([]byte(value), &media); err != nil || media == nil || ValidateSMSMediaURLs(media) != nil {
		return nil, unreadableCapture("SMS")
	}
	return media, nil
}
