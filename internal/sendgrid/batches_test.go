package sendgrid

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func batchTestRequest(method, path, body, environment, secret string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	if config.OpenWorkspace && environment != "" {
		r.Header.Set("X-DevLab-Environment", environment)
	}
	if secret != "" {
		r.Header.Set("Authorization", "Bearer "+secret)
	}
	router := mux.NewRouter()
	router.HandleFunc("/v3/mail/batch", CreateMailBatch).Methods("POST")
	router.HandleFunc("/v3/mail/batch/{batch}", GetMailBatch).Methods("GET")
	router.HandleFunc("/v3/user/scheduled_sends", ListScheduledSends).Methods("GET")
	router.HandleFunc("/v3/user/scheduled_sends", CreateScheduledSend).Methods("POST")
	router.HandleFunc("/v3/user/scheduled_sends/{batch}", GetScheduledSend).Methods("GET")
	router.HandleFunc("/v3/user/scheduled_sends/{batch}", UpdateScheduledSend).Methods("PATCH")
	router.HandleFunc("/v3/user/scheduled_sends/{batch}", DeleteScheduledSend).Methods("DELETE")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	return w
}

func createTestBatch(t *testing.T, f scheduledJSONFixture) string {
	t.Helper()
	w := batchTestRequest(http.MethodPost, "/v3/mail/batch", "", f.environment, f.secret)
	var result scheduledBatchResponse
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.BatchID == "" || result.Status != "" || w.Header().Get("X-MIM-DevLab-Simulation") != "true" {
		t.Fatalf("create batch returned %d or an invalid result", w.Code)
	}
	return result.BatchID
}

func expectBatchControls(t *testing.T, w *httptest.ResponseRecorder, id, status string) {
	t.Helper()
	var result []scheduledBatchResponse
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result) != 1 || result[0].BatchID != id || result[0].Status != status {
		t.Fatalf("batch control response was invalid: HTTP %d", w.Code)
	}
}

func TestScheduledBatchProviderLifecycle(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			id := createTestBatch(t, f)
			batchPath := "/v3/mail/batch/" + id
			controlPath := "/v3/user/scheduled_sends/" + id
			request := func(method, path, body string) *httptest.ResponseRecorder {
				return batchTestRequest(method, path, body, f.environment, f.secret)
			}
			if w := request(http.MethodGet, batchPath, ""); w.Code != http.StatusOK {
				t.Fatalf("issued ID did not validate: %d", w.Code)
			}
			sandbox := map[string]any{"sandbox_mode": map[string]bool{"enable": true}}
			if w := f.request(validPayload(t, map[string]any{"batch_id": id, "mail_settings": sandbox})); w.Code != http.StatusOK || len(f.messages(t)) != 0 {
				t.Fatalf("batch validation-only request returned %d or captured a message", w.Code)
			}
			if w := f.request(validPayload(t, map[string]any{"batch_id": "unknown", "mail_settings": sandbox})); w.Code != http.StatusBadRequest {
				t.Fatalf("unknown validation-only batch returned %d", w.Code)
			}
			due := time.Now().Add(time.Hour).Unix()
			mixed := map[string]any{
				"batch_id": id, "send_at": due,
				"personalizations": []map[string]any{
					{"to": []map[string]string{{"email": "immediate@example.test"}}, "send_at": time.Now().Add(-time.Minute).Unix()},
					{"to": []map[string]string{{"email": "future@example.test"}}},
				},
			}
			if w := f.request(validPayload(t, mixed)); w.Code != http.StatusAccepted || len(f.messages(t)) != 1 {
				t.Fatalf("mixed immediate/future batch returned %d", w.Code)
			}
			if w := request(http.MethodPost, "/v3/user/scheduled_sends", fmt.Sprintf(`{"batch_id":%q,"status":"pause"}`, id)); w.Code != http.StatusCreated {
				t.Fatalf("pause returned %d", w.Code)
			}
			expectBatchControls(t, request(http.MethodGet, "/v3/user/scheduled_sends", ""), id, "pause")
			expectBatchControls(t, request(http.MethodGet, controlPath, ""), id, "pause")
			if w := request(http.MethodPost, "/v3/user/scheduled_sends", fmt.Sprintf(`{"batch_id":%q,"status":"pause"}`, id)); w.Code != http.StatusBadRequest {
				t.Fatalf("duplicate control returned %d", w.Code)
			}
			if w := f.request(validPayload(t, map[string]any{"batch_id": id, "send_at": due + 60})); w.Code != http.StatusAccepted {
				t.Fatalf("future send to paused batch returned %d", w.Code)
			}
			if w := f.request(validPayload(t, map[string]any{"batch_id": id})); w.Code != http.StatusBadRequest || len(f.messages(t)) != 1 {
				t.Fatalf("paused immediate send was not rejected atomically: %d", w.Code)
			}
			queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
			if err != nil || len(queued) != 2 {
				t.Fatalf("expected both future groups, got %d, %v", len(queued), err)
			}
			if w := request(http.MethodPatch, controlPath, `{"status":"cancel"}`); w.Code != http.StatusNoContent || w.Body.Len() != 0 {
				t.Fatalf("change to cancel returned %d", w.Code)
			}
			expectBatchControls(t, request(http.MethodGet, controlPath, ""), id, "cancel")
			if queued, err := storage.ListScheduledEmails(context.Background(), f.environment); err != nil || len(queued) != 2 {
				t.Fatal("cancel removed pending captures before their due time")
			}
			if w := request(http.MethodDelete, controlPath, ""); w.Code != http.StatusNoContent || w.Body.Len() != 0 {
				t.Fatalf("remove cancellation returned %d", w.Code)
			}
			if w := request(http.MethodGet, controlPath, ""); w.Code != http.StatusNotFound {
				t.Fatalf("removed control returned %d", w.Code)
			}
			if w := f.request(validPayload(t, map[string]any{"batch_id": id})); w.Code != http.StatusAccepted || len(f.messages(t)) != 2 {
				t.Fatalf("resumed immediate send returned %d", w.Code)
			}
		})
	}
}

