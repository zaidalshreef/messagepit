package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/websession"
)

func withEnvironmentWrite(ctx context.Context, environmentID string, write func(context.Context, *sql.Tx) error) error {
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
	if err := checkEnvironmentWriter(ctx, tx, environmentID); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return tx.Commit()
}

func checkEnvironmentWriter(ctx context.Context, tx *sql.Tx, environmentID string) error {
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
