package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	standaloneMaildropKey = "standalone"
	maildropLeaseTTL      = 600 * time.Second
	// MaildropLeaseSkewMargin is the multi-node clock-skew tolerance for
	// reclaim and holder-currency checks. It matches the documented 5s NTP
	// interim operator bound for clustered POP3.
	MaildropLeaseSkewMargin = 5 * time.Second
	// maildropLeaseMutationBoundDefault caps lease-guarded delete so a hung
	// store cannot block QUIT UPDATE indefinitely (matches pop3LeaseCheckBound).
	maildropLeaseMutationBoundDefault = 5 * time.Second
)

// maildropLeaseMutationBound is the live deadline for DeleteMessagesForMaildropLease.
// Tests may shorten it; production keeps the default.
var maildropLeaseMutationBound = maildropLeaseMutationBoundDefault

// maildropReapCutoff is the ExpiresAt threshold for reclaim and peer
// exclusivity/pin guards: a lease is reaped only when ExpiresAt + margin <= now
// (ExpiresAt <= cutoff), so a peer whose clock is ahead by up to the margin
// cannot steal a still-live lease.
func maildropReapCutoff(now int64) int64 {
	return now - MaildropLeaseSkewMargin.Milliseconds()
}

// maildropHolderCutoff is the ExpiresAt threshold for holder currency and
// holder-token guards: the holder is current only while ExpiresAt > now + margin,
// so it fail-closes before a lagging peer becomes eligible to reclaim.
func maildropHolderCutoff(now int64) int64 {
	return now + MaildropLeaseSkewMargin.Milliseconds()
}

var (
	// ErrMaildropLocked means another POP3 TRANSACTION holds the exclusive maildrop lease.
	ErrMaildropLocked = errors.New("maildrop is locked by another POP3 transaction")
	// ErrMaildropPinned means a delete targeted IDs pinned by an active POP3 lease.
	ErrMaildropPinned = errors.New("messages are pinned by an active POP3 maildrop lease")
	// ErrMaildropLease means the caller’s lease token is missing, expired, or mismatched.
	ErrMaildropLease = errors.New("POP3 maildrop lease is invalid or expired")
	// ErrMaildropStorageAmbiguous means a lease-guarded batch aborted with an
	// outcome the client cannot treat as committed (timeout, truncated results,
	// or mid-statement inject). Callers must fail closed: no success, no
	// half-applied authority under the old token.
	ErrMaildropStorageAmbiguous = errors.New("maildrop storage batch response ambiguous")
)

// MaildropLeaseOpHook is an optional test inject point invoked at the start of
// acquire / release / current / delete-with-lease. Production leaves this nil.
// Returning a non-nil error makes the op fail closed without mutating lease
// state (simulates storage timeout / hung DB / mid-session storage failure).
// The ctx is the caller's deadline (e.g. pop3LeaseCheckBound); hooks may block
// until ctx.Done() to model a hung store that only fails when the client times out.
var MaildropLeaseOpHook func(ctx context.Context, op string) error

func invokeMaildropLeaseOpHook(ctx context.Context, op string) error {
	if h := MaildropLeaseOpHook; h != nil {
		if ctx == nil {
			ctx = context.Background()
		}
		return h(ctx, op)
	}
	return nil
}

// MaildropLeaseMutationHook is an optional test inject point for mid-statement /
// ambiguous batch abort after the lease/pin guard has succeeded. Production
// leaves this nil. Phase values:
//   - "delete-after-guard": lease/pin guard passed; no mailbox DELETE yet
//   - "delete-mid": after the first mailbox-table DELETE inside the TX/batch path
//   - "acquire-after-lease": lease row inserted; pins not yet written
//   - "rqlite-batch": immediately before a server-side rqliteBatch (delete/acquire)
//
// Returning a non-nil error aborts without treating the mutation as success
// (SQLite rolls back; rqlite callers must not accept truncated/ambiguous results).
var MaildropLeaseMutationHook func(phase string) error

func invokeMaildropLeaseMutationHook(phase string) error {
	if h := MaildropLeaseMutationHook; h != nil {
		return h(phase)
	}
	return nil
}

type pinConflictPolicy int

const (
	pinFail pinConflictPolicy = iota
	pinSkip
)

