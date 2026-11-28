package storage

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/leporo/sqlf"
	"github.com/lithammer/shortuuid/v4"
)

const webhookSnippetBytes = 250

func webhookSnippetIsUTF8(snippet string, bodySize int64) bool {
	if !utf8.ValidString(snippet) {
		return false
	}
	if sqlDriver == "rqlite" {
		// rqlite's JSON transport can replace invalid bytes before we read the
		// snippet. A changed byte count means the original prefix was not kept.
		return bodySize >= 0 && int64(len(snippet)) == min(bodySize, webhookSnippetBytes)
	}
	return true
}

// StoreWebhook saves an inbound HTTP request to the database.
// Returns the database ID of the saved request.
func StoreWebhook(method, path, query string, headers map[string][]string, body []byte, contentType, sourceIP string) (string, error) {
	return storeWebhook(context.Background(), "", "", method, path, query, headers, body, contentType, sourceIP, "", "", nil)
}

// StoreWebhookInEnvironment atomically saves a request and its environment ownership.
func StoreWebhookInEnvironment(ctx context.Context, environmentID, method, path, query string, headers map[string][]string, body []byte, contentType, sourceIP string) (string, error) {
	if environmentID == "" {
		return "", ErrEnvironmentNotFound
	}
	return storeWebhook(ctx, environmentID, "", method, path, query, headers, body, contentType, sourceIP, "", "", nil)
}

// StoreServiceWebhook saves using a previously authenticated service identity.
// The token is rechecked in the same transaction as the capture.
func StoreServiceWebhook(ctx context.Context, token ServiceToken, method, path, query string, headers map[string][]string, body []byte, contentType, sourceIP string) (string, error) {
	if token.ID == "" || token.EnvironmentID == "" {
		return "", ErrInvalidToken
	}
	return storeWebhook(ctx, token.EnvironmentID, token.ID, method, path, query, headers, body, contentType, sourceIP, "", "", nil)
}

// HTTPMockResponse is the response selected alongside a scoped HTTP capture.
type HTTPMockResponse struct {
	Status      int
	ContentType string
	Body        string
	Headers     []HTTPMockHeader
	DelayMS     int
}

// StoreWebhookWithMock atomically captures an open-workspace request and selects its response.
func StoreWebhookWithMock(ctx context.Context, environmentID, method, path, query string, headers map[string][]string, body []byte, contentType, sourceIP string) (string, *HTTPMockResponse, error) {
	if environmentID == "" {
		return "", nil, ErrEnvironmentNotFound
	}
	var response *HTTPMockResponse
	id, err := storeWebhook(ctx, environmentID, "", method, path, query, headers, body, contentType, sourceIP, "", "", &response)
	if err != nil {
		return "", nil, err
	}
	return id, response, nil
}

// StoreServiceWebhookWithMock also rechecks its token before committing.
func StoreServiceWebhookWithMock(ctx context.Context, token ServiceToken, method, path, query string, headers map[string][]string, body []byte, contentType, sourceIP string) (string, *HTTPMockResponse, error) {
	if token.ID == "" || token.EnvironmentID == "" {
		return "", nil, ErrInvalidToken
	}
	var response *HTTPMockResponse
	id, err := storeWebhook(ctx, token.EnvironmentID, token.ID, method, path, query, headers, body, contentType, sourceIP, "", "", &response)
	if err != nil {
		return "", nil, err
	}
	return id, response, nil
}

// WebhookCapture contains the listener's parsed request and observed target.
type WebhookCapture struct {
	Method, Path, Query, Authority, EscapedPath, ContentType, SourceIP string
	Headers                                                            map[string][]string
	Body                                                               []byte
}

// StoreListenerWebhook stores a listener capture and selects any scoped mock.
// A non-nil token is rechecked inside the capture transaction.
func StoreListenerWebhook(ctx context.Context, environmentID string, token *ServiceToken, capture WebhookCapture) (string, *HTTPMockResponse, error) {
	tokenID := ""
	if token != nil {
		if token.ID == "" || environmentID == "" || token.EnvironmentID != environmentID {
			return "", nil, ErrInvalidToken
		}
		tokenID = token.ID
	}
	if environmentID == "" {
		// Preserve standalone capture behavior after the client disconnects.
		ctx = context.Background()
	}
	var response *HTTPMockResponse
	var mock **HTTPMockResponse
	if environmentID != "" {
		mock = &response
	}
	id, err := storeWebhook(ctx, environmentID, tokenID, capture.Method, capture.Path, capture.Query, capture.Headers, capture.Body, capture.ContentType, capture.SourceIP, capture.Authority, capture.EscapedPath, mock)
	return id, response, err
}

