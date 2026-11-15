package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/scopedevents"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/lithammer/shortuuid/v4"
	"github.com/rqlite/gorqlite"
)

const (
	maxScheduledEmailBatchIDs      = 10000
	maxScheduledEmailBatchControls = 100
	scheduledEmailBatchValidity    = 10 * 24 * time.Hour
	scheduledEmailPauseExpiry      = 72 * time.Hour
	scheduledEmailControlCutoff    = 10 * time.Minute
)

var (
	ErrScheduledEmailBatchNotFound = errors.New("scheduled email batch not found")
	ErrScheduledEmailBatchExpired  = errors.New("scheduled email batch ID expired")
	ErrScheduledEmailBatchConflict = errors.New("scheduled email batch control conflict")
	ErrScheduledEmailBatchTooLate  = errors.New("scheduled email batch control is too late")
	ErrScheduledEmailBatchLimit    = errors.New("scheduled email batch limit reached")
)

// ScheduledEmailBatch is the scoped identity and current control of a group.
// An empty Status means scheduled work is active.
type ScheduledEmailBatch struct {
	ID      string    `json:"batch_id"`
	Status  string    `json:"status,omitempty"`
	Created time.Time `json:"created_at"`
	Expires time.Time `json:"expires_at"`
}

type scheduledBatchQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// scheduledBatchAccess verifies the current environment and writer/reader.
// In provider handlers tokenID is the previously authenticated service token;
// native workspace handlers instead supply the principal in ctx.
func scheduledBatchAccess(ctx context.Context, queryer scheduledBatchQueryer, environmentID, tokenID string, permission access.Permission) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if lifetime := websession.Lifetime(ctx); lifetime != nil && lifetime.Err() != nil {
		return ErrEnvironmentNotFound
	}
	if !config.WorkspaceEnabled() {
		if environmentID != "" || tokenID != "" {
			return ErrEnvironmentNotFound
		}
		return nil
	}
	if environmentID == "" || sqlDriver != "sqlite" {
		return ErrEnvironmentNotFound
	}
	var exists bool
	if err := queryer.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("project_environments")+` WHERE ID = ?)`, environmentID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrEnvironmentNotFound
	}
	if service, ok := websession.CurrentServicePrincipal(ctx); ok {
		if service.ID == "" || service.EnvironmentID != environmentID || tokenID != "" && tokenID != service.ID {
			return ErrInvalidToken
		}
		tokenID = service.ID
	}
	if tokenID != "" {
		var role access.Role
		err := queryer.QueryRowContext(ctx, `SELECT Role FROM `+tenant("service_tokens")+` WHERE ID = ? AND EnvironmentID = ? AND Revoked = 0 AND Expires > ?`, tokenID, environmentID, time.Now().UnixMilli()).Scan(&role)
		if errors.Is(err, sql.ErrNoRows) || err == nil && !role.Allows(permission) {
			return ErrInvalidToken
		}
		return err
	}
	if config.OpenWorkspace {
		return nil
	}
	principal, ok := websession.CurrentPrincipal(ctx)
	if !ok || !config.LocalAuth || !localUserActive(ctx, queryer, principal) {
		return ErrEnvironmentNotFound
	}
	if principal.Admin {
		return nil
	}
	var role access.Role
	query := fmt.Sprintf(`SELECT m.Role FROM %s AS e JOIN %s AS m ON m.ProjectID = e.ProjectID WHERE e.ID = ? AND m.Issuer = ? AND m.Subject = ?`, tenant("project_environments"), tenant("project_memberships"))
	err := queryer.QueryRowContext(ctx, query, environmentID, principal.Issuer, principal.Subject).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !role.Allows(permission) {
		return ErrEnvironmentNotFound
	}
	return err
}

func scheduledBatchContext(ctx context.Context) (context.Context, func()) {
	if lifetime := websession.Lifetime(ctx); lifetime != nil {
		child, cancel := context.WithCancel(ctx)
		stop := context.AfterFunc(lifetime, cancel)
		return child, func() { stop(); cancel() }
	}
	return ctx, func() {}
}

