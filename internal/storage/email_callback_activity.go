package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// EmailCallbackActivity summarizes delivery sequences without recipient or destination data.
type EmailCallbackActivity struct {
	Total     int                    `json:"total"`
	Pending   int                    `json:"pending"`
	Running   int                    `json:"running"`
	Completed int                    `json:"completed"`
	Failed    int                    `json:"failed"`
	Stopped   int                    `json:"stopped"`
	Recent    []EmailCallbackAttempt `json:"recent"`
	UpdatedAt *time.Time             `json:"updated_at,omitempty"`
}

// ReadEmailCallbackActivity returns counts only for an owned captured email.
func ReadEmailCallbackActivity(ctx context.Context, environmentID, recordID string) (EmailCallbackActivity, error) {
	activity := EmailCallbackActivity{Recent: []EmailCallbackAttempt{}}
	query := fmt.Sprintf(`SELECT r.State, r.Attempts, r.Updated FROM %s r JOIN %s m ON m.ID = r.RecordID WHERE r.EnvironmentID = ? AND r.RecordID = ? AND %s ORDER BY r.Updated DESC, r.ID DESC LIMIT ?`, tenant("email_callback_reports"), tenant("mailbox"), ownershipPredicate("m.ID"))
	rows, err := db.QueryContext(ctx, query, environmentID, recordID, "email", LegacyEnvironmentID, environmentID, maxEmailCallbackJobs+1)
	if err != nil {
		return activity, err
	}
	defer rows.Close()
	var updated int64
	for rows.Next() {
		var state CallbackState
		var encoded string
		var latest int64
		if err := rows.Scan(&state, &encoded, &latest); err != nil {
			return EmailCallbackActivity{}, err
		}
		var attempts []EmailCallbackAttempt
		if activity.Total >= maxEmailCallbackJobs || len(encoded) > 8192 || json.Unmarshal([]byte(encoded), &attempts) != nil || !validEmailCallbackReport(state, attempts) {
			return EmailCallbackActivity{}, errors.New("invalid email callback activity")
		}
		switch state {
		case CallbackPending:
			activity.Pending++
		case CallbackRunning:
			activity.Running++
		case CallbackCompleted:
			activity.Completed++
		case CallbackFailed:
			activity.Failed++
		case CallbackStopped:
			activity.Stopped++
		default:
			return EmailCallbackActivity{}, errors.New("invalid email callback activity")
		}
		activity.Total++
		for i := len(attempts) - 1; i >= 0 && len(activity.Recent) < 10; i-- {
			activity.Recent = append(activity.Recent, attempts[i])
		}
		if latest > updated {
			updated = latest
		}
	}
	if err := rows.Err(); err != nil {
		return EmailCallbackActivity{}, err
	}
	if activity.Total > 0 {
		value := time.UnixMilli(updated)
		activity.UpdatedAt = &value
	}
	return activity, nil
}
