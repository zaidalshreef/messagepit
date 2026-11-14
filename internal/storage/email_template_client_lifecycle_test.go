package storage

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/websession"
)

type clientLifecycleFixture struct {
	ctx        context.Context
	env, other string
	token      ServiceToken
}

func newClientLifecycleFixture(t *testing.T, mode string) clientLifecycleFixture {
	t.Helper()
	oldDB, oldTenant, oldLocal, oldOpen := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = filepath.Join(t.TempDir(), "client-lifecycle.db"), "", mode == "local", mode == "open"
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		Close()
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace = oldDB, oldTenant, oldLocal, oldOpen
	})
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Client lifecycle")
	if err != nil {
		t.Fatal(err)
	}
	var envs []string
	for _, name := range []string{"First", "Other"} {
		project, err := CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		list, err := ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(list) != 1 {
			t.Fatal("environment missing")
		}
		envs = append(envs, list[0].ID)
	}
	fixture := clientLifecycleFixture{env: envs[0], other: envs[1]}
	if mode == "open" {
		fixture.ctx = websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	} else {
		fixture.token, _, err = IssueServiceToken(ctx, fixture.env, "synthetic lifecycle writer", access.Developer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		fixture.ctx = websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: fixture.token.ID, EnvironmentID: fixture.env, Role: fixture.token.Role})
	}
	return fixture
}

func createClientLifecycleTemplate(t *testing.T, f clientLifecycleFixture, input EmailTemplate) (EmailTemplate, EmailTemplateClientIdentity) {
	t.Helper()
	item, identity, err := CreateEmailClientTemplate(f.ctx, f.env, input)
	if err != nil {
		t.Fatal(err)
	}
	return item, identity
}

