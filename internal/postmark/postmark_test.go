package postmark

import (
	"bytes"
	"context"
	"crypto/tls"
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
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestPostmarkSingleAndBatchCapture(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	oldKey, oldLogging, oldInsecure := config.SendGridAPIKey, logger.NoLogging, config.AllowInsecureHTTP
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
		config.SendGridAPIKey, logger.NoLogging, config.AllowInsecureHTTP = oldKey, oldLogging, oldInsecure
	})
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "postmark.db"), "", mode == "local", mode == "open", 0
			config.SendGridAPIKey, logger.NoLogging, config.AllowInsecureHTTP = "", true, false
			if mode == "standalone" {
				config.SendGridAPIKey = "synthetic-postmark-key"
			}
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			defer storage.Close()
			ctx := context.Background()
			var env, other, writer, viewer, revoked string
			if mode != "standalone" {
				group, err := storage.CreateGroup(ctx, "Synthetic Postmark")
				if err != nil {
					t.Fatal(err)
				}
				for index, target := range []*string{&env, &other} {
					project, err := storage.CreateProject(ctx, group.ID, fmt.Sprintf("Project %d", index))
					if err != nil {
						t.Fatal(err)
					}
					environments, err := storage.ListProjectEnvironments(ctx, project.ID)
					if err != nil || len(environments) != 1 {
						t.Fatal("could not create synthetic environment")
					}
					*target = environments[0].ID
				}
			}
			if mode == "local" {
				_, writer, _ = storage.IssueServiceToken(ctx, env, "writer", access.Developer, time.Hour)
				_, viewer, _ = storage.IssueServiceToken(ctx, env, "viewer", access.Viewer, time.Hour)
				token, secret, err := storage.IssueServiceToken(ctx, env, "revoked", access.Developer, time.Hour)
				if err != nil || writer == "" || viewer == "" || storage.RevokeServiceToken(ctx, env, token.ID) != nil {
					t.Fatal("could not issue synthetic credentials")
				}
				revoked = secret
			} else if mode == "standalone" {
				writer = config.SendGridAPIKey
			}
			request := func(batch bool, data []byte, secret, environment, remote string, secure, duplicate bool) *httptest.ResponseRecorder {
				t.Helper()
				path := "/email"
				if batch {
					path = "/email/batch"
				}
				r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(data))
				r.RemoteAddr = remote
				r.Header.Set("Content-Type", "application/json")
				if secret != "" {
					r.Header.Set("X-Postmark-Server-Token", secret)
				}
				if duplicate {
					r.Header.Add("X-Postmark-Server-Token", "duplicate")
				}
				if environment != "" {
					r.Header.Set("X-DevLab-Environment", environment)
				}
				if mode != "standalone" {
					r.Header.Set(storage.CorrelationHeader, "postmark-run")
				}
				if secure {
					r.TLS = &tls.ConnectionState{}
				}
				w := httptest.NewRecorder()
				if batch {
					CreateBatch(w, r)
				} else {
					CreateMessage(w, r)
				}
				if writer != "" && strings.Contains(w.Body.String(), writer) {
					t.Fatal("response exposed a credential")
				}
				return w
			}
			list := func(environment string) []storage.MessageSummary {
				t.Helper()
				var items []storage.MessageSummary
				var err error
				if mode == "standalone" {
					items, err = storage.List(0, 0, 100)
				} else {
					items, err = storage.ListEnvironmentMessages(environment, 0, 0, 100)
				}
				if err != nil {
					t.Fatal(err)
				}
				return items
			}
			valid := `{"From":"QA Sender <sender@example.test>","To":"one@example.test,two@example.test","Cc":"copy@example.test","Bcc":"blind@example.test","ReplyTo":"reply@example.test","Subject":"اختبار Postmark","TextBody":"Hello مرحبا \ud83d\ude00","HtmlBody":"<p>Hello</p>","Headers":[{"Name":"X-Synthetic","Value":"fixture"}],"Attachments":[{"Name":"report.bin","Content":"AAEC/v8=","ContentType":"application/octet-stream"}],"Metadata":{"scenario":"registration","client-id":"synthetic-fixture-id"},"MessageStream":"outbound"}`
			if mode != "open" {
				for _, secret := range []string{"", "wrong", viewer, revoked, "POSTMARK_API_TEST"} {
					if w := request(false, []byte(valid), secret, env, "127.0.0.1:1234", false, false); w.Code != http.StatusUnauthorized {
						t.Errorf("invalid credential returned %d", w.Code)
					}
				}
				if w := request(false, []byte(valid), writer, env, "127.0.0.1:1234", false, true); w.Code != http.StatusUnauthorized {
					t.Errorf("duplicate credentials returned %d", w.Code)
				}
			}
			if mode == "local" {
				if w := request(false, []byte(valid), writer, env, "192.0.2.5:1234", false, false); w.Code != http.StatusUnauthorized {
					t.Error("remote plaintext credential was accepted")
				}
				if w := request(false, []byte(`{}`), writer, env, "192.0.2.5:1234", true, false); w.Code != http.StatusUnprocessableEntity {
					t.Error("TLS credential did not reach validation")
				}
			}
			invalid := []string{
				`{`, `{}`, `{"From":"sender@example.test","To":"not-an-address","TextBody":"body"}`,
				`{"From":"sender@example.test","To":"one@example.test","TextBody":"\ud800"}`,
				`{"From":"sender@example.test","To":"one@example.test","TextBody":"body","Headers":[{"Name":"Bcc","Value":"hidden@example.test"}]}`,
				`{"From":"sender@example.test","To":"one@example.test","TextBody":"body","Headers":[{"Name":"Resent-Bcc","Value":"hidden@example.test"}]}`,
				`{"From":"sender@example.test","To":"one@example.test","TextBody":"body","Headers":[{"Name":"mEsSaGe-Id","Value":"<other@example.test>"}]}`,
				`{"From":"sender@example.test","To":"one@example.test","TextBody":"body","Headers":[{"Name":"x-Pm-trace","Value":"test"}]}`,
				`{"From":"sender@example.test","To":"one@example.test","TextBody":"body","Headers":[{"Name":"x-messagepit-correlation-id","Value":"test"}]}`,
				`{"From":"sender@example.test","from":"other@example.test","To":"one@example.test","TextBody":"body"}`,
				`{"From":"sender@example.test","To":"one@example.test","TextBody":"body","Headers":[{"Name":"X-Safe","name":"Bcc","Value":"hidden@example.test"}]}`,
				`{"From":"sender@example.test","To":"one@example.test","TextBody":"body","Metadata":{"Name":"a","name":"b"}}`,
				`{"From":"sender@example.test","To":"one@example.test","TextBody":"body","Metadata":{"name":null}}`,
				`{"From":"sender@example.test","To":"one@example.test","TextBody":"body","Metadata":{"name":123}}`,
				`{"From":"sender@example.test","To":"one@example.test","TextBody":"body","Metadata":{"":"value"}}`,
				`{"From":"sender@example.test","To":"one@example.test","TextBody":"body","Metadata":{"name":"line\nbreak"}}`,
				`{"From":"sender@example.test","To":"one@example.test","TextBody":"body","Metadata":{"` + strings.Repeat("k", 21) + `":"value"}}`,
				`{"From":"sender@example.test","To":"one@example.test","TextBody":"body","Metadata":{"name":"` + strings.Repeat("v", 81) + `"}}`,
				`{"From":"sender@example.test","To":"one@example.test","TextBody":"body","Metadata":{"a":"1","b":"2","c":"3","d":"4","e":"5","f":"6","g":"7","h":"8","i":"9","j":"10","k":"11"}}`,
				`{"From":"sender@example.test","To":"one@example.test","TextBody":"body","Attachments":[{"Name":"bad.bin","Content":"!!!","ContentType":"application/octet-stream"}]}`,
				`{"From":"sender@example.test","To":"one@example.test","TextBody":"body","TrackLinks":"Unsupported"}`,
				`{"From":"sender@example.test","To":"` + strings.Repeat("one@example.test,", 50) + `one@example.test","TextBody":"body"}`,
			}
			for _, body := range invalid {
				if w := request(false, []byte(body), writer, env, "127.0.0.1:1234", false, false); w.Code != http.StatusUnprocessableEntity {
					t.Errorf("invalid request returned %d", w.Code)
				}
			}
			invalidBatch := `[` + valid + `,{"From":"sender@example.test","To":"one@example.test","TextBody":"\udfff"}]`
			if w := request(true, []byte(invalidBatch), writer, env, "127.0.0.1:1234", false, false); w.Code != http.StatusUnprocessableEntity {
				t.Errorf("invalid Unicode batch returned %d", w.Code)
			}
			if len(list(env)) != 0 {
				t.Fatal("rejected request created a capture")
			}
			w := request(false, []byte(valid), writer, env, "127.0.0.1:1234", false, false)
			var response struct {
				To, SubmittedAt, MessageID, Message string
				ErrorCode                           int
			}
			if w.Code != http.StatusOK || w.Header().Get("X-MIM-DevLab-Simulation") != "true" || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.ErrorCode != 0 || response.MessageID == "" || response.SubmittedAt == "" || response.To != "one@example.test,two@example.test" {
				t.Fatalf("single send returned %d: %s", w.Code, w.Body.String())
			}
			items := list(env)
			if len(items) != 1 {
				t.Fatalf("captured %d messages", len(items))
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.Subject != "اختبار Postmark" || len(message.To) != 2 || len(message.Cc) != 1 || len(message.Bcc) != 1 || len(message.ReplyTo) != 1 || len(message.Attachments) != 1 || !strings.Contains(message.Text, "مرحبا 😀") {
				t.Fatal("captured message fields differ")
			}
			encoded, err := json.Marshal(message)
			var details struct{ CaptureMetadata map[string]string }
			if err != nil || json.Unmarshal(encoded, &details) != nil || details.CaptureMetadata["scenario"] != "registration" || details.CaptureMetadata["client-id"] != "synthetic-fixture-id" {
				t.Fatal("capture metadata was not preserved in message details")
			}
			part, err := storage.GetAttachmentPart(items[0].ID, message.Attachments[0].PartID)
			if err != nil || !bytes.Equal(part.Content, []byte{0, 1, 2, 254, 255}) {
				t.Fatal("attachment bytes changed")
			}
			raw, err := storage.GetMessageRaw(items[0].ID)
			if err != nil || bytes.Contains(raw, []byte("blind@example.test")) || bytes.Contains(raw, []byte("synthetic-fixture-id")) || !bytes.Contains(raw, []byte("X-Synthetic: fixture")) {
				t.Fatal("raw message lost headers or exposed Bcc")
			}
			storage.Close()
			if err := storage.InitDB(); err != nil {
				t.Fatal(err)
			}
			reopened, err := storage.ReadMessage(items[0].ID)
			if err != nil || reopened.CaptureMetadata["client-id"] != "synthetic-fixture-id" {
				t.Fatal("capture metadata did not survive database restart")
			}
			var matches []storage.MessageSummary
			if mode == "standalone" {
				matches, _, err = storage.Search("message-id:"+response.MessageID, "", 0, 0, 10)
			} else {
				matches, _, err = storage.SearchEnvironmentMessages(env, "message-id:"+response.MessageID, "", 0, 0, 10)
			}
			if err != nil || len(matches) != 1 || matches[0].ID != items[0].ID {
				t.Fatal("captured message cannot be found by the response ID")
			}
			if mode == "standalone" {
				matches, _, err = storage.Search("synthetic-fixture-id", "", 0, 0, 10)
			} else {
				matches, _, err = storage.SearchEnvironmentMessages(env, "synthetic-fixture-id", "", 0, 0, 10)
			}
			if err != nil || len(matches) != 1 || matches[0].ID != items[0].ID {
				t.Fatal("capture metadata could not be searched")
			}
			if mode != "standalone" {
				if len(list(other)) != 0 {
					t.Fatal("capture escaped its environment")
				}
				otherMatches, _, err := storage.SearchEnvironmentMessages(other, "synthetic-fixture-id", "", 0, 0, 10)
				if err != nil || len(otherMatches) != 0 {
					t.Fatal("metadata search escaped its environment")
				}
				if records, err := storage.ListCorrelatedRecords(ctx, env, "postmark-run"); err != nil || len(records) != 1 {
					t.Fatal("correlation was not retained")
				}
			}
			batch := `[` + valid + `,{"From":"sender@example.test","To":"invalid","TextBody":"body"},` + valid + `]`
			w = request(true, []byte(batch), writer, env, "127.0.0.1:1234", false, false)
			var results []struct{ ErrorCode int }
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != 3 || results[0].ErrorCode != 0 || results[1].ErrorCode == 0 || results[2].ErrorCode != 0 || len(list(env)) != 3 {
				t.Fatalf("batch did not preserve ordered per-item results: HTTP %d", w.Code)
			}
			db, err := sql.Open("sqlite", config.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TRIGGER reject_postmark BEFORE INSERT ON mailbox WHEN NEW.Subject = 'Batch reject' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`); err != nil {
				t.Fatal(err)
			}
			failureBatch := `[{"From":"sender@example.test","To":"one@example.test","Subject":"Batch first","TextBody":"body","Metadata":{"scenario":"first"}},{"From":"sender@example.test","To":"two@example.test","Subject":"Batch reject","TextBody":"body","Metadata":{"scenario":"second"}}]`
			if w := request(true, []byte(failureBatch), writer, env, "127.0.0.1:1234", false, false); w.Code != http.StatusInternalServerError {
				t.Fatalf("storage failure returned %d", w.Code)
			}
			want := 3
			if mode == "standalone" {
				want++
			}
			if got := len(list(env)); got != want {
				t.Fatalf("storage failure left %d captures, want %d", got, want)
			}
			if _, err := db.Exec(`DROP TRIGGER reject_postmark`); err != nil {
				t.Fatal(err)
			}
			if w := request(true, []byte(failureBatch), writer, env, "127.0.0.1:1234", false, false); w.Code != http.StatusOK || len(list(env)) != want+2 {
				t.Fatal("batch retry after recovery failed")
			}
		})
	}
}

func TestPostmarkRequestLimits(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	oldKey, oldLogging := config.SendGridAPIKey, logger.NoLogging
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
		config.SendGridAPIKey, logger.NoLogging = oldKey, oldLogging
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "limits.db"), "", false, false, 0
	config.SendGridAPIKey, logger.NoLogging = "", true
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	call := func(batch bool, method, contentType string, body []byte) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/email", bytes.NewReader(body))
		r.ContentLength = -1
		r.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		if batch {
			CreateBatch(w, r)
		} else {
			CreateMessage(w, r)
		}
		return w
	}
	if w := call(false, http.MethodGet, "application/json", nil); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method returned %d", w.Code)
	}
	if w := call(false, http.MethodPost, "text/plain", nil); w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("wrong content type returned %d", w.Code)
	}
	for _, batch := range []bool{false, true} {
		size := 10 << 20
		if batch {
			size = 50 << 20
		}
		if w := call(batch, http.MethodPost, "application/json", bytes.Repeat([]byte(" "), size+1)); w.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("oversized request returned %d", w.Code)
		}
	}
	batch := "[" + strings.Repeat("{},", 499) + "{}]"
	w := call(true, http.MethodPost, "application/json", []byte(batch))
	var results []struct{ ErrorCode int }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != 500 {
		t.Fatal("500-message batch did not return per-message results")
	}
	for _, result := range results {
		if result.ErrorCode == 0 {
			t.Fatal("invalid batch entry was marked successful")
		}
	}
	batch = "[" + strings.Repeat("{},", 500) + "{}]"
	w = call(true, http.MethodPost, "application/json", []byte(batch))
	var failure struct{ ErrorCode int }
	if w.Code != http.StatusUnprocessableEntity || json.Unmarshal(w.Body.Bytes(), &failure) != nil || failure.ErrorCode != 410 {
		t.Fatal("501-message batch did not return the batch limit error")
	}
	recipients := make([]string, 50)
	for i := range recipients {
		recipients[i] = fmt.Sprintf("person%d@example.test", i)
	}
	body, _ := json.Marshal(map[string]string{"From": "sender@example.test", "To": strings.Join(recipients, ","), "TextBody": "Synthetic"})
	if w := call(false, http.MethodPost, "application/json", body); w.Code != http.StatusOK {
		t.Fatalf("50 recipients returned %d", w.Code)
	}
}

func TestPostmarkMetadataBoundaries(t *testing.T) {
	fields := map[string]string{}
	for i := 0; i < 10; i++ {
		fields[fmt.Sprintf("field%015d", i)] = strings.Repeat("ي", 80)
	}
	cases := []struct {
		name     string
		metadata any
		want     int
	}{
		{name: "omitted", want: 0},
		{name: "null", metadata: nil, want: 0},
		{name: "empty", metadata: map[string]string{}, want: 0},
		{name: "ten values at the character limits", metadata: fields, want: 10},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := map[string]any{"From": "sender@example.test", "To": "recipient@example.test", "TextBody": "synthetic"}
			if tc.name != "omitted" {
				payload["Metadata"] = tc.metadata
			}
			data, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			capture, _, err := prepare(data, "")
			if err != nil || len(capture.CaptureMetadata) != tc.want {
				t.Fatalf("metadata count = %d, error = %v", len(capture.CaptureMetadata), err)
			}
			if tc.want == 10 && capture.CaptureMetadata["field000000000000000"] != strings.Repeat("ي", 80) {
				t.Fatal("Unicode metadata changed")
			}
		})
	}
}
