package sendgrid

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

type scheduledJSONFixture struct {
	mode, environment, other, tokenID, secret string
}

func newScheduledJSONFixture(t *testing.T, mode string) scheduledJSONFixture {
	t.Helper()
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey, oldLogging := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey, logger.NoLogging
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "scheduled-json.db"), "", mode == "local", mode == "open", 0
	setup()
	t.Cleanup(func() {
		storage.Close()
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, config.SendGridAPIKey, logger.NoLogging = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldKey, oldLogging
	})
	f := scheduledJSONFixture{mode: mode}
	if mode == "standalone" {
		return f
	}
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic scheduled email")
	if err != nil {
		t.Fatal(err)
	}
	for i, target := range []*string{&f.environment, &f.other} {
		project, err := storage.CreateProject(ctx, group.ID, fmt.Sprintf("Project %d", i))
		if err != nil {
			t.Fatal(err)
		}
		envs, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatalf("fixture environment: %v", err)
		}
		*target = envs[0].ID
	}
	if mode == "local" {
		token, secret, err := storage.IssueServiceToken(ctx, f.environment, "scheduled email writer", access.Developer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		f.tokenID, f.secret = token.ID, secret
	}
	return f
}

func (f scheduledJSONFixture) request(body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	if f.mode == "open" {
		r.Header.Set("X-DevLab-Environment", f.environment)
	}
	if f.secret != "" {
		r.Header.Set("Authorization", "Bearer "+f.secret)
	}
	w := httptest.NewRecorder()
	CreateMessage(w, r)
	return w
}

func (f scheduledJSONFixture) messages(t *testing.T) []storage.MessageSummary {
	t.Helper()
	var messages []storage.MessageSummary
	var err error
	if f.mode == "standalone" {
		messages, err = storage.List(0, 0, 100)
	} else {
		messages, err = storage.ListEnvironmentMessages(f.environment, 0, 0, 100)
	}
	if err != nil {
		t.Fatal(err)
	}
	return messages
}

func scheduledJSONBody(t *testing.T, now time.Time) string {
	t.Helper()
	body := map[string]any{
		"from": map[string]string{"email": "sender@example.test"}, "subject": "Shared subject",
		"content": []map[string]string{{"type": "text/plain", "value": "Hello -name-"}},
		"send_at": now.Add(time.Hour).Unix(), "categories": []string{"synthetic-schedule"},
		"personalizations": []map[string]any{
			{"to": []map[string]string{{"email": "first@example.test"}, {"email": "second@example.test"}}, "bcc": []map[string]string{{"email": "blind@example.test"}}, "subject": "First scheduled", "custom_args": map[string]string{"scenario": "scheduled"}, "substitutions": map[string]string{"-name-": "first"}},
			{"to": []map[string]string{{"email": "immediate@example.test"}}, "subject": "Immediate", "send_at": now.Add(-time.Minute).Unix()},
			{"to": []map[string]string{{"email": "later@example.test"}}, "subject": "Later scheduled", "send_at": now.Add(2 * time.Hour).Unix()},
		},
	}
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestScheduledJSONMixedPersonalizations(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			now := time.Now()
			response := f.request(scheduledJSONBody(t, now))
			if response.Code != http.StatusAccepted {
				t.Fatalf("mixed scheduled request returned %d: %s", response.Code, response.Body.String())
			}
			messages := f.messages(t)
			if len(messages) != 1 || messages[0].Subject != "Immediate" {
				t.Fatalf("immediate capture mismatch: %d messages", len(messages))
			}
			queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 2 || queued[0].Count != 2 || queued[1].Count != 1 {
				t.Fatalf("expected two due-time groups: %#v, %v", queued, err)
			}
			if queued[0].Due.Unix() != now.Add(time.Hour).Unix() || queued[1].Due.Unix() != now.Add(2*time.Hour).Unix() {
				t.Fatal("root or personalization schedule was not preserved")
			}
			if f.other != "" {
				other, err := storage.ListScheduledEmails(context.Background(), f.other)
				if err != nil || len(other) != 0 {
					t.Fatal("queued captures crossed environments")
				}
			}
			actor := context.Background()
			if mode == "open" {
				actor = websession.WithPrincipal(actor, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
			} else if mode == "local" {
				actor = websession.WithServicePrincipal(actor, websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.environment, Role: access.Developer})
			}
			if err := storage.CancelScheduledEmail(actor, f.environment, queued[1].ID); err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`UPDATE scheduled_emails SET Due = ? WHERE ID = ?`, time.Now().Add(-time.Second).UnixMilli(), queued[0].ID); err != nil {
				t.Fatal(err)
			}
			storage.StartScheduledEmailWorker()
			deadline := time.Now().Add(8 * time.Second)
			for len(f.messages(t)) != 3 {
				if time.Now().After(deadline) {
					t.Fatal("scheduled batch did not release after cancellation of the other group")
				}
				time.Sleep(50 * time.Millisecond)
			}
			for _, message := range f.messages(t) {
				if message.Subject == "Later scheduled" {
					t.Fatal("canceled capture appeared")
				}
				if message.Subject != "First scheduled" {
					continue
				}
				detail, err := storage.ReadMessage(message.ID)
				if err != nil || detail.CaptureMetadata["scenario"] != "scheduled" || len(detail.Bcc) != 1 || detail.Bcc[0].Address != "blind@example.test" || len(detail.Tags) != 1 || detail.Tags[0] != "synthetic-schedule" {
					t.Fatal("scheduled capture lost metadata, tags or blind recipients")
				}
			}
		})
	}
}

