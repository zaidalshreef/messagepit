package sendgrid

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestUnsupportedDeliveryOptionsDoNotCreateCaptures(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			identityPolicy(t, f)
			request := func(body string, validation bool, delegated bool, secret string) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(body))
				r.RemoteAddr = "127.0.0.1:1234"
				if mode == "open" {
					r.Header.Set("X-DevLab-Environment", f.environment)
				}
				if secret != "" {
					r.Header.Set("Authorization", "Bearer "+secret)
				}
				if validation {
					r.Header.Set(mailadapter.ValidationOnlyHeader, "true")
				}
				if delegated {
					r.Header.Set("On-Behalf-Of", "synthetic-account")
				}
				w := httptest.NewRecorder()
				CreateMessage(w, r)
				return w
			}
			personalizations := []map[string]any{
				{"to": []map[string]string{{"email": "first@example.test"}}},
				{"to": []map[string]string{{"email": "second@example.test"}}, "send_at": time.Now().Add(time.Hour).Unix()},
			}
			cases := []struct {
				name      string
				fields    map[string]any
				delegated bool
			}{
				{"asm", map[string]any{"asm": map[string]any{"group_id": 123, "groups_to_display": []int{123}}}, false},
				{"uppercase ASM", map[string]any{"ASM": map[string]any{"group_id": 123}}, false},
				{"asm null", map[string]any{"asm": nil}, false},
				{"ip_pool_name", map[string]any{"ip_pool_name": "synthetic-pool"}, false},
				{"ip_pool_name null", map[string]any{"ip_pool_name": nil}, false},
				{"sections", map[string]any{"sections": map[string]string{"-offer-": "Synthetic section"}}, false},
				{"sections null", map[string]any{"sections": nil}, false},
				{"spam_check", map[string]any{"mail_settings": map[string]any{"spam_check": map[string]any{"enable": true, "threshold": 3, "post_to_url": "http://127.0.0.1:9"}}}, false},
				{"uppercase spam_check", map[string]any{"mail_settings": map[string]any{"SPAM_CHECK": nil}}, false},
				{"delegated", nil, true},
			}
			for _, tc := range cases {
				for _, validation := range []bool{false, true} {
					fields := map[string]any{"personalizations": personalizations}
					for key, value := range tc.fields {
						fields[key] = value
					}
					w := request(validPayload(t, fields), validation, tc.delegated, f.secret)
					if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "not supported") {
						t.Errorf("%s validation=%t returned %d: %s", tc.name, validation, w.Code, w.Body.String())
					}
				}
			}
			queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 0 || len(f.messages(t)) != 0 {
				t.Error("unsupported requests created captures or queued messages")
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var callbacks int
			if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs`).Scan(&callbacks); err != nil || callbacks != 0 {
				t.Errorf("unsupported requests created %d callback jobs: %v", callbacks, err)
			}
			if f.other != "" {
				if other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10); err != nil || len(other) != 0 {
					t.Fatal("unsupported requests crossed environments")
				}
			}
			if mode == "local" {
				_, viewer, err := storage.IssueServiceToken(context.Background(), f.environment, "viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				w := request(validPayload(t, map[string]any{"asm": map[string]any{"group_id": 123}}), false, false, viewer)
				if w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer request returned %d", w.Code)
				}
			}
			if w := request(validPayload(t, nil), false, false, f.secret); w.Code != http.StatusAccepted || len(f.messages(t)) != 1 {
				t.Fatalf("valid retry returned %d", w.Code)
			}
		})
	}
}
