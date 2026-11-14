package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/mailtemplate"
)

const MaxEmailTemplates = 100

var (
	ErrInvalidEmailTemplate    = errors.New("invalid email template")
	ErrEmailTemplateNotFound   = errors.New("email template not found")
	ErrEmailTemplateChanged    = errors.New("email template changed")
	ErrEmailTemplateReference  = errors.New("email template reference already used")
	ErrEmailTemplateLimit      = errors.New("email template limit reached")
	ErrEmailTemplateLayout     = errors.New("email layout unavailable")
	ErrEmailLayoutInUse        = errors.New("email layout is in use")
	ErrUnreadableEmailTemplate = errors.New("stored email template is invalid")
)

// EmailTemplate is one reusable email owned by a project environment.
type EmailTemplate struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Reference string    `json:"reference"`
	Kind      string    `json:"kind"`
	LayoutID  string    `json:"layout_id"`
	Subject   string    `json:"subject"`
	Text      string    `json:"text"`
	HTML      string    `json:"html"`
	Revision  int64     `json:"revision"`
	Created   time.Time `json:"created_at"`
	Updated   time.Time `json:"updated_at"`
	// LayoutReference is client-facing metadata and is not stored on the template.
	LayoutReference string `json:"-"`
	layoutSnapshot  *mailtemplate.Definition
	snapshotEnv     string
}

func (template EmailTemplate) Definition() mailtemplate.Definition {
	return mailtemplate.Definition{Subject: template.Subject, Text: template.Text, HTML: template.HTML}
}

func validEmailTemplateName(name string) bool {
	return name != "" && len(name) <= 256 && utf8.ValidString(name) && !strings.ContainsFunc(name, unicode.IsControl)
}

func validateEmailTemplate(template *EmailTemplate) error {
	template.Name = strings.TrimSpace(template.Name)
	if template.Kind == "" {
		template.Kind = "Standard"
	}
	if !validEmailTemplateName(template.Name) || !ValidEmailTemplateReference(template.Reference) || template.LayoutID != "" && template.LayoutReference != "" {
		return ErrInvalidEmailTemplate
	}
	switch template.Kind {
	case "Standard":
		if mailtemplate.Validate(template.Definition()) != nil || !ValidEmailTemplateReference(template.LayoutReference) {
			return ErrInvalidEmailTemplate
		}
	case "Layout":
		if template.Reference == "" || template.Reference[0] >= '0' && template.Reference[0] <= '9' || template.LayoutID != "" || template.LayoutReference != "" || mailtemplate.ValidateLayout(template.Definition()) != nil {
			return ErrInvalidEmailTemplate
		}
	default:
		return ErrInvalidEmailTemplate
	}
	return nil
}

// ValidEmailTemplateReference permits an optional symbolic alias or numeric ID.
func ValidEmailTemplateReference(reference string) bool {
	if reference == "" {
		return true
	}
	if len(reference) > 128 {
		return false
	}
	first := reference[0]
	if first >= '0' && first <= '9' {
		id, err := strconv.ParseInt(reference, 10, 64)
		return err == nil && id > 0 && strconv.FormatInt(id, 10) == reference
	}
	if !(first >= 'A' && first <= 'Z' || first >= 'a' && first <= 'z') {
		return false
	}
	for _, char := range reference[1:] {
		if !(char >= 'A' && char <= 'Z' || char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '.' || char == '_' || char == '-') {
			return false
		}
	}
	return true
}

type emailTemplateScanner interface{ Scan(...any) error }

const emailTemplateColumns = `ID, Name, Reference, Subject, TextBody, HTMLBody, Revision, Created, Updated, Kind, LayoutID`

func scanEmailTemplate(row emailTemplateScanner, extra ...any) (EmailTemplate, error) {
	var template EmailTemplate
	var created, updated int64
	fields := []any{&template.ID, &template.Name, &template.Reference, &template.Subject, &template.Text, &template.HTML, &template.Revision, &created, &updated, &template.Kind, &template.LayoutID}
	if err := row.Scan(append(fields, extra...)...); err != nil {
		return EmailTemplate{}, err
	}
	if template.ID == "" || template.Revision < 1 || template.Revision > 1<<52 || validateEmailTemplate(&template) != nil {
		return EmailTemplate{}, ErrUnreadableEmailTemplate
	}
	template.Created, template.Updated = time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC()
	return template, nil
}

