package storage

import (
	"context"
	"errors"
	"strings"

	"github.com/rqlite/gorqlite"
	rqlitedriver "github.com/rqlite/gorqlite/stdlib"
)

// rqliteBatch uses the server's atomic batch API; database/sql transactions
// in the rqlite driver do not provide commit or rollback.
func rqliteBatch(ctx context.Context, statements []gorqlite.ParameterizedStatement) ([]gorqlite.RequestResult, error) {
	if err := invokeMaildropLeaseMutationHook("rqlite-batch"); err != nil {
		return nil, err
	}
	connection, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer connection.Close()
	var results []gorqlite.RequestResult
	err = connection.Raw(func(raw any) error {
		driver, ok := raw.(*rqlitedriver.Conn)
		if !ok {
			return errors.New("unexpected rqlite database connection")
		}
		if err := driver.SetExecutionWithTransaction(true); err != nil {
			return err
		}
		var err error
		results, err = driver.RequestParameterizedContext(ctx, statements)
		return err
	})
	return results, err
}

// applyRqliteSchema commits a schema change and its marker together.
func applyRqliteSchema(script, marker, version string) error {
	scripts := []string{script}
	if version == "4.17.0" || version == "4.20.0" || version == "4.34.0" || version == "4.39.0" || version == "4.44.0" || version == "4.53.0" {
		// Execute each simple DDL statement in the same atomic batch as its marker.
		scripts = nil
		for _, statement := range strings.Split(script, ";") {
			if statement = strings.TrimSpace(statement); statement != "" {
				scripts = append(scripts, statement)
			}
		}
		if version == "4.17.0" && len(scripts) != 3 || version == "4.20.0" && len(scripts) != 2 || version == "4.34.0" && len(scripts) != 5 || version == "4.39.0" && len(scripts) != 3 || version == "4.44.0" && len(scripts) != 2 || version == "4.53.0" && len(scripts) != 4 {
			return errors.New("invalid rqlite schema migration")
		}
	}
	statements := make([]gorqlite.ParameterizedStatement, 0, len(scripts)+1)
	for _, statement := range scripts {
		statements = append(statements, gorqlite.ParameterizedStatement{Query: statement})
	}
	statements = append(statements, gorqlite.ParameterizedStatement{Query: marker, Arguments: []any{version}})
	results, err := rqliteBatch(context.Background(), statements)
	if err != nil {
		return err
	}
	if len(results) != len(statements) {
		return errors.New("failed to apply rqlite schema")
	}
	for _, result := range results {
		if result.Write == nil {
			return errors.New("failed to apply rqlite schema")
		}
	}
	return nil
}

func storeRqliteMessage(ctx context.Context, summarySQL string, summaryArgs []any, dataSQL string, dataArgs []any, id string, tags []string) error {
	statements := []gorqlite.ParameterizedStatement{
		{Query: summarySQL, Arguments: summaryArgs},
		{Query: dataSQL, Arguments: dataArgs},
	}
	insertTag, insertLink := capturedEmailTagSQL("")
	for _, tag := range tags {
		statements = append(statements,
			gorqlite.ParameterizedStatement{Query: insertTag, Arguments: []any{tag, ""}},
			gorqlite.ParameterizedStatement{Query: insertLink, Arguments: []any{id, "", tag}},
		)
	}
	results, err := rqliteBatch(ctx, statements)
	if err != nil {
		return err
	}
	if len(results) != len(statements) {
		return errors.New("invalid rqlite capture response")
	}
	for _, result := range results {
		if result.Write == nil {
			return errors.New("invalid rqlite capture response")
		}
	}
	return nil
}
