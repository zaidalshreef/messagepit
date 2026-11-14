package storage

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"

	"github.com/coreydaley/messagepit/config"
	"github.com/klauspost/compress/zstd"
)

const standaloneEmailChunkSize = 64 << 10
const standaloneEmailMaxZstdWindow = 64 << 20

// OpenStandaloneEmailReader reads one captured MIME message in bounded chunks
// and returns its stored byte length. It is available only to standalone mailboxes.
func OpenStandaloneEmailReader(ctx context.Context, id string) (io.ReadCloser, int64, error) {
	if config.WorkspaceEnabled() || id == "" {
		return nil, 0, errors.New("standalone mailbox unavailable")
	}
	var length int64
	var compressed int
	query := fmt.Sprintf(`SELECT length(CAST(Email AS BLOB)), Compressed FROM %s WHERE ID = ?`, tenant("mailbox_data"))
	if err := db.QueryRowContext(ctx, query, id).Scan(&length, &compressed); err != nil {
		return nil, 0, err
	}
	if length < 0 {
		return nil, 0, errors.New("invalid stored message length")
	}
	if compressed != 0 && compressed != 1 {
		return nil, 0, errors.New("invalid stored message compression")
	}
	chunks := &standaloneEmailChunks{ctx: ctx, id: id, offset: 1, remaining: length}
	markDatabaseAction()
	if compressed != 1 {
		return io.NopCloser(chunks), length, nil
	}
	decoder, err := zstd.NewReader(chunks, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true), zstd.WithDecoderMaxMemory(standaloneEmailMaxZstdWindow))
	if err != nil {
		return nil, 0, err
	}
	return &standaloneCompressedEmailReader{ctx: ctx, decoder: decoder}, length, nil
}

type standaloneCompressedEmailReader struct {
	ctx     context.Context
	decoder *zstd.Decoder
}

func (r *standaloneCompressedEmailReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.decoder.Read(p)
}

func (r *standaloneCompressedEmailReader) Close() error {
	r.decoder.Close()
	return nil
}

type standaloneEmailChunks struct {
	ctx       context.Context
	id        string
	offset    int64
	remaining int64
	buffer    []byte
}

func (r *standaloneEmailChunks) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if len(p) == 0 {
		return 0, nil
	}
	if len(r.buffer) == 0 {
		if r.remaining == 0 {
			return 0, io.EOF
		}
		if sqlDriver == "rqlite" {
			// rqlite returns an expression's blob as JSON text; hex preserves
			// arbitrary bytes without invalid UTF-8 replacement.
			query := fmt.Sprintf(`SELECT hex(substr(CAST(Email AS BLOB), ?, ?)) FROM %s WHERE ID = ?`, tenant("mailbox_data"))
			var encoded string
			if err := db.QueryRowContext(r.ctx, query, r.offset, standaloneEmailChunkSize, r.id).Scan(&encoded); err != nil {
				return 0, err
			}
			decoded, err := hex.DecodeString(encoded)
			if err != nil {
				return 0, err
			}
			r.buffer = decoded
		} else {
			query := fmt.Sprintf(`SELECT substr(CAST(Email AS BLOB), ?, ?) FROM %s WHERE ID = ?`, tenant("mailbox_data"))
			if err := db.QueryRowContext(r.ctx, query, r.offset, standaloneEmailChunkSize, r.id).Scan(&r.buffer); err != nil {
				return 0, err
			}
		}
		if len(r.buffer) == 0 || int64(len(r.buffer)) > r.remaining {
			return 0, io.ErrUnexpectedEOF
		}
		r.offset += int64(len(r.buffer))
		r.remaining -= int64(len(r.buffer))
	}
	n := copy(p, r.buffer)
	r.buffer = r.buffer[n:]
	return n, nil
}
