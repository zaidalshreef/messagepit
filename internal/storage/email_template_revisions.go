package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/coreydaley/messagepit/internal/mailtemplate"
)

// MaxEmailTemplateRevisions bounds storage per template, including the current version.
const MaxEmailTemplateRevisions = 20

type EmailTemplateRevision struct {
	Revision int64     `json:"revision"`
	Updated  time.Time `json:"updated_at"`
}

// recordEmailTemplateRevision runs in the same transaction as the template write.
func recordEmailTemplateRevision(ctx context.Context, tx *sql.Tx, environmentID, id string) error {
	query := fmt.Sprintf(`INSERT INTO %s (TemplateID, EnvironmentID, Name, Reference, Subject, TextBody, HTMLBody, Revision, Created, Updated, Kind, LayoutID, LayoutText, LayoutHTML)
		SELECT t.ID, t.EnvironmentID, t.Name, t.Reference, t.Subject, t.TextBody, t.HTMLBody, t.Revision, t.Created, t.Updated, t.Kind, t.LayoutID, COALESCE(l.TextBody, ''), COALESCE(l.HTMLBody, '')
		FROM %s t LEFT JOIN %s l ON l.ID = t.LayoutID AND l.EnvironmentID = t.EnvironmentID AND l.Kind = 'Layout' WHERE t.EnvironmentID = ? AND t.ID = ?`, tenant("email_template_revisions"), tenant("email_templates"), tenant("email_templates"))
	if _, err := tx.ExecContext(ctx, query, environmentID, id); err != nil {
		return err
	}
	query = fmt.Sprintf(`DELETE FROM %s WHERE EnvironmentID = ? AND TemplateID = ? AND Revision NOT IN
		(SELECT Revision FROM %s WHERE EnvironmentID = ? AND TemplateID = ? ORDER BY Revision DESC LIMIT ?)`, tenant("email_template_revisions"), tenant("email_template_revisions"))
	_, err := tx.ExecContext(ctx, query, environmentID, id, environmentID, id, MaxEmailTemplateRevisions)
	return err
}

// ListEmailTemplateRevisions returns newest-first metadata without message bodies.
func ListEmailTemplateRevisions(ctx context.Context, environmentID, id string) ([]EmailTemplateRevision, error) {
	if _, err := GetEmailTemplate(ctx, environmentID, id); err != nil {
		return nil, err
	}
	query := fmt.Sprintf(`SELECT r.Revision, r.Updated FROM %s r JOIN %s t ON t.ID = r.TemplateID AND t.EnvironmentID = r.EnvironmentID
		WHERE r.EnvironmentID = ? AND r.TemplateID = ? ORDER BY r.Revision DESC LIMIT ?`, tenant("email_template_revisions"), tenant("email_templates"))
	rows, err := db.QueryContext(ctx, query, environmentID, id, MaxEmailTemplateRevisions)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []EmailTemplateRevision{}
	for rows.Next() {
		var item EmailTemplateRevision
		var updated int64
		if err := rows.Scan(&item.Revision, &updated); err != nil {
			return nil, err
		}
		item.Updated = time.UnixMilli(updated).UTC()
		items = append(items, item)
	}
	return items, rows.Err()
}

// GetEmailTemplateRevision reads a saved version only while its template exists in the environment.
func GetEmailTemplateRevision(ctx context.Context, environmentID, id string, revision int64) (EmailTemplate, error) {
	if environmentID == "" || id == "" || revision < 1 || revision > 1<<52 {
		return EmailTemplate{}, ErrEmailTemplateNotFound
	}
	query := fmt.Sprintf(`SELECT r.TemplateID, r.Name, r.Reference, r.Subject, r.TextBody, r.HTMLBody, r.Revision, r.Created, r.Updated, r.Kind, r.LayoutID, r.LayoutText, r.LayoutHTML
		FROM %s r JOIN %s t ON t.ID = r.TemplateID AND t.EnvironmentID = r.EnvironmentID
		WHERE r.EnvironmentID = ? AND r.TemplateID = ? AND r.Revision = ?`, tenant("email_template_revisions"), tenant("email_templates"))
	var layoutText, layoutHTML string
	item, err := scanEmailTemplate(db.QueryRowContext(ctx, query, environmentID, id, revision), &layoutText, &layoutHTML)
	if errors.Is(err, sql.ErrNoRows) {
		return EmailTemplate{}, ErrEmailTemplateNotFound
	}
	if err == nil && item.LayoutID != "" {
		item.layoutSnapshot = &mailtemplate.Definition{Text: layoutText, HTML: layoutHTML}
		item.snapshotEnv = environmentID
		if mailtemplate.ValidateLayout(*item.layoutSnapshot) != nil {
			return EmailTemplate{}, ErrUnreadableEmailTemplate
		}
	}
	return item, err
}