// ListEmailTemplates returns only templates from the selected environment.
func ListEmailTemplates(ctx context.Context, environmentID string) ([]EmailTemplate, error) {
	if environmentID == "" {
		return nil, ErrEnvironmentNotFound
	}
	query := fmt.Sprintf(`SELECT %s FROM %s WHERE EnvironmentID = ? ORDER BY Name, ID LIMIT ?`, emailTemplateColumns, tenant("email_templates"))
	rows, err := db.QueryContext(ctx, query, environmentID, MaxEmailTemplates)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []EmailTemplate{}
	for rows.Next() {
		item, err := scanEmailTemplate(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// GetEmailTemplate returns a scoped template without exposing other environments.
func GetEmailTemplate(ctx context.Context, environmentID, id string) (EmailTemplate, error) {
	if environmentID == "" || id == "" {
		return EmailTemplate{}, ErrEmailTemplateNotFound
	}
	query := fmt.Sprintf(`SELECT %s FROM %s WHERE EnvironmentID = ? AND ID = ?`, emailTemplateColumns, tenant("email_templates"))
	template, err := scanEmailTemplate(db.QueryRowContext(ctx, query, environmentID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return EmailTemplate{}, ErrEmailTemplateNotFound
	}
	return template, err
}

// GetEmailTemplateByReference resolves a stable reference only in its environment.
func GetEmailTemplateByReference(ctx context.Context, environmentID, reference string) (EmailTemplate, error) {
	if environmentID == "" || reference == "" || !ValidEmailTemplateReference(reference) {
		return EmailTemplate{}, ErrEmailTemplateNotFound
	}
	query := fmt.Sprintf(`SELECT %s FROM %s WHERE EnvironmentID = ? AND Reference = ?`, emailTemplateColumns, tenant("email_templates"))
	template, err := scanEmailTemplate(db.QueryRowContext(ctx, query, environmentID, reference))
	if errors.Is(err, sql.ErrNoRows) {
		return EmailTemplate{}, ErrEmailTemplateNotFound
	}
	return template, err
}

// GetEmailTemplateByReferenceOrName prefers a reference, then a unique exact name.
func GetEmailTemplateByReferenceOrName(ctx context.Context, environmentID, identifier string) (EmailTemplate, error) {
	if environmentID == "" || identifier == "" || len(identifier) > 256 || !utf8.ValidString(identifier) {
		return EmailTemplate{}, ErrEmailTemplateNotFound
	}
	query := fmt.Sprintf(`SELECT %s FROM %s WHERE EnvironmentID = ? AND (Reference = ? OR Name = ?)
		ORDER BY CASE WHEN Reference = ? THEN 0 ELSE 1 END, ID LIMIT 2`, emailTemplateColumns, tenant("email_templates"))
	rows, err := db.QueryContext(ctx, query, environmentID, identifier, identifier, identifier)
	if err != nil {
		return EmailTemplate{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return EmailTemplate{}, err
		}
		return EmailTemplate{}, ErrEmailTemplateNotFound
	}
	template, err := scanEmailTemplate(rows)
	if err != nil {
		return EmailTemplate{}, err
	}
	if template.Reference == identifier {
		return template, nil
	}
	if rows.Next() {
		return EmailTemplate{}, ErrEmailTemplateNotFound
	}
	if err := rows.Err(); err != nil {
		return EmailTemplate{}, err
	}
	return template, nil
}

// CreateEmailTemplate rechecks the writer after acquiring the database lock.
func CreateEmailTemplate(ctx context.Context, environmentID string, input EmailTemplate) (EmailTemplate, error) {
	template, _, err := createEmailTemplate(ctx, environmentID, input, false)
	return template, err
}

// CreateEmailClientTemplate also returns the persistent client identity atomically.
func CreateEmailClientTemplate(ctx context.Context, environmentID string, input EmailTemplate) (EmailTemplate, EmailTemplateClientIdentity, error) {
	return createEmailTemplate(ctx, environmentID, input, true)
}

func createEmailTemplate(ctx context.Context, environmentID string, input EmailTemplate, clientIdentity bool) (EmailTemplate, EmailTemplateClientIdentity, error) {
	var identity EmailTemplateClientIdentity
	if environmentID == "" || validateEmailTemplate(&input) != nil {
		return EmailTemplate{}, identity, ErrInvalidEmailTemplate
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return EmailTemplate{}, identity, err
	}
	input.ID, input.Revision = "d-"+hex.EncodeToString(random[:]), 1
	input.Created = time.Now().UTC().Truncate(time.Millisecond)
	input.Updated = input.Created
	created, duplicate := false, false
	var outcome error
	err := withEnvironmentWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
		if err := lockEmailTemplateWrite(ctx, tx); err != nil {
			return err
		}
		if input.LayoutReference != "" {
			query := fmt.Sprintf(`SELECT ID FROM %s WHERE EnvironmentID = ? AND Reference = ? AND Kind = 'Layout'`, tenant("email_templates"))
			if err := tx.QueryRowContext(ctx, query, environmentID, input.LayoutReference).Scan(&input.LayoutID); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					outcome = ErrEmailTemplateLayout
					return nil
				}
				return err
			}
			input.LayoutReference = ""
		}
		if err := checkEmailLayout(ctx, tx, environmentID, input.LayoutID); err != nil {
			if errors.Is(err, ErrEmailTemplateLayout) || errors.Is(err, ErrUnreadableEmailTemplate) {
				outcome = err
				return nil
			}
			return err
		}
		// Numbers below the next client ID remain reserved after deletion.
		query := fmt.Sprintf(`INSERT INTO %s (ID, EnvironmentID, Name, Reference, Subject, TextBody, HTMLBody, Revision, Created, Updated, Kind, LayoutID)
			SELECT ?, ID, ?, ?, ?, ?, ?, 1, ?, ?, ?, ? FROM %s WHERE ID = ? AND (SELECT COUNT(*) FROM %s WHERE EnvironmentID = ?) < ?
			AND (? = '' OR NOT EXISTS (SELECT 1 FROM %s WHERE EnvironmentID = ? AND Reference = ?))
			AND (? = '' OR NOT EXISTS (SELECT 1 FROM %s WHERE EnvironmentID = ? AND CAST(ClientID AS TEXT) = ?))
			AND NOT EXISTS (SELECT 1 FROM %s WHERE EnvironmentID = ? AND CAST(? AS INTEGER) BETWEEN 1 AND NextTemplateID - 1)`,
			tenant("email_templates"), tenant("project_environments"), tenant("email_templates"),
			tenant("email_templates"), tenant("template_client_identities"), tenant("template_client_environments"))
		result, err := tx.ExecContext(ctx, query,
			input.ID, input.Name, input.Reference, input.Subject, input.Text, input.HTML,
			input.Created.UnixMilli(), input.Updated.UnixMilli(), input.Kind, input.LayoutID, environmentID, environmentID, MaxEmailTemplates,
			input.Reference, environmentID, input.Reference,
			input.Reference, environmentID, input.Reference,
			environmentID, input.Reference)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		created = count == 1
		if err != nil {
			return err
		}
		if created {
			if err := recordEmailTemplateRevision(ctx, tx, environmentID, input.ID); err != nil {
				return err
			}
			if clientIdentity {
				query := fmt.Sprintf(`SELECT i.ClientID, e.ServerID FROM %s i JOIN %s e ON e.EnvironmentID = i.EnvironmentID WHERE i.TemplateID = ? AND i.EnvironmentID = ?`, tenant("template_client_identities"), tenant("template_client_environments"))
				if err := tx.QueryRowContext(ctx, query, input.ID, environmentID).Scan(&identity.ClientID, &identity.ServerID); err != nil {
					if errors.Is(err, sql.ErrNoRows) {
						return ErrUnreadableEmailTemplate
					}
					return err
				}
				if identity.ClientID <= 0 || identity.ClientID > maxSafeTemplateClientID || identity.ServerID <= 0 || identity.ServerID > maxSafeTemplateClientID {
					return ErrUnreadableEmailTemplate
				}
			}
			return nil
		}
		if input.Reference == "" {
			return nil
		}
		query = fmt.Sprintf(`SELECT EXISTS(
			SELECT 1 FROM %s WHERE EnvironmentID = ? AND Reference = ?
			UNION ALL SELECT 1 FROM %s WHERE EnvironmentID = ? AND CAST(ClientID AS TEXT) = ?
			UNION ALL SELECT 1 FROM %s WHERE EnvironmentID = ? AND CAST(? AS INTEGER) BETWEEN 1 AND NextTemplateID - 1)`,
			tenant("email_templates"), tenant("template_client_identities"), tenant("template_client_environments"))
		return tx.QueryRowContext(ctx, query, environmentID, input.Reference, environmentID, input.Reference, environmentID, input.Reference).Scan(&duplicate)
	})
	if err != nil {
		return EmailTemplate{}, EmailTemplateClientIdentity{}, err
	}
	if outcome != nil {
		return EmailTemplate{}, EmailTemplateClientIdentity{}, outcome
	}
	if !created {
		if duplicate {
			return EmailTemplate{}, identity, ErrEmailTemplateReference
		}
		return EmailTemplate{}, identity, ErrEmailTemplateLimit
	}
	return input, identity, nil
}

