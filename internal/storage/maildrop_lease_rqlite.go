package storage

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/rqlite/gorqlite"
)

const (
	rqliteMaildropGuardLocked = "maildrop locked"
	rqliteMaildropGuardPinned = "maildrop pinned"
	rqliteMaildropGuardLease  = "maildrop lease"
)

// acquireRqliteStandaloneMaildropLease uses one server-side batch. Expiry and
// reclaim compare against the caller-supplied millisecond timestamp — never a
// trigger-local clock — because rqlite does not rewrite nondeterministic time
// inside triggers across nodes.
func acquireRqliteStandaloneMaildropLease(ctx context.Context, messageIDs []string, token string, now, expires int64) ([]string, error) {
	lease, pins := tenant("standalone_maildrop_lease"), tenant("standalone_maildrop_lease_pins")
	// Best-effort token list for in-process write-fence notification. The
	// following batch still performs the atomic delete+acquire.
	reapAt := maildropReapCutoff(now)
	reaped, err := listExpiredRqliteMaildropLeaseTokens(ctx, now)
	if err != nil {
		return nil, err
	}
	statements := []gorqlite.ParameterizedStatement{
		{Query: fmt.Sprintf(`DELETE FROM %s WHERE MaildropKey IN (SELECT MaildropKey FROM %s WHERE ExpiresAt <= ?)`, pins, lease), Arguments: []any{reapAt}},
		{Query: fmt.Sprintf(`DELETE FROM %s WHERE ExpiresAt <= ?`, lease), Arguments: []any{reapAt}},
	}
	guardIndex := len(statements)
	statements = append(statements, gorqlite.ParameterizedStatement{
		Query: fmt.Sprintf(
			`SELECT CASE WHEN EXISTS(SELECT 1 FROM %s WHERE MaildropKey = ? AND ExpiresAt > ?) THEN json('%s') ELSE 1 END`,
			lease, rqliteMaildropGuardLocked),
		Arguments: []any{standaloneMaildropKey, reapAt},
	})
	statements = append(statements,
		gorqlite.ParameterizedStatement{Query: fmt.Sprintf(`DELETE FROM %s WHERE MaildropKey = ?`, pins), Arguments: []any{standaloneMaildropKey}},
		gorqlite.ParameterizedStatement{Query: fmt.Sprintf(`DELETE FROM %s WHERE MaildropKey = ?`, lease), Arguments: []any{standaloneMaildropKey}},
		gorqlite.ParameterizedStatement{
			Query:     fmt.Sprintf(`INSERT INTO %s (MaildropKey, Token, AcquiredAt, ExpiresAt) VALUES (?, ?, ?, ?)`, lease),
			Arguments: []any{standaloneMaildropKey, token, now, expires},
		},
	)
	for _, id := range messageIDs {
		if id == "" {
			continue
		}
		statements = append(statements, gorqlite.ParameterizedStatement{
			Query:     fmt.Sprintf(`INSERT INTO %s (MaildropKey, MessageID) VALUES (?, ?)`, pins),
			Arguments: []any{standaloneMaildropKey, id},
		})
	}
	results, err := rqliteBatch(ctx, statements)
	if err != nil {
		if classified := classifyRqliteMaildropGuard(results, guardIndex, ErrMaildropLocked, err); !errors.Is(classified, err) {
			return nil, classified
		}
		return nil, classifyRqliteMaildropBatchAmbiguous(results, len(statements), err)
	}
	if err := classifyRqliteMaildropBatchAmbiguous(results, len(statements), nil); err != nil {
		return nil, err
	}
	return reaped, nil
}

func listExpiredRqliteMaildropLeaseTokens(ctx context.Context, now int64) ([]string, error) {
	lease := tenant("standalone_maildrop_lease")
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`SELECT Token FROM %s WHERE ExpiresAt <= ?`, lease), maildropReapCutoff(now))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var tokens []string
	for rows.Next() {
		var token string
		if err := rows.Scan(&token); err != nil {
			return nil, err
		}
		tokens = append(tokens, token)
	}
	return tokens, rows.Err()
}

func releaseRqliteStandaloneMaildropLease(ctx context.Context, token string) error {
	lease, pins := tenant("standalone_maildrop_lease"), tenant("standalone_maildrop_lease_pins")
	statements := []gorqlite.ParameterizedStatement{
		{Query: fmt.Sprintf(`DELETE FROM %s WHERE MaildropKey IN (SELECT MaildropKey FROM %s WHERE Token = ?)`, pins, lease), Arguments: []any{token}},
		{Query: fmt.Sprintf(`DELETE FROM %s WHERE Token = ?`, lease), Arguments: []any{token}},
	}
	results, err := rqliteBatch(ctx, statements)
	if err != nil {
		return err
	}
	if len(results) != len(statements) {
		return errors.New("invalid rqlite maildrop lease release response")
	}
	return nil
}

