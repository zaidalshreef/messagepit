package storage

import (
	"context"
	"database/sql"
	"fmt"
)

const maxSafeTemplateClientID = 1<<53 - 1

// EmailTemplateClientIdentity contains persistent local simulation IDs.
type EmailTemplateClientIdentity struct {
	ClientID int64
	ServerID int64
}

// GetEmailClientTemplate resolves a scoped reference or issued client ID.
// Missing or ambiguous identity mappings fail closed rather than selecting a record.
func GetEmailClientTemplate(ctx context.Context, environmentID, identifier string) (EmailTemplate, EmailTemplateClientIdentity, error) {
	var identity EmailTemplateClientIdentity
	if environmentID == "" || identifier == "" || !ValidEmailTemplateReference(identifier) {
		return EmailTemplate{}, identity, ErrEmailTemplateNotFound
	}
	query := fmt.Sprintf(`SELECT t.ID, t.Name, t.Reference, t.Subject, t.TextBody, t.HTMLBody, t.Revision, t.Created, t.Updated, i.ClientID, e.ServerID
		FROM %s t LEFT JOIN %s i ON i.TemplateID = t.ID AND i.EnvironmentID = t.EnvironmentID
		LEFT JOIN %s e ON e.EnvironmentID = t.EnvironmentID
		WHERE t.EnvironmentID = ? AND (t.Reference = ? OR CAST(i.ClientID AS TEXT) = ?) ORDER BY t.ID LIMIT 2`,
		tenant("email_templates"), tenant("template_client_identities"), tenant("template_client_environments"))
	rows, err := db.QueryContext(ctx, query, environmentID, identifier, identifier)
	if err != nil {
		return EmailTemplate{}, identity, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return EmailTemplate{}, identity, err
		}
		return EmailTemplate{}, identity, ErrEmailTemplateNotFound
	}
	var clientID, serverID sql.NullInt64
	template, err := scanEmailTemplate(rows, &clientID, &serverID)
	if err != nil {
		return EmailTemplate{}, identity, err
	}
	if !clientID.Valid || clientID.Int64 <= 0 || clientID.Int64 > maxSafeTemplateClientID || !serverID.Valid || serverID.Int64 <= 0 || serverID.Int64 > maxSafeTemplateClientID {
		return EmailTemplate{}, identity, ErrUnreadableEmailTemplate
	}
	if rows.Next() {
		return EmailTemplate{}, identity, ErrUnreadableEmailTemplate
	}
	if err := rows.Err(); err != nil {
		return EmailTemplate{}, identity, err
	}
	identity.ClientID, identity.ServerID = clientID.Int64, serverID.Int64
	return template, identity, nil
}
