package storage

import (
	"context"
	"errors"

	"github.com/rqlite/gorqlite"
	rqlitedriver "github.com/rqlite/gorqlite/stdlib"
)

// rqliteBatch uses the server's atomic batch API; database/sql transactions
// in the rqlite driver do not provide commit or rollback.
func rqliteBatch(ctx context.Context, statements []gorqlite.ParameterizedStatement) ([]gorqlite.RequestResult, error) {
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
	statements := []gorqlite.ParameterizedStatement{
		{Query: script},
		{Query: marker, Arguments: []any{version}},
	}
	results, err := rqliteBatch(context.Background(), statements)
	if err != nil {
		return err
	}
	if len(results) != len(statements) || results[0].Write == nil || results[1].Write == nil {
		return errors.New("failed to apply rqlite schema")
	}
	return nil
}

func storeRqliteMessage(ctx context.Context, summarySQL string, summaryArgs []any, dataSQL string, dataArgs []any) error {
	statements := []gorqlite.ParameterizedStatement{
		{Query: summarySQL, Arguments: summaryArgs},
		{Query: dataSQL, Arguments: dataArgs},
	}
	results, err := rqliteBatch(ctx, statements)
	if err != nil {
		return err
	}
	if len(results) != len(statements) || results[0].Write == nil || results[1].Write == nil {
		return errors.New("invalid rqlite capture response")
	}
	return nil
}