func TestScheduledJSONRejectsInvalidTimesBeforeCapture(t *testing.T) {
	f := newScheduledJSONFixture(t, "open")
	now := time.Now()
	base := `{"from":{"email":"sender@example.test"},"subject":"Synthetic","personalizations":[{"to":[{"email":"one@example.test"}]},{"to":[{"email":"two@example.test"}]}],"content":[{"type":"text/plain","value":"Synthetic"}]}`
	for name, field := range map[string]string{
		"null": `"send_at":null,`, "string": `"send_at":"123",`, "fraction": `"send_at":1.5,`,
		"too late": fmt.Sprintf(`"send_at":%d,`, now.Add(73*time.Hour).Unix()),
		"overflow": `"send_at":9223372036854775808,`, "duplicate": `"send_at":1,"SEND_AT":2,`,
		"unsupported per-recipient array": `"send_each_at":[1],`,
		"unsupported batch identifier":    fmt.Sprintf(`"send_at":%d,"batch_id":"synthetic",`, now.Add(time.Hour).Unix()),
	} {
		t.Run(name, func(t *testing.T) {
			body := strings.Replace(base, `{`, `{`+field, 1)
			response := f.request(body)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("invalid schedule returned %d", response.Code)
			}
		})
	}
	invalidLater := strings.Replace(base, `{"to":[{"email":"two@example.test"}]}`, `{"to":[{"email":"two@example.test"}],"send_at":null}`, 1)
	if response := f.request(invalidLater); response.Code != http.StatusBadRequest {
		t.Fatalf("invalid later personalization returned %d", response.Code)
	}
	duplicateLater := strings.Replace(base, `{"to":[{"email":"two@example.test"}]}`, `{"to":[{"email":"two@example.test"}],"send_at":1,"SEND_AT":2}`, 1)
	if response := f.request(duplicateLater); response.Code != http.StatusBadRequest {
		t.Fatalf("ambiguous later personalization returned %d", response.Code)
	}
	hiddenSchedule := strings.Replace(base, `"personalizations":`, `"personalizations":[{"to":[{"email":"hidden@example.test"}],"send_at":1}],"personalizations":`, 1)
	if response := f.request(hiddenSchedule); response.Code != http.StatusBadRequest {
		t.Fatalf("overwritten personalization schedule returned %d", response.Code)
	}
	unsupportedLater := strings.Replace(base, `{"to":[{"email":"two@example.test"}]}`, `{"to":[{"email":"two@example.test"}],"send_each_at":[1]}`, 1)
	if response := f.request(unsupportedLater); response.Code != http.StatusBadRequest {
		t.Fatalf("unsupported later schedule returned %d", response.Code)
	}
	if len(f.messages(t)) != 0 {
		t.Fatal("invalid schedule created an immediate capture")
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), f.environment); err != nil || len(queued) != 0 {
		t.Fatal("invalid schedule created queued work")
	}
}

