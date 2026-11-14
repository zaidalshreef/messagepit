package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"
)

var ErrEmailClientPageTooLarge = errors.New("captured emails exceed the page budget")

const maxEmailClientPageBytes = 32 << 20

// EmailClientSearch describes filters over the existing captured-email inbox.
type EmailClientSearch struct {
	Count, Offset                   int
	Recipient, Sender, Subject, Tag string
	MetadataKey, MetadataValue      string
	FromDate, ToDate                *time.Time
	Empty                           bool
}

type EmailClientRef struct {
	ID        string `json:"id"`
	MessageID string `json:"message_id"`
}

// SearchEmailClientRefs returns a count and page from a single database snapshot.
// Only capture identifiers and sizes are read until the page budget is checked.
func SearchEmailClientRefs(ctx context.Context, environmentID, username string, filter EmailClientSearch) ([]EmailClientRef, int, error) {
	if username == "" || filter.Count < 1 || filter.Count > 500 || filter.Offset < 0 || filter.Offset > 10000-filter.Count {
		return nil, 0, ErrInvalidCapturePage
	}
	query := fmt.Sprintf(`WITH matched AS (SELECT m.ID, m.MessageID, m.Size, m.Created FROM %s m WHERE json_extract(m.Metadata, '$.Username') = ?`, tenant("mailbox"))
	args := []any{username}
	if environmentID != "" {
		query += ` AND ` + ownershipPredicate("m.ID")
		args = append(args, "email", LegacyEnvironmentID, environmentID)
	}
	if filter.Empty {
		query += ` AND 0`
	}
	if filter.Recipient != "" {
		query += ` AND (EXISTS (SELECT 1 FROM json_each(m.Metadata, '$.To') a WHERE instr(lower(json_extract(a.value, '$.Address')), lower(?)) > 0)
			OR EXISTS (SELECT 1 FROM json_each(m.Metadata, '$.Cc') a WHERE instr(lower(json_extract(a.value, '$.Address')), lower(?)) > 0)
			OR EXISTS (SELECT 1 FROM json_each(m.Metadata, '$.Bcc') a WHERE instr(lower(json_extract(a.value, '$.Address')), lower(?)) > 0))`
		args = append(args, filter.Recipient, filter.Recipient, filter.Recipient)
	}
	if filter.Sender != "" {
		query += ` AND instr(lower(json_extract(m.Metadata, '$.From.Address')), lower(?)) > 0`
		args = append(args, filter.Sender)
	}
	if filter.Subject != "" {
		query += ` AND instr(lower(m.Subject), lower(?)) > 0`
		args = append(args, filter.Subject)
	}
	if filter.Tag != "" {
		query += fmt.Sprintf(` AND EXISTS (SELECT 1 FROM %s mt JOIN %s t ON t.ID = mt.TagID WHERE mt.ID = m.ID AND t.Name = ? COLLATE BINARY)`, tenant("message_tags"), tenant("tags"))
		args = append(args, filter.Tag)
	}
	if filter.MetadataKey != "" {
		query += ` AND EXISTS (SELECT 1 FROM json_each(m.Metadata, '$.CaptureMetadata') v WHERE v.key = ? AND v.value = ?)`
		args = append(args, filter.MetadataKey, filter.MetadataValue)
	}
	if filter.FromDate != nil {
		query += ` AND m.Created >= ?`
		lower := filter.FromDate.UnixMilli()
		// Created is stored in milliseconds. Round a fractional lower bound
		// up so an earlier capture in the same millisecond is not included.
		if filter.FromDate.After(time.UnixMilli(lower)) {
			lower++
		}
		args = append(args, lower)
	}
	if filter.ToDate != nil {
		query += ` AND m.Created <= ?`
		args = append(args, filter.ToDate.UnixMilli())
	}
	query += `), page AS (SELECT * FROM matched ORDER BY Created DESC, ID DESC LIMIT ? OFFSET ?)
		SELECT total.n, page.ID, page.MessageID, page.Size FROM (SELECT COUNT(*) AS n FROM matched) total LEFT JOIN page ON 1=1 ORDER BY page.Created DESC, page.ID DESC`
	args = append(args, filter.Count, filter.Offset)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, preferContextError(ctx, err)
	}
	defer rows.Close()
	refs := []EmailClientRef{}
	var total int
	var size int64
	for rows.Next() {
		var id, messageID sql.NullString
		var bytes sql.NullFloat64
		if err := rows.Scan(&total, &id, &messageID, &bytes); err != nil {
			return nil, 0, unreadableCapture("email")
		}
		if !id.Valid {
			continue
		}
		if !messageID.Valid || !bytes.Valid || math.IsNaN(bytes.Float64) || math.IsInf(bytes.Float64, 0) || bytes.Float64 < 0 || bytes.Float64 > maxEmailClientPageBytes || math.Trunc(bytes.Float64) != bytes.Float64 {
			return nil, 0, ErrEmailClientPageTooLarge
		}
		size += int64(bytes.Float64)
		if size > maxEmailClientPageBytes {
			return nil, 0, ErrEmailClientPageTooLarge
		}
		refs = append(refs, EmailClientRef{ID: id.String, MessageID: messageID.String})
	}
	if err := rows.Err(); err != nil {
		return nil, 0, preferContextError(ctx, err)
	}
	return refs, total, ctx.Err()
}

// EmailClientRefsStillOwned prevents a page from returning records moved or changed while read.
func EmailClientRefsStillOwned(ctx context.Context, environmentID, username string, refs []EmailClientRef) (bool, error) {
	if len(refs) == 0 {
		return true, ctx.Err()
	}
	encoded, err := json.Marshal(refs)
	if err != nil {
		return false, err
	}
	query := fmt.Sprintf(`SELECT COUNT(*) FROM json_each(?) r JOIN %s m ON m.ID = json_extract(r.value, '$.id') AND m.MessageID = json_extract(r.value, '$.message_id') WHERE json_extract(m.Metadata, '$.Username') = ?`, tenant("mailbox"))
	args := []any{string(encoded), username}
	if environmentID != "" {
		query += ` AND ` + ownershipPredicate("m.ID")
		args = append(args, "email", LegacyEnvironmentID, environmentID)
	}
	var count int
	if err := db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return false, preferContextError(ctx, err)
	}
	return count == len(refs), ctx.Err()
}