// writeScheduledBatch defers even expected state errors until current authority
// is rechecked under the same SQLite write lock.
func writeScheduledBatch(ctx context.Context, environmentID, tokenID string, write func(context.Context, *sql.Tx) error) error {
	if db == nil {
		return errors.New("database unavailable")
	}
	ctx, cancel := scheduledBatchContext(ctx)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+tenant("scheduled_email_batches")+` WHERE 0`); err != nil {
		return err
	}
	if err := scheduledBatchAccess(ctx, tx, environmentID, tokenID, access.WriteMessages); err != nil {
		return err
	}
	outcome := write(ctx, tx)
	if err := scheduledBatchAccess(ctx, tx, environmentID, tokenID, access.WriteMessages); err != nil {
		return err
	}
	if outcome != nil {
		return outcome
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return tx.Commit()
}

func scanScheduledEmailBatch(row interface{ Scan(...any) error }) (ScheduledEmailBatch, error) {
	var item ScheduledEmailBatch
	var created, expires float64 // rqlite represents numeric values as float64.
	if err := row.Scan(&item.ID, &item.Status, &created, &expires); errors.Is(err, sql.ErrNoRows) {
		return item, ErrScheduledEmailBatchNotFound
	} else if err != nil {
		return item, err
	}
	if item.ID == "" || !validScheduledEmailBatchStatus(item.Status) || !validScheduledBatchTimes(created, expires) {
		return ScheduledEmailBatch{}, ErrInvalidScheduledEmail
	}
	item.Created, item.Expires = time.UnixMilli(int64(created)).UTC(), time.UnixMilli(int64(expires)).UTC()
	return item, nil
}

func validScheduledBatchTimes(created, expires float64) bool {
	return created > 0 && expires > created && created < 1<<52 && expires < 1<<52 && float64(int64(created)) == created && float64(int64(expires)) == expires
}

func validScheduledBatchTimeFields(created, expires sql.NullString) bool {
	if !created.Valid || !expires.Valid {
		return false
	}
	createdValue, createdErr := strconv.ParseInt(created.String, 10, 64)
	expiresValue, expiresErr := strconv.ParseInt(expires.String, 10, 64)
	return createdErr == nil && expiresErr == nil && validScheduledBatchTimes(float64(createdValue), float64(expiresValue))
}

// Use inside conditional database writes so a damaged batch cannot act as an
// active, paused or cancelled control merely because its status looks valid.
func scheduledBatchIntegritySQL(alias string) string {
	if alias != "" {
		alias += "."
	}
	return fmt.Sprintf(`typeof(%[1]sCreated) = 'integer' AND %[1]sCreated > 0 AND %[1]sCreated < 4503599627370496 AND typeof(%[1]sExpires) = 'integer' AND %[1]sExpires > %[1]sCreated AND %[1]sExpires < 4503599627370496 AND %[1]sStatus IN ('', 'pause', 'cancel')`, alias)
}

func validScheduledEmailBatchStatus(status string) bool {
	return status == "" || status == "pause" || status == "cancel"
}

func scheduledBatchRow(ctx context.Context, queryer scheduledBatchQueryer, environmentID, id string) (ScheduledEmailBatch, error) {
	query := `SELECT ID, Status, Created, Expires FROM ` + tenant("scheduled_email_batches") + ` WHERE ID = ? AND EnvironmentID = ?`
	return scanScheduledEmailBatch(queryer.QueryRowContext(ctx, query, id, environmentID))
}

func checkScheduledBatchForEnqueue(ctx context.Context, queryer scheduledBatchQueryer, environmentID, id string, immediate int, now time.Time) error {
	item, err := scheduledBatchRow(ctx, queryer, environmentID, id)
	if err != nil {
		return err
	}
	if !now.Before(item.Expires) {
		return ErrScheduledEmailBatchExpired
	}
	if immediate > 0 && item.Status != "" {
		return ErrScheduledEmailBatchConflict
	}
	return nil
}