func TestScheduledBatchProviderRespectsSuppressions(t *testing.T) {
	f := newScheduledJSONFixture(t, "open")
	id := createTestBatch(t, f)
	actor := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	if _, err := storage.ChangeEmailSuppressions(actor, f.environment, []string{"blocked@example.test"}, false); err != nil {
		t.Fatal(err)
	}
	fields := map[string]any{
		"batch_id": id, "send_at": time.Now().Add(time.Hour).Unix(),
		"personalizations": []map[string]any{
			{"to": []map[string]string{{"email": "immediate@example.test"}}, "send_at": time.Now().Add(-time.Minute).Unix()},
			{"to": []map[string]string{{"email": "blocked@example.test"}}},
		},
	}
	body := validPayload(t, fields)
	if w := f.request(body); w.Code != http.StatusUnprocessableEntity || len(f.messages(t)) != 0 {
		t.Fatalf("suppressed batch was not rejected atomically: %d", w.Code)
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), f.environment); err != nil || len(queued) != 0 {
		t.Fatal("suppressed batch queued work")
	}
	if _, err := storage.ChangeEmailSuppressions(actor, f.environment, []string{"blocked@example.test"}, true); err != nil {
		t.Fatal(err)
	}
	if w := f.request(body); w.Code != http.StatusAccepted || len(f.messages(t)) != 1 {
		t.Fatalf("batch did not recover after suppression removal: %d", w.Code)
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), f.environment); err != nil || len(queued) != 1 {
		t.Fatal("recovered batch did not queue its future capture")
	}
}

func TestScheduledBatchProviderAuthorizationAndIsolation(t *testing.T) {
	f := newScheduledJSONFixture(t, "local")
	id := createTestBatch(t, f)
	batchPath := "/v3/mail/batch/" + id
	controlPath := "/v3/user/scheduled_sends/" + id
	control := fmt.Sprintf(`{"batch_id":%q,"status":"pause"}`, id)
	if w := batchTestRequest(http.MethodPost, "/v3/user/scheduled_sends", control, f.environment, f.secret); w.Code != http.StatusCreated {
		t.Fatalf("fixture pause returned %d", w.Code)
	}
	viewer, viewerSecret, err := storage.IssueServiceToken(context.Background(), f.environment, "batch viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{batchPath, controlPath, "/v3/user/scheduled_sends"} {
		if w := batchTestRequest(http.MethodGet, path, "", f.environment, viewerSecret); w.Code != http.StatusOK {
			t.Fatalf("viewer read returned %d", w.Code)
		}
	}
	for _, item := range []struct{ method, path, body string }{
		{http.MethodPost, "/v3/mail/batch", ""},
		{http.MethodPost, "/v3/user/scheduled_sends", control},
		{http.MethodPatch, controlPath, `{"status":"cancel"}`},
		{http.MethodDelete, controlPath, ""},
	} {
		if w := batchTestRequest(item.method, item.path, item.body, f.environment, viewerSecret); w.Code != http.StatusUnauthorized {
			t.Fatalf("viewer mutation returned %d", w.Code)
		}
	}
	_, otherSecret, err := storage.IssueServiceToken(context.Background(), f.other, "other writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if w := batchTestRequest(http.MethodGet, batchPath, "", f.other, otherSecret); w.Code != http.StatusBadRequest {
		t.Fatalf("other environment validated batch: %d", w.Code)
	}
	if w := batchTestRequest(http.MethodGet, controlPath, "", f.other, otherSecret); w.Code != http.StatusNotFound {
		t.Fatalf("other environment read control: %d", w.Code)
	}
	if err := storage.RevokeServiceToken(context.Background(), f.environment, viewer.ID); err != nil {
		t.Fatal(err)
	}
	if w := batchTestRequest(http.MethodGet, batchPath, "", f.environment, viewerSecret); w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked viewer validated batch: %d", w.Code)
	}
}

