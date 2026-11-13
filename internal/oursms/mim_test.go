package oursms

import (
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
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestMIMSMSClientCaptureAndIsolation(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldInsecure := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.AllowInsecureHTTP
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.AllowInsecureHTTP = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldInsecure
	})
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.AllowInsecureHTTP = filepath.Join(t.TempDir(), "mim-sms.db"), "", mode == "local", mode == "open", 0, false
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			defer storage.Close()
			ctx := context.Background()
			group, err := storage.CreateGroup(ctx, "Synthetic MIM SMS")
			if err != nil {
				t.Fatal(err)
			}
			var environments []string
			for _, name := range []string{"Allowed", "Other"} {
				project, err := storage.CreateProject(ctx, group.ID, name)
				if err != nil {
					t.Fatal(err)
				}
				envs, err := storage.ListProjectEnvironments(ctx, project.ID)
				if err != nil || len(envs) != 1 {
					t.Fatalf("environment: %v", err)
				}
				environments = append(environments, envs[0].ID)
			}
			var writer, viewer, revoked string
			if mode == "local" {
				_, writer, err = storage.IssueServiceToken(ctx, environments[0], "writer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				_, viewer, err = storage.IssueServiceToken(ctx, environments[0], "viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				token, secret, err := storage.IssueServiceToken(ctx, environments[0], "revoked", access.Developer, time.Hour)
				if err != nil || storage.RevokeServiceToken(ctx, environments[0], token.ID) != nil {
					t.Fatal("could not prepare a revoked token")
				}
				revoked = secret
			}
			request := func(method, credential, body, contentType, environment, correlation, remote string, duplicate, secure bool) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(method, "/msgs/mim", strings.NewReader(body))
				r.RemoteAddr = remote
				r.Header.Set("Content-Type", contentType)
				if credential != "" {
					r.Header.Add("X-API-Key", credential)
				}
				if duplicate {
					r.Header.Add("X-API-Key", "other-synthetic-key")
				}
				if environment != "" {
					r.Header.Set("X-DevLab-Environment", environment)
				}
				if correlation != "" {
					r.Header.Set(storage.CorrelationHeader, correlation)
				}
				if secure {
					r.TLS = &tls.ConnectionState{}
				}
				w := httptest.NewRecorder()
				CreateMIMMessage(w, r)
				if strings.Contains(w.Body.String(), "private-username-marker") || (writer != "" && strings.Contains(w.Body.String(), writer)) || strings.Contains(w.Body.String(), "Synthetic code") {
					t.Fatal("adapter response exposed submitted content or credentials")
				}
				return w
			}
			const valid = `{"msg":"  Synthetic code: ١٢٣٤٥٦\n","numbers":" +15550000001, +15550000002 ","username":"private-username-marker"}`
			call := func(body string) *httptest.ResponseRecorder {
				return request(http.MethodPost, writer, body, "application/json", environments[0], "run-mim", "127.0.0.1:1234", false, false)
			}
			if mode == "local" {
				for _, credential := range []string{"", "invalid", viewer, revoked} {
					if w := request(http.MethodPost, credential, valid, "application/json", environments[0], "", "127.0.0.1:1234", false, false); w.Code != http.StatusUnauthorized {
						t.Errorf("invalid credential returned %d", w.Code)
					}
				}
				if w := request(http.MethodPost, writer, valid, "application/json", environments[0], "", "127.0.0.1:1234", true, false); w.Code != http.StatusUnauthorized {
					t.Errorf("ambiguous API keys returned %d", w.Code)
				}
				if w := request(http.MethodPost, writer, valid, "application/json", environments[0], "", "192.0.2.4:1234", false, false); w.Code != http.StatusUnauthorized {
					t.Errorf("remote plaintext credential returned %d", w.Code)
				}
				if w := request(http.MethodPost, writer, "{", "application/json", environments[0], "", "192.0.2.4:1234", false, true); w.Code != http.StatusBadRequest {
					t.Errorf("TLS request did not reach validation: %d", w.Code)
				}
			}
			if w := request(http.MethodGet, writer, valid, "application/json", environments[0], "", "127.0.0.1:1234", false, false); w.Code != http.StatusMethodNotAllowed {
				t.Errorf("unsupported method returned %d", w.Code)
			}
			invalid := []struct {
				body, contentType, correlation string
				want                           int
			}{
				{valid, "text/plain", "", http.StatusUnsupportedMediaType},
				{"{", "application/json", "", http.StatusBadRequest},
				{valid + ` {}`, "application/json", "", http.StatusBadRequest},
				{`{"msg":"","numbers":"1"}`, "application/json", "", http.StatusBadRequest},
				{`{"msg":"body","numbers":""}`, "application/json", "", http.StatusBadRequest},
				{`{"msg":"body","numbers":"1,,2"}`, "application/json", "", http.StatusBadRequest},
				{`{"msg":"body","numbers":"1\n2"}`, "application/json", "", http.StatusBadRequest},
				{`{"msg":"body","numbers":"` + strings.Repeat("x", 129) + `"}`, "application/json", "", http.StatusBadRequest},
				{`{"msg":"body","numbers":"` + strings.TrimSuffix(strings.Repeat("1,", 101), ",") + `"}`, "application/json", "", http.StatusBadRequest},
				{valid, "application/json", "bad correlation", http.StatusBadRequest},
				{`{"msg":"` + strings.Repeat("x", 1<<20) + `","numbers":"1"}`, "application/json", "", http.StatusRequestEntityTooLarge},
				{valid + strings.Repeat(" ", 1<<20), "application/json", "", http.StatusRequestEntityTooLarge},
			}
			for _, tc := range invalid {
				if w := request(http.MethodPost, writer, tc.body, tc.contentType, environments[0], tc.correlation, "127.0.0.1:1234", false, false); w.Code != tc.want {
					t.Errorf("invalid request returned %d, want %d", w.Code, tc.want)
				}
			}
			if items, err := storage.ListEnvironmentSMS(environments[0], 0, 100); err != nil || len(items) != 0 {
				t.Fatal("rejected request stored captures")
			}
			response := call(valid)
			var accepted struct {
				Accepted int `json:"accepted"`
			}
			if response.Code != http.StatusAccepted || json.Unmarshal(response.Body.Bytes(), &accepted) != nil || accepted.Accepted != 2 {
				t.Fatalf("valid batch returned %d", response.Code)
			}
			items, err := storage.ListEnvironmentSMS(environments[0], 0, 100)
			if err != nil || len(items) != 2 {
				t.Fatal("valid MIM batch did not capture two recipients")
			}
			for _, item := range items {
				if item.From != "" || item.Body != "  Synthetic code: ١٢٣٤٥٦\n" || (item.To != "+15550000001" && item.To != "+15550000002") {
					t.Fatal("capture changed its synthetic body or recipient, or invented a sender")
				}
				stored, err := storage.GetSMS(item.ID)
				encoded, _ := json.Marshal(stored)
				if err != nil || strings.Contains(string(encoded), "private-username-marker") {
					t.Fatal("capture retained the ignored username")
				}
			}
			if hidden, err := storage.ListEnvironmentSMS(environments[1], 0, 100); err != nil || len(hidden) != 0 {
				t.Fatal("capture escaped its environment")
			}
			if correlated, err := storage.ListCorrelatedRecords(ctx, environments[0], "run-mim"); err != nil || len(correlated) != 2 {
				t.Fatal("correlation was not preserved")
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER reject_mim_recipient BEFORE INSERT ON sms_mailbox WHEN NEW.ToNumber = '+15550000002' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if w := call(valid); w.Code != http.StatusInternalServerError {
				t.Fatalf("injected failure returned %d", w.Code)
			}
			if items, err := storage.ListEnvironmentSMS(environments[0], 0, 100); err != nil || len(items) != 2 {
				t.Fatal("failed batch left a partial capture")
			}
			if _, err := db.Exec(`DROP TRIGGER reject_mim_recipient`); err != nil {
				t.Fatal(err)
			}
			if w := call(valid); w.Code != http.StatusAccepted {
				t.Fatalf("retry returned %d", w.Code)
			}
			if mode == "local" {
				spoofed := request(http.MethodPost, writer, valid, "application/json", environments[1], "", "127.0.0.1:1234", false, false)
				if spoofed.Code != http.StatusAccepted {
					t.Fatalf("authorized request with a spoofed header returned %d", spoofed.Code)
				}
				if hidden, err := storage.ListEnvironmentSMS(environments[1], 0, 100); err != nil || len(hidden) != 0 {
					t.Fatal("a client-supplied environment overrode the credential")
				}
			}
		})
	}
}