// CreateScheduledEmailBatch issues one bounded, 10-day local batch identity.
func CreateScheduledEmailBatch(ctx context.Context, environmentID, tokenID string) (ScheduledEmailBatch, error) {
	if db == nil {
		return ScheduledEmailBatch{}, errors.New("database unavailable")
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	item := ScheduledEmailBatch{ID: shortuuid.New(), Created: now, Expires: now.Add(scheduledEmailBatchValidity)}
	prune := `DELETE FROM ` + tenant("scheduled_email_batches") + ` WHERE EnvironmentID = ? AND Expires <= ? AND NOT EXISTS (SELECT 1 FROM ` + tenant("scheduled_emails") + ` AS s WHERE s.EnvironmentID = ? AND s.BatchID = ` + tenant("scheduled_email_batches") + `.ID)`
	insert := `INSERT INTO ` + tenant("scheduled_email_batches") + ` (ID, EnvironmentID, Created, Expires, Status) SELECT ?, ?, ?, ?, '' WHERE (SELECT COUNT(*) FROM ` + tenant("scheduled_email_batches") + ` WHERE EnvironmentID = ?) < ?`
	if sqlDriver == "rqlite" {
		if err := scheduledBatchAccess(ctx, db, environmentID, tokenID, access.WriteMessages); err != nil {
			return ScheduledEmailBatch{}, err
		}
		results, err := rqliteBatch(ctx, []gorqlite.ParameterizedStatement{
			{Query: prune, Arguments: []any{environmentID, now.UnixMilli(), environmentID}},
			{Query: insert, Arguments: []any{item.ID, environmentID, item.Created.UnixMilli(), item.Expires.UnixMilli(), environmentID, maxScheduledEmailBatchIDs}},
		})
		if err != nil {
			return ScheduledEmailBatch{}, err
		}
		if len(results) != 2 || results[0].Write == nil || results[1].Write == nil {
			return ScheduledEmailBatch{}, errors.New("invalid batch storage response")
		}
		if results[1].Write.RowsAffected != 1 {
			return ScheduledEmailBatch{}, ErrScheduledEmailBatchLimit
		}
		return item, nil
	}
	err := writeScheduledBatch(ctx, environmentID, tokenID, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, prune, environmentID, now.UnixMilli(), environmentID); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, insert, item.ID, environmentID, item.Created.UnixMilli(), item.Expires.UnixMilli(), environmentID, maxScheduledEmailBatchIDs)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrScheduledEmailBatchLimit
		}
		return nil
	})
	if err != nil {
		return ScheduledEmailBatch{}, err
	}
	return item, nil
}

// ReadScheduledEmailBatch returns the scoped ID even after its expiry while it
// remains stored. Callers validating new submissions must check Expires.
func ReadScheduledEmailBatch(ctx context.Context, environmentID, tokenID, id string) (ScheduledEmailBatch, error) {
	if db == nil {
		return ScheduledEmailBatch{}, errors.New("database unavailable")
	}
	ctx, cancel := scheduledBatchContext(ctx)
	defer cancel()
	if sqlDriver == "rqlite" {
		if err := scheduledBatchAccess(ctx, db, environmentID, tokenID, access.ReadMessages); err != nil {
			return ScheduledEmailBatch{}, err
		}
		return scheduledBatchRow(ctx, db, environmentID, id)
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ScheduledEmailBatch{}, err
	}
	defer func() { _ = tx.Rollback() }()
	item, outcome := scheduledBatchRow(ctx, tx, environmentID, id)
	if err := scheduledBatchAccess(ctx, tx, environmentID, tokenID, access.ReadMessages); err != nil {
		return ScheduledEmailBatch{}, err
	}
	if err := tx.Commit(); err != nil {
		return ScheduledEmailBatch{}, err
	}
	if err := scheduledBatchAccess(ctx, db, environmentID, tokenID, access.ReadMessages); err != nil {
		return ScheduledEmailBatch{}, err
	}
	return item, outcome
}

