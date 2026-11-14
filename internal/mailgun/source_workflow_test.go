package mailgun

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
	"github.com/klauspost/compress/zstd"
)

type sourceEventPage struct {
	Items []struct {
		ID, Event, Recipient string
		Timestamp            float64
		Message              struct{ Headers map[string]string }
		Storage              struct{ Key string }
		Domain               struct{ Name string }
	} `json:"items"`
	Paging map[string]string `json:"paging"`
	Next   string            `json:"DevLabNextCursor"`
}

func sourceRequest(h *templateHarness, path, secret, env string, detail bool) *httptest.ResponseRecorder {
	h.t.Helper()
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.RemoteAddr = "127.0.0.1:1234"
	if secret != "" {
		r.SetBasicAuth("api", secret)
	}
	if env != "" {
		r.Header.Set("X-DevLab-Environment", env)
	}
	segments := strings.Split(r.URL.Path, "/")
	vars := map[string]string{"domain": segments[2]}
	if detail {
		vars = map[string]string{"domain": segments[3], "storage_key": segments[5]}
	}
	r = mux.SetURLVars(r, vars)
	w := httptest.NewRecorder()
	if detail {
		GetStoredSourceMessage(w, r)
	} else {
		ListSourceEvents(w, r)
	}
	return w
}

func parseSourcePage(t *testing.T, w *httptest.ResponseRecorder) sourceEventPage {
	t.Helper()
	var result sourceEventPage
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-MIM-DevLab-Simulation") != "true" || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Paging == nil || len(result.Paging) != 0 {
		t.Fatalf("event list returned %d: %s", w.Code, w.Body.String())
	}
	return result
}

