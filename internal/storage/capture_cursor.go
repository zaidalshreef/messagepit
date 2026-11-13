package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/leporo/sqlf"
)

var ErrInvalidCapturePage = errors.New("invalid capture page")

type capturePosition struct {
	Version int    `json:"v"`
	Created int64  `json:"t"`
	ID      string `json:"id"`
	Scope   string `json:"scope"`
}

// CapturePage is a scoped page; Total is present only for filtered searches.
type CapturePage struct {
	Messages   any    `json:"messages"`
	Total      *int   `json:"total,omitempty"`
	NextCursor string `json:"next_cursor"`
}

func captureOrder(environmentID string) string {
	return captureOrderForSearch(environmentID != "")
}

func captureOrderForSearch(scoped bool) string {
	if scoped {
		return "m.Created DESC, m.ID DESC"
	}
	return "m.Created DESC"
}

func applyCapturePosition(q *sqlf.Stmt, after *capturePosition) {
	if after != nil {
		q.Where(`(m.Created, m.ID) < (?, ?)`, after.Created, after.ID)
	}
}

func captureScope(environmentID, kind, query, timezone string) string {
	encoded, _ := json.Marshal([4]string{environmentID, kind, query, timezone})
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:16])
}

func validCapturePositionID(id string) bool {
	return id != "" && len(id) <= 256 && utf8.ValidString(id) && !strings.ContainsFunc(id, unicode.IsControl)
}

// CaptureCursor constructs a continuation for the selected capture and scope.
// It is an opaque position, not an authorization credential or a snapshot.
func CaptureCursor(environmentID, kind, query, timezone string, created time.Time, id string) (string, error) {
	if !validCapturePositionID(id) {
		return "", unreadableCapture(kind)
	}
	position := capturePosition{Version: 1, Created: created.UnixMilli(), ID: id, Scope: captureScope(environmentID, kind, query, timezone)}
	encoded, err := json.Marshal(position)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(encoded), nil
}

func parseCaptureCursor(cursor, environmentID, kind, query, timezone string) (*capturePosition, error) {
	if cursor == "" {
		return nil, nil
	}
	if len(cursor) > 1024 || strings.ContainsAny(cursor, "\r\n") {
		return nil, ErrInvalidCapturePage
	}
	data, err := base64.RawURLEncoding.Strict().DecodeString(cursor)
	if err != nil {
		return nil, ErrInvalidCapturePage
	}
	var position capturePosition
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&position) != nil || decoder.Decode(&struct{}{}) != io.EOF || position.Version != 1 || !validCapturePositionID(position.ID) || position.Scope != captureScope(environmentID, kind, query, timezone) {
		return nil, ErrInvalidCapturePage
	}
	return &position, nil
}

// ListEnvironmentCapturePage uses a stable position for forward pagination.
// Each search count and page share a SQLite snapshot, but later requests do not.
func ListEnvironmentCapturePage(ctx context.Context, environmentID, kind, query, timezone, cursor string, limit int) (CapturePage, error) {
	if environmentID == "" || len(query) > 512 || len(timezone) > 256 || limit < 1 || limit > 100 {
		return CapturePage{}, ErrInvalidCapturePage
	}
	after, err := parseCaptureCursor(cursor, environmentID, kind, query, timezone)
	if err != nil {
		return CapturePage{}, err
	}
	switch kind {
	case "email":
		var items []MessageSummary
		var total int
		if query == "" {
			items, err = listMessages(ctx, environmentID, 0, 0, limit+1, after)
		} else {
			items, total, err = searchMessages(ctx, environmentID, query, timezone, 0, 0, limit+1, after, "")
		}
		if err != nil {
			return CapturePage{}, err
		}
		return finishCapturePage(items, total, query != "", limit, environmentID, kind, query, timezone, func(m MessageSummary) (time.Time, string) { return m.Created, m.ID })
	case "sms":
		var items []SMSMessageSummary
		var total int
		if query == "" {
			items, err = listSMS(ctx, environmentID, 0, limit+1, after)
		} else {
			items, total, err = searchSMS(ctx, environmentID, query, 0, limit+1, after)
		}
		if err != nil {
			return CapturePage{}, err
		}
		return finishCapturePage(items, total, query != "", limit, environmentID, kind, query, timezone, func(m SMSMessageSummary) (time.Time, string) { return m.Created, m.ID })
	case "webhook":
		var items []WebhookRequestSummary
		var total int
		if query == "" {
			items, err = listWebhooks(ctx, environmentID, 0, limit+1, after)
		} else {
			items, total, err = searchWebhooks(ctx, environmentID, query, 0, limit+1, after)
		}
		if err != nil {
			return CapturePage{}, err
		}
		return finishCapturePage(items, total, query != "", limit, environmentID, kind, query, timezone, func(m WebhookRequestSummary) (time.Time, string) { return m.Created, m.ID })
	default:
		return CapturePage{}, ErrInvalidCapturePage
	}
}

// ListEnvironmentTaggedEmails uses exact tag matching and tag-bound cursors.
func ListEnvironmentTaggedEmails(ctx context.Context, environmentID, tag, cursor string, limit int) (CapturePage, error) {
	if environmentID == "" || !ValidEmailTag(tag) || limit < 1 || limit > 100 {
		return CapturePage{}, ErrInvalidCapturePage
	}
	const kind = "email-tag"
	after, err := parseCaptureCursor(cursor, environmentID, kind, tag, "")
	if err != nil {
		return CapturePage{}, err
	}
	items, total, err := searchMessages(ctx, environmentID, "", "", 0, 0, limit+1, after, tag)
	if err != nil {
		return CapturePage{}, err
	}
	return finishCapturePage(items, total, true, limit, environmentID, kind, tag, "", func(m MessageSummary) (time.Time, string) { return m.Created, m.ID })
}

func finishCapturePage[T any](items []T, total int, filtered bool, limit int, environmentID, kind, query, timezone string, position func(T) (time.Time, string)) (CapturePage, error) {
	result := CapturePage{}
	if filtered {
		result.Total = &total
	}
	if len(items) > limit {
		items = items[:limit]
		created, id := position(items[len(items)-1])
		cursor, err := CaptureCursor(environmentID, kind, query, timezone, created, id)
		if err != nil {
			return CapturePage{}, err
		}
		result.NextCursor = cursor
	}
	result.Messages = items
	return result, nil
}
