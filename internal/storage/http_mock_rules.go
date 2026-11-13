package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/lithammer/shortuuid/v4"
)

const maxHTTPMockRules = 100

var (
	ErrInvalidHTTPMock    = errors.New("invalid HTTP mock rule")
	ErrHTTPMockConflict   = errors.New("HTTP mock already exists or rule limit reached")
	ErrHTTPMockChanged    = errors.New("HTTP mock changed since it was loaded")
	ErrHTTPMockNotFound   = errors.New("HTTP mock not found")
	ErrUnreadableHTTPMock = errors.New("stored HTTP mock is invalid")
)

// HTTPMockRule is an exact method and path match in a project environment.
type HTTPMockRule struct {
	ID          string           `json:"id"`
	Method      string           `json:"method"`
	Path        string           `json:"path"`
	Status      int              `json:"status"`
	ContentType string           `json:"content_type"`
	Body        string           `json:"body"`
	Headers     []HTTPMockHeader `json:"headers"`
	Created     time.Time        `json:"created_at"`
}

func validateHTTPMock(rule *HTTPMockRule) error {
	rule.Method = strings.ToUpper(strings.TrimSpace(rule.Method))
	switch rule.Method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead:
	default:
		return ErrInvalidHTTPMock
	}
	if len(rule.Path) == 0 || len(rule.Path) > 2048 || !strings.HasPrefix(rule.Path, "/") || strings.ContainsAny(rule.Path, "?#\\") || !utf8.ValidString(rule.Path) || strings.ContainsFunc(rule.Path, unicode.IsControl) {
		return ErrInvalidHTTPMock
	}
	if rule.Status < 200 || rule.Status > 599 || len(rule.Body) > 4096 || !utf8.ValidString(rule.Body) || ((rule.Status == 204 || rule.Status == 205 || rule.Status == 304) && rule.Body != "") {
		return ErrInvalidHTTPMock
	}
	if len(rule.ContentType) > 256 || strings.ContainsAny(rule.ContentType, "\r\n") {
		return ErrInvalidHTTPMock
	}
	mediaType, params, err := mime.ParseMediaType(rule.ContentType)
	if err != nil || !strings.Contains(mediaType, "/") {
		return ErrInvalidHTTPMock
	}
	rule.ContentType = mime.FormatMediaType(mediaType, params)
	if len(rule.ContentType) > 256 {
		return ErrInvalidHTTPMock
	}
	if validateHTTPMockHeaders(rule.Headers) != nil {
		return ErrInvalidHTTPMock
	}
	if rule.Headers == nil {
		rule.Headers = []HTTPMockHeader{}
	}
	return nil
}

// ListHTTPMockRules lists rules belonging to one environment.
func ListHTTPMockRules(ctx context.Context, environmentID string) ([]HTTPMockRule, error) {
	if environmentID == "" {
		return nil, ErrEnvironmentNotFound
	}
	query := fmt.Sprintf(`SELECT ID, Method, Path, Status, ContentType, Body, Headers, Created FROM %s WHERE EnvironmentID = ? ORDER BY Method, Path LIMIT ?`, tenant("http_mock_rules"))
	rows, err := db.QueryContext(ctx, query, environmentID, maxHTTPMockRules)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rules := []HTTPMockRule{}
	for rows.Next() {
		var rule HTTPMockRule
		var created int64
		var headers string
		if err := rows.Scan(&rule.ID, &rule.Method, &rule.Path, &rule.Status, &rule.ContentType, &rule.Body, &headers, &created); err != nil {
			return nil, err
		}
		rule.Headers, err = storedHTTPMockHeaders(headers)
		if err != nil {
			return nil, err
		}
		if validateHTTPMock(&rule) != nil {
			return nil, ErrUnreadableHTTPMock
		}
		rule.Created = time.UnixMilli(created).UTC()
		rules = append(rules, rule)
	}
	return rules, rows.Err()
}

// CreateHTTPMockRule writes only if the caller still has environment write access.
func CreateHTTPMockRule(ctx context.Context, environmentID string, input HTTPMockRule) (HTTPMockRule, error) {
	if environmentID == "" || validateHTTPMock(&input) != nil {
		return HTTPMockRule{}, ErrInvalidHTTPMock
	}
	input.ID = shortuuid.New()
	input.Created = time.Now().UTC().Truncate(time.Millisecond)
	created := false
	err := withHTTPMockWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
		query := fmt.Sprintf(`INSERT INTO %s (ID, EnvironmentID, Method, Path, Status, ContentType, Body, Headers, Created)
			SELECT ?, ID, ?, ?, ?, ?, ?, ?, ? FROM %s WHERE ID = ? AND (SELECT count(*) FROM %s WHERE EnvironmentID = ?) < ?
			ON CONFLICT(EnvironmentID, Method, Path) DO NOTHING`, tenant("http_mock_rules"), tenant("project_environments"), tenant("http_mock_rules"))
		result, err := tx.ExecContext(ctx, query, input.ID, input.Method, input.Path, input.Status, input.ContentType, input.Body, httpMockHeadersJSON(input.Headers), input.Created.UnixMilli(), environmentID, environmentID, maxHTTPMockRules)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		created = count == 1
		return err
	})
	if err != nil {
		return HTTPMockRule{}, err
	}
	if !created {
		return HTTPMockRule{}, ErrHTTPMockConflict
	}
	return input, nil
}

