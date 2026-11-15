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

// RFC 3339 timestamps use years 0001 through 9999.
const minEmailCaptureUnixMillis int64 = -62135596800000
const maxEmailCaptureUnixMillis int64 = 253402300799999

// EmailClientSearch describes filters over the existing captured-email inbox.
type EmailClientSearch struct {
	Count, Offset                   int
	Recipient, Sender, Subject, Tag string
	MetadataKey, MetadataValue      string
	Stream                          string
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
	// Legacy rows have no reliable capture timestamp. Keep them in unfiltered
	// listings, but do not guess when applying a date filter. Invalid stored
	// timestamps fail the search instead of disappearing from filtered pages.
	// SQLite's lower() is ASCII-only; long s is the only non-ASCII simple-fold
	// variant in "EmailStream", which Go's JSON decoder also matches.
	query := fmt.Sprintf(`WITH base AS (SELECT m.ID, m.MessageID, m.Size, m.Created,
		json_extract(m.Metadata, '$.CapturedAt') AS CapturedAt,
		COALESCE(NULLIF(json_extract(m.Metadata, '$.EmailStream'), ''), 'outbound') AS EmailStream,
		CASE WHEN (SELECT COUNT(*) FROM json_each(m.Metadata) v WHERE lower(replace(v.key, 'ſ', 's')) = 'emailstream') > 1
			OR EXISTS (SELECT 1 FROM json_each(m.Metadata) v WHERE lower(replace(v.key, 'ſ', 's')) = 'emailstream' AND
				(v.key != 'EmailStream' COLLATE BINARY OR v.type != 'text' OR (v.value != '' AND
				(length(CAST(v.value AS BLOB)) > 30 OR substr(v.value, 1, 1) NOT GLOB '[A-Za-z]'
				 OR v.value GLOB '*[^A-Za-z0-9_.-]*' OR instr(v.value, char(0)) > 0)))) THEN 1
			ELSE 0 END AS InvalidStream,
		CASE WHEN json_type(m.Metadata, '$.CapturedAt') IS NULL OR json_type(m.Metadata, '$.CapturedAt') = 'null' THEN 0
			WHEN json_type(m.Metadata, '$.CapturedAt') = 'integer' AND json_extract(m.Metadata, '$.CapturedAt') BETWEEN %d AND %d THEN 0
			ELSE 1 END AS InvalidTime FROM %s m WHERE json_extract(m.Metadata, '$.Username') = ?`, minEmailCaptureUnixMillis, maxEmailCaptureUnixMillis, tenant("mailbox"))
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
	query += `), matched AS (SELECT * FROM base WHERE 1=1`
	if filter.Stream != "" {
		query += ` AND EmailStream = ? COLLATE BINARY`
		args = append(args, filter.Stream)
	}
	if filter.FromDate != nil {
		query += ` AND CapturedAt >= ?`
		lower := filter.FromDate.UnixMilli()
		// Capture times are stored in milliseconds. Round a fractional lower bound
		// up so an earlier capture in the same millisecond is not included.
		if filter.FromDate.After(time.UnixMilli(lower)) {
			lower++
		}
		args = append(args, lower)
	}
	if filter.ToDate != nil {
		query += ` AND CapturedAt <= ?`
		args = append(args, filter.ToDate.UnixMilli())
	}
	query += `), page AS (SELECT *, COALESCE(CapturedAt, Created) AS SortTime FROM matched ORDER BY SortTime DESC, ID DESC LIMIT ? OFFSET ?)
		SELECT total.n, invalid.n, page.ID, page.MessageID, page.Size FROM (SELECT COUNT(*) AS n FROM matched) total
		CROSS JOIN (SELECT COUNT(*) AS n FROM base WHERE InvalidTime = 1 OR InvalidStream = 1) invalid LEFT JOIN page ON 1=1 ORDER BY page.SortTime DESC, page.ID DESC`
	args = append(args, filter.Count, filter.Offset)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, preferContextError(ctx, err)
	}
	defer rows.Close()
	refs := []EmailClientRef{}
	var total, invalid int
	var size int64
	for rows.Next() {
		var id, messageID sql.NullString
		var bytes sql.NullFloat64
		if err := rows.Scan(&total, &invalid, &id, &messageID, &bytes); err != nil {
			return nil, 0, unreadableCapture("email")
		}
		if invalid != 0 {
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
