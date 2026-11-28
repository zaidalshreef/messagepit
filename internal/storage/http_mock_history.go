package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// MaxHTTPMockHistory bounds retained prior configurations per rule.
const MaxHTTPMockHistory = 20

// HTTPMockHistoryEntry is a prior configuration of one mock rule.
type HTTPMockHistoryEntry struct {
	ID          int64              `json:"id"`
	Method      string             `json:"method"`
	Path        string             `json:"path"`
	Status      int                `json:"status"`
	ContentType string             `json:"content_type"`
	Body        string             `json:"body"`
	Headers     []HTTPMockHeader   `json:"headers"`
	DelayMS     int                `json:"delay_ms"`
	Matchers    HTTPMockMatchers   `json:"matchers"`
	Scenarios   []HTTPMockScenario `json:"scenarios"`
	Created     time.Time          `json:"created_at"`
}

func (entry HTTPMockHistoryEntry) rule() HTTPMockRule {
	return HTTPMockRule{
		Method: entry.Method, Path: entry.Path, Status: entry.Status, ContentType: entry.ContentType,
		Body: entry.Body, Headers: entry.Headers, DelayMS: entry.DelayMS, Matchers: entry.Matchers, Scenarios: entry.Scenarios,
	}
}

func parseHTTPMockHistoryID(historyID string) (int64, error) {
	id, err := strconv.ParseInt(historyID, 10, 64)
	if err != nil || id < 1 {
		return 0, ErrHTTPMockNotFound
	}
	return id, nil
}

// recordHTTPMockHistory stores the previous rule fields after a successful update.
func recordHTTPMockHistory(ctx context.Context, tx *sql.Tx, environmentID, ruleID string, previous HTTPMockRule) error {
	query := fmt.Sprintf(`INSERT INTO %s (RuleID, EnvironmentID, Method, Path, Status, ContentType, Body, Headers, DelayMS, Matchers, Scenarios, Created)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, tenant("http_mock_rule_history"))
	if _, err := tx.ExecContext(ctx, query, ruleID, environmentID, previous.Method, previous.Path, previous.Status, previous.ContentType, previous.Body,
		httpMockHeadersJSON(previous.Headers), previous.DelayMS, httpMockMatchersJSON(previous.Matchers), httpMockScenariosJSON(previous.Scenarios), time.Now().UTC().UnixMilli()); err != nil {
		return err
	}
	query = fmt.Sprintf(`DELETE FROM %s WHERE EnvironmentID = ? AND RuleID = ? AND ID NOT IN
		(SELECT ID FROM %s WHERE EnvironmentID = ? AND RuleID = ? ORDER BY ID DESC LIMIT ?)`,
		tenant("http_mock_rule_history"), tenant("http_mock_rule_history"))
	_, err := tx.ExecContext(ctx, query, environmentID, ruleID, environmentID, ruleID, MaxHTTPMockHistory)
	return err
}

func scanHTTPMockHistory(row interface {
	Scan(dest ...any) error
}) (HTTPMockHistoryEntry, error) {
	var entry HTTPMockHistoryEntry
	var headers, matchers, scenarios string
	var created int64
	if err := row.Scan(&entry.ID, &entry.Method, &entry.Path, &entry.Status, &entry.ContentType, &entry.Body, &headers, &entry.DelayMS, &matchers, &scenarios, &created); err != nil {
		return HTTPMockHistoryEntry{}, err
	}
	var err error
	entry.Headers, err = storedHTTPMockHeaders(headers)
	if err != nil {
		return HTTPMockHistoryEntry{}, ErrUnreadableHTTPMock
	}
	entry.Matchers, err = storedHTTPMockMatchers(matchers)
	if err != nil {
		return HTTPMockHistoryEntry{}, ErrUnreadableHTTPMock
	}
	entry.Scenarios, err = storedHTTPMockScenarios(scenarios)
	if err != nil {
		return HTTPMockHistoryEntry{}, ErrUnreadableHTTPMock
	}
	rule := entry.rule()
	if validateHTTPMock(&rule) != nil {
		return HTTPMockHistoryEntry{}, ErrUnreadableHTTPMock
	}
	entry.Headers, entry.Matchers, entry.Scenarios = rule.Headers, rule.Matchers, rule.Scenarios
	entry.ContentType, entry.Method = rule.ContentType, rule.Method
	entry.Created = time.UnixMilli(created).UTC()
	return entry, nil
}

func httpMockRuleExists(ctx context.Context, environmentID, ruleID string) error {
	if environmentID == "" || ruleID == "" {
		return ErrHTTPMockNotFound
	}
	query := fmt.Sprintf(`SELECT 1 FROM %s WHERE EnvironmentID = ? AND ID = ?`, tenant("http_mock_rules"))
	var found int
	err := db.QueryRowContext(ctx, query, environmentID, ruleID).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrHTTPMockNotFound
	}
	return err
}

// ListHTTPMockHistory returns newest-first prior configurations for one rule.
func ListHTTPMockHistory(ctx context.Context, environmentID, ruleID string) ([]HTTPMockHistoryEntry, error) {
	if err := httpMockRuleExists(ctx, environmentID, ruleID); err != nil {
		return nil, err
	}
	query := fmt.Sprintf(`SELECT h.ID, h.Method, h.Path, h.Status, h.ContentType, h.Body, h.Headers, h.DelayMS, h.Matchers, h.Scenarios, h.Created
		FROM %s h JOIN %s r ON r.ID = h.RuleID AND r.EnvironmentID = h.EnvironmentID
		WHERE h.EnvironmentID = ? AND h.RuleID = ? ORDER BY h.ID DESC LIMIT ?`,
		tenant("http_mock_rule_history"), tenant("http_mock_rules"))
	rows, err := db.QueryContext(ctx, query, environmentID, ruleID, MaxHTTPMockHistory)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []HTTPMockHistoryEntry{}
	for rows.Next() {
		entry, err := scanHTTPMockHistory(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, entry)
	}
	return items, rows.Err()
}

// GetHTTPMockHistory reads one prior configuration while its rule still exists.
func GetHTTPMockHistory(ctx context.Context, environmentID, ruleID, historyID string) (HTTPMockHistoryEntry, error) {
	id, err := parseHTTPMockHistoryID(historyID)
	if err != nil || environmentID == "" || ruleID == "" {
		return HTTPMockHistoryEntry{}, ErrHTTPMockNotFound
	}
	query := fmt.Sprintf(`SELECT h.ID, h.Method, h.Path, h.Status, h.ContentType, h.Body, h.Headers, h.DelayMS, h.Matchers, h.Scenarios, h.Created
		FROM %s h JOIN %s r ON r.ID = h.RuleID AND r.EnvironmentID = h.EnvironmentID
		WHERE h.EnvironmentID = ? AND h.RuleID = ? AND h.ID = ?`,
		tenant("http_mock_rule_history"), tenant("http_mock_rules"))
	entry, err := scanHTTPMockHistory(db.QueryRowContext(ctx, query, environmentID, ruleID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return HTTPMockHistoryEntry{}, ErrHTTPMockNotFound
	}
	return entry, err
}

// RestoreHTTPMockRuleFromHistory applies a history snapshot as a normal update.
func RestoreHTTPMockRuleFromHistory(ctx context.Context, environmentID, ruleID, historyID string, expected HTTPMockRule) (HTTPMockRule, error) {
	entry, err := GetHTTPMockHistory(ctx, environmentID, ruleID, historyID)
	if err != nil {
		return HTTPMockRule{}, err
	}
	return UpdateHTTPMockRule(ctx, environmentID, ruleID, entry.rule(), expected)
}
