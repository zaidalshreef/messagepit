package storage

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rqlite/gorqlite"
)

const maxRqliteSearchDeleteMessages = 1000
const rqliteSearchLimitFailure = "CHECK constraint failed: messagepit_search_delete_limit"

// ErrSearchDeleteTooLarge reports that a search exceeds the atomic rqlite limit.
var ErrSearchDeleteTooLarge = fmt.Errorf("search matches more than %d messages; narrow the search", maxRqliteSearchDeleteMessages)

// deleteRqliteMessages uses one server-side batch because the driver's
// database/sql transaction methods do not commit or roll back anything.
// leaseToken non-empty asserts the POP3 holder; empty applies pinFail.
func deleteRqliteMessages(ctx context.Context, ids []string, leaseToken string) ([]string, uint64, error) {
	placeholders := "?" + strings.Repeat(",?", len(ids)-1)
	mailbox := tenant("mailbox")
	data := tenant("mailbox_data")
	links := tenant("message_tags")
	tags := tenant("tags")
	selected := fmt.Sprintf(`SELECT ID FROM %s WHERE ID IN (%s)`, mailbox, placeholders)
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	now := time.Now().UnixMilli()
	// SQLite's RAISE is available only in triggers. Invalid JSON makes the
	// transaction fail if data cannot be scanned like the SQLite path.
	validateSizes := fmt.Sprintf(`SELECT CASE WHEN EXISTS (
		SELECT 1 FROM %s WHERE ID IN (%s) AND (Size IS NULL OR typeof(Size) NOT IN ('integer', 'real'))
	) THEN json('invalid message size') ELSE 1 END`, mailbox, placeholders)
	// changes() still refers to the preceding mailbox DELETE across this SELECT.
	validateTags := fmt.Sprintf(`SELECT CASE WHEN changes() > 0 AND EXISTS (
		SELECT 1 FROM %s WHERE Name IS NULL
	) THEN json('invalid tag data') ELSE 1 END`, tags)

	statements := make([]gorqlite.ParameterizedStatement, 0, 9)
	guardIndex := -1
	var guardSentinel error
	if leaseToken != "" {
		guardIndex = len(statements)
		guardSentinel = ErrMaildropLease
		statements = append(statements, rqliteLeaseTokenGuard(leaseToken, now))
	} else {
		guardIndex = len(statements)
		guardSentinel = ErrMaildropPinned
		statements = append(statements, rqlitePinnedIDsGuard(ids, now))
	}
	statements = append(statements, []gorqlite.ParameterizedStatement{
		{Query: fmt.Sprintf(`SELECT ID, Size FROM %s WHERE ID IN (%s)`, mailbox, placeholders), Arguments: args},
		{Query: fmt.Sprintf(`DELETE FROM %s WHERE ID IN (%s)`, data, selected), Arguments: args},
		{Query: fmt.Sprintf(`DELETE FROM %s WHERE ID IN (%s)`, links, selected), Arguments: args},
		{Query: validateSizes, Arguments: args},
		{Query: fmt.Sprintf(`DELETE FROM %s WHERE ID IN (%s)`, mailbox, placeholders), Arguments: args},
		{Query: validateTags},
		{Query: fmt.Sprintf(`DELETE FROM %s WHERE changes() > 0 AND NOT EXISTS (SELECT 1 FROM %s WHERE %s.TagID = %s.ID)`, tags, links, links, tags)},
	}...)
	selectIndex := guardIndex + 1

	results, err := rqliteBatch(ctx, statements)
	if err != nil {
		if classified := classifyRqliteMaildropGuard(results, guardIndex, guardSentinel, err); !errors.Is(classified, err) {
			return nil, 0, classified
		}
		if (len(results) > selectIndex+3 && results[selectIndex+3].Err != nil) || (len(results) > selectIndex+5 && results[selectIndex+5].Err != nil) {
			return nil, 0, fmt.Errorf("validate selected message or tag data: %w", err)
		}
		return nil, 0, classifyRqliteMaildropBatchAmbiguous(results, len(statements), err)
	}
	if err := classifyRqliteMaildropBatchAmbiguous(results, len(statements), nil); err != nil {
		return nil, 0, err
	}
	if results[selectIndex].Query == nil {
		return nil, 0, fmt.Errorf("%w: missing deletion select result", ErrMaildropStorageAmbiguous)
	}
	return rqliteDeletedMessages(results[selectIndex].Query)
}

