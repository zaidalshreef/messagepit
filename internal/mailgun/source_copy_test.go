package mailgun

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

func sourceCopyRequest(t *testing.T, h *templateHarness, domain, key string, fields []testField, credential, environment string) *httptest.ResponseRecorder {
	t.Helper()
	body, contentType := testMultipart(t, fields)
	r := httptest.NewRequest(http.MethodPost, "/v3/domains/"+domain+"/messages/"+key, bytes.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", contentType)
	if credential != "" {
		r.SetBasicAuth("api", credential)
	}
	if environment != "" {
		r.Header.Set("X-DevLab-Environment", environment)
	}
	r = mux.SetURLVars(r, map[string]string{"domain": domain, "storage_key": key})
	w := httptest.NewRecorder()
	CopyStoredSourceMessage(w, r)
	return w
}

func TestSourceCopyRejectsInFlightRevocation(t *testing.T) {
	h := newTemplateHarness(t, "local")
	fields := []testField{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("subject", "Synthetic"), textField("text", "Body")}
	if w := h.request(fields, h.env, h.writer); w.Code != http.StatusOK {
		t.Fatal("source capture failed")
	}
	page := parseSourcePage(t, sourceRequest(h, "/v3/example.test/events", h.writer, h.env, false))
	key := page.Items[0].Storage.Key
	for _, identifier := range []string{key, "missing"} {
		token, secret, err := storage.IssueServiceToken(context.Background(), h.env, "temporary writer", access.Developer, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		body, contentType := testMultipart(t, []testField{textField("to", "two@example.test")})
		reader := &validationReadHook{reader: bytes.NewReader(body), once: func() error {
			return storage.RevokeServiceToken(context.Background(), h.env, token.ID)
		}}
		r := httptest.NewRequest(http.MethodPost, "/v3/domains/example.test/messages/"+identifier, reader)
		r.RemoteAddr = "127.0.0.1:1234"
		r.SetBasicAuth("api", secret)
		r.Header.Set("Content-Type", contentType)
		r = mux.SetURLVars(r, map[string]string{"domain": "example.test", "storage_key": identifier})
		w := httptest.NewRecorder()
		CopyStoredSourceMessage(w, r)
		if w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "not found") {
			t.Fatalf("in-flight revoked credential returned %d or exposed source state", w.Code)
		}
	}
	if len(h.captures()) != 1 {
		t.Fatal("in-flight revoked writer created a copy")
	}
	if w := sourceCopyRequest(t, h, "example.test", key, []testField{textField("to", "two@example.test")}, h.writer, h.env); w.Code != http.StatusOK {
		t.Fatalf("authorized retry returned %d", w.Code)
	}
}

func TestSourceCopyWorkflow(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			raw := "From: sender@example.test\r\nTo: visible@example.test\r\nCc: originalcopy@example.test\r\nBcc: oldblind@example.test\r\nMessage-ID: <copy-source@example.test>\r\nSubject: Private synthetic\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=fixture\r\n\r\n--fixture\r\nContent-Type: text/plain\r\n\r\nOriginal body\r\n--fixture\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=sample.bin\r\nContent-Transfer-Encoding: base64\r\n\r\nAAEC/v8=\r\n--fixture--\r\n"
			fields := []testField{textField("to", "visible@example.test, oldblind@example.test"), {name: "message", filename: "source.eml", data: []byte(raw)}, textField("v:trace", "synthetic"), textField("o:require-tls", "yes"), textField("o:tracking-opens", "no")}
			if w := requestPersonalizedMIME(t, h, fields, h.env, h.writer); w.Code != http.StatusOK {
				t.Fatalf("source capture returned %d: %s", w.Code, w.Body.String())
			}
			page := parseSourcePage(t, sourceRequest(h, "/v3/example.test/events?event=accepted", h.writer, h.env, false))
			if len(page.Items) != 2 || page.Items[0].Storage.Key != page.Items[1].Storage.Key {
				t.Fatal("source event missing or split unexpectedly")
			}
			originalID := page.Items[0].Storage.Key
			originalRaw, err := storage.GetMessageRaw(originalID)
			if err != nil {
				t.Fatal(err)
			}
			originalMetadata, err := storage.GetMetadata(originalID)
			if err != nil {
				t.Fatal(err)
			}
			to := []testField{textField("to", `"Doe, Jane" <Jane@example.test>, jane@example.test`), textField("to", `Jane@EXAMPLE.test, "User@tag"@example.test`)}
			w := sourceCopyRequest(t, h, "EXAMPLE.TEST", originalID, to, h.writer, h.env)
			var result struct{ ID, Message string }
			newID := w.Header().Get("X-MIM-DevLab-Capture-ID")
			if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-MIM-DevLab-Simulation") != "true" || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.ID != "<copy-source@example.test>" || newID == "" || newID == originalID {
				t.Fatalf("copy returned %d: %s", w.Code, w.Body.String())
			}
			copiedRaw, err := storage.GetMessageRaw(newID)
			if err != nil || !bytes.Equal(copiedRaw, originalRaw) {
				t.Fatal("local copy changed the original MIME bytes")
			}
			copiedMetadata, err := storage.GetMetadata(newID)
			if err != nil || copiedMetadata.Source == nil || copiedMetadata.Source.Domain != "example.test" || !reflect.DeepEqual(copiedMetadata.Source.Recipients, []string{"Jane@example.test", "jane@example.test", `"User@tag"@example.test`}) {
				t.Fatalf("copy did not preserve the new envelope: %v", err)
			}
			if !reflect.DeepEqual(originalMetadata.Tracking, copiedMetadata.Tracking) || !reflect.DeepEqual(originalMetadata.DeliverySecurity, copiedMetadata.DeliverySecurity) || !reflect.DeepEqual(originalMetadata.CaptureMetadata, copiedMetadata.CaptureMetadata) {
				t.Fatal("local copy lost original request metadata")
			}
			if !reflect.DeepEqual(copiedMetadata.Bcc, originalMetadata.Bcc) {
				t.Fatal("copy changed the original blind-recipient metadata")
			}
			all := parseSourcePage(t, sourceRequest(h, "/v3/example.test/events?event=accepted", h.writer, h.env, false))
			var copiedRecipients []string
			for _, event := range all.Items {
				if event.Storage.Key == newID {
					copiedRecipients = append(copiedRecipients, event.Recipient)
					if event.Message.Headers["message-id"] != "copy-source@example.test" {
						t.Fatal("copy event lost the original MIME message ID")
					}
				}
			}
			if !reflect.DeepEqual(copiedRecipients, copiedMetadata.Source.Recipients) {
				t.Fatalf("copy events did not use the new envelope: %q", copiedRecipients)
			}
			if w := sourceCopyRequest(t, h, "other.test", originalID, to, h.writer, h.env); w.Code != http.StatusNotFound {
				t.Fatalf("wrong domain returned %d", w.Code)
			}
			if mode == "local" {
				if w := sourceCopyRequest(t, h, "example.test", originalID, to, h.viewer, h.env); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer copy returned %d", w.Code)
				}
				if w := sourceCopyRequest(t, h, "example.test", originalID, to, h.otherWriter, h.other); w.Code != http.StatusNotFound {
					t.Fatalf("cross-environment copy returned %d", w.Code)
				}
			}
			if w := sourceCopyRequest(t, h, "example.test", "missing", to, h.writer, h.env); w.Code != http.StatusNotFound {
				t.Fatalf("missing source returned %d", w.Code)
			}
		})
	}
}

