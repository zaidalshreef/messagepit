package sendgrid

import (
	"bytes"
	"compress/gzip"
	"context"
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

func gzipRequestBody(t *testing.T, input []byte, level int) []byte {
	t.Helper()
	var output bytes.Buffer
	writer, err := gzip.NewWriterLevel(&output, level)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write(input); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func TestGzipMailSend(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newScheduledJSONFixture(t, mode)
			if mode == "standalone" {
				config.SendGridAPIKey = "synthetic-key"
				f.secret = config.SendGridAPIKey
			}
			request := func(body []byte, encodings []string, secret, environment string) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", bytes.NewReader(body))
				r.RemoteAddr = "127.0.0.1:1234"
				for _, encoding := range encodings {
					r.Header.Add("Content-Encoding", encoding)
				}
				if secret != "" {
					r.Header.Set("Authorization", "Bearer "+secret)
				}
				if environment != "" {
					r.Header.Set("X-DevLab-Environment", environment)
				}
				w := httptest.NewRecorder()
				CreateMessage(w, r)
				return w
			}
			payload := []byte(validPayload(t, map[string]any{"subject": "Synthetic مرحبا"}))
			compressed := gzipRequestBody(t, payload, gzip.DefaultCompression)
			if mode != "open" {
				if w := request([]byte("invalid gzip"), []string{"gzip"}, "wrong", f.environment); w.Code != http.StatusUnauthorized {
					t.Fatalf("invalid credential returned %d", w.Code)
				}
			}
			w := request(compressed, []string{"GZip"}, f.secret, f.environment)
			if w.Code != http.StatusAccepted {
				t.Fatalf("compressed request returned %d: %s", w.Code, w.Body.String())
			}
			if messages := f.messages(t); len(messages) != 1 || messages[0].Subject != "Synthetic مرحبا" {
				t.Fatalf("compressed capture mismatch: %#v", messages)
			}
			if f.other != "" {
				messages, err := storage.ListEnvironmentMessages(f.other, 0, 0, 100)
				if err != nil || len(messages) != 0 {
					t.Fatal("compressed capture crossed environments")
				}
			}
			badCRC := append([]byte(nil), compressed...)
			badCRC[len(badCRC)-1] ^= 0xff
			for _, tc := range []struct {
				name      string
				body      []byte
				encodings []string
			}{
				{"malformed", []byte("not gzip"), []string{"gzip"}},
				{"truncated", compressed[:len(compressed)-3], []string{"gzip"}},
				{"checksum", badCRC, []string{"gzip"}},
				{"trailing garbage", append(append([]byte(nil), compressed...), []byte("garbage")...), []string{"gzip"}},
				{"unsupported", payload, []string{"br"}},
				{"multiple", compressed, []string{"gzip", "identity"}},
				{"combined", compressed, []string{"gzip, identity"}},
			} {
				t.Run(tc.name, func(t *testing.T) {
					if w := request(tc.body, tc.encodings, f.secret, f.environment); w.Code != http.StatusBadRequest {
						t.Fatalf("invalid encoding returned %d", w.Code)
					}
					if len(f.messages(t)) != 1 {
						t.Fatal("invalid compressed request stored a message")
					}
				})
			}
			if w := request(payload, []string{"identity"}, f.secret, f.environment); w.Code != http.StatusAccepted || len(f.messages(t)) != 2 {
				t.Fatal("ordinary request did not recover")
			}
			if mode == "local" {
				_, viewer, err := storage.IssueServiceToken(context.Background(), f.environment, "viewer", access.Viewer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				if w := request(compressed, []string{"gzip"}, viewer, f.environment); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer returned %d", w.Code)
				}
				if err := storage.RevokeServiceToken(context.Background(), f.environment, f.tokenID); err != nil {
					t.Fatal(err)
				}
				if w := request(compressed, []string{"gzip"}, f.secret, f.environment); w.Code != http.StatusUnauthorized {
					t.Fatalf("revoked credential returned %d", w.Code)
				}
			}
		})
	}
}

func TestGzipMailSendBodyLimits(t *testing.T) {
	f := newScheduledJSONFixture(t, "standalone")
	const limit = mailadapter.MaxRequestBodyBytes
	base := validPayload(t, nil)
	for _, tc := range []struct {
		name  string
		body  []byte
		level int
	}{
		{"expanded", []byte(base + strings.Repeat(" ", limit+1-len(base))), gzip.BestSpeed},
		{"wire", []byte(base + strings.Repeat(" ", limit-len(base))), gzip.NoCompression},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", bytes.NewReader(gzipRequestBody(t, tc.body, tc.level)))
			r.Header.Set("Content-Encoding", "gzip")
			w := httptest.NewRecorder()
			CreateMessage(w, r)
			if w.Code != http.StatusRequestEntityTooLarge || len(f.messages(t)) != 0 {
				t.Fatalf("oversized compressed request returned %d or stored data", w.Code)
			}
		})
	}
	boundary := []byte(base + strings.Repeat(" ", limit-len(base)))
	r := httptest.NewRequest(http.MethodPost, "/v3/mail/send", bytes.NewReader(gzipRequestBody(t, boundary, gzip.BestSpeed)))
	r.Header.Set("Content-Encoding", "gzip")
	w := httptest.NewRecorder()
	CreateMessage(w, r)
	if w.Code != http.StatusAccepted || len(f.messages(t)) != 1 {
		t.Fatalf("request at decoded limit returned %d", w.Code)
	}
	if w := f.request(base); w.Code != http.StatusAccepted || len(f.messages(t)) != 2 {
		t.Fatal("request did not recover after size errors")
	}
}

func TestGzipMailSendSchedulingAndValidation(t *testing.T) {
	f := newScheduledJSONFixture(t, "local")
	payload := gzipRequestBody(t, []byte(scheduledJSONBody(t, time.Now())), gzip.DefaultCompression)
	server := httptest.NewServer(http.HandlerFunc(CreateMessage))
	defer server.Close()
	request := func(validation bool) *http.Response {
		t.Helper()
		r, err := http.NewRequest(http.MethodPost, server.URL+"/v3/mail/send", bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+f.secret)
		r.Header.Set("Content-Encoding", "gzip")
		if validation {
			r.Header.Set(mailadapter.ValidationOnlyHeader, "true")
		}
		response, err := server.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response
	}
	if response := request(true); response.StatusCode != http.StatusOK || response.Header.Get(mailadapter.ValidatedHeader) != "true" {
		t.Fatalf("compressed validation returned %d", response.StatusCode)
	}
	queued, err := storage.ListScheduledEmails(context.Background(), f.environment)
	if err != nil || len(queued) != 0 || len(f.messages(t)) != 0 {
		t.Fatal("validation stored a capture or queued a message")
	}
	if response := request(false); response.StatusCode != http.StatusAccepted {
		t.Fatalf("compressed schedule returned %d", response.StatusCode)
	}
	queued, err = storage.ListScheduledEmails(context.Background(), f.environment)
	if err != nil || len(queued) != 2 || len(f.messages(t)) != 1 {
		t.Fatal("compressed schedule did not use the existing capture and queue")
	}
}