// deleteRqliteSelectedMessages freezes selected IDs in the server-side batch,
// because the rqlite database/sql driver's transaction methods are no-ops.
// pinFail rejects when any selected ID is leased; pinSkip drops those IDs first.
func deleteRqliteSelectedMessages(ctx context.Context, selection string, args []any, maximum int, policy pinConflictPolicy) ([]string, uint64, error) {
	const selected = `temp.__messagepit_delete_candidates`
	mailbox, data := tenant("mailbox"), tenant("mailbox_data")
	links, tags := tenant("message_tags"), tenant("tags")
	selectedIDs := `SELECT ID FROM ` + selected
	now := time.Now().UnixMilli()
	validateSizes := fmt.Sprintf(`SELECT CASE WHEN EXISTS (
		SELECT 1 FROM %s WHERE ID IN (%s) AND (Size IS NULL OR typeof(Size) NOT IN ('integer', 'real'))
	) THEN json('invalid message size') ELSE 1 END`, mailbox, selectedIDs)
	validateTags := fmt.Sprintf(`SELECT CASE WHEN changes() > 0 AND EXISTS (
		SELECT 1 FROM %s WHERE Name IS NULL
	) THEN json('invalid tag data') ELSE 1 END`, tags)
	statements := []gorqlite.ParameterizedStatement{
		{Query: `CREATE TEMP TABLE __messagepit_delete_candidates (ID TEXT PRIMARY KEY)`},
		{Query: `INSERT INTO ` + selected + ` (ID) ` + selection, Arguments: args},
	}
	limitIndex := -1
	if maximum > 0 {
		statements = append(statements, gorqlite.ParameterizedStatement{Query: `CREATE TEMP TABLE __messagepit_search_limit (
			Exceeded INTEGER CONSTRAINT messagepit_search_delete_limit CHECK (Exceeded = 0)
		)`})
		limitIndex = len(statements)
		statements = append(statements, gorqlite.ParameterizedStatement{
			Query:     `INSERT INTO temp.__messagepit_search_limit (Exceeded) SELECT 1 WHERE (SELECT COUNT(*) FROM ` + selected + `) > ?`,
			Arguments: []any{maximum},
		}, gorqlite.ParameterizedStatement{Query: `DROP TABLE temp.__messagepit_search_limit`})
		// The previous search path scanned every matching summary before deleting.
		// Validate those same fields inside the batch, before any mutation.
		statements = append(statements,
			gorqlite.ParameterizedStatement{Query: fmt.Sprintf(`SELECT CASE WHEN EXISTS (
				SELECT 1 FROM %s WHERE ID IN (%s) AND (
					typeof(Created) NOT IN ('integer', 'real') OR
					typeof(Attachments) != 'integer' OR typeof(Read) != 'integer' OR Metadata IS NULL
				)
			) THEN json('invalid message summary') ELSE 1 END`, mailbox, selectedIDs)},
			gorqlite.ParameterizedStatement{Query: fmt.Sprintf(`SELECT SUM(length(json(Metadata))) FROM %s WHERE ID IN (%s)`, mailbox, selectedIDs)},
		)
	}
	pinGuardIndex := -1
	switch policy {
	case pinSkip:
		statements = append(statements, rqliteSkipPinnedFromTemp(selected, now))
	default:
		pinGuardIndex = len(statements)
		statements = append(statements, gorqlite.ParameterizedStatement{
			Query: fmt.Sprintf(`SELECT CASE WHEN EXISTS (
				SELECT 1 FROM %s p
				INNER JOIN %s l ON l.MaildropKey = p.MaildropKey
				WHERE p.MaildropKey = ? AND l.ExpiresAt > ? AND p.MessageID IN (%s)
			) THEN json('%s') ELSE 1 END`,
				tenant("standalone_maildrop_lease_pins"), tenant("standalone_maildrop_lease"), selectedIDs, rqliteMaildropGuardPinned),
			Arguments: []any{standaloneMaildropKey, maildropReapCutoff(now)},
		})
	}
	selectedIndex := len(statements)
	statements = append(statements, []gorqlite.ParameterizedStatement{
		{Query: fmt.Sprintf(`SELECT ID, Size FROM %s WHERE ID IN (%s)`, mailbox, selectedIDs)},
		{Query: validateSizes},
		{Query: fmt.Sprintf(`DELETE FROM %s WHERE ID IN (%s)`, data, selectedIDs)},
		{Query: fmt.Sprintf(`DELETE FROM %s WHERE ID IN (%s)`, links, selectedIDs)},
		{Query: fmt.Sprintf(`DELETE FROM %s WHERE ID IN (%s)`, mailbox, selectedIDs)},
		{Query: validateTags},
		{Query: fmt.Sprintf(`DELETE FROM %s WHERE changes() > 0 AND NOT EXISTS (SELECT 1 FROM %s WHERE %s.TagID = %s.ID)`, tags, links, links, tags)},
		{Query: `DROP TABLE ` + selected},
	}...)
	results, err := rqliteBatch(ctx, statements)
	if err != nil {
		if classified := classifyRqliteMaildropGuard(results, pinGuardIndex, ErrMaildropPinned, err); !errors.Is(classified, err) {
			return nil, 0, classified
		}
		return nil, 0, classifyRqliteSearchDeleteError(results, limitIndex, err)
	}
	if len(results) != len(statements) || results[selectedIndex].Query == nil {
		return nil, 0, errors.New("invalid rqlite selected deletion response")
	}
	return rqliteDeletedMessages(results[selectedIndex].Query)
}

