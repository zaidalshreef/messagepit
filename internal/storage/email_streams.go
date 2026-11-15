package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
)

const (
	DefaultEmailStream = "outbound"
	MaxEmailStreams    = 10
)

var (
	ErrInvalidEmailStream      = errors.New("invalid email stream")
	ErrEmailStreamNotFound     = errors.New("email stream not found")
	ErrEmailStreamConflict     = errors.New("email stream already exists or has changed")
	ErrEmailStreamLimit        = errors.New("email stream limit reached")
	ErrEmailStreamDefault      = errors.New("default email stream cannot be archived")
	ErrEmailStreamsUnavailable = errors.New("email streams require a SQLite workspace")
)

// EmailStream is a local outgoing-email group within one environment.
type EmailStream struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Revision    int64      `json:"revision"`
	Archived    bool       `json:"archived"`
	Created     time.Time  `json:"created_at"`
	Updated     time.Time  `json:"updated_at"`
	ArchivedAt  *time.Time `json:"archived_at,omitempty"`
}

// ValidEmailStreamID uses a URL-safe local subset of client stream identifiers.
func ValidEmailStreamID(id string) bool {
	if len(id) < 1 || len(id) > 30 || !asciiStreamLetter(id[0]) {
		return false
	}
	for i := 1; i < len(id); i++ {
		c := id[i]
		if !asciiStreamLetter(c) && !(c >= '0' && c <= '9') && c != '-' && c != '_' && c != '.' {
			return false
		}
	}
	return true
}

func asciiStreamLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func validEmailStreamFields(stream EmailStream) bool {
	if !ValidEmailStreamID(stream.ID) || stream.Name == "" || len(stream.Name) > 200 || len(stream.Description) > 1000 ||
		!utf8.ValidString(stream.Name) || !utf8.ValidString(stream.Description) || strings.TrimSpace(stream.Name) != stream.Name {
		return false
	}
	if strings.ContainsFunc(stream.Name, unicode.IsControl) || strings.ContainsFunc(stream.Description, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
	}) {
		return false
	}
	return true
}

func emailStreamsAvailable() bool {
	return config.WorkspaceEnabled() && sqlDriver == "sqlite" && db != nil
}

type emailStreamScanner interface{ Scan(...any) error }

func scanEmailStream(row emailStreamScanner) (EmailStream, error) {
	var stream EmailStream
	var created, updated, archived int64
	var archivedAt sql.NullInt64
	if err := row.Scan(&stream.ID, &stream.Name, &stream.Description, &stream.Revision, &created, &updated, &archived, &archivedAt); err != nil {
		return EmailStream{}, err
	}
	if !validEmailStreamFields(stream) || stream.Revision < 1 || stream.Revision >= 1<<52 || created < 0 || updated < created || archived < 0 || archived > 1 || stream.ID == DefaultEmailStream && archived != 0 || archivedAt.Valid && (archived == 0 || archivedAt.Int64 < created || archivedAt.Int64 > updated) {
		return EmailStream{}, errors.New("unreadable email stream")
	}
	stream.Archived = archived == 1
	stream.Created, stream.Updated = time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC()
	if archivedAt.Valid {
		value := time.UnixMilli(archivedAt.Int64).UTC()
		stream.ArchivedAt = &value
	}
	return stream, nil
}