// AcquireStandaloneMaildropLease creates an exclusive lease for the standalone
// maildrop and pins the TRANSACTION snapshot IDs. SQLite uses a local
// transaction; standalone rqlite uses one atomic server-side batch with an
// explicit millisecond expiry (never trigger-local time). Does not hold a
// long-lived write transaction for the client session. Reclaim and currency
// comparisons apply MaildropLeaseSkewMargin so multi-node clocks within the
// documented 5s NTP bound cannot overlap holder-live and peer-reclaim windows.
func AcquireStandaloneMaildropLease(ctx context.Context, messageIDs []string) (string, error) {
	if err := invokeMaildropLeaseOpHook(ctx, "acquire"); err != nil {
		return "", err
	}
	token, err := newMaildropLeaseToken()
	if err != nil {
		return "", err
	}
	now := time.Now().UnixMilli()
	expires := now + maildropLeaseTTL.Milliseconds()
	switch sqlDriver {
	case "sqlite":
		reaped, err := acquireSQLiteStandaloneMaildropLease(ctx, messageIDs, token, now, expires)
		if err != nil {
			return "", err
		}
		notifyMaildropLeaseReaped(reaped)
		return token, nil
	case "rqlite":
		reaped, err := acquireRqliteStandaloneMaildropLease(ctx, messageIDs, token, now, expires)
		if err != nil {
			return "", err
		}
		notifyMaildropLeaseReaped(reaped)
		return token, nil
	default:
		return "", errors.New("maildrop lease requires sqlite or rqlite")
	}
}

func acquireSQLiteStandaloneMaildropLease(ctx context.Context, messageIDs []string, token string, now, expires int64) ([]string, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	reaped, err := reapExpiredMaildropLeases(ctx, tx, now)
	if err != nil {
		return nil, err
	}

	var existing string
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT Token FROM %s WHERE MaildropKey = ? AND ExpiresAt > ?`, tenant("standalone_maildrop_lease")), standaloneMaildropKey, maildropReapCutoff(now)).Scan(&existing)
	if err == nil {
		return nil, ErrMaildropLocked
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE MaildropKey = ?`, tenant("standalone_maildrop_lease_pins")), standaloneMaildropKey); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE MaildropKey = ?`, tenant("standalone_maildrop_lease")), standaloneMaildropKey); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`INSERT INTO %s (MaildropKey, Token, AcquiredAt, ExpiresAt) VALUES (?, ?, ?, ?)`, tenant("standalone_maildrop_lease")),
		standaloneMaildropKey, token, now, expires); err != nil {
		return nil, err
	}
	if err := invokeMaildropLeaseMutationHook("acquire-after-lease"); err != nil {
		return nil, err
	}
	for _, id := range messageIDs {
		if id == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`INSERT INTO %s (MaildropKey, MessageID) VALUES (?, ?)`, tenant("standalone_maildrop_lease_pins")),
			standaloneMaildropKey, id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return reaped, nil
}

// StandaloneMaildropLeaseCurrent reports whether token is still the active,
// unexpired standalone maildrop lease in shared storage. POP3 write fencing
// uses this so a holder in another OS process can fail closed after remote
// reclaim without relying on process-local MaildropLeaseReapedFunc.
func StandaloneMaildropLeaseCurrent(ctx context.Context, token string) (bool, error) {
	if token == "" {
		return false, nil
	}
	if err := invokeMaildropLeaseOpHook(ctx, "current"); err != nil {
		return false, err
	}
	if db == nil {
		return false, errors.New("database not initialized")
	}
	now := time.Now().UnixMilli()
	// float64: rqlite JSON numeric columns do not scan into int64.
	var expires float64
	err := db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT ExpiresAt FROM %s WHERE Token = ? AND MaildropKey = ?`,
		tenant("standalone_maildrop_lease")), token, standaloneMaildropKey).Scan(&expires)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return int64(expires) > maildropHolderCutoff(now), nil
}

// ReleaseStandaloneMaildropLease drops the lease and pins for the given token.
func ReleaseStandaloneMaildropLease(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	if err := invokeMaildropLeaseOpHook(ctx, "release"); err != nil {
		return err
	}
	switch sqlDriver {
	case "sqlite":
		return releaseSQLiteStandaloneMaildropLease(ctx, token)
	case "rqlite":
		return releaseRqliteStandaloneMaildropLease(ctx, token)
	default:
		return nil
	}
}

