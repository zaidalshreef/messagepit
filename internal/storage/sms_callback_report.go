package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/coreydaley/messagepit/internal/scopedevents"
)

// CallbackState describes the simulator's callback sequence, not SMS delivery.
type CallbackState string

const (
	CallbackPending   CallbackState = "pending"
	CallbackRunning   CallbackState = "running"
	CallbackCompleted CallbackState = "completed"
	CallbackFailed    CallbackState = "failed"
	CallbackStopped   CallbackState = "stopped"
)

// CallbackOutcome deliberately excludes destination and error details.
type CallbackOutcome string

const (
	CallbackAccepted     CallbackOutcome = "accepted"
	CallbackHTTPError    CallbackOutcome = "http_error"
	CallbackNetworkError CallbackOutcome = "network_error"
	CallbackTimeout      CallbackOutcome = "timeout"
	CallbackBlocked      CallbackOutcome = "blocked"
)

// SMSCallbackAttempt is a bounded, content-free record of one callback attempt.
type SMSCallbackAttempt struct {
	Status     string          `json:"status"`
	Attempt    int             `json:"attempt"`
	Outcome    CallbackOutcome `json:"outcome"`
	HTTPStatus int             `json:"http_status,omitempty"`
}

// SMSCallbackReport is stored with the associated SMS and deleted with it.
type SMSCallbackReport struct {
	State     CallbackState        `json:"state"`
	Attempts  []SMSCallbackAttempt `json:"attempts"`
	UpdatedAt *time.Time           `json:"updated_at,omitempty"`
}