func storeWebhook(ctx context.Context, environmentID, tokenID, method, path, query string, headers map[string][]string, body []byte, contentType, sourceIP, authority, escapedPath string, mock **HTTPMockResponse) (string, error) {
	id := shortuuid.New()
	created := time.Now()

	headersJSON, _ := json.Marshal(headers)

	snippet := ""
	if len(body) > webhookSnippetBytes {
		snippet = string(body[:webhookSnippetBytes])
	} else if len(body) > 0 {
		snippet = string(body)
	}

	correlationID := ""
	if environmentID != "" {
		for name, values := range headers {
			if strings.EqualFold(name, CorrelationHeader) && len(values) > 0 {
				correlationID = values[0]
				break
			}
		}
	}
	err := saveRecord(ctx, environmentID, tokenID, "webhook", id, correlationID, func(execer recordExecer) error {
		_, err := execer.ExecContext(ctx, fmt.Sprintf( // #nosec
			`INSERT INTO %s (ID, Method, Path, Query, Headers, Body, BodySize, ContentType, SourceIP, Read, Created, Snippet, Authority, EscapedPath) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?)`,
			tenant("webhook_requests"),
		), id, method, path, query, string(headersJSON), body, int64(len(body)), contentType, sourceIP, created.UnixMilli(), snippet, authority, escapedPath)
		if err != nil || mock == nil {
			return err
		}
		var response HTTPMockResponse
		var headerJSON, matchersJSON, scenariosJSON, ruleID string
		var callCount int
		match := fmt.Sprintf(`SELECT ID, Status, ContentType, Body, Headers, DelayMS, Matchers, Scenarios, CallCount FROM %s WHERE EnvironmentID = ? AND Method = ? AND Path = ?`, tenant("http_mock_rules"))
		err = execer.QueryRowContext(ctx, match, environmentID, method, path).Scan(&ruleID, &response.Status, &response.ContentType, &response.Body, &headerJSON, &response.DelayMS, &matchersJSON, &scenariosJSON, &callCount)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err == nil {
			responseHeaders, err := storedHTTPMockHeaders(headerJSON)
			if err != nil {
				return err
			}
			matchers, err := storedHTTPMockMatchers(matchersJSON)
			if err != nil {
				return err
			}
			scenarios, err := storedHTTPMockScenarios(scenariosJSON)
			if err != nil {
				return err
			}
			rule := HTTPMockRule{
				ID: ruleID, Method: method, Path: path, Status: response.Status, ContentType: response.ContentType,
				Body: response.Body, Headers: responseHeaders, DelayMS: response.DelayMS, Matchers: matchers, Scenarios: scenarios, CallCount: callCount,
			}
			if validateHTTPMock(&rule) != nil {
				return ErrUnreadableHTTPMock
			}
			if selectMatchingHTTPMockRule([]HTTPMockRule{rule}, query, headers) == nil {
				return nil
			}
			selected := selectHTTPMockResponse(rule)
			if len(rule.Scenarios) > 0 {
				next := nextHTTPMockCallCount(callCount)
				advance := fmt.Sprintf(`UPDATE %s SET CallCount = ? WHERE EnvironmentID = ? AND ID = ?`, tenant("http_mock_rules"))
				if _, err := execer.ExecContext(ctx, advance, next, environmentID, ruleID); err != nil {
					return err
				}
			}
			*mock = &selected
		}
		return err
	})
	if err != nil {
		return "", err
	}
	if environmentID != "" {
		return id, nil
	}

	c := &WebhookRequestSummary{
		ID:            id,
		Method:        method,
		Path:          path,
		ContentType:   contentType,
		SourceIP:      sourceIP,
		BodySize:      int64(len(body)),
		Snippet:       snippet,
		SnippetIsUTF8: utf8.ValidString(snippet),
		Read:          false,
		Created:       created,
	}

	broadcast("webhook", c)
	sendWebhook(c)

	markDatabaseAction()

	logger.Log().Debugf("[db] saved webhook %s %s %s", id, method, path)

	return id, nil
}

// ListWebhooks returns a subset of webhook requests, sorted latest to oldest.
func ListWebhooks(start, limit int) ([]WebhookRequestSummary, error) {
	return listWebhooks(context.Background(), "", start, limit, nil, captureOrdering{})
}

// ListEnvironmentWebhooks returns captured requests belonging to one environment.
func ListEnvironmentWebhooks(environmentID string, start, limit int) ([]WebhookRequestSummary, error) {
	return ListEnvironmentWebhooksContext(context.Background(), environmentID, start, limit)
}

// ListEnvironmentWebhooksContext stops reading when the context is canceled.
func ListEnvironmentWebhooksContext(ctx context.Context, environmentID string, start, limit int) ([]WebhookRequestSummary, error) {
	if environmentID == "" {
		return nil, ErrEnvironmentNotFound
	}
	return listWebhooks(ctx, environmentID, start, limit, nil, captureOrdering{})
}