func rqliteActiveLeaseGuard(now int64) (gorqlite.ParameterizedStatement, int) {
	return gorqlite.ParameterizedStatement{
		Query: fmt.Sprintf(
			`SELECT CASE WHEN EXISTS(SELECT 1 FROM %s WHERE MaildropKey = ? AND ExpiresAt > ?) THEN json('%s') ELSE 1 END`,
			tenant("standalone_maildrop_lease"), rqliteMaildropGuardPinned),
		Arguments: []any{standaloneMaildropKey, maildropReapCutoff(now)},
	}, 0
}

func rqlitePinnedIDsGuard(ids []string, now int64) gorqlite.ParameterizedStatement {
	placeholders := "?" + strings.Repeat(",?", len(ids)-1)
	args := make([]any, 0, len(ids)+2)
	args = append(args, standaloneMaildropKey, maildropReapCutoff(now))
	for _, id := range ids {
		args = append(args, id)
	}
	return gorqlite.ParameterizedStatement{
		Query: fmt.Sprintf(`SELECT CASE WHEN EXISTS (
			SELECT 1 FROM %s p
			INNER JOIN %s l ON l.MaildropKey = p.MaildropKey
			WHERE p.MaildropKey = ? AND l.ExpiresAt > ? AND p.MessageID IN (%s)
		) THEN json('%s') ELSE 1 END`,
			tenant("standalone_maildrop_lease_pins"), tenant("standalone_maildrop_lease"), placeholders, rqliteMaildropGuardPinned),
		Arguments: args,
	}
}

func rqliteLeaseTokenGuard(token string, now int64) gorqlite.ParameterizedStatement {
	return gorqlite.ParameterizedStatement{
		Query: fmt.Sprintf(
			`SELECT CASE WHEN EXISTS(SELECT 1 FROM %s WHERE Token = ? AND MaildropKey = ? AND ExpiresAt > ?) THEN 1 ELSE json('%s') END`,
			tenant("standalone_maildrop_lease"), rqliteMaildropGuardLease),
		Arguments: []any{token, standaloneMaildropKey, maildropHolderCutoff(now)},
	}
}

func rqliteSkipPinnedFromTemp(selected string, now int64) gorqlite.ParameterizedStatement {
	return gorqlite.ParameterizedStatement{
		Query: fmt.Sprintf(`DELETE FROM %s WHERE ID IN (
			SELECT p.MessageID FROM %s p
			INNER JOIN %s l ON l.MaildropKey = p.MaildropKey
			WHERE p.MaildropKey = ? AND l.ExpiresAt > ?
		)`, selected, tenant("standalone_maildrop_lease_pins"), tenant("standalone_maildrop_lease")),
		Arguments: []any{standaloneMaildropKey, maildropReapCutoff(now)},
	}
}

func classifyRqliteMaildropGuard(results []gorqlite.RequestResult, guardIndex int, sentinel, err error) error {
	if guardIndex < 0 || guardIndex >= len(results) || results[guardIndex].Err == nil {
		return err
	}
	guardErr := results[guardIndex].Err
	// gorqlite transport failures (deadline, connection reset) return a single
	// synthetic result whose Err is the transport error itself — not a statement
	// guard. Keep the transport err so callers classify as ambiguous/fail-closed
	// instead of a false lease/pin/locked sentinel.
	if len(results) == 1 && errors.Is(err, guardErr) {
		if _, ok := err.(gorqlite.StatementErrors); !ok {
			return err
		}
	}
	statementErrors, ok := err.(gorqlite.StatementErrors)
	if ok && len(statementErrors) == 1 && errors.Is(statementErrors[0], guardErr) {
		return sentinel
	}
	if errors.Is(err, guardErr) {
		return sentinel
	}
	return err
}

// classifyRqliteMaildropBatchAmbiguous fail-closes when the client cannot trust
// whether a lease-guarded rqlite batch committed: truncated/empty results with
// a transport error, or a success-shaped reply whose result count mismatches.
func classifyRqliteMaildropBatchAmbiguous(results []gorqlite.RequestResult, want int, err error) error {
	if err != nil {
		if len(results) == 0 || len(results) != want {
			return fmt.Errorf("%w: %v", ErrMaildropStorageAmbiguous, err)
		}
		return err
	}
	if len(results) != want {
		return fmt.Errorf("%w: got %d results want %d", ErrMaildropStorageAmbiguous, len(results), want)
	}
	return nil
}

// maildropGuardSentinel maps a known json(...) guard payload to its Go error.
// Used by always-on classification tests; live batches use statement index.
func maildropGuardSentinel(payload string) error {
	switch payload {
	case rqliteMaildropGuardLocked:
		return ErrMaildropLocked
	case rqliteMaildropGuardPinned:
		return ErrMaildropPinned
	case rqliteMaildropGuardLease:
		return ErrMaildropLease
	default:
		return nil
	}
}