// UpdateEmailTemplate requires the revision that the editor originally loaded.
func UpdateEmailTemplate(ctx context.Context, environmentID, id string, revision int64, input EmailTemplate) (EmailTemplate, error) {
	return updateEmailTemplate(ctx, environmentID, id, revision, input, nil)
}

func updateEmailTemplate(ctx context.Context, environmentID, id string, revision int64, input EmailTemplate, guard *emailClientMutation) (EmailTemplate, error) {
	if environmentID == "" || id == "" {
		return EmailTemplate{}, ErrEmailTemplateNotFound
	}
	if guard == nil {
		// Editor reads include a display alias; editor updates use the stable ID.
		input.LayoutReference = ""
	}
	if revision < 1 || revision >= 1<<52 || validateEmailTemplate(&input) != nil {
		return EmailTemplate{}, ErrInvalidEmailTemplate
	}
	updated := time.Now().UTC().Truncate(time.Millisecond)
	var result EmailTemplate
	var outcome error
	err := withEnvironmentWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
		if err := lockEmailTemplateWrite(ctx, tx); err != nil {
			return err
		}
		if guard != nil {
			matches, err := guard.matches(ctx, tx, environmentID)
			if errors.Is(err, ErrUnreadableEmailTemplate) {
				outcome = err
				return nil
			}
			if err != nil {
				return err
			}
			if !matches {
				outcome = ErrEmailTemplateChanged
				return nil
			}
		}
		if input.LayoutReference != "" {
			query := fmt.Sprintf(`SELECT ID FROM %s WHERE EnvironmentID = ? AND Reference = ? AND Kind = 'Layout'`, tenant("email_templates"))
			if err := tx.QueryRowContext(ctx, query, environmentID, input.LayoutReference).Scan(&input.LayoutID); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					outcome = ErrEmailTemplateLayout
					return nil
				}
				return err
			}
			input.LayoutReference = ""
		}
		if err := checkEmailLayout(ctx, tx, environmentID, input.LayoutID); err != nil {
			if errors.Is(err, ErrEmailTemplateLayout) || errors.Is(err, ErrUnreadableEmailTemplate) {
				outcome = err
				return nil
			}
			return err
		}
		if guard != nil {
			unchanged, err := guard.unchanged(ctx, tx, environmentID, input)
			if errors.Is(err, ErrUnreadableEmailTemplate) {
				outcome = err
				return nil
			}
			if err != nil {
				return err
			}
			if unchanged {
				// withEnvironmentWrite still rechecks the writer before commit.
				result = guard.selected
				return nil
			}
		}
		// An unchanged legacy reference or this template's own client ID is allowed.
		query := fmt.Sprintf(`UPDATE %s SET Name = ?, Reference = ?, Subject = ?, TextBody = ?, HTMLBody = ?, LayoutID = ?, Revision = Revision + 1, Updated = ? WHERE EnvironmentID = ? AND ID = ? AND Revision = ? AND Kind = ?
			AND (? = '' OR NOT EXISTS (SELECT 1 FROM %s WHERE EnvironmentID = ? AND Reference = ? AND ID != ?))
			AND (? = '' OR NOT EXISTS (SELECT 1 FROM %s WHERE EnvironmentID = ? AND CAST(ClientID AS TEXT) = ? AND TemplateID != ?))
			AND (? = Reference OR EXISTS (SELECT 1 FROM %s WHERE EnvironmentID = ? AND TemplateID = ? AND CAST(ClientID AS TEXT) = ?) OR NOT EXISTS (SELECT 1 FROM %s WHERE EnvironmentID = ? AND CAST(? AS INTEGER) BETWEEN 1 AND NextTemplateID - 1))`,
			tenant("email_templates"), tenant("email_templates"), tenant("template_client_identities"),
			tenant("template_client_identities"), tenant("template_client_environments"))
		write, err := tx.ExecContext(ctx, query,
			input.Name, input.Reference, input.Subject, input.Text, input.HTML, input.LayoutID, updated.UnixMilli(), environmentID, id, revision, input.Kind,
			input.Reference, environmentID, input.Reference, id,
			input.Reference, environmentID, input.Reference, id,
			input.Reference, environmentID, id, input.Reference, environmentID, input.Reference)
		if err != nil {
			return err
		}
		count, err := write.RowsAffected()
		if err != nil {
			return err
		}
		query = fmt.Sprintf(`SELECT %s FROM %s WHERE EnvironmentID = ? AND ID = ?`, emailTemplateColumns, tenant("email_templates"))
		result, err = scanEmailTemplate(tx.QueryRowContext(ctx, query, environmentID, id))
		if errors.Is(err, sql.ErrNoRows) {
			outcome = ErrEmailTemplateNotFound
			return nil
		}
		if err != nil {
			return err
		}
		if count == 0 {
			if result.Kind != input.Kind {
				outcome = ErrInvalidEmailTemplate
			} else if result.Revision == revision {
				outcome = ErrEmailTemplateReference
			} else {
				outcome = ErrEmailTemplateChanged
			}
			return nil
		}
		if err := recordEmailTemplateRevision(ctx, tx, environmentID, id); err != nil {
			return err
		}
		if guard != nil {
			var identity EmailTemplateClientIdentity
			result, identity, err = getEmailClientTemplate(ctx, tx, environmentID, strconv.FormatInt(guard.identity.ClientID, 10))
			if err != nil || identity != guard.identity || result.ID != id {
				// The write has already occurred. Recheck the writer before returning
				// a state-dependent error, then roll the whole transaction back.
				if authErr := checkEnvironmentWriter(ctx, tx, environmentID); authErr != nil {
					return authErr
				}
				if err == nil || errors.Is(err, ErrEmailTemplateNotFound) || errors.Is(err, ErrUnreadableEmailTemplate) {
					return ErrUnreadableEmailTemplate
				}
				return err
			}
		}
		return nil
	})
	if err != nil {
		return EmailTemplate{}, err
	}
	if outcome != nil {
		return EmailTemplate{}, outcome
	}
	return result, nil
}