func listWebhooks(ctx context.Context, environmentID string, start, limit int, after *capturePosition, ordering captureOrdering) ([]WebhookRequestSummary, error) {
	results := []WebhookRequestSummary{}

	q := sqlf.From(tenant("webhook_requests") + " m").
		Select(`m.ID, m.Method, m.Path, m.ContentType, m.SourceIP, m.BodySize, m.Snippet, m.Read, m.Created`).
		OrderBy(ordering.orderBy(environmentID != "")).
		Limit(limit).
		Offset(start)
	if environmentID != "" {
		q = q.Where(ownershipPredicate("m.ID"), "webhook", LegacyEnvironmentID, environmentID)
	}
	ordering.applyPosition(q, after)

	var scanErr error
	if err := q.QueryAndClose(ctx, db, func(row *sql.Rows) {
		if scanErr != nil {
			return
		}
		var msg WebhookRequestSummary
		var created float64
		var read int

		if err := row.Scan(&msg.ID, &msg.Method, &msg.Path, &msg.ContentType, &msg.SourceIP, &msg.BodySize, &msg.Snippet, &read, &created); err != nil {
			scanErr = unreadableCapture("webhook")
			return
		}

		msg.Read = read == 1
		msg.SnippetIsUTF8 = webhookSnippetIsUTF8(msg.Snippet, msg.BodySize)
		msg.Created = time.UnixMilli(int64(created))
		results = append(results, msg)
	}); err != nil {
		return nil, preferContextError(ctx, err)
	}
	if scanErr != nil {
		return nil, scanErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return results, nil
}

// GetWebhook returns a single webhook request by ID.
func GetWebhook(id string) (WebhookRequest, error) {
	return GetWebhookContext(context.Background(), id)
}

// GetWebhookContext stops waiting for the database when the context is canceled.
func GetWebhookContext(ctx context.Context, id string) (WebhookRequest, error) {
	var msg WebhookRequest
	var created float64
	var read int
	var headersJSON string
	var body []byte
	var bodyType string

	err := db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT ID, Method, Path, Query, Headers, Body, typeof(Body), BodySize, ContentType, SourceIP, Read, Created, Authority, EscapedPath FROM %s WHERE ID = ?`, tenant("webhook_requests")), // #nosec
		id,
	).Scan(&msg.ID, &msg.Method, &msg.Path, &msg.Query, &headersJSON, &body, &bodyType, &msg.BodySize, &msg.ContentType, &msg.SourceIP, &read, &created, &msg.Authority, &msg.EscapedPath)
	if err != nil {
		return msg, err
	}
	if err := ctx.Err(); err != nil {
		return WebhookRequest{}, err
	}
	// rqlite returns BLOBs as base64 and stores byte parameters as base64
	// text. Plain text rows with a matching byte count need no decoding.
	if sqlDriver == "rqlite" && (bodyType == "blob" || bodyType == "text" && int64(len(body)) != msg.BodySize) {
		decoded, err := base64.StdEncoding.Strict().DecodeString(string(body))
		if err != nil || int64(len(decoded)) != msg.BodySize {
			return WebhookRequest{}, unreadableCapture("webhook")
		}
		body = decoded
	}

	msg.Read = read == 1
	msg.Created = time.UnixMilli(int64(created))
	msg.Body = string(body)
	msg.BodyIsUTF8 = utf8.Valid(body)
	if headersJSON != "" {
		if err := json.Unmarshal([]byte(headersJSON), &msg.Headers); err != nil {
			return WebhookRequest{}, unreadableCapture("webhook")
		}
	}

	return msg, nil
}

// MarkWebhookRead marks a webhook request as read.
func MarkWebhookRead(id string) error {
	if _, err := db.Exec(
		fmt.Sprintf(`UPDATE %s SET Read = 1 WHERE ID = ?`, tenant("webhook_requests")), // #nosec
		id,
	); err != nil {
		return err
	}

	d := struct {
		ID   string
		Read bool
	}{ID: id, Read: true}
	broadcast("update", d)

	return nil
}

// DeleteWebhook deletes a single webhook request by ID.
func DeleteWebhook(id string) error {
	_, err := db.Exec(
		fmt.Sprintf(`DELETE FROM %s WHERE ID = ?`, tenant("webhook_requests")), // #nosec
		id,
	)
	if err != nil {
		return err
	}

	broadcast("webhook_delete", id)
	markDatabaseAction()

	return nil
}

// DeleteAllWebhooks deletes all webhook requests.
func DeleteAllWebhooks() error {
	_, err := db.Exec(fmt.Sprintf(`DELETE FROM %s`, tenant("webhook_requests"))) // #nosec
	if err != nil {
		return err
	}

	broadcast("webhook_truncate", nil)
	markDatabaseAction()

	return nil
}

// SearchWebhooks searches the request target, content type, source IP and snippet.
// It returns the matching page and total match count.
func SearchWebhooks(query string, start, limit int) ([]WebhookRequestSummary, int, error) {
	return searchWebhooks(context.Background(), "", query, "", start, limit, nil, captureOrdering{})
}

// SearchEnvironmentWebhooks searches the full request, including headers and body.
func SearchEnvironmentWebhooks(environmentID, query string, start, limit int) ([]WebhookRequestSummary, int, error) {
	return SearchEnvironmentWebhooksContext(context.Background(), environmentID, query, start, limit)
}

// SearchEnvironmentWebhooksContext searches webhooks until ctx is canceled.
func SearchEnvironmentWebhooksContext(ctx context.Context, environmentID, query string, start, limit int) ([]WebhookRequestSummary, int, error) {
	if environmentID == "" {
		return nil, 0, ErrEnvironmentNotFound
	}
	return searchWebhooks(ctx, environmentID, query, "", start, limit, nil, captureOrdering{})
}

func searchWebhooks(ctx context.Context, environmentID, query, timezone string, start, limit int, after *capturePosition, ordering captureOrdering) ([]WebhookRequestSummary, int, error) {
	var results []WebhookRequestSummary
	var total int
	err := withSearchReader(ctx, environmentID, func(reader sqlf.Executor) error {
		var err error
		results, total, err = searchWebhooksWithReader(ctx, reader, environmentID, query, timezone, start, limit, after, ordering)
		return err
	})
	if err != nil {
		return nil, 0, err
	}
	return results, total, nil
}

func searchWebhooksWithReader(ctx context.Context, reader sqlf.Executor, environmentID, query, timezone string, start, limit int, after *capturePosition, ordering captureOrdering) ([]WebhookRequestSummary, int, error) {
	like := "%" + query + "%"
	results := []WebhookRequestSummary{}

	condition := `(Method LIKE ? OR Path LIKE ? OR Authority LIKE ? OR EscapedPath LIKE ? OR Query LIKE ? OR ContentType LIKE ? OR SourceIP LIKE ? OR Snippet LIKE ?)`
	args := []any{like, like, like, like, like, like, like, like}
	if environmentID != "" {
		condition, args = scopedWebhookSearchCondition(query, timezone)
	}
	q := sqlf.From(tenant("webhook_requests")+" m").
		Select(`ID, Method, Path, ContentType, SourceIP, BodySize, Snippet, Read, Created`).
		Where(condition, args...).
		OrderBy(ordering.orderBy(environmentID != "")).
		Limit(limit).
		Offset(start)
	if environmentID != "" {
		q = q.Where(ownershipPredicate("m.ID"), "webhook", LegacyEnvironmentID, environmentID)
	}
	ordering.applyPosition(q, after)

	var scanErr error
	if err := q.QueryAndClose(ctx, reader, func(row *sql.Rows) {
		if scanErr != nil {
			return
		}
		var msg WebhookRequestSummary
		var created float64
		var read int
		if err := row.Scan(&msg.ID, &msg.Method, &msg.Path, &msg.ContentType, &msg.SourceIP, &msg.BodySize, &msg.Snippet, &read, &created); err != nil {
			scanErr = unreadableCapture("webhook")
			return
		}
		msg.Read = read == 1
		msg.SnippetIsUTF8 = webhookSnippetIsUTF8(msg.Snippet, msg.BodySize)
		msg.Created = time.UnixMilli(int64(created))
		results = append(results, msg)
	}); err != nil {
		return nil, 0, preferContextError(ctx, err)
	}
	if scanErr != nil {
		return nil, 0, scanErr
	}

	var count int
	countQuery := fmt.Sprintf(`SELECT COUNT(*) FROM %s m WHERE %s`, tenant("webhook_requests"), condition)
	args = slices.Clone(args)
	if environmentID != "" {
		countQuery += ` AND ` + ownershipPredicate("m.ID")
		args = append(args, "webhook", LegacyEnvironmentID, environmentID)
	}
	if err := reader.QueryRowContext(ctx, countQuery, args...).Scan(&count); err != nil { // #nosec
		return nil, 0, preferContextError(ctx, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}

	return results, count, nil
}

// GetWebhookMailboxStats returns total and unread webhook request counts.
func GetWebhookMailboxStats() (WebhookMailboxStats, error) {
	var stats WebhookMailboxStats

	if err := db.QueryRow(
		fmt.Sprintf(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN Read = 0 THEN 1 ELSE 0 END), 0) FROM %s`, tenant("webhook_requests")), // #nosec
	).Scan(&stats.Total, &stats.Unread); err != nil {
		return stats, err
	}

	return stats, nil
}