func TestScheduledBatchStandaloneOptionalBearer(t *testing.T) {
	f := newScheduledJSONFixture(t, "standalone")
	config.SendGridAPIKey = "synthetic-batch-key"
	if w := batchTestRequest(http.MethodPost, "/v3/mail/batch", "", "", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("missing configured bearer returned %d", w.Code)
	}
	f.secret = config.SendGridAPIKey
	id := createTestBatch(t, f)
	if w := batchTestRequest(http.MethodGet, "/v3/mail/batch/"+id, "", "", "wrong"); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong configured bearer returned %d", w.Code)
	}
	if w := batchTestRequest(http.MethodGet, "/v3/mail/batch/"+id, "", "", f.secret); w.Code != http.StatusOK {
		t.Fatalf("correct configured bearer returned %d", w.Code)
	}
}

func TestScheduledBatchValidationOnlyRechecksRevocation(t *testing.T) {
	f := newScheduledJSONFixture(t, "local")
	id := createTestBatch(t, f)
	body := validPayload(t, map[string]any{"batch_id": id, "mail_settings": map[string]any{"sandbox_mode": map[string]bool{"enable": true}}})
	r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Authorization", "Bearer "+f.secret)
	r.Body = io.NopCloser(&validationReadHook{reader: strings.NewReader(body), once: func() error {
		return storage.RevokeServiceToken(context.Background(), f.environment, f.tokenID)
	}})
	w := httptest.NewRecorder()
	CreateMessage(w, r)
	if w.Code != http.StatusUnauthorized || len(f.messages(t)) != 0 {
		t.Fatalf("revoked validation-only request returned %d or created a capture", w.Code)
	}
	queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
	if err != nil || len(queued) != 0 {
		t.Fatal("revoked validation-only request queued work")
	}
}

func TestScheduledBatchProviderRejectsInvalidRequests(t *testing.T) {
	f := newScheduledJSONFixture(t, "open")
	id := createTestBatch(t, f)
	controlPath := "/v3/user/scheduled_sends/" + id
	if w := batchTestRequest(http.MethodPost, "/v3/mail/batch", `{ "extra": true }`, f.environment, f.secret); w.Code != http.StatusBadRequest {
		t.Fatalf("unexpected batch creation fields returned %d", w.Code)
	}
	if w := batchTestRequest(http.MethodPost, "/v3/mail/batch", strings.Repeat("x", maxBatchControlBody+1), f.environment, f.secret); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized batch creation returned %d", w.Code)
	}
	if w := batchTestRequest(http.MethodPost, "/v3/mail/batch", `{ }`, f.environment, f.secret); w.Code != http.StatusCreated {
		t.Fatalf("empty batch creation object returned %d", w.Code)
	}
	for _, body := range []string{
		`{}`, `{"batch_id":null,"status":"pause"}`, `{"batch_id":2,"status":"pause"}`,
		fmt.Sprintf(`{"batch_id":%q,"status":"other"}`, id),
		fmt.Sprintf(`{"batch_id":%q,"STATUS":"pause","status":"cancel"}`, id),
		fmt.Sprintf(`{"batch_id":%q,"status":"pause","extra":true}`, id),
	} {
		if w := batchTestRequest(http.MethodPost, "/v3/user/scheduled_sends", body, f.environment, f.secret); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid control returned %d", w.Code)
		}
	}
	if w := batchTestRequest(http.MethodPatch, controlPath, `{"status":"`+strings.Repeat("a", maxBatchControlBody)+`"}`, f.environment, f.secret); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized control returned %d", w.Code)
	}
	for _, value := range []any{nil, "", 123, []string{"bad"}, strings.Repeat("a", 129), "unknown"} {
		if w := f.request(validPayload(t, map[string]any{"batch_id": value, "send_at": time.Now().Add(time.Hour).Unix()})); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid or unissued batch send returned %d", w.Code)
		}
	}
	if w := f.request(validPayload(t, map[string]any{"batch_id": "unknown"})); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown all-immediate batch returned %d", w.Code)
	}
	if len(f.messages(t)) != 0 {
		t.Fatal("invalid batch requests created a capture")
	}
	queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
	if err != nil || len(queued) != 0 {
		t.Fatal("invalid batch requests queued work")
	}
}