func releaseSQLiteStandaloneMaildropLease(ctx context.Context, token string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var key string
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT MaildropKey FROM %s WHERE Token = ?`, tenant("standalone_maildrop_lease")), token).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE MaildropKey = ?`, tenant("standalone_maildrop_lease_pins")), key); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE MaildropKey = ?`, tenant("standalone_maildrop_lease")), key); err != nil {
		return err
	}
	return tx.Commit()
}

func newMaildropLeaseToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func reapExpiredMaildropLeases(ctx context.Context, tx *sql.Tx, now int64) ([]string, error) {
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`SELECT MaildropKey, Token FROM %s WHERE ExpiresAt <= ?`, tenant("standalone_maildrop_lease")), maildropReapCutoff(now))
	if err != nil {
		return nil, err
	}
	var keys, tokens []string
	for rows.Next() {
		var key, token string
		if err := rows.Scan(&key, &token); err != nil {
			_ = rows.Close()
			return nil, err
		}
		keys = append(keys, key)
		tokens = append(tokens, token)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for _, key := range keys {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE MaildropKey = ?`, tenant("standalone_maildrop_lease_pins")), key); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE MaildropKey = ?`, tenant("standalone_maildrop_lease")), key); err != nil {
			return nil, err
		}
	}
	return tokens, nil
}

func assertActiveMaildropLease(ctx context.Context, tx *sql.Tx, token string, now int64) error {
	// float64: rqlite JSON numeric columns do not scan into int64.
	var expires float64
	err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT ExpiresAt FROM %s WHERE Token = ? AND MaildropKey = ?`, tenant("standalone_maildrop_lease")), token, standaloneMaildropKey).Scan(&expires)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && int64(expires) <= maildropHolderCutoff(now)) {
		return ErrMaildropLease
	}
	return err
}

func assertNoActiveMaildropLease(ctx context.Context, tx *sql.Tx, now int64) error {
	var token string
	err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT Token FROM %s WHERE MaildropKey = ? AND ExpiresAt > ?`, tenant("standalone_maildrop_lease")), standaloneMaildropKey, maildropReapCutoff(now)).Scan(&token)
	if err == nil {
		return ErrMaildropPinned
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

func pinnedMessageIDs(ctx context.Context, tx *sql.Tx, ids []string, now int64) (map[string]struct{}, error) {
	pinned := map[string]struct{}{}
	if sqlDriver != "sqlite" || len(ids) == 0 {
		return pinned, nil
	}
	args := make([]any, 0, len(ids)+2)
	args = append(args, standaloneMaildropKey, maildropReapCutoff(now))
	for _, id := range ids {
		args = append(args, id)
	}
	query := fmt.Sprintf(`SELECT p.MessageID FROM %s p
		INNER JOIN %s l ON l.MaildropKey = p.MaildropKey
		WHERE p.MaildropKey = ? AND l.ExpiresAt > ? AND p.MessageID IN (?%s)`,
		tenant("standalone_maildrop_lease_pins"), tenant("standalone_maildrop_lease"), strings.Repeat(",?", len(ids)-1))
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		pinned[id] = struct{}{}
	}
	return pinned, rows.Err()
}

func applyPinPolicy(ctx context.Context, tx *sql.Tx, ids []string, policy pinConflictPolicy, leaseToken string, now int64) ([]string, error) {
	if sqlDriver != "sqlite" {
		return ids, nil
	}
	if leaseToken != "" {
		if err := assertActiveMaildropLease(ctx, tx, leaseToken, now); err != nil {
			return nil, err
		}
		return ids, nil
	}
	if policy == pinFail {
		if len(ids) == 0 {
			return ids, nil
		}
		pinned, err := pinnedMessageIDs(ctx, tx, ids, now)
		if err != nil {
			return nil, err
		}
		if len(pinned) > 0 {
			return nil, ErrMaildropPinned
		}
		return ids, nil
	}
	// pinSkip: retention/auto-prune defers pinned IDs.
	pinned, err := pinnedMessageIDs(ctx, tx, ids, now)
	if err != nil {
		return nil, err
	}
	if len(pinned) == 0 {
		return ids, nil
	}
	kept := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, ok := pinned[id]; !ok {
			kept = append(kept, id)
		}
	}
	return kept, nil
}
