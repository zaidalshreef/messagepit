package sendgrid

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestPersonalizedHeadersAndCorrelation(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey
	})
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "headers.db"), "", mode == "local", mode == "open", 0
			setup()
			defer storage.Close()
			ctx := context.Background()
			var environment, other, secret string
			if mode != "standalone" {
				group, err := storage.CreateGroup(ctx, "Synthetic header tests")
				if err != nil {
					t.Fatal(err)
				}
				for _, name := range []string{"Allowed", "Other"} {
					project, err := storage.CreateProject(ctx, group.ID, name)
					if err != nil {
						t.Fatal(err)
					}
					envs, err := storage.ListProjectEnvironments(ctx, project.ID)
					if err != nil || len(envs) != 1 {
						t.Fatalf("environment: %v", err)
					}
					if name == "Allowed" {
						environment = envs[0].ID
					} else {
						other = envs[0].ID
					}
				}
				if mode == "local" {
					_, secret, err = storage.IssueServiceToken(ctx, environment, "synthetic writer", access.Developer, time.Hour)
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			payload := func(personalizations []map[string]any) string {
				t.Helper()
				data, err := json.Marshal(map[string]any{
					"from": map[string]string{"email": "sender@example.test"}, "subject": "Synthetic headers",
					"headers":          map[string]string{"X-Trace": "global", "X-Shared": "common", storage.CorrelationHeader: "root-flow"},
					"personalizations": personalizations, "content": []map[string]string{{"type": "text/plain", "value": "synthetic"}},
				})
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}
			request := func(body, correlation string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(body))
				r.RemoteAddr = "127.0.0.1:1234"
				if mode == "open" {
					r.Header.Set("X-DevLab-Environment", environment)
				}
				if secret != "" {
					r.Header.Set("Authorization", "Bearer "+secret)
				}
				if correlation != "" {
					r.Header.Set(storage.CorrelationHeader, correlation)
				}
				w := httptest.NewRecorder()
				CreateMessage(w, r)
				return w
			}
			personalizations := []map[string]any{
				{"to": []map[string]string{{"email": "one@example.test"}}, "headers": map[string]string{"x-trace": "one", "X-Only-One": "first", "x-messagepit-correlation-id": "one-flow"}},
				{"to": []map[string]string{{"email": "two@example.test"}}, "headers": map[string]string{"X-Only-Two": "second"}},
			}
			if response := request(payload(personalizations), ""); response.Code != http.StatusAccepted {
				t.Fatalf("valid request returned %d", response.Code)
			}
			var messages []storage.MessageSummary
			var err error
			if mode == "standalone" {
				messages = listMessages(t)
			} else {
				messages, err = storage.ListEnvironmentMessages(environment, 0, 0, 100)
				if err != nil {
					t.Fatal(err)
				}
			}
			if len(messages) != 2 {
				t.Fatalf("got %d captures, want two", len(messages))
			}
			for _, item := range messages {
				raw, err := storage.GetMessageRaw(item.ID)
				if err != nil {
					t.Fatal(err)
				}
				message, err := mail.ReadMessage(strings.NewReader(string(raw)))
				if err != nil {
					t.Fatal(err)
				}
				if message.Header.Get("X-Shared") != "common" || len(message.Header["X-Trace"]) != 1 {
					t.Error("shared header changed or case-insensitive override duplicated a header")
				}
				switch item.To[0].Address {
				case "one@example.test":
					if message.Header.Get("X-Trace") != "one" || message.Header.Get("X-Only-One") != "first" || message.Header.Get("X-Only-Two") != "" || message.Header.Get(storage.CorrelationHeader) != "one-flow" {
						t.Error("first recipient received the wrong personalized headers")
					}
				case "two@example.test":
					if message.Header.Get("X-Trace") != "global" || message.Header.Get("X-Only-One") != "" || message.Header.Get("X-Only-Two") != "second" || message.Header.Get(storage.CorrelationHeader) != "root-flow" {
						t.Error("second recipient received the wrong personalized headers")
					}
				default:
					t.Error("unexpected synthetic recipient")
				}
			}
			if mode != "standalone" {
				for _, flow := range []string{"one-flow", "root-flow"} {
					records, err := storage.ListCorrelatedRecords(ctx, environment, flow)
					if err != nil || len(records) != 1 {
						t.Errorf("correlation %s has %d records: %v", flow, len(records), err)
					}
				}
				if response := request(payload(personalizations), "request-flow"); response.Code != http.StatusAccepted {
					t.Fatalf("request correlation override returned %d", response.Code)
				}
				records, err := storage.ListCorrelatedRecords(ctx, environment, "request-flow")
				if err != nil || len(records) != 2 {
					t.Errorf("request correlation did not override both personalized records: %v", err)
				}
				for _, flow := range []string{"one-flow", "root-flow"} {
					records, err := storage.ListCorrelatedRecords(ctx, environment, flow)
					if err != nil || len(records) != 1 {
						t.Errorf("request override changed %s correlation: %v", flow, err)
					}
				}
				if hidden, err := storage.ListEnvironmentMessages(other, 0, 0, 100); err != nil || len(hidden) != 0 {
					t.Error("personalized captures escaped to another environment")
				}
			}
			invalidHeaders := []map[string]any{
				{"Bad Header": "invalid"}, {"Subject": "forged"}, {"X-Test": "one", "x-test": "two"}, {"X-Test": "invalid\x00value"}, {"X-Test": 7}, {"X-Test": nil},
			}
			if mode != "standalone" {
				invalidHeaders = append(invalidHeaders, map[string]any{storage.CorrelationHeader: "bad flow"})
			}
			for _, headers := range invalidHeaders {
				invalid := []map[string]any{
					{"to": []map[string]string{{"email": "valid@example.test"}}},
					{"to": []map[string]string{{"email": "invalid@example.test"}}, "headers": headers},
				}
				if response := request(payload(invalid), ""); response.Code != http.StatusBadRequest {
					t.Errorf("invalid later personalization returned %d", response.Code)
				}
			}
			if mode != "standalone" {
				invalid := []map[string]any{{"to": []map[string]string{{"email": "invalid@example.test"}}, "headers": map[string]string{storage.CorrelationHeader: "bad flow"}}}
				if response := request(payload(invalid), "request-flow"); response.Code != http.StatusBadRequest {
					t.Errorf("request correlation masked an invalid personalized correlation: HTTP %d", response.Code)
				}
			}
			expected := uint64(2)
			if mode != "standalone" {
				expected = 4
			}
			if count := storage.CountTotal(); count != expected {
				t.Errorf("invalid sends changed capture count to %d, want %d", count, expected)
			}
		})
	}
}