func TestSourceCaptureDiscoveryAndDetail(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			reader := h.writer
			if mode == "local" {
				reader = h.viewer
			}
			multipart := []testField{textField("from", "sender@other.test"), textField("to", "alpha@example.test, alpha@EXAMPLE.test"), textField("subject", "Multipart"), textField("text", "Body one")}
			if w := h.request(multipart, h.env, h.writer); w.Code != http.StatusOK {
				t.Fatalf("multipart capture returned %d: %s", w.Code, w.Body.String())
			}
			raw := "From: sender@other.test\r\nTo: visible@example.test\r\nSubject: MIME\r\nX-Synthetic: first\r\nX-Synthetic: second\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nHello مرحبا"
			mime := []testField{textField("to", "envelope@example.test, envelope@EXAMPLE.test"), {name: "message", filename: "mail.eml", data: []byte(raw)}}
			if w := requestPersonalizedMIME(t, h, mime, h.env, h.writer); w.Code != http.StatusOK {
				t.Fatalf("MIME capture returned %d: %s", w.Code, w.Body.String())
			}
			personalized := []testField{textField("from", "sender@other.test"), textField("to", "alice@example.test, bob@example.test"), textField("subject", "Personalized %recipient.name%"), textField("text", "Hello %recipient.name%"), textField("recipient-variables", `{"alice@example.test":{"name":"Alice"},"bob@example.test":{"name":"Bob"}}`)}
			if w := h.request(personalized, h.env, h.writer); w.Code != http.StatusOK {
				t.Fatalf("personalized capture returned %d: %s", w.Code, w.Body.String())
			}
			all := parseSourcePage(t, sourceRequest(h, "/v3/example.test/events?event=accepted&limit=100", reader, h.env, false))
			if len(all.Items) != 4 || all.Next != "" {
				t.Fatalf("got %d events, next=%q", len(all.Items), all.Next)
			}
			byRecipient := map[string]string{}
			ids := map[string]bool{}
			for _, item := range all.Items {
				if item.Event != "accepted" || item.Domain.Name != "example.test" || item.Storage.Key == "" || item.ID == "" || item.Timestamp <= 0 || ids[item.ID] || byRecipient[item.Recipient] != "" {
					t.Fatal("invalid or duplicate source event")
				}
				ids[item.ID], byRecipient[item.Recipient] = true, item.Storage.Key
			}
			if len(byRecipient) != 4 || byRecipient["alice@example.test"] == byRecipient["bob@example.test"] || byRecipient["envelope@example.test"] == "" || byRecipient["alpha@example.test"] == "" {
				t.Fatalf("incorrect source recipients: %v", byRecipient)
			}
			for recipient, key := range byRecipient {
				w := sourceRequest(h, "/v3/domains/example.test/messages/"+key, reader, h.env, true)
				var detail map[string]any
				if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-MIM-DevLab-Simulation") != "true" || json.Unmarshal(w.Body.Bytes(), &detail) != nil || detail["recipients"] != recipient {
					t.Fatalf("stored detail for %s returned %d: %s", recipient, w.Code, w.Body.String())
				}
				if recipient == "envelope@example.test" {
					if detail["Subject"] != "MIME" || detail["body-plain"] != "Hello مرحبا" || detail["To"] != "visible@example.test" {
						t.Fatal("MIME detail did not distinguish envelope and headers")
					}
					headers, ok := detail["message-headers"].([]any)
					var repeated []string
					for _, value := range headers {
						pair := value.([]any)
						if pair[0] == "X-Synthetic" {
							repeated = append(repeated, pair[1].(string))
						}
					}
					if !ok || !reflect.DeepEqual(repeated, []string{"first", "second"}) {
						t.Fatal("repeated MIME header order was not retained")
					}
				}
				if recipient == "alice@example.test" && !strings.Contains(detail["body-plain"].(string), "Alice") || recipient == "bob@example.test" && !strings.Contains(detail["body-plain"].(string), "Bob") {
					t.Fatal("personalized body did not match its recipient")
				}
			}
			var paged []string
			cursor := ""
			for pageNumber := 0; pageNumber < 5; pageNumber++ {
				path := "/v3/example.test/events?event=accepted&limit=1"
				if cursor != "" {
					path += "&cursor=" + url.QueryEscape(cursor)
				}
				page := parseSourcePage(t, sourceRequest(h, path, reader, h.env, false))
				for _, item := range page.Items {
					paged = append(paged, item.ID)
				}
				cursor = page.Next
				if cursor == "" {
					break
				}
			}
			if len(paged) != len(all.Items) {
				t.Fatalf("pagination returned %d events", len(paged))
			}
			for index, item := range all.Items {
				if paged[index] != item.ID {
					t.Fatal("pagination did not preserve stable event identities")
				}
			}
			messageID := all.Items[0].Message.Headers["message-id"]
			filtered := parseSourcePage(t, sourceRequest(h, "/v3/example.test/events?message-id="+url.QueryEscape("<"+messageID+">"), reader, h.env, false))
			for _, item := range filtered.Items {
				if item.Message.Headers["message-id"] != messageID {
					t.Fatal("message-ID filter crossed captures")
				}
			}
			if w := sourceRequest(h, "/v3/domains/other.test/messages/"+byRecipient["alpha@example.test"], reader, h.env, true); w.Code != http.StatusNotFound {
				t.Fatalf("wrong-domain detail returned %d", w.Code)
			}
			if mode == "local" {
				if w := sourceRequest(h, "/v3/domains/example.test/messages/"+byRecipient["alpha@example.test"], h.otherWriter, h.other, true); w.Code != http.StatusNotFound {
					t.Fatalf("cross-environment detail returned %d", w.Code)
				}
				if page := parseSourcePage(t, sourceRequest(h, "/v3/example.test/events", h.otherWriter, h.other, false)); len(page.Items) != 0 {
					t.Fatal("event list crossed environments")
				}
				if w := sourceRequest(h, "/v3/example.test/events", "wrong", h.env, false); w.Code != http.StatusUnauthorized {
					t.Fatalf("invalid credential returned %d", w.Code)
				}
			}
			key := byRecipient["alpha@example.test"]
			var err error
			if mode == "standalone" {
				err = storage.DeleteMessages([]string{key})
			} else {
				err = storage.DeleteEnvironmentRecord(context.Background(), "email", key, h.env)
			}
			if err != nil {
				t.Fatal(err)
			}
			if w := sourceRequest(h, "/v3/domains/example.test/messages/"+key, reader, h.env, true); w.Code != http.StatusNotFound {
				t.Fatalf("deleted capture returned %d", w.Code)
			}
			remaining := parseSourcePage(t, sourceRequest(h, "/v3/example.test/events", reader, h.env, false))
			if len(remaining.Items) != 3 {
				t.Fatal("deleted capture remained in discovery")
			}
		})
	}
}