func classifyRqliteSearchDeleteError(results []gorqlite.RequestResult, limitIndex int, err error) error {
	statementErrors, ok := err.(gorqlite.StatementErrors)
	if ok && len(statementErrors) == 1 && limitIndex >= 0 && limitIndex < len(results) {
		guardErr := results[limitIndex].Err
		if guardErr != nil && guardErr.Error() == rqliteSearchLimitFailure && errors.Is(statementErrors[0], guardErr) {
			return ErrSearchDeleteTooLarge
		}
	}
	return err
}

func rqliteDeletedMessages(query *gorqlite.QueryResult) ([]string, uint64, error) {
	var deleted []string
	var totalSize uint64
	for query.Next() {
		var id string
		var size float64
		if err := query.Scan(&id, &size); err != nil {
			return nil, 0, err
		}
		deleted = append(deleted, id)
		totalSize += uint64(size)
	}
	return deleted, totalSize, nil
}

func deleteAllRqliteMessages(ctx context.Context) (int, error) {
	now := time.Now().UnixMilli()
	guard, _ := rqliteActiveLeaseGuard(now)
	statements := []gorqlite.ParameterizedStatement{guard}
	guardIndex := 0
	statements = append(statements, gorqlite.ParameterizedStatement{Query: fmt.Sprintf(`SELECT COUNT(*) FROM %s`, tenant("mailbox"))})
	countIndex := 1
	for _, table := range []string{"mailbox", "mailbox_data", "tags", "message_tags"} {
		statements = append(statements, gorqlite.ParameterizedStatement{Query: fmt.Sprintf(`DELETE FROM %s`, tenant(table))})
	}
	results, err := rqliteBatch(ctx, statements)
	if err != nil {
		return 0, classifyRqliteMaildropGuard(results, guardIndex, ErrMaildropPinned, err)
	}
	if len(results) != len(statements) || results[countIndex].Query == nil {
		return 0, errors.New("invalid rqlite delete-all response")
	}
	for _, result := range results[countIndex+1:] {
		if result.Write == nil {
			return 0, errors.New("invalid rqlite delete-all response")
		}
	}
	query := results[countIndex].Query
	if !query.Next() {
		return 0, errors.New("missing rqlite delete-all count")
	}
	var total int
	if err := query.Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}
