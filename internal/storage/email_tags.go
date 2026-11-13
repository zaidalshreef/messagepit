package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/scopedevents"
)

const (
	maxEmailTagRunes = 1000
	maxEmailTagBytes = 4000
	maxEmailTags     = 20
	maxEmailTagTotal = 16000
)

var (
	ErrInvalidEmailTag = errors.New("invalid email tag")
	ErrEmailTagLimit   = errors.New("email tag limit reached")
)

// ValidEmailTag preserves literal names while bounding stored and displayed data.
func ValidEmailTag(tag string) bool {
	return len(tag) > 0 && len(tag) <= maxEmailTagBytes && utf8.ValidString(tag) &&
		utf8.RuneCountInString(tag) <= maxEmailTagRunes && strings.TrimSpace(tag) != "" &&
		!strings.ContainsFunc(tag, unicode.IsControl)
}

func emailTagScope(environmentID string) string {
	if environmentID == LegacyEnvironmentID {
		return ""
	}
	return environmentID
}

// ChangeEnvironmentEmailTag changes one tag and returns the current list.
// The write and the final permission check share a SQLite transaction.
func ChangeEnvironmentEmailTag(ctx context.Context, environmentID, id, tag string, add bool) ([]string, error) {
	if environmentID == "" || id == "" || id == "latest" {
		return nil, ErrRecordNotFound
	}
	if !ValidEmailTag(tag) {
		return nil, ErrInvalidEmailTag
	}
	var tags []string
	var outcome error
	changed := false
	err := withEnvironmentWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
		// Acquire the SQLite writer lock before reading ownership or tags. No
		// rows are changed and no row triggers fire for this statement.
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+tenant("message_tags")+` WHERE 0`); err != nil {
			return err
		}
		var owned bool
		query := fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s AS m WHERE m.ID = ? AND %s)`, tenant("mailbox"), ownershipPredicate("m.ID"))
		if err := tx.QueryRowContext(ctx, query, id, "email", LegacyEnvironmentID, environmentID).Scan(&owned); err != nil {
			return err
		}
		if !owned {
			outcome = ErrRecordNotFound
			return nil
		}
		var err error
		tags, err = getMessageTags(ctx, tx, id)
		if err != nil {
			outcome = err
			return nil
		}
		scope := emailTagScope(environmentID)
		comparison := `Name = ? COLLATE BINARY`
		if scope == "" {
			comparison = `Name = ? COLLATE NOCASE`
		} else {
			comparison = `EnvironmentID <> '' AND ` + comparison
		}
		lookup := fmt.Sprintf(`SELECT ID FROM %s WHERE EnvironmentID = ? AND %s`, tenant("tags"), comparison)
		var tagID int64
		err = tx.QueryRowContext(ctx, lookup, scope, tag).Scan(&tagID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if !add {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			result, err := tx.ExecContext(ctx, `DELETE FROM `+tenant("message_tags")+` WHERE ID = ? AND TagID = ?`, id, tagID)
			if err != nil {
				return err
			}
			count, err := result.RowsAffected()
			if err != nil {
				return err
			}
			changed = count > 0
			if changed {
				_, err = tx.ExecContext(ctx, `DELETE FROM `+tenant("tags")+` WHERE ID = ? AND NOT EXISTS (SELECT 1 FROM `+tenant("message_tags")+` WHERE TagID = ?)`, tagID, tagID)
				if err != nil {
					return err
				}
			}
		} else {
			if err == nil {
				var linked bool
				if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+tenant("message_tags")+` WHERE ID = ? AND TagID = ?)`, id, tagID).Scan(&linked); err != nil {
					return err
				}
				if linked {
					return nil
				}
			}
			bytes := len(tag)
			for _, existing := range tags {
				bytes += len(existing)
			}
			if len(tags) >= maxEmailTags || bytes > maxEmailTagTotal {
				outcome = ErrEmailTagLimit
				return nil
			}
			if errors.Is(err, sql.ErrNoRows) {
				if _, err := tx.ExecContext(ctx, `INSERT INTO `+tenant("tags")+` (Name, EnvironmentID) VALUES (?, ?)`, tag, scope); err != nil {
					return err
				}
				if err := tx.QueryRowContext(ctx, lookup, scope, tag).Scan(&tagID); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO `+tenant("message_tags")+` (ID, TagID) VALUES (?, ?)`, id, tagID); err != nil {
				return err
			}
			changed = true
		}
		tags, err = getMessageTags(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	if outcome != nil {
		return nil, outcome
	}
	if changed {
		scopedevents.Notify(environmentID)
	}
	return tags, nil
}