// ListScheduledEmailBatchControls returns only paused or cancelled batches.
func ListScheduledEmailBatchControls(ctx context.Context, environmentID, tokenID string) ([]ScheduledEmailBatch, error) {
	if db == nil {
		return nil, errors.New("database unavailable")
	}
	ctx, cancel := scheduledBatchContext(ctx)
	defer cancel()
	read := func(queryer interface {
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	}) ([]ScheduledEmailBatch, error) {
		query := `SELECT ID, Status, Created, Expires FROM ` + tenant("scheduled_email_batches") + ` WHERE EnvironmentID = ? AND Status != '' ORDER BY Created, ID LIMIT ?`
		rows, err := queryer.QueryContext(ctx, query, environmentID, maxScheduledEmailBatchControls+1)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		items := []ScheduledEmailBatch{}
		for rows.Next() {
			item, err := scanScheduledEmailBatch(rows)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if len(items) > maxScheduledEmailBatchControls {
			return nil, ErrScheduledEmailBatchLimit
		}
		return items, nil
	}
	if sqlDriver == "rqlite" {
		if err := scheduledBatchAccess(ctx, db, environmentID, tokenID, access.ReadMessages); err != nil {
			return nil, err
		}
		return read(db)
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	items, outcome := read(tx)
	if err := scheduledBatchAccess(ctx, tx, environmentID, tokenID, access.ReadMessages); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if err := scheduledBatchAccess(ctx, db, environmentID, tokenID, access.ReadMessages); err != nil {
		return nil, err
	}
	return items, outcome
}

// CreateScheduledEmailBatchControl creates a pause or cancellation once.
func CreateScheduledEmailBatchControl(ctx context.Context, environmentID, tokenID, id, status string) error {
	return changeScheduledEmailBatchControl(ctx, environmentID, tokenID, id, "", status, "create")
}

// UpdateScheduledEmailBatchControl changes an existing pause or cancellation.
func UpdateScheduledEmailBatchControl(ctx context.Context, environmentID, tokenID, id, status string) error {
	return changeScheduledEmailBatchControl(ctx, environmentID, tokenID, id, "", status, "update")
}

// DeleteScheduledEmailBatchControl resumes an existing controlled batch.
func DeleteScheduledEmailBatchControl(ctx context.Context, environmentID, tokenID, id string) error {
	return changeScheduledEmailBatchControl(ctx, environmentID, tokenID, id, "", "", "delete")
}

// CompareAndSetScheduledEmailBatchControl protects a native UI from stale state.
func CompareAndSetScheduledEmailBatchControl(ctx context.Context, environmentID, tokenID, id, expected, status string) error {
	return changeScheduledEmailBatchControl(ctx, environmentID, tokenID, id, expected, status, "compare")
}

func changeScheduledEmailBatchControl(ctx context.Context, environmentID, tokenID, id, expected, status, mode string) error {
	if db == nil {
		return errors.New("database unavailable")
	}
	if sqlDriver == "rqlite" {
		return changeRqliteScheduledEmailBatchControl(ctx, environmentID, tokenID, id, expected, status, mode)
	}
	err := writeScheduledBatch(ctx, environmentID, tokenID, func(ctx context.Context, tx *sql.Tx) error {
		item, err := scheduledBatchRow(ctx, tx, environmentID, id)
		if err != nil {
			return err
		}
		if !validScheduledEmailBatchStatus(status) || !validScheduledEmailBatchStatus(expected) || (mode == "create" || mode == "update") && status == "" {
			return ErrScheduledEmailBatchConflict
		}
		if mode == "create" && item.Status != "" || (mode == "update" || mode == "delete") && item.Status == "" || mode == "compare" && item.Status != expected {
			return ErrScheduledEmailBatchConflict
		}
		now := time.Now().UTC()
		plans, _, _, err := scheduledBatchDiscardPlans(ctx, tx, environmentID, id, item.Status, "", now)
		if err != nil {
			return err
		}
		if err := applySQLiteBatchDiscards(ctx, tx, plans); err != nil {
			return err
		}
		if status != "" && status != item.Status {
			var tooLate bool
			query := `SELECT EXISTS(SELECT 1 FROM ` + tenant("scheduled_emails") + ` WHERE EnvironmentID = ? AND BatchID = ? AND Due < ?)`
			if err := tx.QueryRowContext(ctx, query, environmentID, id, now.Add(scheduledEmailControlCutoff).UnixMilli()).Scan(&tooLate); err != nil {
				return err
			}
			if tooLate {
				return ErrScheduledEmailBatchTooLate
			}
		}
		if status != "" && item.Status == "" {
			var count int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+tenant("scheduled_email_batches")+` WHERE EnvironmentID = ? AND Status != ''`, environmentID).Scan(&count); err != nil {
				return err
			}
			if count >= maxScheduledEmailBatchControls {
				return ErrScheduledEmailBatchLimit
			}
		}
		result, err := tx.ExecContext(ctx, `UPDATE `+tenant("scheduled_email_batches")+` SET Status = ? WHERE EnvironmentID = ? AND ID = ? AND Status = ?`, status, environmentID, id, item.Status)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrScheduledEmailBatchConflict
		}
		return nil
	})
	if err == nil && environmentID != "" {
		scopedevents.Notify(environmentID)
	}
	return err
}