func TestEmailClientLifecycleUpdateDeleteAndHistory(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newClientLifecycleFixture(t, mode)
			layout, _ := createClientLifecycleTemplate(t, f, EmailTemplate{Name: "Shell", Reference: "shell", Kind: "Layout", Text: "Shell {{{ @content }}}"})
			item, identity := createClientLifecycleTemplate(t, f, EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Subject", Text: "Hello"})
			selected, gotID, err := GetEmailClientTemplate(f.ctx, f.env, "welcome")
			if err != nil || gotID != identity {
				t.Fatalf("alias lookup failed: %v", err)
			}
			input := selected
			input.Name, input.Text, input.Reference, input.LayoutID, input.LayoutReference = "Updated", "Hello {{name}}", "renamed", "", "shell"
			updated, returned, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, input)
			if err != nil || returned != identity || updated.ID != item.ID || updated.Revision != 2 || updated.LayoutID != layout.ID || updated.LayoutReference != "shell" {
				t.Fatalf("client update failed: %v", err)
			}
			if _, _, err := GetEmailClientTemplate(f.ctx, f.env, "welcome"); !errors.Is(err, ErrEmailTemplateNotFound) {
				t.Fatalf("old alias still resolved: %v", err)
			}
			layoutSelected, layoutIdentity, err := GetEmailClientTemplate(f.ctx, f.env, "shell")
			if err != nil {
				t.Fatal(err)
			}
			if err := DeleteEmailClientTemplate(f.ctx, f.env, "shell", layoutSelected, layoutIdentity); !errors.Is(err, ErrEmailLayoutInUse) {
				t.Fatalf("in-use layout deleted: %v", err)
			}
			numeric := strconv.FormatInt(identity.ClientID, 10)
			selected, gotID, err = GetEmailClientTemplate(f.ctx, f.env, numeric)
			if err != nil || gotID != identity {
				t.Fatalf("numeric lookup failed: %v", err)
			}
			input = selected
			input.LayoutID, input.LayoutReference = "", ""
			updated, _, err = UpdateEmailClientTemplate(f.ctx, f.env, numeric, selected, identity, input)
			if err != nil || updated.Revision != 3 || updated.LayoutID != "" {
				t.Fatalf("detaching layout failed: %v", err)
			}
			if err := DeleteEmailClientTemplate(f.ctx, f.env, strconv.FormatInt(layoutIdentity.ClientID, 10), layoutSelected, layoutIdentity); err != nil {
				t.Fatalf("detached layout delete failed: %v", err)
			}
			history, err := GetEmailTemplateRevision(f.ctx, f.env, item.ID, 2)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := ResolveEmailTemplateLayout(f.ctx, f.env, history)
			if err != nil || snapshot == nil || snapshot.Text != "Shell {{{ @content }}}" {
				t.Fatal("layout history did not survive layout deletion")
			}
			if err := DeleteEmailClientTemplate(f.ctx, f.env, numeric, updated, identity); err != nil {
				t.Fatalf("template delete failed: %v", err)
			}
			if _, _, err := GetEmailClientTemplate(f.ctx, f.env, numeric); !errors.Is(err, ErrEmailTemplateNotFound) {
				t.Fatal("deleted identity remained reachable")
			}
			var revisions, identities int
			if err := db.QueryRow(`SELECT COUNT(*) FROM email_template_revisions WHERE TemplateID=?`, item.ID).Scan(&revisions); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM template_client_identities WHERE TemplateID=?`, item.ID).Scan(&identities); err != nil {
				t.Fatal(err)
			}
			if revisions != 0 || identities != 0 {
				t.Fatal("deletion left revisions or identity")
			}
		})
	}
}

func TestEmailClientLifecycleStaleBindingsAndConcurrentEdits(t *testing.T) {
	f := newClientLifecycleFixture(t, "open")
	item, identity := createClientLifecycleTemplate(t, f, EmailTemplate{Name: "Original", Reference: "reused", Subject: "Subject", Text: "First"})
	selected, _, err := GetEmailClientTemplate(f.ctx, f.env, "reused")
	if err != nil {
		t.Fatal(err)
	}
	renamed := item
	renamed.Reference = "renamed"
	if _, err := UpdateEmailTemplate(f.ctx, f.env, item.ID, item.Revision, renamed); err != nil {
		t.Fatal(err)
	}
	replacement, replacementID := createClientLifecycleTemplate(t, f, EmailTemplate{Name: "Replacement", Reference: "reused", Subject: "Subject", Text: "Keep"})
	input := selected
	input.Text = "Stale change"
	if _, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "reused", selected, identity, input); !errors.Is(err, ErrEmailTemplateChanged) {
		t.Fatalf("stale alias update: %v", err)
	}
	if err := DeleteEmailClientTemplate(f.ctx, f.env, "reused", selected, identity); !errors.Is(err, ErrEmailTemplateChanged) {
		t.Fatalf("stale alias delete: %v", err)
	}
	if current, err := GetEmailTemplate(f.ctx, f.env, replacement.ID); err != nil || current.Text != "Keep" || current.Revision != 1 {
		t.Fatal("stale alias changed the replacement")
	}
	numeric := strconv.FormatInt(identity.ClientID, 10)
	selected, _, err = GetEmailClientTemplate(f.ctx, f.env, numeric)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE template_client_identities SET ClientID=999 WHERE TemplateID=?`, selected.ID); err != nil {
		t.Fatal(err)
	}
	if err := DeleteEmailClientTemplate(f.ctx, f.env, numeric, selected, identity); !errors.Is(err, ErrEmailTemplateChanged) {
		t.Fatalf("changed numeric binding: %v", err)
	}
	if _, err := db.Exec(`UPDATE template_client_identities SET ClientID=? WHERE TemplateID=?`, identity.ClientID, replacement.ID); err != nil {
		t.Fatal(err)
	}
	if err := DeleteEmailClientTemplate(f.ctx, f.env, numeric, selected, identity); !errors.Is(err, ErrEmailTemplateChanged) {
		t.Fatalf("reassigned numeric binding: %v", err)
	}
	if current, err := GetEmailTemplate(f.ctx, f.env, replacement.ID); err != nil || current.Text != "Keep" {
		t.Fatal("reassigned numeric ID deleted the replacement")
	}
	if _, err := db.Exec(`UPDATE template_client_identities SET ClientID=? WHERE TemplateID=?`, replacementID.ClientID, replacement.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE template_client_identities SET ClientID=? WHERE TemplateID=?`, identity.ClientID, selected.ID); err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	results := make(chan error, 2)
	for _, text := range []string{"Concurrent one", "Concurrent two"} {
		group.Add(1)
		go func(value string) {
			defer group.Done()
			change := selected
			change.Text = value
			_, _, err := UpdateEmailClientTemplate(f.ctx, f.env, numeric, selected, identity, change)
			results <- err
		}(text)
	}
	group.Wait()
	close(results)
	var winners, conflicts int
	for err := range results {
		if err == nil {
			winners++
		} else if errors.Is(err, ErrEmailTemplateChanged) {
			conflicts++
		} else {
			t.Fatalf("concurrent update: %v", err)
		}
	}
	if winners != 1 || conflicts != 1 {
		t.Fatalf("concurrent outcomes winners=%d conflicts=%d", winners, conflicts)
	}
	selected, _, err = GetEmailClientTemplate(f.ctx, f.env, numeric)
	if err != nil {
		t.Fatal(err)
	}
	results = make(chan error, 2)
	group.Add(2)
	go func() {
		defer group.Done()
		change := selected
		change.Text = "Racing update"
		_, _, err := UpdateEmailClientTemplate(f.ctx, f.env, numeric, selected, identity, change)
		results <- err
	}()
	go func() {
		defer group.Done()
		results <- DeleteEmailClientTemplate(f.ctx, f.env, numeric, selected, identity)
	}()
	group.Wait()
	close(results)
	winners, conflicts = 0, 0
	for err := range results {
		if err == nil {
			winners++
		} else if errors.Is(err, ErrEmailTemplateChanged) {
			conflicts++
		} else {
			t.Fatalf("update/delete race: %v", err)
		}
	}
	if winners != 1 || conflicts != 1 {
		t.Fatalf("update/delete outcomes winners=%d conflicts=%d", winners, conflicts)
	}
}

func TestEmailClientLifecycleValidationAndRollback(t *testing.T) {
	f := newClientLifecycleFixture(t, "open")
	layout, _ := createClientLifecycleTemplate(t, f, EmailTemplate{Name: "Shell", Reference: "shell", Kind: "Layout", Text: "{{{ @content }}}"})
	_, identity := createClientLifecycleTemplate(t, f, EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Subject", Text: "Original"})
	selected, _, err := GetEmailClientTemplate(f.ctx, f.env, "welcome")
	if err != nil {
		t.Fatal(err)
	}
	invalid := selected
	invalid.Name = ""
	if _, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, invalid); !errors.Is(err, ErrInvalidEmailTemplate) {
		t.Fatalf("invalid name accepted: %v", err)
	}
	duplicate := selected
	duplicate.Reference = layout.Reference
	if _, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, duplicate); !errors.Is(err, ErrEmailTemplateReference) {
		t.Fatalf("duplicate alias accepted: %v", err)
	}
	missing := selected
	missing.LayoutReference = "missing"
	if _, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, missing); !errors.Is(err, ErrEmailTemplateLayout) {
		t.Fatalf("missing layout accepted: %v", err)
	}
	if _, _, err := CreateEmailClientTemplate(f.ctx, f.other, EmailTemplate{Name: "Other shell", Reference: "foreign-shell", Kind: "Layout", Text: "{{{ @content }}}"}); err != nil {
		t.Fatal(err)
	}
	foreign := selected
	foreign.LayoutReference = "foreign-shell"
	if _, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, foreign); !errors.Is(err, ErrEmailTemplateLayout) {
		t.Fatalf("cross-environment layout accepted: %v", err)
	}
	if _, _, err := GetEmailClientTemplate(f.ctx, f.other, "welcome"); !errors.Is(err, ErrEmailTemplateNotFound) {
		t.Fatal("template crossed environments")
	}
	if err := DeleteEmailClientTemplate(f.ctx, f.other, "welcome", selected, identity); !errors.Is(err, ErrEmailTemplateChanged) {
		t.Fatalf("cross-environment delete: %v", err)
	}
	if _, err := db.Exec(`CREATE TRIGGER reject_client_revision BEFORE INSERT ON email_template_revisions WHEN NEW.Revision > 1 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	input := selected
	input.Text = "After recovery"
	// A trigger that removes the client mapping after the write must roll the
	// update back, including its revision, rather than committing an error.
	if _, err := db.Exec(`DROP TRIGGER reject_client_revision`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER damage_client_identity AFTER UPDATE ON email_templates BEGIN DELETE FROM template_client_identities WHERE TemplateID=NEW.ID; END`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, input); !errors.Is(err, ErrUnreadableEmailTemplate) {
		t.Fatalf("damaged identity was accepted: %v", err)
	}
	if current, _, err := GetEmailClientTemplate(f.ctx, f.env, "welcome"); err != nil || current.Revision != 1 || current.Text != "Original" {
		t.Fatal("damaged identity was not rolled back")
	}
	if _, err := db.Exec(`DROP TRIGGER damage_client_identity`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER reject_client_revision BEFORE INSERT ON email_template_revisions WHEN NEW.Revision > 1 BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, input); err == nil {
		t.Fatal("injected history failure accepted")
	}
	current, _, err := GetEmailClientTemplate(f.ctx, f.env, "welcome")
	if err != nil || current.Revision != 1 || current.Text != "Original" {
		t.Fatal("failed update changed the template")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_client_revision`); err != nil {
		t.Fatal(err)
	}
	updated, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, input)
	if err != nil {
		t.Fatalf("update did not recover: %v", err)
	}
	if _, err := db.Exec(`CREATE TRIGGER reject_client_identity_delete BEFORE DELETE ON template_client_identities BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := DeleteEmailClientTemplate(f.ctx, f.env, "welcome", updated, identity); err == nil {
		t.Fatal("identity deletion failure accepted")
	}
	if current, _, err := GetEmailClientTemplate(f.ctx, f.env, "welcome"); err != nil || current.Revision != 2 {
		t.Fatal("failed delete lost template or identity")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_client_identity_delete`); err != nil {
		t.Fatal(err)
	}
	if err := DeleteEmailClientTemplate(f.ctx, f.env, "welcome", updated, identity); err != nil {
		t.Fatalf("delete did not recover: %v", err)
	}
}