func TestScheduledJSONTooManyDistinctDueTimes(t *testing.T) {
	f := newScheduledJSONFixture(t, "open")
	personalizations := make([]map[string]any, storage.MaxScheduledEmails+1)
	for i := range personalizations {
		personalizations[i] = map[string]any{
			"to": []map[string]string{{"email": "recipient@example.test"}}, "send_at": time.Now().Add(time.Hour).Unix() + int64(i),
		}
	}
	body, err := json.Marshal(map[string]any{
		"from": map[string]string{"email": "sender@example.test"}, "subject": "Too many groups",
		"content": []map[string]string{{"type": "text/plain", "value": "Synthetic"}}, "personalizations": personalizations,
	})
	if err != nil {
		t.Fatal(err)
	}
	if response := f.request(string(body)); response.Code != http.StatusTooManyRequests {
		t.Fatalf("too many distinct due times returned %d", response.Code)
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), f.environment); err != nil || len(queued) != 0 || len(f.messages(t)) != 0 {
		t.Fatal("too many due times left partial work")
	}
}

func TestScheduledJSONPastTimesCaptureImmediately(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			body := `{"from":{"email":"sender@example.test"},"subject":"Past","send_at":0,"personalizations":[{"to":[{"email":"one@example.test"}]},{"to":[{"email":"two@example.test"}],"send_at":-1}],"content":[{"type":"text/plain","value":"Synthetic"}]}`
			if response := f.request(body); response.Code != http.StatusAccepted {
				t.Fatalf("past timestamps returned %d: %s", response.Code, response.Body.String())
			}
			if queued, err := storage.ListScheduledEmails(context.Background(), f.environment); err != nil || len(queued) != 0 || len(f.messages(t)) != 2 {
				t.Fatal("past timestamps did not capture both messages immediately")
			}
		})
	}
}

func TestScheduledJSONAtomicFailureAndRecovery(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER fail_scheduled_json BEFORE INSERT ON scheduled_emails BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			if response := f.request(scheduledJSONBody(t, time.Now())); response.Code < 500 {
				t.Fatalf("injected queue failure returned %d", response.Code)
			}
			if len(f.messages(t)) != 0 {
				t.Fatal("queue failure left an immediate partial capture")
			}
			if queued, err := storage.ListScheduledEmails(context.Background(), f.environment); err != nil || len(queued) != 0 {
				t.Fatal("queue failure left scheduled work")
			}
			if _, err := db.Exec(`DROP TRIGGER fail_scheduled_json`); err != nil {
				t.Fatal(err)
			}
			if mode == "local" {
				trigger := fmt.Sprintf(`CREATE TRIGGER revoke_scheduled_json AFTER INSERT ON scheduled_emails BEGIN UPDATE service_tokens SET Revoked = 1 WHERE ID = '%s'; END`, f.tokenID)
				if _, err := db.Exec(trigger); err != nil {
					t.Fatal(err)
				}
				if response := f.request(scheduledJSONBody(t, time.Now())); response.Code != http.StatusUnauthorized {
					t.Fatalf("revoked in-flight token returned %d", response.Code)
				}
				if len(f.messages(t)) != 0 {
					t.Fatal("token revocation left an immediate capture")
				}
				if queued, err := storage.ListScheduledEmails(context.Background(), f.environment); err != nil || len(queued) != 0 {
					t.Fatal("token revocation left scheduled work")
				}
				if _, err := db.Exec(`DROP TRIGGER revoke_scheduled_json`); err != nil {
					t.Fatal(err)
				}
			}
			if response := f.request(scheduledJSONBody(t, time.Now())); response.Code != http.StatusAccepted {
				t.Fatalf("schedule did not recover: %d %s", response.Code, response.Body.String())
			}
		})
	}
}

