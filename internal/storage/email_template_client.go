package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

const maxSafeTemplateClientID = 1<<53 - 1

// EmailTemplateClientIdentity contains persistent local simulation IDs.
type EmailTemplateClientIdentity struct {
	ClientID int64
	ServerID int64
}

// EmailClientTemplateSummary is a bounded metadata snapshot for one template.
type EmailClientTemplateSummary struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Reference string `json:"reference"`
	Revision  int64  `json:"revision"`
	ClientID  int64  `json:"client_id"`
}

// ListEmailClientTemplates returns a count and page from one scoped snapshot.
func ListEmailClientTemplates(ctx context.Context, environmentID string, count, offset int, empty bool) ([]EmailClientTemplateSummary, int, int64, error) {
	if environmentID == "" || count < 1 || count > 500 || offset < 0 || offset > 10000 {
		return nil, 0, 0, ErrInvalidCapturePage
	}
	query := fmt.Sprintf(`WITH matched AS (
		SELECT t.ID, t.Name, t.Reference, t.Revision, i.ClientID FROM %s t
		LEFT JOIN %s i ON i.TemplateID = t.ID AND i.EnvironmentID = t.EnvironmentID
		WHERE t.EnvironmentID = ? AND ? = 0
	), totals AS (SELECT COUNT(*) AS n, COALESCE(SUM(CASE WHEN ClientID IS NULL THEN 1 ELSE 0 END), 0) AS missing FROM matched),
	page AS (SELECT * FROM matched ORDER BY ClientID, ID LIMIT ? OFFSET ?)
	SELECT e.ServerID, totals.n, totals.missing, page.ID, page.Name, page.Reference, page.Revision, page.ClientID
	FROM %s e CROSS JOIN totals LEFT JOIN page ON 1 WHERE e.EnvironmentID = ?`,
		tenant("email_templates"), tenant("template_client_identities"), tenant("template_client_environments"))
	filterEmpty := 0
	if empty {
		filterEmpty = 1
	}
	rows, err := db.QueryContext(ctx, query, environmentID, filterEmpty, count, offset, environmentID)
	if err != nil {
		return nil, 0, 0, preferContextError(ctx, err)
	}
	defer rows.Close()
	items := []EmailClientTemplateSummary{}
	var total int
	var serverID int64
	found := false
	for rows.Next() {
		found = true
		var missing int
		var id, name, reference sql.NullString
		var revision, clientID sql.NullInt64
		if err := rows.Scan(&serverID, &total, &missing, &id, &name, &reference, &revision, &clientID); err != nil {
			return nil, 0, 0, preferContextError(ctx, err)
		}
		if serverID <= 0 || serverID > maxSafeTemplateClientID || total > MaxEmailTemplates || missing != 0 {
			return nil, 0, 0, ErrUnreadableEmailTemplate
		}
		if !id.Valid {
			continue
		}
		name.String = strings.TrimSpace(name.String)
		if id.String == "" || !name.Valid || !validEmailTemplateName(name.String) || !reference.Valid || !ValidEmailTemplateReference(reference.String) || !revision.Valid || revision.Int64 < 1 || revision.Int64 > 1<<52 || !clientID.Valid || clientID.Int64 <= 0 || clientID.Int64 > maxSafeTemplateClientID {
			return nil, 0, 0, ErrUnreadableEmailTemplate
		}
		items = append(items, EmailClientTemplateSummary{ID: id.String, Name: name.String, Reference: reference.String, Revision: revision.Int64, ClientID: clientID.Int64})
	}
	if err := rows.Err(); err != nil {
		return nil, 0, 0, preferContextError(ctx, err)
	}
	if !found {
		return nil, 0, 0, ErrEnvironmentNotFound
	}
	return items, total, serverID, ctx.Err()
}

// EmailClientTemplatesStillCurrent checks that returned metadata remains owned and unchanged.
func EmailClientTemplatesStillCurrent(ctx context.Context, environmentID string, serverID int64, items []EmailClientTemplateSummary) (bool, error) {
	if environmentID == "" || serverID <= 0 || serverID > maxSafeTemplateClientID || len(items) > MaxEmailTemplates {
		return false, ErrInvalidCapturePage
	}
	if len(items) == 0 {
		var serverExists bool
		query := fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s WHERE EnvironmentID = ? AND ServerID = ?)`, tenant("template_client_environments"))
		if err := db.QueryRowContext(ctx, query, environmentID, serverID).Scan(&serverExists); err != nil {
			return false, preferContextError(ctx, err)
		}
		return serverExists, ctx.Err()
	}
	encoded, err := json.Marshal(items)
	if err != nil {
		return false, err
	}
	query := fmt.Sprintf(`SELECT COUNT(*) FROM json_each(?) r JOIN %s t ON t.ID = json_extract(r.value, '$.id') AND t.EnvironmentID = ?
		JOIN %s i ON i.TemplateID = t.ID AND i.EnvironmentID = t.EnvironmentID
		JOIN %s e ON e.EnvironmentID = t.EnvironmentID AND e.ServerID = ?
		WHERE t.Name = json_extract(r.value, '$.name') AND t.Reference = json_extract(r.value, '$.reference')
		AND t.Revision = json_extract(r.value, '$.revision') AND i.ClientID = json_extract(r.value, '$.client_id')`,
		tenant("email_templates"), tenant("template_client_identities"), tenant("template_client_environments"))
	var count int
	if err := db.QueryRowContext(ctx, query, string(encoded), environmentID, serverID).Scan(&count); err != nil {
		return false, preferContextError(ctx, err)
	}
	return count == len(items), ctx.Err()
}

// EmailClientTemplateStillCurrent verifies the exact scoped body and identity.
func EmailClientTemplateStillCurrent(ctx context.Context, environmentID string, template EmailTemplate, identity EmailTemplateClientIdentity) (bool, error) {
	if environmentID == "" || template.ID == "" || identity.ClientID <= 0 || identity.ClientID > maxSafeTemplateClientID || identity.ServerID <= 0 || identity.ServerID > maxSafeTemplateClientID {
		return false, ErrInvalidCapturePage
	}
	query := fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s t
		JOIN %s i ON i.TemplateID = t.ID AND i.EnvironmentID = t.EnvironmentID
		JOIN %s e ON e.EnvironmentID = t.EnvironmentID
		WHERE t.EnvironmentID = ? AND t.ID = ? AND i.ClientID = ? AND e.ServerID = ?
		AND t.Name = ? AND t.Reference = ? AND t.Revision = ? AND t.Subject = ? AND t.TextBody = ? AND t.HTMLBody = ?)`,
		tenant("email_templates"), tenant("template_client_identities"), tenant("template_client_environments"))
	var current bool
	if err := db.QueryRowContext(ctx, query, environmentID, template.ID, identity.ClientID, identity.ServerID,
		template.Name, template.Reference, template.Revision, template.Subject, template.Text, template.HTML).Scan(&current); err != nil {
		return false, preferContextError(ctx, err)
	}
	return current, ctx.Err()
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
