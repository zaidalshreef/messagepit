package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/coreydaley/messagepit/internal/mailtemplate"
)

// emailClientMutation protects an identifier resolved by a client before it
// merged a partial request into a full template.
type emailClientMutation struct {
	identifier string
	selected   EmailTemplate
	identity   EmailTemplateClientIdentity
}

// matches re-resolves under the writer lock. A disappeared or reassigned alias,
// revision, layout, or identity cannot redirect a stale client mutation.
func (guard *emailClientMutation) matches(ctx context.Context, tx *sql.Tx, environmentID string) (bool, error) {
	current, identity, err := getEmailClientTemplate(ctx, tx, environmentID, guard.identifier)
	if errors.Is(err, ErrEmailTemplateNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	selected := guard.selected
	return identity == guard.identity && current.ID == selected.ID && current.Revision == selected.Revision &&
		current.Reference == selected.Reference && current.Kind == selected.Kind && current.LayoutID == selected.LayoutID && current.LayoutReference == selected.LayoutReference &&
		current.Name == selected.Name && current.Subject == selected.Subject && current.Text == selected.Text && current.HTML == selected.HTML &&
		current.Created.Equal(selected.Created) && current.Updated.Equal(selected.Updated), nil
}

func sameEmailTemplateValues(a, b EmailTemplate) bool {
	return a.Name == b.Name && a.Reference == b.Reference && a.Kind == b.Kind &&
		a.Subject == b.Subject && a.Text == b.Text && a.HTML == b.HTML && a.LayoutID == b.LayoutID
}

// unchanged avoids a duplicate client revision only when the current history
// is intact and its linked layout content still matches the live layout.
func (guard *emailClientMutation) unchanged(ctx context.Context, tx *sql.Tx, environmentID string, input EmailTemplate) (bool, error) {
	selected := guard.selected
	if !sameEmailTemplateValues(selected, input) {
		return false, nil
	}
	query := fmt.Sprintf(`SELECT TemplateID, Name, Reference, Subject, TextBody, HTMLBody, Revision, Created, Updated, Kind, LayoutID, LayoutText, LayoutHTML
		FROM %s WHERE EnvironmentID = ? AND TemplateID = ? AND Revision = ?`, tenant("email_template_revisions"))
	var layoutText, layoutHTML string
	snapshot, err := scanEmailTemplate(tx.QueryRowContext(ctx, query, environmentID, selected.ID, selected.Revision), &layoutText, &layoutHTML)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrUnreadableEmailTemplate) {
		return false, ErrUnreadableEmailTemplate
	}
	if err != nil {
		return false, err
	}
	if snapshot.ID != selected.ID || snapshot.Revision != selected.Revision || !snapshot.Created.Equal(selected.Created) ||
		!snapshot.Updated.Equal(selected.Updated) || !sameEmailTemplateValues(snapshot, selected) {
		return false, ErrUnreadableEmailTemplate
	}
	if input.LayoutID == "" {
		if layoutText != "" || layoutHTML != "" {
			return false, ErrUnreadableEmailTemplate
		}
		return true, nil
	}
	if mailtemplate.ValidateLayout(mailtemplate.Definition{Text: layoutText, HTML: layoutHTML}) != nil {
		return false, ErrUnreadableEmailTemplate
	}
	query = fmt.Sprintf(`SELECT TextBody, HTMLBody FROM %s WHERE EnvironmentID = ? AND ID = ? AND Kind = 'Layout'`, tenant("email_templates"))
	var currentText, currentHTML string
	err = tx.QueryRowContext(ctx, query, environmentID, input.LayoutID).Scan(&currentText, &currentHTML)
	return layoutText == currentText && layoutHTML == currentHTML, err
}

// UpdateEmailClientTemplate edits the same scoped alias or numeric client ID
// previously returned by GetEmailClientTemplate. Supply LayoutReference for a
// new layout alias, LayoutID to retain a selected layout, or neither to detach.
func UpdateEmailClientTemplate(ctx context.Context, environmentID, identifier string, selected EmailTemplate, identity EmailTemplateClientIdentity, input EmailTemplate) (EmailTemplate, EmailTemplateClientIdentity, error) {
	if environmentID == "" || identifier == "" || !ValidEmailTemplateReference(identifier) || selected.ID == "" {
		return EmailTemplate{}, EmailTemplateClientIdentity{}, ErrEmailTemplateNotFound
	}
	guard := &emailClientMutation{identifier: identifier, selected: selected, identity: identity}
	updated, err := updateEmailTemplate(ctx, environmentID, selected.ID, selected.Revision, input, guard)
	if err != nil {
		return EmailTemplate{}, EmailTemplateClientIdentity{}, err
	}
	return updated, identity, nil
}

// DeleteEmailClientTemplate deletes only the selected identifier binding and
// revision. Existing layout-use and authorization checks remain in force.
func DeleteEmailClientTemplate(ctx context.Context, environmentID, identifier string, selected EmailTemplate, identity EmailTemplateClientIdentity) error {
	if environmentID == "" || identifier == "" || !ValidEmailTemplateReference(identifier) || selected.ID == "" {
		return ErrEmailTemplateNotFound
	}
	guard := &emailClientMutation{identifier: identifier, selected: selected, identity: identity}
	return deleteEmailTemplate(ctx, environmentID, selected.ID, guard)
}