// Rqlite's database/sql driver does not provide transactions. Keep cleanup,
// compare-and-set and its guard in one server-side transaction instead.
func changeRqliteScheduledEmailBatchControl(ctx context.Context, environmentID, tokenID, id, expected, status, mode string) error {
	if err := scheduledBatchAccess(ctx, db, environmentID, tokenID, access.WriteMessages); err != nil {
		return err
	}
	if !validScheduledEmailBatchStatus(status) || !validScheduledEmailBatchStatus(expected) || (mode == "create" || mode == "update") && status == "" {
		return ErrScheduledEmailBatchConflict
	}
	condition := ""
	var args []any
	switch mode {
	case "create":
		condition = ` AND Status = ''`
	case "update", "delete":
		condition = ` AND Status != ''`
	case "compare":
		condition = ` AND Status = ?`
		args = append(args, expected)
	default:
		return ErrScheduledEmailBatchConflict
	}
	item, err := scheduledBatchRow(ctx, db, environmentID, id)
	if err != nil {
		return err
	}
	nowTime := time.Now().UTC()
	now := nowTime.UnixMilli()
	plans, cutoff, _, err := scheduledBatchDiscardPlans(ctx, db, environmentID, id, item.Status, "", nowTime)
	if err != nil {
		return err
	}
	statements := make([]gorqlite.ParameterizedStatement, 0, len(plans)*2+4)
	guards := make(map[int]bool)
	for _, plan := range plans {
		statements = append(statements, plan)
		guards[len(statements)] = true
		statements = append(statements, gorqlite.ParameterizedStatement{Query: `SELECT CASE WHEN changes() = 1 THEN 1 ELSE json('scheduled batch changed') END`})
	}
	if _, controlled := controlledDiscardCutoff(item.Status, nowTime); controlled {
		guards[len(statements)] = true
		statements = append(statements, scheduledBatchStatusGuard(environmentID, id, item.Status))
		guards[len(statements)] = true
		statements = append(statements, gorqlite.ParameterizedStatement{
			Query:     `SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM ` + tenant("scheduled_emails") + ` WHERE EnvironmentID = ? AND BatchID = ? AND Due <= ?) THEN 1 ELSE json('scheduled batch changed') END`,
			Arguments: []any{environmentID, id, cutoff},
		})
	}
	query := `UPDATE ` + tenant("scheduled_email_batches") + ` SET Status = ? WHERE EnvironmentID = ? AND ID = ? AND ` + scheduledBatchIntegritySQL("") + condition +
		` AND Status = ?` +
		` AND (? = '' OR ? = Status OR NOT EXISTS (SELECT 1 FROM ` + tenant("scheduled_emails") + ` AS s WHERE s.EnvironmentID = ? AND s.BatchID = ? AND s.Due < ?))` +
		` AND (? = '' OR Status != '' OR (SELECT COUNT(*) FROM ` + tenant("scheduled_email_batches") + ` WHERE EnvironmentID = ? AND Status != '') < ?)`
	updateArgs := []any{status, environmentID, id}
	updateArgs = append(updateArgs, args...)
	updateArgs = append(updateArgs, item.Status, status, status, environmentID, id, now+int64(scheduledEmailControlCutoff/time.Millisecond), status, environmentID, maxScheduledEmailBatchControls)
	updateIndex := len(statements)
	statements = append(statements, gorqlite.ParameterizedStatement{Query: query, Arguments: updateArgs})
	guards[len(statements)] = true
	statements = append(statements, gorqlite.ParameterizedStatement{Query: `SELECT CASE WHEN changes() = 1 THEN 1 ELSE json('scheduled email batch control rejected') END`})
	results, err := rqliteBatch(ctx, statements)
	if err != nil {
		for index, result := range results {
			if guards[index] && result.Err != nil {
				return classifyRqliteScheduledBatchControl(ctx, environmentID, id, expected, status, mode, now)
			}
		}
		return err
	}
	if len(results) != len(statements) || results[updateIndex].Write == nil || results[updateIndex].Write.RowsAffected != 1 {
		return errors.New("invalid batch storage response")
	}
	for i, result := range results {
		if guards[i] && result.Query == nil || !guards[i] && result.Write == nil {
			return errors.New("invalid batch storage response")
		}
	}
	return nil
}