// UpdateHTTPMockRule replaces a rule only if its previously read values still match.
func UpdateHTTPMockRule(ctx context.Context, environmentID, id string, input, expected HTTPMockRule) (HTTPMockRule, error) {
	if environmentID == "" || id == "" {
		return HTTPMockRule{}, ErrHTTPMockNotFound
	}
	if validateHTTPMock(&input) != nil || validateHTTPMock(&expected) != nil {
		return HTTPMockRule{}, ErrInvalidHTTPMock
	}
	var outcome error
	var created int64
	err := withHTTPMockWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
		query := fmt.Sprintf(`UPDATE %s SET Method = ?, Path = ?, Status = ?, ContentType = ?, Body = ?, Headers = ?
			WHERE EnvironmentID = ? AND ID = ? AND Method = ? AND Path = ? AND Status = ? AND ContentType = ? AND Body = ? AND Headers = ?
			AND NOT EXISTS (SELECT 1 FROM %s WHERE EnvironmentID = ? AND Method = ? AND Path = ? AND ID <> ?)`,
			tenant("http_mock_rules"), tenant("http_mock_rules"))
		result, err := tx.ExecContext(ctx, query, input.Method, input.Path, input.Status, input.ContentType, input.Body, httpMockHeadersJSON(input.Headers),
			environmentID, id, expected.Method, expected.Path, expected.Status, expected.ContentType, expected.Body, httpMockHeadersJSON(expected.Headers),
			environmentID, input.Method, input.Path, id)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		var current HTTPMockRule
		var headers string
		query = fmt.Sprintf(`SELECT Method, Path, Status, ContentType, Body, Headers, Created FROM %s WHERE EnvironmentID = ? AND ID = ?`, tenant("http_mock_rules"))
		err = tx.QueryRowContext(ctx, query, environmentID, id).Scan(&current.Method, &current.Path, &current.Status, &current.ContentType, &current.Body, &headers, &created)
		if errors.Is(err, sql.ErrNoRows) {
			outcome = ErrHTTPMockNotFound
			return nil
		}
		if err != nil {
			return err
		}
		current.Headers, err = storedHTTPMockHeaders(headers)
		if err != nil {
			if count > 0 {
				return ErrUnreadableHTTPMock
			}
			outcome = ErrUnreadableHTTPMock
			return nil
		}
		if count == 0 {
			if validateHTTPMock(&current) != nil {
				outcome = ErrUnreadableHTTPMock
			} else if current.Method == expected.Method && current.Path == expected.Path && current.Status == expected.Status && current.ContentType == expected.ContentType && current.Body == expected.Body && httpMockHeadersJSON(current.Headers) == httpMockHeadersJSON(expected.Headers) {
				outcome = ErrHTTPMockConflict
			} else {
				outcome = ErrHTTPMockChanged
			}
		}
		return nil
	})
	if err != nil {
		return HTTPMockRule{}, err
	}
	if outcome != nil {
		return HTTPMockRule{}, outcome
	}
	input.ID = id
	input.Created = time.UnixMilli(created).UTC()
	return input, nil
}

// DeleteHTTPMockRule deletes only a rule in the authorized environment.
func DeleteHTTPMockRule(ctx context.Context, environmentID, id string) error {
	if environmentID == "" || id == "" {
		return ErrHTTPMockNotFound
	}
	deleted := false
	err := withHTTPMockWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
		query := fmt.Sprintf(`DELETE FROM %s WHERE EnvironmentID = ? AND ID = ?`, tenant("http_mock_rules"))
		result, err := tx.ExecContext(ctx, query, environmentID, id)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		deleted = count == 1
		return err
	})
	if err != nil {
		return err
	}
	if !deleted {
		return ErrHTTPMockNotFound
	}
	return nil
}

func withHTTPMockWrite(ctx context.Context, environmentID string, write func(context.Context, *sql.Tx) error) error {
	if lifetime := websession.Lifetime(ctx); lifetime != nil {
		if lifetime.Err() != nil {
			return ErrEnvironmentNotFound
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		stop := context.AfterFunc(lifetime, cancel)
		defer func() { stop(); cancel() }()
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Perform the write first so credential and membership checks happen after
	// acquiring the write lock, and a concurrent revocation cannot be missed.
	if err := write(ctx, tx); err != nil {
		return err
	}
	if err := checkHTTPMockWriter(ctx, tx, environmentID); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return tx.Commit()
}

func checkHTTPMockWriter(ctx context.Context, tx *sql.Tx, environmentID string) error {
	var exists bool
	query := fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s WHERE ID = ?)`, tenant("project_environments"))
	if err := tx.QueryRowContext(ctx, query, environmentID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrEnvironmentNotFound
	}
	if service, ok := websession.CurrentServicePrincipal(ctx); ok {
		if service.EnvironmentID != environmentID || service.ID == "" {
			return ErrEnvironmentNotFound
		}
		if err := checkCaptureToken(ctx, tx, environmentID, service.ID); err != nil {
			if errors.Is(err, ErrInvalidToken) {
				return ErrEnvironmentNotFound
			}
			return err
		}
		return nil
	}
	principal, ok := websession.CurrentPrincipal(ctx)
	if !ok {
		return ErrEnvironmentNotFound
	}
	if principal.Issuer == websession.OpenIssuer && config.OpenWorkspace && principal.Admin {
		return nil
	}
	if !config.LocalAuth || !localUserActive(ctx, tx, principal) {
		return ErrEnvironmentNotFound
	}
	if principal.Admin {
		return nil
	}
	var role access.Role
	query = fmt.Sprintf(`SELECT m.Role FROM %s AS e JOIN %s AS m ON m.ProjectID = e.ProjectID WHERE e.ID = ? AND m.Issuer = ? AND m.Subject = ?`, tenant("project_environments"), tenant("project_memberships"))
	if err := tx.QueryRowContext(ctx, query, environmentID, principal.Issuer, principal.Subject).Scan(&role); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrEnvironmentNotFound
		}
		return err
	}
	if !role.Allows(access.WriteMessages) {
		return ErrEnvironmentNotFound
	}
	return nil
}
