package oursms

import (
	"bytes"
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestObservedSMSClientContractAndIsolation(t *testing.T) {
	previousDB, previousTenant, previousLocal, previousLogging := config.Database, config.TenantID, config.LocalAuth, logger.NoLogging
	config.Database, config.TenantID, config.LocalAuth, logger.NoLogging = filepath.Join(t.TempDir(), "oursms.db"), "", true, true
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		storage.Close()
		config.Database, config.TenantID, config.LocalAuth, logger.NoLogging = previousDB, previousTenant, previousLocal, previousLogging
	})
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Adapter tests")
	if err != nil {
		t.Fatal(err)
	}
	var environments []string
	for _, name := range []string{"Project A", "Project B"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		envs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatal("project fixture has no default environment")
		}
		environments = append(environments, envs[0].ID)
	}
	writerA, secretA, err := storage.IssueServiceToken(ctx, environments[0], "writer A", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	_, secretB, err := storage.IssueServiceToken(ctx, environments[1], "writer B", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	_, viewer, err := storage.IssueServiceToken(ctx, environments[0], "viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	revoked, revokedSecret, err := storage.IssueServiceToken(ctx, environments[0], "revoked", access.Developer, time.Hour)
	if err != nil || storage.RevokeServiceToken(ctx, environments[0], revoked.ID) != nil {
		t.Fatal("could not prepare revoked credential")
	}
	expired, expiredSecret, err := storage.IssueServiceToken(ctx, environments[0], "expired", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	injected, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer injected.Close()
	if _, err := injected.Exec(`UPDATE service_tokens SET Expires = ? WHERE ID = ?`, time.Now().Add(-time.Minute).UnixMilli(), expired.ID); err != nil {
		t.Fatal(err)
	}
	request := func(secret, remote, contentType, body, correlation, claimedEnvironment string, secure bool) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/msgs/sms", strings.NewReader(body))
		r.RemoteAddr = remote
		r.Header.Set("Content-Type", contentType)
		if secret != "" {
			r.Header.Set("Authorization", "Bearer "+secret)
		}
		if secure {
			r.TLS = &tls.ConnectionState{}
		}
		r.Header.Set(storage.CorrelationHeader, correlation)
		r.Header.Set("X-MessagePit-Environment-ID", claimedEnvironment)
		w := httptest.NewRecorder()
		CreateMessage(w, r)
		if bytes.Contains(w.Body.Bytes(), []byte(secretA)) || bytes.Contains(w.Body.Bytes(), []byte("Synthetic code")) {
			t.Fatal("adapter response disclosed a credential or message body")
		}
		return w
	}
	valid := `{"src":"MIM","dests":["+15550000001","+15550000002"],"body":"Synthetic code: 123456","priority":1}`
	wrongMethod := httptest.NewRecorder()
	CreateMessage(wrongMethod, httptest.NewRequest(http.MethodGet, "/msgs/sms", nil))
	if wrongMethod.Code != http.StatusMethodNotAllowed {
		t.Fatal("adapter accepted an unsupported method")
	}
	for _, secret := range []string{"", "invalid", viewer, revokedSecret, expiredSecret} {
		if w := request(secret, "127.0.0.1:1234", "application/json", valid, "", "", false); w.Code != http.StatusUnauthorized {
			t.Fatalf("unauthorized credential returned %d", w.Code)
		}
	}
	if w := request(secretA, "192.0.2.10:1234", "application/json", valid, "", "", false); w.Code != http.StatusUnauthorized {
		t.Fatalf("plaintext remote credential returned %d", w.Code)
	}
	if w := request(secretA, "192.0.2.10:1234", "application/json", "{", "", "", true); w.Code != http.StatusBadRequest {
		t.Fatalf("synthetic TLS request did not reach validation: %d", w.Code)
	}

	invalid := []struct {
		name, contentType, body, correlation string
		want                                 int
	}{
		{"wrong content type", "text/plain", valid, "", http.StatusUnsupportedMediaType},
		{"malformed JSON", "application/json", "{", "", http.StatusBadRequest},
		{"trailing JSON", "application/json", valid + ` {}`, "", http.StatusBadRequest},
		{"missing source", "application/json", `{"dests":["1"],"body":"x"}`, "", http.StatusBadRequest},
		{"missing body", "application/json", `{"src":"x","dests":["1"]}`, "", http.StatusBadRequest},
		{"no destinations", "application/json", `{"src":"x","dests":[],"body":"x"}`, "", http.StatusBadRequest},
		{"empty destination", "application/json", `{"src":"x","dests":[" "],"body":"x"}`, "", http.StatusBadRequest},
		{"wrong destination type", "application/json", `{"src":"x","dests":[1],"body":"x"}`, "", http.StatusBadRequest},
		{"invalid priority", "application/json", `{"src":"x","dests":["1"],"body":"x","priority":"high"}`, "", http.StatusBadRequest},
		{"control in source", "application/json", `{"src":"MIM\nspoofed","dests":["1"],"body":"x"}`, "", http.StatusBadRequest},
		{"leading control in source", "application/json", `{"src":"\nMIM","dests":["1"],"body":"x"}`, "", http.StatusBadRequest},
		{"control in destination", "application/json", `{"src":"MIM","dests":["1\nspoofed"],"body":"x"}`, "", http.StatusBadRequest},
		{"long source", "application/json", `{"src":"` + strings.Repeat("x", 129) + `","dests":["1"],"body":"x"}`, "", http.StatusBadRequest},
		{"long destination", "application/json", `{"src":"x","dests":["` + strings.Repeat("x", 129) + `"],"body":"x"}`, "", http.StatusBadRequest},
		{"too many destinations", "application/json", `{"src":"x","dests":[` + strings.TrimSuffix(strings.Repeat(`"1",`, 101), ",") + `],"body":"x"}`, "", http.StatusBadRequest},
		{"invalid correlation", "application/json", valid, "bad id", http.StatusBadRequest},
		{"oversized body", "application/json", `{"src":"x","dests":["1"],"body":"` + strings.Repeat("x", 1<<20) + `"}`, "", http.StatusRequestEntityTooLarge},
		{"oversized trailing whitespace", "application/json", valid + strings.Repeat(" ", 1<<20), "", http.StatusRequestEntityTooLarge},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			if w := request(secretA, "127.0.0.1:1234", tc.contentType, tc.body, tc.correlation, "", false); w.Code != tc.want {
				t.Fatalf("invalid input returned %d, want %d", w.Code, tc.want)
			}
		})
	}
	if items, err := storage.ListEnvironmentSMS(environments[0], 0, 100); err != nil || len(items) != 0 {
		t.Fatal("rejected requests created captures")
	}

	w := request(secretA, "127.0.0.1:1234", "application/json; charset=utf-8", valid, "run-123", environments[1], false)
	var result struct {
		Accepted int `json:"accepted"`
	}
	if w.Code != http.StatusAccepted || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Accepted != 2 {
		t.Fatalf("valid batch returned %d with unexpected count", w.Code)
	}
	itemsA, err := storage.ListEnvironmentSMS(environments[0], 0, 100)
	if err != nil || len(itemsA) != 2 {
		t.Fatal("writer A did not capture two scoped messages")
	}
	if itemsB, err := storage.ListEnvironmentSMS(environments[1], 0, 100); err != nil || len(itemsB) != 0 {
		t.Fatal("client environment claim overrode the credential")
	}
	correlated, err := storage.ListCorrelatedRecords(ctx, environments[0], "run-123")
	if err != nil || len(correlated) != 2 {
		t.Fatal("batch correlation was not retained")
	}
	if w := request(secretA, "127.0.0.1:1234", "application/json", valid, "", "", false); w.Code != http.StatusAccepted {
		t.Fatal("repeated accepted request failed")
	}
	if items, err := storage.ListEnvironmentSMS(environments[0], 0, 100); err != nil || len(items) != 4 {
		t.Fatal("independent repeated request was incorrectly deduplicated")
	}
	if w := request(secretB, "127.0.0.1:1234", "application/json", valid, "", environments[0], false); w.Code != http.StatusAccepted {
		t.Fatal("writer B was rejected")
	}
	if items, err := storage.ListEnvironmentSMS(environments[1], 0, 100); err != nil || len(items) != 2 {
		t.Fatal("writer B did not stay in its own environment")
	}
	unicodeSMS := `{"src":"MIM","dests":["+15550000004"],"body":"رمز التحقق: 123456"}`
	if w := request(secretB, "127.0.0.1:1234", "application/json", unicodeSMS, "", "", false); w.Code != http.StatusAccepted {
		t.Fatal("Unicode SMS without priority was rejected")
	}
	itemsB, err := storage.ListEnvironmentSMS(environments[1], 0, 100)
	if err != nil || len(itemsB) != 3 {
		t.Fatal("Unicode SMS was not captured")
	}
	foundUnicode := false
	for _, item := range itemsB {
		if item.Body == "رمز التحقق: 123456" {
			foundUnicode = true
		}
	}
	if !foundUnicode {
		t.Fatal("Unicode SMS content was not preserved")
	}

	if _, err := injected.Exec(`CREATE TRIGGER reject_adapter_recipient BEFORE INSERT ON sms_mailbox WHEN NEW.ToNumber = '+15550000003' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
		t.Fatal(err)
	}
	failing := `{"src":"MIM","dests":["+15550000001","+15550000003"],"body":"Synthetic code: 123456","priority":1}`
	if w := request(secretA, "127.0.0.1:1234", "application/json", failing, "", "", false); w.Code != http.StatusInternalServerError {
		t.Fatalf("injected storage failure returned %d", w.Code)
	}
	if items, err := storage.ListEnvironmentSMS(environments[0], 0, 100); err != nil || len(items) != 4 {
		t.Fatal("failed adapter batch left partial captures")
	}
	if _, err := injected.Exec(`DROP TRIGGER reject_adapter_recipient`); err != nil {
		t.Fatal(err)
	}
	if w := request(secretA, "127.0.0.1:1234", "application/json", failing, "", "", false); w.Code != http.StatusAccepted {
		t.Fatal("batch retry failed after removing the synthetic fault")
	}
	for _, environment := range environments {
		items, err := storage.ListEnvironmentSMS(environment, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			if err := storage.DeleteEnvironmentRecord(ctx, "sms", item.ID, environment); err != nil {
				t.Fatal(err)
			}
		}
		if items, err := storage.ListEnvironmentSMS(environment, 0, 100); err != nil || len(items) != 0 {
			t.Fatal("synthetic captures were not cleaned up")
		}
	}
	if err := storage.RevokeServiceToken(ctx, environments[0], writerA.ID); err != nil {
		t.Fatal(err)
	}
	if w := request(secretA, "127.0.0.1:1234", "application/json", valid, "", "", false); w.Code != http.StatusUnauthorized {
		t.Fatal("revoked writer could still capture")
	}
	config.LocalAuth = false
	if w := request(secretB, "127.0.0.1:1234", "application/json", valid, "", "", false); w.Code != http.StatusServiceUnavailable {
		t.Fatal("adapter was available without local shared authentication")
	}
	config.LocalAuth = true
}