// ListEmailStreams requires the caller to authorize and recheck reads.
func ListEmailStreams(ctx context.Context, environmentID string) ([]EmailStream, error) {
	if !emailStreamsAvailable() {
		return nil, ErrEmailStreamsUnavailable
	}
	if environmentID == "" {
		return nil, ErrEnvironmentNotFound
	}
	rows, err := db.QueryContext(ctx, `SELECT ID, Name, Description, Revision, Created, Updated, Archived, ArchivedAt FROM `+tenant("email_streams")+` WHERE EnvironmentID = ? ORDER BY CASE WHEN ID = 'outbound' THEN 0 ELSE 1 END, ID LIMIT ?`, environmentID, MaxEmailStreams+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []EmailStream{}
	for rows.Next() {
		item, err := scanEmailStream(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(items) > MaxEmailStreams || len(items) > 0 && items[0].ID != DefaultEmailStream {
		return nil, errors.New("unreadable email streams")
	}
	if len(items) == 0 {
		return nil, ErrEnvironmentNotFound
	}
	return items, ctx.Err()
}

// GetEmailStream requires the caller to authorize and recheck reads.
func GetEmailStream(ctx context.Context, environmentID, id string) (EmailStream, error) {
	if !emailStreamsAvailable() {
		return EmailStream{}, ErrEmailStreamsUnavailable
	}
	if environmentID == "" || !ValidEmailStreamID(id) {
		return EmailStream{}, ErrEmailStreamNotFound
	}
	item, err := scanEmailStream(db.QueryRowContext(ctx, `SELECT ID, Name, Description, Revision, Created, Updated, Archived, ArchivedAt FROM `+tenant("email_streams")+` WHERE EnvironmentID = ? AND ID = ?`, environmentID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return EmailStream{}, ErrEmailStreamNotFound
	}
	return item, err
}

// CreateEmailStream rechecks write access in the stream transaction.
func CreateEmailStream(ctx context.Context, environmentID string, input EmailStream) (EmailStream, error) {
	if !emailStreamsAvailable() {
		return EmailStream{}, ErrEmailStreamsUnavailable
	}
	if environmentID == "" || !validEmailStreamFields(input) || input.Archived {
		return EmailStream{}, ErrInvalidEmailStream
	}
	input.Revision, input.Created = 1, time.Now().UTC().Truncate(time.Millisecond)
	input.Updated = input.Created
	input.ArchivedAt = nil
	var outcome error
	err := withEnvironmentWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+tenant("email_streams")+` WHERE 0`); err != nil {
			return err
		}
		if err := checkEnvironmentWriter(ctx, tx, environmentID); err != nil {
			return err
		}
		var count int
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(MAX(ID = ?), 0) FROM `+tenant("email_streams")+` WHERE EnvironmentID = ?`, input.ID, environmentID).Scan(&count, &exists); err != nil {
			return err
		}
		if exists {
			outcome = ErrEmailStreamConflict
			return nil
		}
		if count >= MaxEmailStreams {
			outcome = ErrEmailStreamLimit
			return nil
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO `+tenant("email_streams")+` (EnvironmentID, ID, Name, Description, Revision, Created, Updated, Archived) VALUES (?, ?, ?, ?, ?, ?, ?, 0)`, environmentID, input.ID, input.Name, input.Description, input.Revision, input.Created.UnixMilli(), input.Updated.UnixMilli())
		return err
	})
	if err != nil {
		return EmailStream{}, err
	}
	if outcome != nil {
		return EmailStream{}, outcome
	}
	return input, nil
}

// UpdateEmailStream uses an optimistic revision and preserves the default stream.
func UpdateEmailStream(ctx context.Context, environmentID string, input EmailStream) (EmailStream, error) {
	if !emailStreamsAvailable() {
		return EmailStream{}, ErrEmailStreamsUnavailable
	}
	if environmentID == "" || !validEmailStreamFields(input) || input.Revision < 1 || input.Revision >= (1<<52)-1 {
		return EmailStream{}, ErrInvalidEmailStream
	}
	var result EmailStream
	var outcome error
	err := withEnvironmentWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+tenant("email_streams")+` WHERE 0`); err != nil {
			return err
		}
		if err := checkEnvironmentWriter(ctx, tx, environmentID); err != nil {
			return err
		}
		current, err := scanEmailStream(tx.QueryRowContext(ctx, `SELECT ID, Name, Description, Revision, Created, Updated, Archived, ArchivedAt FROM `+tenant("email_streams")+` WHERE EnvironmentID = ? AND ID = ?`, environmentID, input.ID))
		if errors.Is(err, sql.ErrNoRows) {
			outcome = ErrEmailStreamNotFound
			return nil
		}
		if err != nil {
			return err
		}
		if current.Revision != input.Revision {
			outcome = ErrEmailStreamConflict
			return nil
		}
		if input.ID == DefaultEmailStream && input.Archived {
			outcome = ErrEmailStreamDefault
			return nil
		}
		input.Revision++
		input.Created = current.Created
		input.Updated = time.Now().UTC().Truncate(time.Millisecond)
		if input.Updated.Before(current.Updated) {
			input.Updated = current.Updated
		}
		input.ArchivedAt = nil
		var archivedAt any
		if input.Archived {
			input.ArchivedAt = current.ArchivedAt
			if !current.Archived {
				timestamp := input.Updated
				input.ArchivedAt = &timestamp
			}
			if input.ArchivedAt != nil {
				archivedAt = input.ArchivedAt.UnixMilli()
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE `+tenant("email_streams")+` SET Name = ?, Description = ?, Revision = ?, Updated = ?, Archived = ?, ArchivedAt = ? WHERE EnvironmentID = ? AND ID = ?`, input.Name, input.Description, input.Revision, input.Updated.UnixMilli(), input.Archived, archivedAt, environmentID, input.ID)
		result = input
		return err
	})
	if err != nil {
		return EmailStream{}, err
	}
	if outcome != nil {
		return EmailStream{}, outcome
	}
	return result, nil
}