func classifyRqliteScheduledBatchControl(ctx context.Context, environmentID, id, expected, status, mode string, now int64) error {
	item, err := scheduledBatchRow(ctx, db, environmentID, id)
	if err != nil {
		return err
	}
	if mode == "create" && item.Status != "" || (mode == "update" || mode == "delete") && item.Status == "" || mode == "compare" && item.Status != expected {
		return ErrScheduledEmailBatchConflict
	}
	if status != "" && status != item.Status {
		// The transaction rolled its trim back. A multi-recipient SMTP row can
		// still contain later recipients even when its original Due was discarded.
		_, _, earliestRemaining, err := scheduledBatchDiscardPlans(ctx, db, environmentID, id, item.Status, "", time.UnixMilli(now))
		if err != nil {
			return err
		}
		if earliestRemaining != 0 && earliestRemaining < now+int64(scheduledEmailControlCutoff/time.Millisecond) {
			return ErrScheduledEmailBatchTooLate
		}
		query := `SELECT EXISTS(SELECT 1 FROM ` + tenant("scheduled_emails") + ` WHERE EnvironmentID = ? AND BatchID = ? AND Due < ? AND NOT ((? = 'cancel' AND Due <= ?) OR (? = 'pause' AND Due <= ?)))`
		var tooLate float64
		if err := db.QueryRowContext(ctx, query, environmentID, id, now+int64(scheduledEmailControlCutoff/time.Millisecond), item.Status, now, item.Status, now-int64(scheduledEmailPauseExpiry/time.Millisecond)).Scan(&tooLate); err != nil {
			return err
		}
		if tooLate == 1 {
			return ErrScheduledEmailBatchTooLate
		}
		if tooLate != 0 {
			return errors.New("invalid batch storage response")
		}
	}
	if status != "" && item.Status == "" {
		var count int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+tenant("scheduled_email_batches")+` WHERE EnvironmentID = ? AND Status != ''`, environmentID).Scan(&count); err != nil {
			return err
		}
		if count >= maxScheduledEmailBatchControls {
			return ErrScheduledEmailBatchLimit
		}
	}
	return ErrScheduledEmailBatchConflict
}
