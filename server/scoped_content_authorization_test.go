package server

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/mail"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestLocalSearchAndDownloadsStayWithinEnvironment(t *testing.T) {
	oldLocal, oldURL, oldAdmin, oldPassword := config.LocalAuth, config.LocalPublicURL, config.LocalAdminUsername, config.LocalAdminPassword
	oldDB, oldTenant, oldWebroot, oldManager := config.Database, config.TenantID, config.Webroot, sessionManager
	t.Cleanup(func() {
		config.LocalAuth, config.LocalPublicURL, config.LocalAdminUsername, config.LocalAdminPassword = oldLocal, oldURL, oldAdmin, oldPassword
		config.Database, config.TenantID, config.Webroot, sessionManager = oldDB, oldTenant, oldWebroot, oldManager
	})
	config.LocalAuth, config.LocalAdminUsername, config.LocalAdminPassword = true, "admin", "admin-test-password"
	config.Database, config.TenantID, config.Webroot = filepath.Join(t.TempDir(), "content.db"), "", "/"
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	app := httptest.NewUnstartedServer(nil)
	defer app.Close()
	config.LocalPublicURL = "http://" + app.Listener.Addr().String()
	ctx := context.Background()
	if err := InitSharedAuth(ctx); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"alice", "bob", "auditor"} {
		if err := storage.CreateLocalUser(ctx, user, "member-test-password"); err != nil {
			t.Fatal(err)
		}
	}
	group, err := storage.CreateGroup(ctx, "Content test")
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"alice", "bob", "auditor"} {
		if err := storage.AddGroupMember(ctx, group.ID, websession.LocalIssuer, user); err != nil {
			t.Fatal(err)
		}
	}
	type fixture struct {
		environment, email, part, sms, webhook, marker, attachment string
	}
	var fixtures []fixture
	for index, marker := range []string{"alpha", "beta"} {
		project, err := storage.CreateProject(ctx, group.ID, "Project "+marker)
		if err != nil {
			t.Fatal(err)
		}
		user := []string{"alice", "bob"}[index]
		for _, subject := range []string{user, "auditor"} {
			if err := storage.GrantProjectRole(ctx, project.ID, websession.LocalIssuer, subject, access.Viewer); err != nil {
				t.Fatal(err)
			}
		}
		envs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatal("project fixture has no default environment")
		}
		attachment := "attachment-" + marker
		message := []byte(fmt.Sprintf("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: shared %s\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=fixture\r\n\r\n--fixture\r\nContent-Type: text/plain\r\n\r\nshared %s body\r\n--fixture\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=fixture.bin\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n--fixture--\r\n", marker, marker, base64.StdEncoding.EncodeToString([]byte(attachment))))
		emailIDs, err := storage.StoreEmailCapturesInEnvironment(ctx, envs[0].ID, []storage.EmailCapture{{
			Body: message, BlindCopies: []mail.Address{{Address: "blind-" + marker + "@example.test"}},
		}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(emailIDs) != 1 {
			t.Fatal("synthetic email capture was not stored")
		}
		email := emailIDs[0]
		parsed, err := storage.ReadMessage(email)
		if err != nil || len(parsed.Attachments) != 1 || len(parsed.Bcc) != 1 || parsed.Bcc[0].Address != "blind-"+marker+"@example.test" {
			t.Fatal("synthetic email attachment or blind recipient was not stored")
		}
		sms, err := storage.StoreSMSInEnvironment(ctx, envs[0].ID, "sender", "recipient", "shared "+marker, "", "")
		if err != nil {
			t.Fatal(err)
		}
		hook, err := storage.StoreWebhookInEnvironment(ctx, envs[0].ID, "POST", "/shared-"+marker, "", nil, []byte("shared "+marker), "text/plain", "")
		if err != nil {
			t.Fatal(err)
		}
		fixtures = append(fixtures, fixture{envs[0].ID, email, parsed.Attachments[0].PartID, sms, hook, marker, attachment})
	}
	token, secret, err := storage.IssueServiceToken(ctx, fixtures[0].environment, "viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	app.Config.Handler = sessionManager.Wrap(apiRoutes())
	app.Start()

	newClient := func() *http.Client {
		t.Helper()
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Client{Jar: jar, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	request := func(client *http.Client, method, path, body, bearer string) (int, []byte) {
		t.Helper()
		r, err := http.NewRequest(method, app.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Origin", app.URL)
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		if body != "" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, data
	}
	login := func(user, password string) *http.Client {
		t.Helper()
		client := newClient()
		form := url.Values{"username": {user}, "password": {password}}
		status, _ := request(client, http.MethodPost, "/auth/login", form.Encode(), "")
		if status != http.StatusSeeOther {
			t.Fatalf("synthetic user %s could not sign in: %d", user, status)
		}
		return client
	}
	admin := login("admin", "admin-test-password")
	alice := login("alice", "member-test-password")
	bob := login("bob", "member-test-password")
	auditor := login("auditor", "member-test-password")
	check := func(client *http.Client, path, bearer string, want int) []byte {
		t.Helper()
		status, data := request(client, http.MethodGet, path, "", bearer)
		if status != want {
			t.Fatalf("GET %s returned %d, want %d", path, status, want)
		}
		return data
	}

	for index, client := range []*http.Client{alice, bob} {
		own, other := fixtures[index], fixtures[1-index]
		base := "/api/v1/environments/" + own.environment
		otherBase := "/api/v1/environments/" + other.environment
		search := check(client, base+"/search?query=shared", "", http.StatusOK)
		for _, id := range []string{own.email, own.sms, own.webhook} {
			if !strings.Contains(string(search), id) {
				t.Fatal("authorized search omitted a matching capture")
			}
		}
		for _, id := range []string{other.email, other.sms, other.webhook} {
			if strings.Contains(string(search), id) {
				t.Fatal("cross-project search returned another project's capture")
			}
		}
		for kind, id := range map[string]string{"messages": own.email, "sms": own.sms, "webhooks": own.webhook} {
			listing := check(client, base+"/"+kind+"?query=shared", "", http.StatusOK)
			var decoded struct {
				Messages []json.RawMessage `json:"messages"`
				Total    int               `json:"total"`
			}
			if err := json.Unmarshal(listing, &decoded); err != nil || len(decoded.Messages) != 1 || decoded.Total != 1 || !strings.Contains(string(decoded.Messages[0]), id) {
				t.Fatalf("%s search returned an incorrect scoped result", kind)
			}
			check(client, otherBase+"/"+kind+"?query=shared", "", http.StatusNotFound)
		}
		raw := check(client, base+"/messages/"+own.email+"/raw", "", http.StatusOK)
		if !strings.Contains(string(raw), "shared "+own.marker) || strings.Contains(string(raw), "shared "+other.marker) {
			t.Fatal("raw export returned the wrong message")
		}
		attachment := check(client, base+"/messages/"+own.email+"/part/"+own.part, "", http.StatusOK)
		if string(attachment) != own.attachment {
			t.Fatal("attachment download returned the wrong content")
		}
		check(client, base+"/messages/"+other.email, "", http.StatusNotFound)
		check(client, base+"/messages/"+own.email+"/links", "", http.StatusOK)
		check(client, base+"/messages/"+other.email+"/links", "", http.StatusNotFound)
		check(client, otherBase+"/messages/"+other.email+"/links", "", http.StatusNotFound)
		check(client, base+"/sms/"+other.sms, "", http.StatusNotFound)
		check(client, base+"/webhooks/"+other.webhook, "", http.StatusNotFound)
		if got := check(client, base+"/webhooks/"+own.webhook+"/body", "", http.StatusOK); string(got) != "shared "+own.marker {
			t.Fatal("webhook download returned the wrong body")
		}
		check(client, base+"/webhooks/"+other.webhook+"/body", "", http.StatusNotFound)
		check(client, otherBase+"/webhooks/"+other.webhook+"/body", "", http.StatusNotFound)
		check(client, "/api/v1/webhook/"+own.webhook+"/body", "", http.StatusForbidden)
		check(client, otherBase+"/messages/"+other.email+"/raw", "", http.StatusNotFound)
		check(client, otherBase+"/messages/"+other.email+"/part/"+other.part, "", http.StatusNotFound)
		check(client, "/api/v1/messages", "", http.StatusForbidden)
		check(client, "/api/v1/search?query=shared", "", http.StatusForbidden)
		check(client, "/api/v1/message/"+other.email+"/raw", "", http.StatusForbidden)
		check(client, "/api/v1/message/"+own.email+"/link-check", "", http.StatusForbidden)
		check(client, "/api/v1/message/"+other.email+"/part/"+other.part, "", http.StatusForbidden)
		check(client, "/api/v1/message/"+own.email+"/part/"+own.part+"/thumb", "", http.StatusForbidden)
		check(client, "/api/v1/message/"+other.email+"/part/"+other.part+"/thumb", "", http.StatusForbidden)
	}
	check(admin, "/api/v1/message/"+fixtures[0].email+"/part/"+fixtures[0].part+"/thumb", "", http.StatusOK)
	check(admin, "/api/v1/webhook/"+fixtures[0].webhook+"/body", "", http.StatusOK)
	// Even a user authorized for both projects, or a system administrator,
	// cannot combine one environment with another environment's record ID.
	for _, client := range []*http.Client{auditor, admin} {
		base := "/api/v1/environments/" + fixtures[0].environment
		check(client, base+"/messages/"+fixtures[1].email, "", http.StatusNotFound)
		check(client, base+"/messages/"+fixtures[1].email+"/links", "", http.StatusNotFound)
		check(client, base+"/sms/"+fixtures[1].sms, "", http.StatusNotFound)
		check(client, base+"/webhooks/"+fixtures[1].webhook, "", http.StatusNotFound)
		check(client, base+"/messages/"+fixtures[1].email+"/raw", "", http.StatusNotFound)
		check(client, base+"/messages/"+fixtures[1].email+"/part/"+fixtures[1].part, "", http.StatusNotFound)
	}
	service := newClient()
	base := "/api/v1/environments/" + fixtures[0].environment
	check(service, base+"/search?query=shared", secret, http.StatusOK)
	for _, kind := range []string{"messages", "sms", "webhooks"} {
		check(service, base+"/"+kind, secret, http.StatusOK)
		check(service, base+"/"+kind+"?query=shared", secret, http.StatusOK)
		check(service, "/api/v1/environments/"+fixtures[1].environment+"/"+kind, secret, http.StatusNotFound)
	}
	recordPaths := []string{
		base + "/messages/" + fixtures[0].email,
		base + "/messages/" + fixtures[0].email + "/raw?dl=1",
		base + "/messages/" + fixtures[0].email + "/headers",
		base + "/messages/" + fixtures[0].email + "/links",
		base + "/messages/" + fixtures[0].email + "/part/" + fixtures[0].part,
		base + "/messages/" + fixtures[0].email + "/simulation",
		base + "/sms/" + fixtures[0].sms,
		base + "/sms/" + fixtures[0].sms + "/simulation",
		base + "/webhooks/" + fixtures[0].webhook,
		base + "/webhooks/" + fixtures[0].webhook + "/body",
	}
	for _, path := range recordPaths {
		check(service, path, secret, http.StatusOK)
	}
	htmlCheckPath := base + "/messages/" + fixtures[0].email + "/html-check"
	check(service, htmlCheckPath, secret, http.StatusBadRequest) // This fixture has no HTML.
	check(service, base+"/messages/"+fixtures[1].email+"/raw", secret, http.StatusNotFound)
	check(service, base+"/messages/"+fixtures[1].email+"/part/"+fixtures[1].part, secret, http.StatusNotFound)
	check(service, "/api/v1/environments/"+fixtures[1].environment+"/search?query=shared", secret, http.StatusNotFound)
	check(service, "/api/v1/message/"+fixtures[0].email+"/raw", secret, http.StatusUnauthorized)
	check(service, "/api/v1/message/"+fixtures[0].email+"/link-check", secret, http.StatusUnauthorized)
	check(service, "/api/v1/webhook/"+fixtures[0].webhook+"/body", secret, http.StatusUnauthorized)
	check(service, "/api/v1/message/"+fixtures[0].email+"/part/"+fixtures[0].part+"/thumb", secret, http.StatusUnauthorized)
	check(newClient(), "/api/v1/message/"+fixtures[0].email+"/part/"+fixtures[0].part+"/thumb", "", http.StatusUnauthorized)
	check(newClient(), base+"/messages/"+fixtures[0].email+"/raw", "", http.StatusUnauthorized)

	// A broken stored row must not become a successful but incomplete inbox or search.
	database, err := sql.Open("sqlite", "file:"+config.Database+"?mode=rw")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	for _, tc := range []struct {
		name, kind, table, column, id, value string
	}{
		{"email_read", "messages", "mailbox", "Read", fixtures[0].email, "sensitive-synthetic-value"},
		{"email_metadata", "messages", "mailbox", "Metadata", fixtures[0].email, `["sensitive-synthetic-value"]`},
		{"sms", "sms", "sms_mailbox", "Read", fixtures[0].sms, "sensitive-synthetic-value"},
		{"webhook", "webhooks", "webhook_requests", "Read", fixtures[0].webhook, "sensitive-synthetic-value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var original any
			if err := database.QueryRow(`SELECT `+tc.column+` FROM `+tc.table+` WHERE ID = ?`, tc.id).Scan(&original); err != nil {
				t.Fatal(err)
			}
			if _, err := database.Exec(`UPDATE `+tc.table+` SET `+tc.column+` = ? WHERE ID = ?`, tc.value, tc.id); err != nil {
				t.Fatal(err)
			}
			restored := false
			defer func() {
				if !restored {
					if _, err := database.Exec(`UPDATE `+tc.table+` SET `+tc.column+` = ? WHERE ID = ?`, original, tc.id); err != nil {
						t.Errorf("restore synthetic row: %v", err)
					}
				}
			}()
			for _, path := range []string{base + "/" + tc.kind, base + "/" + tc.kind + "?query=shared", base + "/search?query=shared"} {
				status, body := request(alice, http.MethodGet, path, "", "")
				if status != http.StatusInternalServerError || strings.Contains(string(body), "sensitive-synthetic-value") {
					t.Errorf("unreadable scoped result: status=%d, leaked value=%t", status, strings.Contains(string(body), "sensitive-synthetic-value"))
				}
				if !strings.Contains(string(body), "Unable to read stored capture data") {
					t.Error("unreadable scoped result did not explain the storage failure")
				}
			}
			status, body := request(service, http.MethodGet, base+"/"+tc.kind+"?query=shared", "", secret)
			if status != http.StatusInternalServerError || strings.Contains(string(body), "sensitive-synthetic-value") {
				t.Errorf("unreadable service result: status=%d, leaked value=%t", status, strings.Contains(string(body), "sensitive-synthetic-value"))
			}
			if !strings.Contains(string(body), "Unable to read stored capture data") {
				t.Error("unreadable service result did not explain the storage failure")
			}
			if tc.name == "email_metadata" {
				for _, client := range []struct {
					client *http.Client
					bearer string
				}{{alice, ""}, {service, secret}} {
					status, body := request(client.client, http.MethodGet, base+"/messages/"+tc.id, "", client.bearer)
					if status != http.StatusInternalServerError || !strings.Contains(string(body), "Unable to read stored capture data") || strings.Contains(string(body), "sensitive-synthetic-value") || strings.Contains(string(body), "blind-alpha@example.test") {
						t.Errorf("unreadable email detail returned incomplete or sensitive data: HTTP %d", status)
					}
					status, raw := request(client.client, http.MethodGet, base+"/messages/"+tc.id+"/raw?dl=1", "", client.bearer)
					if status != http.StatusOK || strings.Contains(string(raw), "blind-alpha@example.test") || strings.Contains(string(raw), "sensitive-synthetic-value") {
						t.Errorf("raw email recovery failed or exposed metadata: HTTP %d", status)
					}
				}
			}
			otherBase := "/api/v1/environments/" + fixtures[1].environment
			check(bob, otherBase+"/"+tc.kind+"?query=shared", "", http.StatusOK)
			check(bob, otherBase+"/search?query=shared", "", http.StatusOK)
			check(service, otherBase+"/search?query=shared", secret, http.StatusNotFound)
			legacy := map[string][]string{
				"messages": {"/api/v1/messages", "/api/v1/search?query=shared"},
				"sms":      {"/api/v1/sms/messages", "/api/v1/sms/search?query=shared"},
				"webhooks": {"/api/v1/webhooks", "/api/v1/webhooks/search?query=shared"},
			}
			for _, path := range legacy[tc.kind] {
				status, body := request(admin, http.MethodGet, path, "", "")
				if status != http.StatusBadRequest || strings.Contains(string(body), "sensitive-synthetic-value") {
					t.Errorf("unreadable legacy result: status=%d, leaked value=%t", status, strings.Contains(string(body), "sensitive-synthetic-value"))
				}
			}
			if _, err := database.Exec(`UPDATE `+tc.table+` SET `+tc.column+` = ? WHERE ID = ?`, original, tc.id); err != nil {
				t.Fatal(err)
			}
			restored = true
			check(alice, base+"/"+tc.kind+"?query=shared", "", http.StatusOK)
			check(alice, base+"/search?query=shared", "", http.StatusOK)
			if tc.name == "email_metadata" {
				status, body := request(alice, http.MethodGet, base+"/messages/"+tc.id, "", "")
				if status != http.StatusOK || !strings.Contains(string(body), "blind-alpha@example.test") {
					t.Errorf("repaired email detail did not restore the blind recipient: HTTP %d", status)
				}
			}
		})
	}

	t.Run("unreadable email tags", func(t *testing.T) {
		if _, err := storage.SetMessageTags(fixtures[0].email, []string{"SyntheticTag"}); err != nil {
			t.Fatal(err)
		}
		var tagID int
		if err := database.QueryRow(`SELECT ID FROM tags WHERE Name = ?`, "SyntheticTag").Scan(&tagID); err != nil {
			t.Fatal(err)
		}
		if _, err := database.Exec(`UPDATE tags SET Name = NULL WHERE ID = ?`, tagID); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := database.Exec(`UPDATE tags SET Name = ? WHERE ID = ?`, "SyntheticTag", tagID); err != nil {
				t.Errorf("restore synthetic tag: %v", err)
			}
		}()
		for _, path := range []string{base + "/messages", base + "/messages?query=shared", base + "/search?query=shared", base + "/messages/" + fixtures[0].email} {
			for _, client := range []struct {
				name   string
				client *http.Client
				bearer string
			}{{"viewer", alice, ""}, {"service token", service, secret}} {
				status, body := request(client.client, http.MethodGet, path, "", client.bearer)
				if status != http.StatusInternalServerError || !strings.Contains(string(body), "Unable to read stored capture data") || strings.Contains(string(body), fixtures[0].email) {
					t.Errorf("%s received an incomplete result for %s: status=%d", client.name, path, status)
				}
			}
		}
		otherBase := "/api/v1/environments/" + fixtures[1].environment
		check(bob, otherBase+"/messages?query=shared", "", http.StatusOK)
		check(bob, otherBase+"/messages/"+fixtures[1].email, "", http.StatusOK)
		check(service, otherBase+"/messages/"+fixtures[1].email, secret, http.StatusNotFound)
		if _, err := database.Exec(`UPDATE tags SET Name = ? WHERE ID = ?`, "SyntheticTag", tagID); err != nil {
			t.Fatal(err)
		}
		check(alice, base+"/messages?query=shared", "", http.StatusOK)
		check(alice, base+"/messages/"+fixtures[0].email, "", http.StatusOK)
	})
	if err := storage.RevokeServiceToken(ctx, fixtures[0].environment, token.ID); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"messages", "sms", "webhooks"} {
		check(service, base+"/"+kind, secret, http.StatusUnauthorized)
		check(service, base+"/"+kind+"?query=shared", secret, http.StatusUnauthorized)
	}
	for _, path := range append(recordPaths, htmlCheckPath) {
		check(service, path, secret, http.StatusUnauthorized)
	}
}
