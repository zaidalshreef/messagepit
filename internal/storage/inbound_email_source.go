package storage

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"

	"github.com/coreydaley/messagepit/internal/inboundemail"
	"github.com/klauspost/compress/zstd"
)

// ReadIncomingEmailSource reads one scoped capture with bounded decompression.
// The caller must authorize the user or worker before invoking it.
func ReadIncomingEmailSource(ctx context.Context, environmentID, id string) ([]byte, error) {
	if sqlDriver != "sqlite" || environmentID == "" || id == "" || id == "latest" {
		return nil, ErrRecordNotFound
	}
	const maxStoredBytes = inboundemail.MaxRawBytes + (1 << 20)
	query := fmt.Sprintf(`SELECT m.Size, d.Compressed, length(CAST(d.Email AS BLOB)),
		CASE WHEN m.Size >= 0 AND m.Size <= ? AND length(CAST(d.Email AS BLOB)) <= ? THEN d.Email ELSE NULL END
		FROM %s m JOIN %s d ON d.ID = m.ID WHERE m.ID = ? AND %s`,
		tenant("mailbox"), tenant("mailbox_data"), ownershipPredicate("m.ID"))
	var size, storedSize int64
	var compressed int
	var encoded []byte
	err := db.QueryRowContext(ctx, query, inboundemail.MaxRawBytes, maxStoredBytes, id, "email", LegacyEnvironmentID, environmentID).Scan(&size, &compressed, &storedSize, &encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRecordNotFound
	}
	if err != nil {
		return nil, err
	}
	raw, err := decodeBoundedStoredEmail(ctx, size, storedSize, compressed, encoded, inboundemail.MaxRawBytes)
	if err != nil {
		return nil, err
	}
	markDatabaseAction()
	return raw, nil
}

func decodeBoundedStoredEmail(ctx context.Context, size, storedSize int64, compressed int, encoded []byte, maximum int64) ([]byte, error) {
	if size < 0 || storedSize < 0 {
		return nil, inboundemail.ErrInvalid
	}
	if size > maximum || storedSize > maximum+(1<<20) {
		return nil, inboundemail.ErrTooLarge
	}
	if int64(len(encoded)) != storedSize {
		return nil, inboundemail.ErrInvalid
	}
	var raw []byte
	switch compressed {
	case 0:
		raw = encoded
	case 1:
		decoder, err := zstd.NewReader(bytes.NewReader(encoded), zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(uint64(maximum+1)))
		if err != nil {
			return nil, inboundemail.ErrInvalid
		}
		raw, err = io.ReadAll(io.LimitReader(decoder, maximum+1))
		decoder.Close()
		if err != nil {
			return nil, inboundemail.ErrInvalid
		}
	default:
		return nil, inboundemail.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if int64(len(raw)) > maximum {
		return nil, inboundemail.ErrTooLarge
	}
	if int64(len(raw)) != size {
		return nil, inboundemail.ErrInvalid
	}
	return raw, nil
}
