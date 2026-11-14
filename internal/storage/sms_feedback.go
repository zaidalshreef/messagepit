package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"github.com/coreydaley/messagepit/internal/scopedevents"
)

// ConfirmTwilioSMSFeedback records the first explicit confirmation on an
// opted-in capture. The scope, account and active writer are checked by the
// update itself, after the database obtains its write lock.
func ConfirmTwilioSMSFeedback(ctx context.Context, token ServiceToken, account, id string) (int64, error) {
	predicate, args := twilioSMSPredicate(token, account, id)
	predicate += ` AND m.Direction = 'outbound' AND m.FeedbackConfirmedAt >= 0`
	query := fmt.Sprintf(`UPDATE %s AS m SET FeedbackConfirmedAt = CASE WHEN FeedbackConfirmedAt = 0 THEN CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER) ELSE FeedbackConfirmedAt END WHERE %s`, tenant("sms_mailbox"), predicate)
	result, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, preferContextError(ctx, err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if count != 1 {
		return 0, ErrRecordNotFound
	}
	// Recheck access and ownership before disclosing the resulting timestamp.
	var confirmedValue string
	query = fmt.Sprintf(`SELECT CAST(m.FeedbackConfirmedAt AS TEXT) FROM %s AS m WHERE %s`, tenant("sms_mailbox"), predicate)
	if err := db.QueryRowContext(ctx, query, args...).Scan(&confirmedValue); errors.Is(err, sql.ErrNoRows) {
		return 0, ErrRecordNotFound
	} else if err != nil {
		return 0, preferContextError(ctx, err)
	}
	confirmedAt, err := strconv.ParseInt(confirmedValue, 10, 64)
	if err != nil || confirmedAt <= 0 {
		return 0, unreadableCapture("SMS")
	}
	if token.EnvironmentID == "" {
		broadcast("sms_update", struct{ ID, Feedback string }{ID: id, Feedback: "confirmed"})
		markDatabaseAction()
	} else {
		scopedevents.Notify(token.EnvironmentID)
	}
	return confirmedAt, nil
}