func TestSourceCopyInputAndRecovery(t *testing.T) {
	h := newTemplateHarness(t, "local")
	fields := []testField{textField("from", "sender@example.test"), textField("to", "one@example.test"), textField("subject", "Synthetic"), textField("text", "Body")}
	if w := h.request(fields, h.env, h.writer); w.Code != http.StatusOK {
		t.Fatal("source capture failed")
	}
	page := parseSourcePage(t, sourceRequest(h, "/v3/example.test/events", h.writer, h.env, false))
	key := page.Items[0].Storage.Key
	for _, fields := range [][]testField{
		nil, {textField("to", "")}, {textField("to", "invalid")}, {textField("to", "a@example.test\r\nBcc: x@example.test")},
		{textField("to", "a@example.test"), textField("unknown", "x")}, {{name: "to", filename: "x.txt", data: []byte("a@example.test")}},
		{textField("to", strings.Repeat("x", maxSourceCopyFieldsBytes+1))},
	} {
		w := sourceCopyRequest(t, h, "example.test", key, fields, h.writer, h.env)
		if w.Code != http.StatusBadRequest && w.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("invalid copy returned %d", w.Code)
		}
	}
	for _, check := range []struct {
		name, value string
		status      int
	}{
		{"X-DevLab-Validate-Only", "true", http.StatusBadRequest},
		{"X-DevLab-Validate-Only", "invalid", http.StatusBadRequest},
		{"Content-Encoding", "gzip", http.StatusUnsupportedMediaType},
	} {
		body, contentType := testMultipart(t, []testField{textField("to", "two@example.test")})
		r := httptest.NewRequest(http.MethodPost, "/v3/domains/example.test/messages/"+key, bytes.NewReader(body))
		r.RemoteAddr = "127.0.0.1:1234"
		r.SetBasicAuth("api", h.writer)
		r.Header.Set("Content-Type", contentType)
		r.Header.Set(check.name, check.value)
		r = mux.SetURLVars(r, map[string]string{"domain": "example.test", "storage_key": key})
		w := httptest.NewRecorder()
		CopyStoredSourceMessage(w, r)
		if w.Code != check.status {
			t.Fatalf("unsupported %s returned %d", check.name, w.Code)
		}
	}
	body, contentType := testMultipart(t, []testField{textField("to", "two@example.test")})
	r := httptest.NewRequest(http.MethodPost, "/v3/domains/example.test/messages/"+key, bytes.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	r.SetBasicAuth("api", h.writer)
	r.Header.Add("Authorization", "Basic c3ludGhldGljOnN5bnRoZXRpYw==")
	r.Header.Set("Content-Type", contentType)
	r = mux.SetURLVars(r, map[string]string{"domain": "example.test", "storage_key": key})
	w := httptest.NewRecorder()
	CopyStoredSourceMessage(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("duplicate authorization returned %d", w.Code)
	}
	if items := h.captures(); len(items) != 1 {
		t.Fatal("rejected inputs created captures")
	}
	if w := sourceCopyRequest(t, h, "example.test", key, []testField{textField("to", "two@example.test")}, h.writer, h.env); w.Code != http.StatusOK {
		t.Fatalf("copy after invalid requests returned %d: %s", w.Code, w.Body.String())
	}
}
