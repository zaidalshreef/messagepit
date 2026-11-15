package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/coreydaley/messagepit/internal/scopedevents"
	"github.com/coreydaley/messagepit/internal/websession"
)

const maxSMSCallbackHistory = 20

var ErrSMSStatusRequiresSQLite = errors.New("SMS status simulation requires a SQLite workspace")

// QueueSimulatedSMSStatus keeps the current callback if it is still pending.
// Terminal activity is archived atomically with the new sequence.
func QueueSimulatedSMSStatus(ctx context.Context, environmentID string, message SMSMessage, job SMSCallbackJob) error {
	if sqlDriver != "sqlite" {
		return ErrSMSStatusRequiresSQLite
	}
	if environmentID == "" || message.ID == "" || message.ID == "latest" || job.EnvironmentID != environmentID ||
		job.RecordID != message.ID || message.Direction != "outbound" || !validSMSCallbackJob(job) || !smsCallbackMMSMatches(job.Events, message.ForcedMMS) || job.Events[0].Origin == "" {
		return ErrInvalidSMSCallbackJob
	}
	if service, ok := websession.CurrentServicePrincipal(ctx); ok {
		if service.ID == "" || job.TokenID != service.ID || job.Events[0].Origin != SMSCallbackOriginService {
			return ErrEnvironmentNotFound
		}
	} else {
		principal, ok := websession.CurrentPrincipal(ctx)
		if !ok || job.TokenID != "" || (principal.Issuer == websession.OpenIssuer && job.Events[0].Origin != SMSCallbackOriginOpen) ||
			(principal.Issuer == websession.LocalIssuer && job.Events[0].Origin != SMSCallbackOriginLocal) ||
			(principal.Issuer != websession.OpenIssuer && principal.Issuer != websession.LocalIssuer) {
			return ErrEnvironmentNotFound
		}
	}
	for _, event := range job.Events {
		params, err := url.ParseQuery(event.Body)
		if err != nil || params.Get("From") != message.From || params.Get("To") != message.To || params.Get("MessagingServiceSid") != message.MessagingServiceSID ||
			(message.AccountSID != "" && params.Get("AccountSid") != message.AccountSID) || params.Get("AccountSid") == "" {
			return ErrInvalidSMSCallbackJob
		}
	}
	now := time.Now()
	err := withEnvironmentWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
		// Acquire the write lock before examining ownership and active work.
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+tenant("sms_callback_jobs")+` WHERE 0`); err != nil {
			return err
		}
		query := fmt.Sprintf(`SELECT FromNumber, ToNumber, AccountSID, MessagingServiceSID, Direction, CAST(ScheduledAt AS TEXT), COALESCE(CAST(ForcedMMS AS TEXT), '') FROM %s AS m WHERE m.ID = ? AND %s`, tenant("sms_mailbox"), ownershipPredicate("m.ID"))
		var from, to, account, service, direction, scheduled, forcedMMS string
		if err := tx.QueryRowContext(ctx, query, message.ID, "sms", LegacyEnvironmentID, environmentID).Scan(&from, &to, &account, &service, &direction, &scheduled, &forcedMMS); errors.Is(err, sql.ErrNoRows) {
			return ErrRecordNotFound
		} else if err != nil {
			return err
		}
		if from != message.From || to != message.To || account != message.AccountSID || service != message.MessagingServiceSID || !validForcedMMS(forcedMMS, direction) || (forcedMMS == "1") != message.ForcedMMS || direction != "outbound" || scheduled != "0" {
			return ErrRecordNotFound
		}
		var pending bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("sms_callback_jobs")+` WHERE RecordID = ?)`, message.ID).Scan(&pending); err != nil {
			return err
		}
		if pending {
			return ErrSMSCallbackInProgress
		}
		var state CallbackState
		var attempts string
		var updated int64
		err := tx.QueryRowContext(ctx, `SELECT State, Attempts, Updated FROM `+tenant("sms_callback_reports")+` WHERE RecordID = ? AND EnvironmentID = ?`, message.ID, environmentID).Scan(&state, &attempts, &updated)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil {
			var previous []SMSCallbackAttempt
			if json.Unmarshal([]byte(attempts), &previous) != nil || previous == nil || !validSMSCallbackReport(state, previous) {
				return errors.New("invalid stored callback report")
			}
			if state == CallbackPending || state == CallbackRunning {
				return ErrSMSCallbackInProgress
			}
			query := `INSERT INTO ` + tenant("sms_callback_history") + ` (RecordID, EnvironmentID, State, Attempts, Updated) VALUES (?, ?, ?, ?, ?)`
			result, err := tx.ExecContext(ctx, query, message.ID, environmentID, state, attempts, updated)
			if err != nil {
				return err
			}
			if count, err := result.RowsAffected(); err != nil {
				return err
			} else if count != 1 {
				return errors.New("unable to archive callback report")
			}
			query = `DELETE FROM ` + tenant("sms_callback_history") + ` WHERE RecordID = ? AND EnvironmentID = ? AND ID NOT IN (SELECT ID FROM ` + tenant("sms_callback_history") + ` WHERE RecordID = ? AND EnvironmentID = ? ORDER BY ID DESC LIMIT ?)`
			if _, err := tx.ExecContext(ctx, query, message.ID, environmentID, message.ID, environmentID, maxSMSCallbackHistory); err != nil {
				return err
			}
			var retained int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+tenant("sms_callback_history")+` WHERE RecordID = ? AND EnvironmentID = ?`, message.ID, environmentID).Scan(&retained); err != nil {
				return err
			}
			if retained > maxSMSCallbackHistory {
				return errors.New("unable to retain bounded callback history")
			}
			result, err = tx.ExecContext(ctx, `DELETE FROM `+tenant("sms_callback_reports")+` WHERE RecordID = ? AND EnvironmentID = ?`, message.ID, environmentID)
			if err != nil {
				return err
			}
			if count, err := result.RowsAffected(); err != nil {
				return err
			} else if count != 1 {
				return errors.New("unable to replace callback report")
			}
		}
		if err := insertSMSCallbackReport(ctx, tx, environmentID, message.ID, now); err != nil {
			return err
		}
		return insertSMSCallbackJob(ctx, tx, job, now)
	})
	if err == nil {
		scopedevents.Notify(environmentID)
	}
	return err
}
