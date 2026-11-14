package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/coreydaley/messagepit/internal/mailtemplate"
)

// Acquire SQLite's writer lock before inspecting a layout or writer identity.
// The false predicate makes this a no-op without firing row triggers.
func lockEmailTemplateWrite(ctx context.Context, tx *sql.Tx) error {
	query := fmt.Sprintf(`UPDATE %s SET ID = ID WHERE 0`, tenant("email_templates"))
	_, err := tx.ExecContext(ctx, query)
	return err
}

// checkEmailLayout runs within the same transaction as the template write.
func checkEmailLayout(ctx context.Context, tx *sql.Tx, environmentID, id string) error {
	if id == "" {
		return nil
	}
	query := fmt.Sprintf(`SELECT %s FROM %s WHERE EnvironmentID = ? AND ID = ? AND Kind = 'Layout'`, emailTemplateColumns, tenant("email_templates"))
	_, err := scanEmailTemplate(tx.QueryRowContext(ctx, query, environmentID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrEmailTemplateLayout
	}
	return err
}

// GetEmailLayout reads a validated layout only from the selected environment.
func GetEmailLayout(ctx context.Context, environmentID, id string) (mailtemplate.Definition, error) {
	item, err := GetEmailTemplate(ctx, environmentID, id)
	if errors.Is(err, ErrEmailTemplateNotFound) || err == nil && item.Kind != "Layout" {
		return mailtemplate.Definition{}, ErrEmailTemplateLayout
	}
	if err != nil {
		return mailtemplate.Definition{}, err
	}
	return item.Definition(), nil
}

// ResolveEmailTemplateLayout returns the layout belonging to this exact saved
// revision. Historical revisions carry their own layout snapshot; live reads
// recheck the current template and layout together in one database statement.
func ResolveEmailTemplateLayout(ctx context.Context, environmentID string, item EmailTemplate) (*mailtemplate.Definition, error) {
	if item.Kind != "" && item.Kind != "Standard" {
		return nil, ErrInvalidEmailTemplate
	}
	if item.LayoutID == "" {
		return nil, nil
	}
	if item.layoutSnapshot != nil {
		if environmentID == "" || item.snapshotEnv != environmentID {
			return nil, ErrEmailTemplateLayout
		}
		return item.layoutSnapshot, nil
	}
	query := fmt.Sprintf(`SELECT l.ID, l.Name, l.Reference, l.Subject, l.TextBody, l.HTMLBody, l.Revision, l.Created, l.Updated, l.Kind, l.LayoutID
		FROM %s t JOIN %s l ON l.ID = t.LayoutID AND l.EnvironmentID = t.EnvironmentID AND l.Kind = 'Layout'
		WHERE t.EnvironmentID = ? AND t.ID = ? AND t.Revision = ? AND t.Kind = 'Standard' AND t.LayoutID = ?
		AND t.Name = ? AND t.Reference = ? AND t.Subject = ? AND t.TextBody = ? AND t.HTMLBody = ?`, tenant("email_templates"), tenant("email_templates"))
	layout, err := scanEmailTemplate(db.QueryRowContext(ctx, query, environmentID, item.ID, item.Revision, item.LayoutID,
		item.Name, item.Reference, item.Subject, item.Text, item.HTML))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrEmailTemplateChanged
	}
	if err != nil {
		return nil, err
	}
	definition := layout.Definition()
	return &definition, nil
}
