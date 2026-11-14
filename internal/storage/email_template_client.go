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
	ID              string `json:"id"`
	Name            string `json:"name"`
	Reference       string `json:"reference"`
	Revision        int64  `json:"revision"`
	ClientID        int64  `json:"client_id"`
	Kind            string `json:"kind"`
	LayoutID        string `json:"layout_id"`
	LayoutReference string `json:"layout_reference"`
}

// ListEmailClientTemplates returns a count and page from one scoped snapshot.
func ListEmailClientTemplates(ctx context.Context, environmentID string, count, offset int, kind, layoutReference string) ([]EmailClientTemplateSummary, int, int64, error) {
	if environmentID == "" || count < 1 || count > 500 || offset < 0 || offset > 10000 {
		return nil, 0, 0, ErrInvalidCapturePage
	}
	query := fmt.Sprintf(`WITH matched AS (
		SELECT t.ID, t.Name, t.Reference, t.Revision, i.ClientID, t.Kind, t.LayoutID, COALESCE(l.Reference, '') AS LayoutReference FROM %s t
		LEFT JOIN %s i ON i.TemplateID = t.ID AND i.EnvironmentID = t.EnvironmentID
		LEFT JOIN %s l ON l.ID = t.LayoutID AND l.EnvironmentID = t.EnvironmentID AND l.Kind = 'Layout'
		WHERE t.EnvironmentID = ? AND (? = '' OR t.Kind = ?) AND (? = '' OR l.Reference = ?)
	), totals AS (SELECT COUNT(*) AS n, COALESCE(SUM(CASE WHEN ClientID IS NULL OR (LayoutID <> '' AND LayoutReference = '') THEN 1 ELSE 0 END), 0) AS missing FROM matched),
	page AS (SELECT * FROM matched ORDER BY ClientID, ID LIMIT ? OFFSET ?)
	SELECT e.ServerID, totals.n, totals.missing, page.ID, page.Name, page.Reference, page.Revision, page.ClientID, page.Kind, page.LayoutID, page.LayoutReference
	FROM %s e CROSS JOIN totals LEFT JOIN page ON 1 WHERE e.EnvironmentID = ?`,
		tenant("email_templates"), tenant("template_client_identities"), tenant("email_templates"), tenant("template_client_environments"))
	rows, err := db.QueryContext(ctx, query, environmentID, kind, kind, layoutReference, layoutReference, count, offset, environmentID)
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
		var id, name, reference, templateKind, layoutID, layoutAlias sql.NullString
		var revision, clientID sql.NullInt64
		if err := rows.Scan(&serverID, &total, &missing, &id, &name, &reference, &revision, &clientID, &templateKind, &layoutID, &layoutAlias); err != nil {
			return nil, 0, 0, preferContextError(ctx, err)
		}
		if serverID <= 0 || serverID > maxSafeTemplateClientID || total > MaxEmailTemplates || missing != 0 {
			return nil, 0, 0, ErrUnreadableEmailTemplate
		}
		if !id.Valid {
			continue
		}
		name.String = strings.TrimSpace(name.String)
		if id.String == "" || !name.Valid || !validEmailTemplateName(name.String) || !reference.Valid || !ValidEmailTemplateReference(reference.String) || !revision.Valid || revision.Int64 < 1 || revision.Int64 > 1<<52 || !clientID.Valid || clientID.Int64 <= 0 || clientID.Int64 > maxSafeTemplateClientID || !templateKind.Valid || templateKind.String != "Standard" && templateKind.String != "Layout" || !layoutID.Valid || !layoutAlias.Valid {
			return nil, 0, 0, ErrUnreadableEmailTemplate
		}
		items = append(items, EmailClientTemplateSummary{ID: id.String, Name: name.String, Reference: reference.String, Revision: revision.Int64, ClientID: clientID.Int64, Kind: templateKind.String, LayoutID: layoutID.String, LayoutReference: layoutAlias.String})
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
		LEFT JOIN %s l ON l.ID = t.LayoutID AND l.EnvironmentID = t.EnvironmentID AND l.Kind = 'Layout'
		WHERE t.Name = json_extract(r.value, '$.name') AND t.Reference = json_extract(r.value, '$.reference')
		AND t.Revision = json_extract(r.value, '$.revision') AND i.ClientID = json_extract(r.value, '$.client_id')
		AND t.Kind = json_extract(r.value, '$.kind') AND t.LayoutID = json_extract(r.value, '$.layout_id') AND COALESCE(l.Reference, '') = json_extract(r.value, '$.layout_reference')`,
		tenant("email_templates"), tenant("template_client_identities"), tenant("template_client_environments"), tenant("email_templates"))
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
		LEFT JOIN %s l ON l.ID = t.LayoutID AND l.EnvironmentID = t.EnvironmentID AND l.Kind = 'Layout'
		WHERE t.EnvironmentID = ? AND t.ID = ? AND i.ClientID = ? AND e.ServerID = ?
		AND t.Name = ? AND t.Reference = ? AND t.Revision = ? AND t.Subject = ? AND t.TextBody = ? AND t.HTMLBody = ?
		AND t.Kind = ? AND t.LayoutID = ? AND COALESCE(l.Reference, '') = ?)`,
		tenant("email_templates"), tenant("template_client_identities"), tenant("template_client_environments"), tenant("email_templates"))
	var current bool
	if err := db.QueryRowContext(ctx, query, environmentID, template.ID, identity.ClientID, identity.ServerID,
		template.Name, template.Reference, template.Revision, template.Subject, template.Text, template.HTML, template.Kind, template.LayoutID, template.LayoutReference).Scan(&current); err != nil {
		return false, preferContextError(ctx, err)
	}
	return current, ctx.Err()
}