// DeleteEmailTemplate removes only a template owned by this environment.
func DeleteEmailTemplate(ctx context.Context, environmentID, id string) error {
	return deleteEmailTemplate(ctx, environmentID, id, nil)
}

func deleteEmailTemplate(ctx context.Context, environmentID, id string, guard *emailClientMutation) error {
	if environmentID == "" || id == "" {
		return ErrEmailTemplateNotFound
	}
	deleted := false
	var outcome error
	err := withEnvironmentWrite(ctx, environmentID, func(ctx context.Context, tx *sql.Tx) error {
		if guard != nil {
			if err := lockEmailTemplateWrite(ctx, tx); err != nil {
				return err
			}
			matches, err := guard.matches(ctx, tx, environmentID)
			if errors.Is(err, ErrUnreadableEmailTemplate) {
				outcome = err
				return nil
			}
			if err != nil {
				return err
			}
			if !matches {
				outcome = ErrEmailTemplateChanged
				return nil
			}
		}
		query := fmt.Sprintf(`DELETE FROM %s WHERE EnvironmentID = ? AND ID = ? AND NOT EXISTS (SELECT 1 FROM %s WHERE EnvironmentID = ? AND LayoutID = ?)`, tenant("email_templates"), tenant("email_templates"))
		result, err := tx.ExecContext(ctx, query, environmentID, id, environmentID, id)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		deleted = count == 1
		if err != nil || deleted {
			return err
		}
		query = fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s WHERE EnvironmentID = ? AND ID = ? AND Kind = 'Layout')`, tenant("email_templates"))
		var inUse bool
		if err := tx.QueryRowContext(ctx, query, environmentID, id).Scan(&inUse); err != nil {
			return err
		}
		if inUse {
			outcome = ErrEmailLayoutInUse
		}
		return nil
	})
	if err != nil {
		return err
	}
	if outcome != nil {
		return outcome
	}
	if !deleted {
		return ErrEmailTemplateNotFound
	}
	return nil
}