func TestScheduledBatchProviderCutoff(t *testing.T) {
	f := newScheduledJSONFixture(t, "open")
	id := createTestBatch(t, f)
	body := validPayload(t, map[string]any{"batch_id": id, "send_at": time.Now().Add(3 * time.Minute).Unix()})
	if w := f.request(body); w.Code != http.StatusAccepted {
		t.Fatalf("near-due send returned %d", w.Code)
	}
	control := fmt.Sprintf(`{"batch_id":%q,"status":"pause"}`, id)
	if w := batchTestRequest(http.MethodPost, "/v3/user/scheduled_sends", control, f.environment, f.secret); w.Code != http.StatusBadRequest {
		t.Fatalf("control inside cutoff returned %d", w.Code)
	}
	queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
	if err != nil || len(queued) != 1 || len(f.messages(t)) != 0 {
		t.Fatal("rejected control changed pending work")
	}
}

func TestScheduledBatchExpiredIDIsNotAccepted(t *testing.T) {
	f := newScheduledJSONFixture(t, "open")
	id := createTestBatch(t, f)
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE scheduled_email_batches SET Created = ?, Expires = ? WHERE ID = ?`, time.Now().Add(-time.Hour).UnixMilli(), time.Now().Add(-time.Minute).UnixMilli(), id); err != nil {
		t.Fatal(err)
	}
	if w := batchTestRequest(http.MethodGet, "/v3/mail/batch/"+id, "", f.environment, f.secret); w.Code != http.StatusBadRequest {
		t.Fatalf("expired batch validation returned %d", w.Code)
	}
	for _, sandbox := range []bool{false, true} {
		fields := map[string]any{"batch_id": id, "send_at": time.Now().Add(time.Hour).Unix()}
		if sandbox {
			fields["mail_settings"] = map[string]any{"sandbox_mode": map[string]bool{"enable": true}}
		}
		if w := f.request(validPayload(t, fields)); w.Code != http.StatusBadRequest {
			t.Fatalf("expired batch send validation-only=%v returned %d", sandbox, w.Code)
		}
	}
	queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
	if err != nil || len(queued) != 0 || len(f.messages(t)) != 0 {
		t.Fatal("expired batch created capture or queued work")
	}
}

func TestScheduledBatchRejectsDelegatedAccount(t *testing.T) {
	f := newScheduledJSONFixture(t, "open")
	id := createTestBatch(t, f)
	for _, tc := range []struct {
		path, body string
		handler    http.HandlerFunc
	}{
		{"/v3/mail/batch", "", CreateMailBatch},
		{"/v3/mail/send", validPayload(t, map[string]any{"batch_id": id}), CreateMessage},
	} {
		r := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-DevLab-Environment", f.environment)
		r.Header.Set("On-Behalf-Of", "synthetic-account")
		w := httptest.NewRecorder()
		tc.handler(w, r)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("delegated batch operation returned %d", w.Code)
		}
	}
	if len(f.messages(t)) != 0 {
		t.Fatal("delegated batch send created a capture")
	}
}

func TestScheduledBatchProviderInFlightRevocationRollsBack(t *testing.T) {
	f := newScheduledJSONFixture(t, "local")
	id := createTestBatch(t, f)
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	trigger := fmt.Sprintf(`CREATE TRIGGER revoke_batch_writer AFTER INSERT ON scheduled_emails BEGIN UPDATE service_tokens SET Revoked=1 WHERE ID='%s'; END`, f.tokenID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	body := validPayload(t, map[string]any{
		"batch_id": id, "send_at": time.Now().Add(time.Hour).Unix(),
		"personalizations": []map[string]any{
			{"to": []map[string]string{{"email": "immediate@example.test"}}, "send_at": time.Now().Add(-time.Minute).Unix()},
			{"to": []map[string]string{{"email": "future@example.test"}}},
		},
	})
	if w := f.request(body); w.Code != http.StatusUnauthorized || len(f.messages(t)) != 0 {
		t.Fatalf("revoked batch returned %d or retained an immediate capture", w.Code)
	}
	if queued, err := storage.ListScheduledEmails(context.Background(), f.environment); err != nil || len(queued) != 0 {
		t.Fatal("revoked batch retained queued work")
	}
	if _, err := db.Exec(`DROP TRIGGER revoke_batch_writer`); err != nil {
		t.Fatal(err)
	}
	if w := f.request(body); w.Code != http.StatusAccepted || len(f.messages(t)) != 1 {
		t.Fatalf("batch did not recover after rollback: %d", w.Code)
	}
}