// GetEmailClientTemplate resolves a scoped reference or issued client ID.
// Missing or ambiguous identity mappings fail closed rather than selecting a record.
func GetEmailClientTemplate(ctx context.Context, environmentID, identifier string) (EmailTemplate, EmailTemplateClientIdentity, error) {
	return getEmailClientTemplate(ctx, db, environmentID, identifier)
}

type emailClientTemplateQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func getEmailClientTemplate(ctx context.Context, reader emailClientTemplateQueryer, environmentID, identifier string) (EmailTemplate, EmailTemplateClientIdentity, error) {
	var identity EmailTemplateClientIdentity
	if environmentID == "" || identifier == "" || !ValidEmailTemplateReference(identifier) {
		return EmailTemplate{}, identity, ErrEmailTemplateNotFound
	}
	query := fmt.Sprintf(`SELECT t.ID, t.Name, t.Reference, t.Subject, t.TextBody, t.HTMLBody, t.Revision, t.Created, t.Updated, t.Kind, t.LayoutID, i.ClientID, e.ServerID, l.Reference
		FROM %s t LEFT JOIN %s i ON i.TemplateID = t.ID AND i.EnvironmentID = t.EnvironmentID
		LEFT JOIN %s e ON e.EnvironmentID = t.EnvironmentID
		LEFT JOIN %s l ON l.ID = t.LayoutID AND l.EnvironmentID = t.EnvironmentID AND l.Kind = 'Layout'
		WHERE t.EnvironmentID = ? AND (t.Reference = ? OR CAST(i.ClientID AS TEXT) = ?) ORDER BY t.ID LIMIT 2`,
		tenant("email_templates"), tenant("template_client_identities"), tenant("template_client_environments"), tenant("email_templates"))
	rows, err := reader.QueryContext(ctx, query, environmentID, identifier, identifier)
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
	var layoutAlias sql.NullString
	template, err := scanEmailTemplate(rows, &clientID, &serverID, &layoutAlias)
	if err != nil {
		return EmailTemplate{}, identity, err
	}
	if !clientID.Valid || clientID.Int64 <= 0 || clientID.Int64 > maxSafeTemplateClientID || !serverID.Valid || serverID.Int64 <= 0 || serverID.Int64 > maxSafeTemplateClientID {
		return EmailTemplate{}, identity, ErrUnreadableEmailTemplate
	}
	if template.LayoutID != "" {
		if !layoutAlias.Valid || layoutAlias.String == "" {
			return EmailTemplate{}, identity, ErrUnreadableEmailTemplate
		}
		template.LayoutReference = layoutAlias.String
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