func TestScheduledJSONQueueCapacityRollsBackWholeRequest(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			for i := 0; i < storage.MaxScheduledEmails-1; i++ {
				_, err := db.Exec(`INSERT INTO scheduled_emails (ID, EnvironmentID, Created, Due, Subject, MessageID, Count, Payload, Size) VALUES (?, ?, ?, ?, '', '', 1, '{}', 2)`, fmt.Sprintf("limit-%03d", i), f.environment, time.Now().UnixMilli(), time.Now().Add(time.Hour).UnixMilli())
				if err != nil {
					t.Fatal(err)
				}
			}
			if response := f.request(scheduledJSONBody(t, time.Now())); response.Code != http.StatusTooManyRequests {
				t.Fatalf("queue limit returned %d", response.Code)
			}
			if len(f.messages(t)) != 0 {
				t.Fatal("full queue left an immediate capture")
			}
			if queued, err := storage.ListScheduledEmails(context.Background(), f.environment); err != nil || len(queued) != storage.MaxScheduledEmails-1 {
				t.Fatal("full queue left a partial scheduled group")
			}
			if _, err := db.Exec(`DELETE FROM scheduled_emails WHERE ID = 'limit-000' AND EnvironmentID = ?`, f.environment); err != nil {
				t.Fatal(err)
			}
			if response := f.request(scheduledJSONBody(t, time.Now())); response.Code != http.StatusAccepted {
				t.Fatalf("request did not recover when queue capacity was available: %d", response.Code)
			}
			if queued, err := storage.ListScheduledEmails(context.Background(), f.environment); err != nil || len(queued) != storage.MaxScheduledEmails || len(f.messages(t)) != 1 {
				t.Fatal("recovered request did not commit all groups and immediate capture")
			}
		})
	}
}

func TestScheduledJSONQueueByteLimitRollsBackWholeRequest(t *testing.T) {
	f := newScheduledJSONFixture(t, "local")
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`INSERT INTO scheduled_emails (ID, EnvironmentID, Created, Due, Subject, MessageID, Count, Payload, Size) VALUES ('size-limit', ?, ?, ?, '', '', 1, '{}', ?)`, f.environment, time.Now().UnixMilli(), time.Now().Add(time.Hour).UnixMilli(), storage.MaxScheduledEmailBytes-10)
	if err != nil {
		t.Fatal(err)
	}
	if response := f.request(scheduledJSONBody(t, time.Now())); response.Code != http.StatusTooManyRequests {
		t.Fatalf("queue byte limit returned %d", response.Code)
	}
	queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
	if err != nil || len(queued) != 1 || len(f.messages(t)) != 0 {
		t.Fatal("queue byte limit left partial work")
	}
	if _, err := db.Exec(`DELETE FROM scheduled_emails WHERE ID = 'size-limit'`); err != nil {
		t.Fatal(err)
	}
	if response := f.request(scheduledJSONBody(t, time.Now())); response.Code != http.StatusAccepted {
		t.Fatalf("request did not recover after queue byte capacity was freed: %d", response.Code)
	}
}

func TestScheduledJSONConcurrentQueueCapacity(t *testing.T) {
	for _, mode := range []string{"standalone", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			for i := 0; i < storage.MaxScheduledEmails-2; i++ {
				_, err := db.Exec(`INSERT INTO scheduled_emails (ID, EnvironmentID, Created, Due, Subject, MessageID, Count, Payload, Size) VALUES (?, ?, ?, ?, '', '', 1, '{}', 2)`, fmt.Sprintf("race-%03d", i), f.environment, time.Now().UnixMilli(), time.Now().Add(time.Hour).UnixMilli())
				if err != nil {
					t.Fatal(err)
				}
			}
			body := scheduledJSONBody(t, time.Now())
			start := make(chan struct{})
			results := make(chan int, 2)
			for i := 0; i < 2; i++ {
				go func() { <-start; results <- f.request(body).Code }()
			}
			close(start)
			accepted, rejected := 0, 0
			for i := 0; i < 2; i++ {
				switch code := <-results; code {
				case http.StatusAccepted:
					accepted++
				case http.StatusTooManyRequests:
					rejected++
				default:
					t.Fatalf("unexpected concurrent response %d", code)
				}
			}
			if accepted != 1 || rejected != 1 || len(f.messages(t)) != 1 {
				t.Fatal("concurrent requests did not produce exactly one complete immediate capture")
			}
			if queued, err := storage.ListScheduledEmails(context.Background(), f.environment); err != nil || len(queued) != storage.MaxScheduledEmails {
				t.Fatal("concurrent requests overfilled or partially changed the queue")
			}
			if response := f.request(body); response.Code != http.StatusTooManyRequests {
				t.Fatalf("retry after concurrent capacity conflict returned %d", response.Code)
			}
		})
	}
}