func validSMSCallbackReport(state CallbackState, attempts []SMSCallbackAttempt) bool {
	switch state {
	case CallbackPending, CallbackRunning, CallbackCompleted, CallbackFailed, CallbackStopped:
	default:
		return false
	}
	if len(attempts) > 6 || (state == CallbackPending && len(attempts) != 0) {
		return false
	}
	if state == CallbackCompleted || state == CallbackFailed || state == CallbackStopped {
		if len(attempts) == 0 {
			return false
		}
		last := attempts[len(attempts)-1].Outcome
		if (state == CallbackCompleted && last != CallbackAccepted) ||
			(state == CallbackFailed && (last == CallbackAccepted || last == CallbackBlocked)) ||
			(state == CallbackStopped && last != CallbackBlocked) {
			return false
		}
	}
	for _, attempt := range attempts {
		switch attempt.Status {
		case "queued", "sent", "delivered", "failed", "undelivered", "received", "canceled":
		default:
			return false
		}
		if attempt.Attempt < 1 || attempt.Attempt > 2 {
			return false
		}
		switch attempt.Outcome {
		case CallbackAccepted:
			if attempt.HTTPStatus < 200 || attempt.HTTPStatus > 299 {
				return false
			}
		case CallbackHTTPError:
			if attempt.HTTPStatus < 100 || attempt.HTTPStatus > 599 || (attempt.HTTPStatus >= 200 && attempt.HTTPStatus < 300) {
				return false
			}
		case CallbackNetworkError, CallbackTimeout, CallbackBlocked:
			if attempt.HTTPStatus != 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func insertSMSCallbackReport(ctx context.Context, execer recordExecer, environmentID, id string, created time.Time) error {
	query := fmt.Sprintf(`INSERT INTO %s (RecordID, EnvironmentID, State, Attempts, Updated) VALUES (?, ?, ?, '[]', ?)`, tenant("sms_callback_reports"))
	result, err := execer.ExecContext(ctx, query, id, environmentID, CallbackPending, created.UnixMilli())
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("unable to record callback report")
	}
	return nil
}

// ReadSMSCallbackReport returns nil when no report was recorded for this capture.
func ReadSMSCallbackReport(ctx context.Context, environmentID, id string) (*SMSCallbackReport, error) {
	return readSMSCallbackReport(ctx, db, environmentID, id)
}

type smsCallbackReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readSMSCallbackReport(ctx context.Context, reader smsCallbackReader, environmentID, id string) (*SMSCallbackReport, error) {
	query := fmt.Sprintf(`SELECT r.State, r.Attempts, r.Updated FROM %s r JOIN %s m ON m.ID = r.RecordID WHERE r.EnvironmentID = ? AND r.RecordID = ? AND %s`, tenant("sms_callback_reports"), tenant("sms_mailbox"), ownershipPredicate("m.ID"))
	var report SMSCallbackReport
	var attempts string
	var updated int64
	err := reader.QueryRowContext(ctx, query, environmentID, id, "sms", LegacyEnvironmentID, environmentID).Scan(&report.State, &attempts, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(attempts), &report.Attempts); err != nil || report.Attempts == nil || !validSMSCallbackReport(report.State, report.Attempts) {
		return nil, errors.New("invalid callback report")
	}
	timestamp := time.UnixMilli(updated).UTC()
	report.UpdatedAt = &timestamp
	return &report, nil
}

// readSMSCallbackHistory returns the last completed sequences without payloads.
func readSMSCallbackHistory(ctx context.Context, reader smsCallbackReader, environmentID, id string) ([]SMSCallbackReport, error) {
	query := fmt.Sprintf(`SELECT r.State, r.Attempts, r.Updated FROM %s r JOIN %s m ON m.ID = r.RecordID WHERE r.EnvironmentID = ? AND r.RecordID = ? AND %s ORDER BY r.ID DESC LIMIT ?`, tenant("sms_callback_history"), tenant("sms_mailbox"), ownershipPredicate("m.ID"))
	rows, err := reader.QueryContext(ctx, query, environmentID, id, "sms", LegacyEnvironmentID, environmentID, maxSMSCallbackHistory)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []SMSCallbackReport{}
	for rows.Next() {
		var report SMSCallbackReport
		var encoded string
		var updated int64
		if err := rows.Scan(&report.State, &encoded, &updated); err != nil {
			return nil, err
		}
		if (report.State != CallbackCompleted && report.State != CallbackFailed && report.State != CallbackStopped) ||
			json.Unmarshal([]byte(encoded), &report.Attempts) != nil || report.Attempts == nil || !validSMSCallbackReport(report.State, report.Attempts) {
			return nil, errors.New("invalid callback history")
		}
		timestamp := time.UnixMilli(updated).UTC()
		report.UpdatedAt = &timestamp
		result = append(result, report)
	}
	return result, rows.Err()
}

// ReadSMSCallbackActivity reads current and previous reports from one snapshot.
func ReadSMSCallbackActivity(ctx context.Context, environmentID, id string) (*SMSCallbackReport, []SMSCallbackReport, error) {
	if sqlDriver != "sqlite" {
		return nil, nil, ErrSMSStatusRequiresSQLite
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback() }()
	report, err := readSMSCallbackReport(ctx, tx, environmentID, id)
	if err != nil {
		return nil, nil, err
	}
	history, err := readSMSCallbackHistory(ctx, tx, environmentID, id)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return report, history, nil
}

// UpdateSMSCallbackReport records a bounded snapshot only while the capture still belongs to the environment.
func UpdateSMSCallbackReport(ctx context.Context, environmentID, id string, state CallbackState, attempts []SMSCallbackAttempt) error {
	if !validSMSCallbackReport(state, attempts) {
		return errors.New("invalid callback report")
	}
	if attempts == nil {
		attempts = []SMSCallbackAttempt{}
	}
	data, err := json.Marshal(attempts)
	if err != nil {
		return err
	}
	query := fmt.Sprintf(`UPDATE %s SET State = ?, Attempts = ?, Updated = ? WHERE EnvironmentID = ? AND RecordID = ? AND EXISTS (SELECT 1 FROM %s m WHERE m.ID = ? AND %s)`, tenant("sms_callback_reports"), tenant("sms_mailbox"), ownershipPredicate("m.ID"))
	result, err := db.ExecContext(ctx, query, state, string(data), time.Now().UnixMilli(), environmentID, id, id, "sms", LegacyEnvironmentID, environmentID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrRecordNotFound
	}
	scopedevents.Notify(environmentID)
	return nil
}