func TestSourceFiltersAndRecovery(t *testing.T) {
	h := newTemplateHarness(t, "local")
	fields := []testField{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("subject", "Synthetic"), textField("text", "Body")}
	if w := h.request(fields, h.env, h.writer); w.Code != http.StatusOK {
		t.Fatalf("setup returned %d", w.Code)
	}
	for _, query := range []string{"event=delivered", "limit=0", "limit=301", "limit=1&Limit=2", "other=value", "cursor=invalid", "message-id=%3C%3E", "event=accepted&event=accepted", "x=" + strings.Repeat("x", 8192)} {
		w := sourceRequest(h, "/v3/example.test/events?"+query, h.viewer, h.env, false)
		if w.Code != http.StatusBadRequest || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("invalid event query returned %d", w.Code)
		}
	}
	if w := sourceRequest(h, "/v3/domains/invalid..test/messages/not-a-key", h.viewer, h.env, true); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid domain returned %d", w.Code)
	}
	if page := parseSourcePage(t, sourceRequest(h, "/v3/EXAMPLE.TEST/events?event=accepted", h.viewer, h.env, false)); len(page.Items) != 1 {
		t.Fatal("valid query did not recover after rejected inputs")
	}
	r := httptest.NewRequest(http.MethodGet, "/v3/example.test/events", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	r.SetBasicAuth("api", h.viewer)
	r.Header.Add("Authorization", "Basic c3ludGhldGljOnN5bnRoZXRpYw==")
	r = mux.SetURLVars(r, map[string]string{"domain": "example.test"})
	w := httptest.NewRecorder()
	ListSourceEvents(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("duplicate authorization returned %d", w.Code)
	}
}

func TestSourceDetailHeaderAndSizeSafety(t *testing.T) {
	valid := []byte("From: sender@example.test\r\nTo: one@example.test\r\nSubject: Synthetic\r\nX-Repeat: first\r\nX-Repeat: second\r\n\tcontinued\r\n\r\nbody")
	headers, err := sourceHeaders(valid)
	if err != nil || !reflect.DeepEqual(headers[3:], [][]string{{"X-Repeat", "first"}, {"X-Repeat", "second continued"}}) {
		t.Fatalf("ordered headers failed: %v", err)
	}
	if _, err := sourceHeaders([]byte("From: sender@example.test\r\nX-Invalid: \xff\r\n\r\nbody")); err == nil {
		t.Fatal("non-UTF8 header was silently changed")
	}
	if _, err := sourceHeaders([]byte("From: sender@example.test\r\nX-Large: " + strings.Repeat("x", maxSourceHeaderBytes) + "\r\n\r\nbody")); !errors.Is(err, errSourceTooLarge) {
		t.Fatalf("oversized header returned %v", err)
	}
	source := &storage.EmailCaptureSource{Domain: "example.test", Recipients: []string{"one@example.test"}}
	if _, err := makeSourceDetail([]byte("From: sender@example.test\r\nTo: one@example.test\r\nContent-Type: text/plain\r\n\r\n"+strings.Repeat("x", maxSourceBodyBytes+1)), source); !errors.Is(err, errSourceTooLarge) {
		t.Fatalf("oversized decoded body returned %v", err)
	}
}

func TestSourceDetailRejectsTruncatedCompressedCapture(t *testing.T) {
	h := newTemplateHarness(t, "standalone")
	fields := []testField{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("subject", "Synthetic"), textField("text", "Valid body that will be truncated")}
	if w := h.request(fields, h.env, h.writer); w.Code != http.StatusOK {
		t.Fatalf("capture returned %d", w.Code)
	}
	page := parseSourcePage(t, sourceRequest(h, "/v3/example.test/events", h.writer, h.env, false))
	if len(page.Items) != 1 {
		t.Fatal("expected one source event")
	}
	id := page.Items[0].Storage.Key
	raw, err := storage.GetMessageRaw(id)
	if err != nil || len(raw) < 2 {
		t.Fatal("could not read synthetic capture")
	}
	db, err := sql.Open("sqlite", config.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var original []byte
	var originalCompressed int
	if err := db.QueryRow(`SELECT Email, Compressed FROM mailbox_data WHERE ID=?`, id).Scan(&original, &originalCompressed); err != nil {
		t.Fatal(err)
	}
	encoder, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	truncated := encoder.EncodeAll(raw[:len(raw)-1], nil)
	encoder.Close()
	if _, err := db.Exec(`UPDATE mailbox_data SET Email=?, Compressed=1 WHERE ID=?`, truncated, id); err != nil {
		t.Fatal(err)
	}
	path := "/v3/domains/example.test/messages/" + id
	w := sourceRequest(h, path, h.writer, h.env, true)
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "Valid body") {
		t.Fatalf("truncated compressed message returned %d or exposed its body", w.Code)
	}
	if _, err := db.Exec(`UPDATE mailbox_data SET Email=?, Compressed=? WHERE ID=?`, original, originalCompressed, id); err != nil {
		t.Fatal(err)
	}
	if w := sourceRequest(h, path, h.writer, h.env, true); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Valid body") {
		t.Fatalf("restored message returned %d", w.Code)
	}
}
