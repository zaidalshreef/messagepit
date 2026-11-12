package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"time"
)

var (
	ErrObservationNotFound = errors.New("correlation observation not found")
	ErrObservationCapacity = errors.New("correlation observation capacity reached")
)

const (
	observationLifetime           = 10 * time.Minute
	maxObservationsPerEnvironment = 64
	maxObservations               = 1024
	observationCleanupBatch       = 500
)

// CorrelationObservation reports only whether each channel has been captured.
type CorrelationObservation struct {
	ID        string `json:"id"`
	ExpiresAt int64  `json:"expires_at"`
	Email     bool   `json:"email"`
	SMS       bool   `json:"sms"`
	Webhooks  bool   `json:"webhooks"`
}

func observationEpoch() (string, error) {
	epoch, ok := dbEpoch.Load().(string)
	if !ok || epoch == "" {
		return "", errors.New("database observation epoch unavailable")
	}
	return epoch, nil
}

// CreateCorrelationObservation atomically records existing channel presence and
// starts observing subsequent committed captures in the same environment.
func CreateCorrelationObservation(ctx context.Context, environmentID, correlationID, owner string) (CorrelationObservation, error) {
	var observation CorrelationObservation
	if environmentID == "" || correlationID == "" || !ValidCorrelationID(correlationID) || owner == "" {
		return observation, ErrInvalidCorrelationID
	}
	epoch, err := observationEpoch()
	if err != nil {
		return observation, err
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return observation, err
	}
	observation.ID = base64.RawURLEncoding.EncodeToString(id[:])
	now := time.Now()
	observation.ExpiresAt = now.Add(observationLifetime).UnixMilli()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return observation, err
	}
	defer func() { _ = tx.Rollback() }()
	// This write acquires SQLite's writer lock before the snapshot, serializing
	// observation creation with the transaction that stores each capture.
	cleanup := fmt.Sprintf(`DELETE FROM %s WHERE ID IN (SELECT ID FROM %s WHERE Expires <= ? LIMIT ?)`, tenant("correlation_observations"), tenant("correlation_observations"))
	if _, err := tx.ExecContext(ctx, cleanup, now.UnixMilli(), observationCleanupBatch); err != nil {
		return observation, err
	}
	var exists, total, inEnvironment int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("project_environments")+` WHERE ID = ?)`, environmentID).Scan(&exists); err != nil {
		return observation, err
	}
	if exists == 0 {
		return observation, ErrEnvironmentNotFound
	}
	counts := fmt.Sprintf(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN EnvironmentID = ? THEN 1 ELSE 0 END), 0) FROM %s`, tenant("correlation_observations"))
	if err := tx.QueryRowContext(ctx, counts, environmentID).Scan(&total, &inEnvironment); err != nil {
		return observation, err
	}
	if total >= maxObservations || inEnvironment >= maxObservationsPerEnvironment {
		return observation, ErrObservationCapacity
	}
	query := fmt.Sprintf(`SELECT
		COALESCE(MAX(CASE WHEN c.Kind = 'email' THEN 1 ELSE 0 END), 0),
		COALESCE(MAX(CASE WHEN c.Kind = 'sms' THEN 1 ELSE 0 END), 0),
		COALESCE(MAX(CASE WHEN c.Kind = 'webhook' THEN 1 ELSE 0 END), 0)
		FROM %s c JOIN %s o ON o.Kind = c.Kind AND o.RecordID = c.RecordID
		WHERE o.EnvironmentID = ? AND c.CorrelationID = ?`, tenant("capture_correlations"), tenant("message_ownership"))
	if err := tx.QueryRowContext(ctx, query, environmentID, correlationID).Scan(&observation.Email, &observation.SMS, &observation.Webhooks); err != nil {
		return observation, err
	}
	query = fmt.Sprintf(`INSERT INTO %s (ID, EnvironmentID, CorrelationID, Owner, Epoch, Expires, EmailSeen, SMSSeen, WebhookSeen) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, tenant("correlation_observations"))
	if _, err := tx.ExecContext(ctx, query, observation.ID, environmentID, correlationID, owner, epoch, observation.ExpiresAt, observation.Email, observation.SMS, observation.Webhooks); err != nil {
		return observation, err
	}
	if err := tx.Commit(); err != nil {
		return observation, err
	}
	return observation, nil
}

// GetCorrelationObservation rejects expired, differently scoped, and pre-restart observations.
func GetCorrelationObservation(ctx context.Context, environmentID, correlationID, owner, id string) (CorrelationObservation, error) {
	var observation CorrelationObservation
	epoch, err := observationEpoch()
	if err != nil {
		return observation, err
	}
	query := fmt.Sprintf(`SELECT ID, Expires, EmailSeen, SMSSeen, WebhookSeen FROM %s WHERE ID = ? AND EnvironmentID = ? AND CorrelationID = ? AND Owner = ? AND Epoch = ? AND Expires > ?`, tenant("correlation_observations"))
	err = db.QueryRowContext(ctx, query, id, environmentID, correlationID, owner, epoch, time.Now().UnixMilli()).Scan(&observation.ID, &observation.ExpiresAt, &observation.Email, &observation.SMS, &observation.Webhooks)
	if errors.Is(err, sql.ErrNoRows) {
		return observation, ErrObservationNotFound
	}
	return observation, err
}

// DeleteCorrelationObservation removes only the requesting principal's observation.
func DeleteCorrelationObservation(ctx context.Context, environmentID, correlationID, owner, id string) error {
	query := fmt.Sprintf(`DELETE FROM %s WHERE ID = ? AND EnvironmentID = ? AND CorrelationID = ? AND Owner = ?`, tenant("correlation_observations"))
	result, err := db.ExecContext(ctx, query, id, environmentID, correlationID, owner)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrObservationNotFound
	}
	return nil
}

// PruneCorrelationObservations bounds each cleanup transaction.
func PruneCorrelationObservations(ctx context.Context, now time.Time) error {
	query := fmt.Sprintf(`DELETE FROM %s WHERE ID IN (SELECT ID FROM %s WHERE Expires <= ? LIMIT ?)`, tenant("correlation_observations"), tenant("correlation_observations"))
	_, err := db.ExecContext(ctx, query, now.UnixMilli(), observationCleanupBatch)
	return err
}
