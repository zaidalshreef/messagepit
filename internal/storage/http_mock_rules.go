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

	"github.com/lithammer/shortuuid/v4"
)

// MaxHTTPMockRules bounds rules in one environment or imported fixture.
const MaxHTTPMockRules = 100

// MaxHTTPMockDelayMS bounds how long a matched request can hold an HTTP handler.
const MaxHTTPMockDelayMS = 10000

var (
	ErrInvalidHTTPMock    = errors.New("invalid HTTP mock rule")
	ErrHTTPMockConflict   = errors.New("HTTP mock already exists or rule limit reached")
	ErrHTTPMockChanged    = errors.New("HTTP mock changed since it was loaded")
	ErrHTTPMockNotFound   = errors.New("HTTP mock not found")
	ErrUnreadableHTTPMock = errors.New("stored HTTP mock is invalid")
)

// HTTPMockRule is an exact method and path match in a project environment.
type HTTPMockRule struct {
	ID          string             `json:"id"`
	Method      string             `json:"method"`
	Path        string             `json:"path"`
	Status      int                `json:"status"`
	ContentType string             `json:"content_type"`
	Body        string             `json:"body"`
	Headers     []HTTPMockHeader   `json:"headers"`
	DelayMS     int                `json:"delay_ms"`
	Matchers    HTTPMockMatchers   `json:"matchers"`
	Scenarios   []HTTPMockScenario `json:"scenarios"`
	CallCount   int                `json:"call_count"`
	Created     time.Time          `json:"created_at"`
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
	if rule.Status < 200 || rule.Status > 599 || len(rule.Body) > 4096 || !utf8.ValidString(rule.Body) || ((rule.Status == 204 || rule.Status == 205 || rule.Status == 304) && rule.Body != "") || rule.DelayMS < 0 || rule.DelayMS > MaxHTTPMockDelayMS {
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
	if validateHTTPMockMatchers(&rule.Matchers) != nil {
		return ErrInvalidHTTPMock
	}
	if rule.Matchers.Query == nil {
		rule.Matchers.Query = []HTTPMockMatcher{}
	}
	if rule.Matchers.Header == nil {
		rule.Matchers.Header = []HTTPMockMatcher{}
	}
	if validateHTTPMockTemplates(rule.Body, rule.Headers) != nil {
		return ErrInvalidHTTPMock
	}
	if validateHTTPMockScenarios(rule.Scenarios) != nil {
		return ErrInvalidHTTPMock
	}
	if rule.Scenarios == nil {
		rule.Scenarios = []HTTPMockScenario{}
	}
	if len(rule.Scenarios) > 0 && !httpMockPrimaryMatchesScenario(rule, rule.Scenarios[0]) {
		return ErrInvalidHTTPMock
	}
	if rule.CallCount < 0 || rule.CallCount > MaxHTTPMockCallCount {
		return ErrInvalidHTTPMock
	}
	return nil
}

// ListHTTPMockRules lists rules belonging to one environment.
func ListHTTPMockRules(ctx context.Context, environmentID string) ([]HTTPMockRule, error) {
	if environmentID == "" {
		return nil, ErrEnvironmentNotFound
	}
	query := fmt.Sprintf(`SELECT ID, Method, Path, Status, ContentType, Body, Headers, DelayMS, Matchers, Scenarios, CallCount, Created FROM %s WHERE EnvironmentID = ? ORDER BY Method, Path LIMIT ?`, tenant("http_mock_rules"))
	rows, err := db.QueryContext(ctx, query, environmentID, MaxHTTPMockRules)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rules := []HTTPMockRule{}
	for rows.Next() {
		var rule HTTPMockRule
		var created int64
		var headers, matchers, scenarios string
		if err := rows.Scan(&rule.ID, &rule.Method, &rule.Path, &rule.Status, &rule.ContentType, &rule.Body, &headers, &rule.DelayMS, &matchers, &scenarios, &rule.CallCount, &created); err != nil {
			return nil, err
		}
		rule.Headers, err = storedHTTPMockHeaders(headers)
		if err != nil {
			return nil, err
		}
		rule.Matchers, err = storedHTTPMockMatchers(matchers)
		if err != nil {
			return nil, err
		}
		rule.Scenarios, err = storedHTTPMockScenarios(scenarios)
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
	input.CallCount = 0
	input.Created = time.Now().UTC().Truncate(time.Millisecond)
	created := false
	err := withEnvironmentWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		created, err = insertHTTPMockRule(ctx, tx, environmentID, input)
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

func insertHTTPMockRule(ctx context.Context, tx *sql.Tx, environmentID string, input HTTPMockRule) (bool, error) {
	query := fmt.Sprintf(`INSERT INTO %s (ID, EnvironmentID, Method, Path, Status, ContentType, Body, Headers, DelayMS, Matchers, Scenarios, CallCount, Created)
		SELECT ?, ID, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM %s WHERE ID = ? AND (SELECT count(*) FROM %s WHERE EnvironmentID = ?) < ?
		ON CONFLICT(EnvironmentID, Method, Path) DO NOTHING`, tenant("http_mock_rules"), tenant("project_environments"), tenant("http_mock_rules"))
	result, err := tx.ExecContext(ctx, query, input.ID, input.Method, input.Path, input.Status, input.ContentType, input.Body, httpMockHeadersJSON(input.Headers), input.DelayMS, httpMockMatchersJSON(input.Matchers), httpMockScenariosJSON(input.Scenarios), 0, input.Created.UnixMilli(), environmentID, environmentID, MaxHTTPMockRules)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}

// ImportHTTPMockRules creates an entire fixture or leaves the environment unchanged.
func ImportHTTPMockRules(ctx context.Context, environmentID string, inputs []HTTPMockRule) error {
	if environmentID == "" || len(inputs) > MaxHTTPMockRules {
		return ErrInvalidHTTPMock
	}
	rules := append([]HTTPMockRule(nil), inputs...)
	for i := range rules {
		if err := validateHTTPMock(&rules[i]); err != nil {
			return err
		}
		rules[i].ID = shortuuid.New()
		rules[i].CallCount = 0
		rules[i].Created = time.Now().UTC().Truncate(time.Millisecond)
	}
	return withEnvironmentWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
		if len(rules) == 0 {
			// Acquire the same writer lock before checking an empty import's authority.
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+tenant("http_mock_rules")+` WHERE 0`); err != nil {
				return err
			}
		}
		for _, rule := range rules {
			created, err := insertHTTPMockRule(ctx, tx, environmentID, rule)
			if err != nil {
				return err
			}
			if !created {
				// Return a conflict only while the caller still has write authority.
				if err := checkEnvironmentWriter(ctx, tx, environmentID); err != nil {
					return err
				}
				return ErrHTTPMockConflict
			}
		}
		return nil
	})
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
	err := withEnvironmentWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
		query := fmt.Sprintf(`UPDATE %s SET Method = ?, Path = ?, Status = ?, ContentType = ?, Body = ?, Headers = ?, DelayMS = ?, Matchers = ?, Scenarios = ?, CallCount = 0
			WHERE EnvironmentID = ? AND ID = ? AND Method = ? AND Path = ? AND Status = ? AND ContentType = ? AND Body = ? AND Headers = ? AND DelayMS = ? AND Matchers = ? AND Scenarios = ?
			AND NOT EXISTS (SELECT 1 FROM %s WHERE EnvironmentID = ? AND Method = ? AND Path = ? AND ID <> ?)`,
			tenant("http_mock_rules"), tenant("http_mock_rules"))
		result, err := tx.ExecContext(ctx, query, input.Method, input.Path, input.Status, input.ContentType, input.Body, httpMockHeadersJSON(input.Headers), input.DelayMS, httpMockMatchersJSON(input.Matchers), httpMockScenariosJSON(input.Scenarios),
			environmentID, id, expected.Method, expected.Path, expected.Status, expected.ContentType, expected.Body, httpMockHeadersJSON(expected.Headers), expected.DelayMS, httpMockMatchersJSON(expected.Matchers), httpMockScenariosJSON(expected.Scenarios),
			environmentID, input.Method, input.Path, id)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		var current HTTPMockRule
		var headers, matchers, scenarios string
		var currentDelay, currentCount int
		query = fmt.Sprintf(`SELECT Method, Path, Status, ContentType, Body, Headers, DelayMS, Matchers, Scenarios, CallCount, Created FROM %s WHERE EnvironmentID = ? AND ID = ?`, tenant("http_mock_rules"))
		err = tx.QueryRowContext(ctx, query, environmentID, id).Scan(&current.Method, &current.Path, &current.Status, &current.ContentType, &current.Body, &headers, &currentDelay, &matchers, &scenarios, &currentCount, &created)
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
		current.Matchers, err = storedHTTPMockMatchers(matchers)
		if err != nil {
			if count > 0 {
				return ErrUnreadableHTTPMock
			}
			outcome = ErrUnreadableHTTPMock
			return nil
		}
		current.Scenarios, err = storedHTTPMockScenarios(scenarios)
		if err != nil {
			if count > 0 {
				return ErrUnreadableHTTPMock
			}
			outcome = ErrUnreadableHTTPMock
			return nil
		}
		current.DelayMS = currentDelay
		current.CallCount = currentCount
		if count == 0 {
			if validateHTTPMock(&current) != nil {
				outcome = ErrUnreadableHTTPMock
			} else if current.Method == expected.Method && current.Path == expected.Path && current.Status == expected.Status && current.ContentType == expected.ContentType && current.Body == expected.Body && httpMockHeadersJSON(current.Headers) == httpMockHeadersJSON(expected.Headers) && current.DelayMS == expected.DelayMS && httpMockMatchersJSON(current.Matchers) == httpMockMatchersJSON(expected.Matchers) && httpMockScenariosJSON(current.Scenarios) == httpMockScenariosJSON(expected.Scenarios) {
				outcome = ErrHTTPMockConflict
			} else {
				outcome = ErrHTTPMockChanged
			}
			return nil
		}
		return recordHTTPMockHistory(ctx, tx, environmentID, id, expected)
	})
	if err != nil {
		return HTTPMockRule{}, err
	}
	if outcome != nil {
		return HTTPMockRule{}, outcome
	}
	input.ID = id
	input.CallCount = 0
	input.Created = time.UnixMilli(created).UTC()
	return input, nil
}

// DeleteHTTPMockRule deletes only a rule in the authorized environment.
func DeleteHTTPMockRule(ctx context.Context, environmentID, id string) error {
	if environmentID == "" || id == "" {
		return ErrHTTPMockNotFound
	}
	deleted := false
	err := withEnvironmentWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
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