func TestEmailClientLifecycleRechecksRevokedWriter(t *testing.T) {
	f := newClientLifecycleFixture(t, "local")
	item, identity := createClientLifecycleTemplate(t, f, EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Subject", Text: "Original"})
	selected, _, err := GetEmailClientTemplate(f.ctx, f.env, "welcome")
	if err != nil {
		t.Fatal(err)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER revoke_client_update AFTER UPDATE ON email_templates WHEN NEW.ID='%s' BEGIN UPDATE service_tokens SET Revoked=1 WHERE ID='%s'; END`, item.ID, f.token.ID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	input := selected
	input.Text = "Do not commit"
	if _, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, input); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("in-flight update revocation: %v", err)
	}
	if current, _, err := GetEmailClientTemplate(context.Background(), f.env, "welcome"); err != nil || current.Revision != 1 || current.Text != "Original" {
		t.Fatal("revoked update was not rolled back")
	}
	if _, err := db.Exec(`DROP TRIGGER revoke_client_update`); err != nil {
		t.Fatal(err)
	}
	trigger = fmt.Sprintf(`CREATE TRIGGER revoke_client_delete BEFORE DELETE ON email_templates WHEN OLD.ID='%s' BEGIN UPDATE service_tokens SET Revoked=1 WHERE ID='%s'; END`, item.ID, f.token.ID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if err := DeleteEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("in-flight delete revocation: %v", err)
	}
	if _, _, err := GetEmailClientTemplate(context.Background(), f.env, "welcome"); err != nil {
		t.Fatal("revoked delete was not rolled back")
	}
	if _, err := db.Exec(`DROP TRIGGER revoke_client_delete`); err != nil {
		t.Fatal(err)
	}
	layout, layoutIdentity := createClientLifecycleTemplate(t, f, EmailTemplate{Name: "Shell", Reference: "shell", Kind: "Layout", Text: "{{{ @content }}}"})
	createClientLifecycleTemplate(t, f, EmailTemplate{Name: "Child", Reference: "child", Subject: "Subject", Text: "Body", LayoutID: layout.ID})
	layoutSelected, _, err := GetEmailClientTemplate(f.ctx, f.env, "shell")
	if err != nil {
		t.Fatal(err)
	}
	if err := RevokeServiceToken(context.Background(), f.env, f.token.ID); err != nil {
		t.Fatal(err)
	}
	missing := selected
	missing.LayoutReference = "missing"
	if _, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, missing); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("revoked caller observed missing layout: %v", err)
	}
	if err := DeleteEmailClientTemplate(f.ctx, f.env, "missing", selected, identity); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("revoked caller observed changed binding: %v", err)
	}
	if err := DeleteEmailClientTemplate(f.ctx, f.env, "shell", layoutSelected, layoutIdentity); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("revoked caller observed in-use layout: %v", err)
	}
	if _, err := db.Exec(`UPDATE service_tokens SET Revoked=0 WHERE ID=?`, f.token.ID); err != nil {
		t.Fatal(err)
	}
	if err := DeleteEmailClientTemplate(f.ctx, f.env, "shell", layoutSelected, layoutIdentity); !errors.Is(err, ErrEmailLayoutInUse) {
		t.Fatalf("authorized caller did not observe in-use layout: %v", err)
	}
}

func TestEmailClientLifecycleRetrySnapshots(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newClientLifecycleFixture(t, mode)
			layout, _ := createClientLifecycleTemplate(t, f, EmailTemplate{Name: "Shell", Reference: "shell", Kind: "Layout", Text: "Old {{{ @content }}}"})
			item, identity := createClientLifecycleTemplate(t, f, EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Subject", Text: "Original", LayoutID: layout.ID})
			selected, _, err := GetEmailClientTemplate(f.ctx, f.env, "welcome")
			if err != nil {
				t.Fatal(err)
			}
			input := selected
			input.Text, input.LayoutID, input.LayoutReference = "Updated", "", "shell"
			updated, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, input)
			if err != nil || updated.Revision != 2 {
				t.Fatalf("initial update: revision=%d err=%v", updated.Revision, err)
			}
			selected, _, err = GetEmailClientTemplate(f.ctx, f.env, strconv.FormatInt(identity.ClientID, 10))
			if err != nil {
				t.Fatal(err)
			}
			input = selected
			input.LayoutID, input.LayoutReference = "", "shell"
			retried, returned, err := UpdateEmailClientTemplate(f.ctx, f.env, strconv.FormatInt(identity.ClientID, 10), selected, identity, input)
			if err != nil || returned != identity || retried.Revision != 2 || !retried.Updated.Equal(updated.Updated) || retried.LayoutReference != "shell" {
				t.Fatalf("identical retry changed revision or result: revision=%d err=%v", retried.Revision, err)
			}
			revisions, err := ListEmailTemplateRevisions(f.ctx, f.env, item.ID)
			if err != nil || len(revisions) != 2 {
				t.Fatalf("identical retry created history: %v", err)
			}
			layout.Text = "New {{{ @content }}}"
			if _, err := UpdateEmailTemplate(f.ctx, f.env, layout.ID, layout.Revision, layout); err != nil {
				t.Fatal(err)
			}
			updated, _, err = UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, input)
			if err != nil || updated.Revision != 3 {
				t.Fatalf("changed layout did not create a snapshot: revision=%d err=%v", updated.Revision, err)
			}
			oldRevision, err := GetEmailTemplateRevision(f.ctx, f.env, item.ID, 2)
			if err != nil {
				t.Fatal(err)
			}
			oldLayout, err := ResolveEmailTemplateLayout(f.ctx, f.env, oldRevision)
			if err != nil || oldLayout == nil || oldLayout.Text != "Old {{{ @content }}}" {
				t.Fatal("old snapshot changed")
			}
			newRevision, err := GetEmailTemplateRevision(f.ctx, f.env, item.ID, 3)
			if err != nil {
				t.Fatal(err)
			}
			newLayout, err := ResolveEmailTemplateLayout(f.ctx, f.env, newRevision)
			if err != nil || newLayout == nil || newLayout.Text != "New {{{ @content }}}" {
				t.Fatal("new snapshot missing")
			}
			selected, _, err = GetEmailClientTemplate(f.ctx, f.env, "welcome")
			if err != nil {
				t.Fatal(err)
			}
			input = selected
			input.LayoutReference = ""
			retried, _, err = UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, input)
			if err != nil || retried.Revision != 3 {
				t.Fatalf("new snapshot retry: revision=%d err=%v", retried.Revision, err)
			}
			if mode == "local" {
				if err := RevokeServiceToken(context.Background(), f.env, f.token.ID); err != nil {
					t.Fatal(err)
				}
				if _, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, input); !errors.Is(err, ErrEnvironmentNotFound) {
					t.Fatalf("revoked unchanged update accepted: %v", err)
				}
			}
		})
	}
}

func TestEmailClientLifecycleRetryNoLayoutAndStaleBinding(t *testing.T) {
	f := newClientLifecycleFixture(t, "open")
	item, identity := createClientLifecycleTemplate(t, f, EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Subject", Text: "Body"})
	selected, _, err := GetEmailClientTemplate(f.ctx, f.env, "welcome")
	if err != nil {
		t.Fatal(err)
	}
	updated, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, selected)
	if err != nil || updated.Revision != 1 {
		t.Fatalf("no-layout retry changed revision: revision=%d err=%v", updated.Revision, err)
	}
	// Editor writes preserve their existing behavior, even with unchanged fields.
	updated, err = UpdateEmailTemplate(f.ctx, f.env, item.ID, item.Revision, item)
	if err != nil || updated.Revision != 2 {
		t.Fatalf("editor behavior changed: revision=%d err=%v", updated.Revision, err)
	}
	if _, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, selected); !errors.Is(err, ErrEmailTemplateChanged) {
		t.Fatalf("stale no-op accepted: %v", err)
	}
	selected, _, err = GetEmailClientTemplate(f.ctx, f.env, "welcome")
	if err != nil {
		t.Fatal(err)
	}
	renamed := selected
	renamed.Reference = "renamed"
	if _, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, renamed); err != nil {
		t.Fatal(err)
	}
	if _, _, err := GetEmailClientTemplate(f.ctx, f.env, "welcome"); !errors.Is(err, ErrEmailTemplateNotFound) {
		t.Fatalf("renamed alias still resolves: %v", err)
	}
	replacement, _ := createClientLifecycleTemplate(t, f, EmailTemplate{Name: "Replacement", Reference: "welcome", Subject: "Subject", Text: "Body"})
	if _, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, selected); !errors.Is(err, ErrEmailTemplateChanged) {
		t.Fatalf("reassigned alias no-op accepted: %v", err)
	}
	if current, err := GetEmailTemplate(f.ctx, f.env, replacement.ID); err != nil || current.Revision != 1 {
		t.Fatal("reassigned alias changed replacement")
	}
}

func TestEmailClientLifecycleRetryCorruptHistory(t *testing.T) {
	cases := []struct {
		name, corruption string
		layout           bool
	}{
		{"missing without layout", `DELETE FROM email_template_revisions WHERE TemplateID=? AND Revision=1`, false},
		{"missing with layout", `DELETE FROM email_template_revisions WHERE TemplateID=? AND Revision=1`, true},
		{"different template body", `UPDATE email_template_revisions SET TextBody='Different' WHERE TemplateID=? AND Revision=1`, false},
		{"malformed template body", `UPDATE email_template_revisions SET TextBody='{{#broken}}' WHERE TemplateID=? AND Revision=1`, false},
		{"malformed layout snapshot", `UPDATE email_template_revisions SET LayoutText='No placeholder' WHERE TemplateID=? AND Revision=1`, true},
		{"layout data without layout", `UPDATE email_template_revisions SET LayoutText='Unexpected' WHERE TemplateID=? AND Revision=1`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newClientLifecycleFixture(t, "local")
			input := EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Subject", Text: "Body"}
			if tc.layout {
				layout, _ := createClientLifecycleTemplate(t, f, EmailTemplate{Name: "Shell", Reference: "shell", Kind: "Layout", Text: "Old {{{ @content }}}"})
				input.LayoutID = layout.ID
			}
			item, identity := createClientLifecycleTemplate(t, f, input)
			selected, _, err := GetEmailClientTemplate(f.ctx, f.env, "welcome")
			if err != nil {
				t.Fatal(err)
			}
			input = selected
			input.LayoutReference = ""
			if _, err := db.Exec(tc.corruption, item.ID); err != nil {
				t.Fatal(err)
			}
			if _, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, input); !errors.Is(err, ErrUnreadableEmailTemplate) {
				t.Fatalf("corrupt history accepted: %v", err)
			}
			if err := RevokeServiceToken(context.Background(), f.env, f.token.ID); err != nil {
				t.Fatal(err)
			}
			if _, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, input); !errors.Is(err, ErrEnvironmentNotFound) {
				t.Fatalf("revoked writer observed corrupt history: %v", err)
			}
			if _, err := db.Exec(`UPDATE service_tokens SET Revoked=0 WHERE ID=?`, f.token.ID); err != nil {
				t.Fatal(err)
			}
			current, _, err := GetEmailClientTemplate(f.ctx, f.env, "welcome")
			if err != nil || current.Revision != 1 {
				t.Fatalf("corruption check changed template: %v", err)
			}
			tx, err := db.BeginTx(f.ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = tx.ExecContext(f.ctx, `DELETE FROM email_template_revisions WHERE TemplateID=? AND Revision=1`, item.ID); err == nil {
				err = recordEmailTemplateRevision(f.ctx, tx, f.env, item.ID)
			}
			if err != nil {
				_ = tx.Rollback()
				t.Fatal(err)
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			updated, _, err := UpdateEmailClientTemplate(f.ctx, f.env, "welcome", selected, identity, input)
			if err != nil || updated.Revision != 1 {
				t.Fatalf("retry after repair: revision=%d err=%v", updated.Revision, err)
			}
		})
	}
}