func TestScheduleTimesBoundariesAndOverrides(t *testing.T) {
	now := time.Unix(1800000000, 0).UTC()
	for _, test := range []struct {
		name string
		json string
		want int64
		bad  bool
	}{
		{"past", `0`, 0, false},
		{"negative past", `-1`, 0, false},
		{"present", `1800000000`, 0, false},
		{"future", `1800000001`, now.Unix() + 1, false},
		{"72 hours", `1800259200`, now.Add(72 * time.Hour).Unix(), false},
		{"over 72 hours", `1800259201`, 0, true},
		{"null", `null`, 0, true},
		{"fraction", `1.0`, 0, true},
		{"scientific", `1e9`, 0, true},
		{"integer overflow", `9223372036854775808`, 0, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, present, err := mailadapter.ParseUnixSchedule(json.RawMessage(test.json), now)
			if !present || (err != nil) != test.bad {
				t.Fatalf("schedule validation: present=%t error=%v", present, err)
			}
			if err == nil && ((test.want == 0 && !got.IsZero()) || (test.want != 0 && got.Unix() != test.want)) {
				t.Fatal("schedule validation returned the wrong time")
			}
		})
	}
	msg := mailSendRequest{
		SendAt: json.RawMessage(`1800001000`),
		Personalizations: []personalization{
			{},
			{SendAt: json.RawMessage(`0`)},
			{SendAt: json.RawMessage(`1800002000`)},
		},
	}
	due, scheduled, err := scheduleTimes(&msg, now)
	if err != nil || !scheduled || len(due) != 3 || due[0].Unix() != now.Unix()+1000 || !due[1].IsZero() || due[2].Unix() != now.Unix()+2000 {
		t.Fatalf("root and personalization schedule precedence failed: %v", err)
	}
}

func TestScheduledJSONPreservesRenderedTemplateAtSubmission(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			ctx := context.Background()
			var actor context.Context
			if mode == "open" {
				actor = websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
			} else {
				actor = websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.environment, Role: access.Developer})
			}
			template, err := storage.CreateEmailTemplate(actor, f.environment, storage.EmailTemplate{Name: "Synthetic", Subject: "Hello {{name}}", Text: "Original {{name}}"})
			if err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(map[string]any{
				"from": map[string]string{"email": "sender@example.test"}, "template_id": template.ID,
				"send_at":     time.Now().Add(time.Hour).Unix(),
				"attachments": []map[string]string{{"content": "c3ludGhldGlj", "filename": "example.txt", "type": "text/plain"}},
				"personalizations": []map[string]any{
					{"to": []map[string]string{{"email": "one@example.test"}}, "dynamic_template_data": map[string]any{"name": "Alice"}},
					{"to": []map[string]string{{"email": "two@example.test"}}, "dynamic_template_data": map[string]any{"name": "Badr"}},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if response := f.request(string(body)); response.Code != http.StatusAccepted {
				t.Fatalf("scheduled template returned %d: %s", response.Code, response.Body.String())
			}
			queued, err := storage.ListScheduledEmails(ctx, f.environment)
			if err != nil || len(queued) != 1 || queued[0].Count != 2 || len(f.messages(t)) != 0 {
				t.Fatal("scheduled template did not enter the shared queue")
			}
			_, err = storage.UpdateEmailTemplate(actor, f.environment, template.ID, template.Revision, storage.EmailTemplate{Name: "Synthetic", Subject: "Changed", Text: "Changed"})
			if err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`UPDATE scheduled_emails SET Due = ? WHERE ID = ?`, time.Now().Add(-time.Second).UnixMilli(), queued[0].ID); err != nil {
				t.Fatal(err)
			}
			storage.StartScheduledEmailWorker()
			deadline := time.Now().Add(8 * time.Second)
			for len(f.messages(t)) != 2 {
				if time.Now().After(deadline) {
					t.Fatal("scheduled template did not release")
				}
				time.Sleep(50 * time.Millisecond)
			}
			for _, summary := range f.messages(t) {
				message, err := storage.GetMessage(summary.ID)
				if err != nil || !strings.HasPrefix(summary.Subject, "Hello ") || !strings.Contains(message.Text, "Original ") || len(message.Attachments) != 1 {
					t.Fatal("scheduled capture did not preserve its rendered template and attachment")
				}
			}
		})
	}
}
