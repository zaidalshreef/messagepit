package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrSMSListTooLarge indicates that an individual capture cannot fit a list page.
var ErrSMSListTooLarge = errors.New("SMS capture is too large for a list page")

const maxSMSListPageBytes = 2 << 20

// TwilioSMSPage contains one bounded page of captures and an opaque continuation.
type TwilioSMSPage struct {
	Messages   []SMSMessage
	Scanned    []SMSMessage
	NextCursor string
}

// ListTwilioSMSPage reads one account and environment in stable newest-first order.
// Scanned captures must be rechecked before returning a filtered continuation.
func ListTwilioSMSPage(ctx context.Context, environmentID, account, from, to, cursor, filterKey string, match func(SMSMessage) bool, limit int) (TwilioSMSPage, error) {
	if account == "" || len(account) > 256 || len(from) > 512 || len(to) > 512 || limit < 1 || limit > 1000 || (filterKey == "") != (match == nil) {
		return TwilioSMSPage{}, ErrInvalidCapturePage
	}
	scope, _ := json.Marshal([3]string{account, from, to})
	if filterKey != "" {
		scope, _ = json.Marshal([4]string{account, from, to, filterKey})
	}
	after, err := parseCaptureCursor(cursor, environmentID, "twilio-sms", string(scope), "")
	if err != nil {
		return TwilioSMSPage{}, err
	}
	// Bound the data returned by the database, including for network-backed
	// storage drivers that buffer a complete result before exposing rows.
	query := fmt.Sprintf(`WITH budget(value) AS (VALUES (?)), candidates AS (
		SELECT m.ID, m.Created,
			COALESCE(length(CAST(m.FromNumber AS BLOB)), 0) + COALESCE(length(CAST(m.ToNumber AS BLOB)), 0) +
			COALESCE(length(CAST(m.Body AS BLOB)), 0) + COALESCE(length(CAST(m.AccountSID AS BLOB)), 0) +
			COALESCE(length(CAST(m.MessagingServiceSID AS BLOB)), 0) + COALESCE(length(CAST(m.MediaURLs AS BLOB)), 0) +
			COALESCE(length(CAST(m.MediaOrdinals AS BLOB)), 0) +
			COALESCE(length(CAST(m.Direction AS BLOB)), 0) + COALESCE(length(CAST(m.OriginalSegments AS BLOB)), 0) + COALESCE(length(CAST(m.Read AS BLOB)), 0) +
			COALESCE(length(CAST(m.ForcedMMS AS BLOB)), 0) +
			COALESCE(length(CAST(m.QueueState AS BLOB)), 0) +
			COALESCE(length(CAST(m.ScheduledAt AS BLOB)), 0) + COALESCE(length(CAST(m.CanceledAt AS BLOB)), 0) + COALESCE(length(CAST(m.ScheduledWork AS BLOB)), 0) +
			COALESCE(length(CAST(m.Created AS BLOB)), 0) + COALESCE(length(CAST(m.ID AS BLOB)), 0) + 512 AS weight
		FROM %s m WHERE m.AccountSID = ?`, tenant("sms_mailbox"))
	args := []any{maxSMSListPageBytes, account}
	if environmentID != "" {
		query += ` AND ` + ownershipPredicate("m.ID")
		args = append(args, "sms", LegacyEnvironmentID, environmentID)
	}
	if from != "" {
		query += ` AND m.FromNumber = ?`
		args = append(args, from)
	}
	if to != "" {
		query += ` AND m.ToNumber = ?`
		args = append(args, to)
	}
	if after != nil {
		query += ` AND (m.Created, m.ID) < (?, ?)`
		args = append(args, after.Created, after.ID)
	}
	query += fmt.Sprintf(` ORDER BY m.Created DESC, m.ID DESC LIMIT ?), ranked AS (
		SELECT ID, Created, weight, SUM(weight) OVER (ORDER BY Created DESC, ID DESC) AS running FROM candidates
	)
	SELECT CASE WHEN r.running <= b.value THEN r.ID END,
		CASE WHEN r.running <= b.value THEN r.Created END, r.running,
		CASE WHEN r.running <= b.value THEN m.FromNumber END,
		CASE WHEN r.running <= b.value THEN m.ToNumber END,
		CASE WHEN r.running <= b.value THEN m.Body END,
		CASE WHEN r.running <= b.value THEN m.Read END,
		CASE WHEN r.running <= b.value THEN m.MediaURLs END,
		CASE WHEN r.running <= b.value THEN m.MessagingServiceSID END,
		CASE WHEN r.running <= b.value THEN m.Direction END,
		CASE WHEN r.running <= b.value THEN m.OriginalSegments END,
		CASE WHEN r.running <= b.value THEN CAST(m.ScheduledAt AS TEXT) END,
		CASE WHEN r.running <= b.value THEN CAST(m.CanceledAt AS TEXT) END,
		CASE WHEN r.running <= b.value THEN %s END,
		CASE WHEN r.running <= b.value THEN %s END,
		CASE WHEN r.running <= b.value THEN COALESCE(CAST(m.ForcedMMS AS TEXT), '') END,
		CASE WHEN r.running <= b.value THEN m.QueueState END,
		CASE WHEN r.running <= b.value THEN m.MediaOrdinals END
	FROM ranked r JOIN %s m ON m.ID = r.ID CROSS JOIN budget b
	WHERE r.running - r.weight <= b.value ORDER BY r.Created DESC, r.ID DESC`, scheduledSMSStateSQL("m", "released_at"), scheduledSMSStateSQL("m", "stopped_at"), tenant("sms_mailbox"))
	scanLimit := limit
	if match != nil && scanLimit < 100 {
		scanLimit = 100
	}
	args = append(args, scanLimit+1)
	rows, err := db.QueryContext(ctx, query, args...) // #nosec G201 -- table names are internal; values are bound.
	if err != nil {
		return TwilioSMSPage{}, preferContextError(ctx, err)
	}
	defer rows.Close()
	page := TwilioSMSPage{Messages: []SMSMessage{}}
	hasMore := false
	for rows.Next() {
		if len(page.Scanned) == scanLimit {
			hasMore = true
			break
		}
		var message SMSMessage
		var id, from, to, body, media, service, direction, scheduled, canceled, released, stopped, forcedMMS, queue, mediaOrdinals sql.NullString
		var read, segments sql.NullInt64
		var created sql.NullFloat64
		var running int64
		if err := rows.Scan(&id, &created, &running, &from, &to, &body, &read, &media, &service, &direction, &segments, &scheduled, &canceled, &released, &stopped, &forcedMMS, &queue, &mediaOrdinals); err != nil {
			return TwilioSMSPage{}, unreadableCapture("SMS")
		}
		if running > maxSMSListPageBytes {
			if len(page.Scanned) == 0 {
				return TwilioSMSPage{}, ErrSMSListTooLarge
			}
			hasMore = true
			break
		}
		if !id.Valid || !created.Valid || !from.Valid || !to.Valid || !body.Valid || !read.Valid || !media.Valid || !service.Valid || !direction.Valid || !segments.Valid || !scheduled.Valid || !canceled.Valid || !released.Valid || !stopped.Valid || !forcedMMS.Valid || !queue.Valid || !mediaOrdinals.Valid || !validForcedMMS(forcedMMS.String, direction.String) || segments.Int64 < 0 || !validSMSDirection(direction.String) {
			return TwilioSMSPage{}, unreadableCapture("SMS")
		}
		message.ID = id.String
		message.From, message.To, message.Body = from.String, to.String, body.String
		message.AccountSID, message.MessagingServiceSID, message.Direction = account, service.String, direction.String
		message.Read, message.Created = read.Int64 == 1, time.UnixMilli(int64(created.Float64))
		message.OriginalSegments = int(segments.Int64)
		message.ForcedMMS = forcedMMS.String == "1"
		message.ScheduledAt, message.CanceledAt, message.ReleasedAt, message.StoppedAt, err = parseScheduledSMSTimes(scheduled.String, canceled.String, released.String, stopped.String, direction.String)
		if err != nil {
			return TwilioSMSPage{}, err
		}
		message.Schedule = smsScheduleView(message.ScheduledAt, message.CanceledAt, message.ReleasedAt, message.StoppedAt)
		message.Queue, err = smsQueueView(queue.String, message.Direction, message.Schedule)
		if err != nil {
			return TwilioSMSPage{}, err
		}
		message.MediaURLs, err = decodeSMSMedia(media.String)
		if err != nil {
			return TwilioSMSPage{}, err
		}
		message.MediaOrdinals, err = decodeSMSMediaOrdinals(mediaOrdinals.String, len(message.MediaURLs))
		if err != nil {
			return TwilioSMSPage{}, err
		}
		matched := match == nil || match(message)
		if matched && len(page.Messages) == limit {
			hasMore = true
			break
		}
		page.Scanned = append(page.Scanned, message)
		if matched {
			page.Messages = append(page.Messages, message)
		}
	}
	if err := rows.Err(); err != nil {
		return TwilioSMSPage{}, preferContextError(ctx, err)
	}
	if err := ctx.Err(); err != nil {
		return TwilioSMSPage{}, err
	}
	if hasMore {
		last := page.Scanned[len(page.Scanned)-1]
		page.NextCursor, err = CaptureCursor(environmentID, "twilio-sms", string(scope), "", last.Created, last.ID)
		if err != nil {
			return TwilioSMSPage{}, err
		}
	}
	return page, nil
}

// TwilioSMSPageStillOwned checks that the returned captures still have the same scope.
func TwilioSMSPageStillOwned(ctx context.Context, environmentID, account string, messages []SMSMessage) (bool, error) {
	if len(messages) > 1000 {
		return false, ErrInvalidCapturePage
	}
	if len(messages) == 0 {
		return true, ctx.Err()
	}
	ids := make([]string, len(messages))
	for i, message := range messages {
		ids[i] = message.ID
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return false, err
	}
	query := fmt.Sprintf(`SELECT COUNT(*) FROM %s m WHERE m.AccountSID = ? AND m.ID IN (SELECT value FROM json_each(?))`, tenant("sms_mailbox"))
	args := []any{account, string(encoded)}
	if environmentID != "" {
		query += ` AND ` + ownershipPredicate("m.ID")
		args = append(args, "sms", LegacyEnvironmentID, environmentID)
	}
	var count int
	if err := db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil { // #nosec G201 -- table names are internal; values are bound.
		return false, preferContextError(ctx, err)
	}
	return count == len(messages), ctx.Err()
}
