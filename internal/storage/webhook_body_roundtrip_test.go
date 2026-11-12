package storage

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestWebhookBodyRoundTrip(t *testing.T) {
	setup("")
	defer Close()
	cases := []struct {
		name string
		body []byte
	}{
		{"JSON", []byte(`{"message":"synthetic-marker"}`)},
		{"base64-looking text", []byte("YWJj")},
		{"Unicode", []byte("مرحبا")},
		{"binary", []byte{0xff, 0, 'A', 'B'}},
		{"truncated Unicode snippet", []byte(strings.Repeat("a", 249) + "م")},
		{"empty", []byte{}},
		{"nil", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id, err := StoreWebhook("POST", "/roundtrip", "", nil, tc.body, "application/octet-stream", "")
			if err != nil {
				t.Fatal(err)
			}
			var kind string
			var storedSize, bodySize int
			if err := db.QueryRow(`SELECT typeof(Body), COALESCE(length(Body), 0), BodySize FROM webhook_requests WHERE ID = ?`, id).Scan(&kind, &storedSize, &bodySize); err != nil {
				t.Fatal(err)
			}
			t.Logf("stored type=%s, stored length=%d, body size=%d", kind, storedSize, bodySize)
			got, err := GetWebhook(id)
			if err != nil || got.Body != string(tc.body) || got.BodySize != int64(len(tc.body)) || got.BodyIsUTF8 != utf8.Valid(tc.body) {
				t.Errorf("webhook body did not round trip: got %q, size %d, error %v", got.Body, got.BodySize, err)
			}
			items, err := ListWebhooks(0, 100)
			if err != nil {
				t.Fatal(err)
			}
			prefix := tc.body
			if len(prefix) > 250 {
				prefix = prefix[:250]
			}
			found := false
			for _, item := range items {
				if item.ID == id {
					found = true
					if item.SnippetIsUTF8 != utf8.Valid(prefix) {
						t.Error("webhook summary reported an incorrect snippet encoding")
					}
				}
			}
			if !found {
				t.Fatal("webhook summary was not found")
			}
		})
	}
	results, total, err := SearchWebhooks("synthetic-marker", 0, 20)
	if err != nil || total != 1 || len(results) != 1 {
		t.Errorf("standalone snippet search returned %d matches, %d items, error %v", total, len(results), err)
	}
	// Preserve rows inserted as plain text or a native SQLite BLOB as well as
	// the byte parameters written by the application.
	for _, tc := range []struct{ id, value, want string }{
		{"plain-text", `'YWJj'`, "YWJj"},
		{"native-blob", `x'41424344'`, "ABCD"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			query := fmt.Sprintf(`INSERT INTO webhook_requests (ID, Method, Path, Body, BodySize, Created) VALUES (?, 'POST', '/', %s, ?, 0)`, tc.value)
			if _, err := db.Exec(query, tc.id, len(tc.want)); err != nil {
				t.Fatal(err)
			}
			got, err := GetWebhook(tc.id)
			if err != nil || got.Body != tc.want || got.BodySize != int64(len(tc.want)) {
				t.Errorf("existing webhook body did not round trip: got %q, size %d, error %v", got.Body, got.BodySize, err)
			}
		})
	}
	if sqlDriver == "rqlite" {
		if _, err := db.Exec(`INSERT INTO webhook_requests (ID, Method, Path, Body, BodySize, Created) VALUES ('invalid-body', 'POST', '/', 'sensitive-invalid-body', 2, 0)`); err != nil {
			t.Fatal(err)
		}
		got, err := GetWebhook("invalid-body")
		if !errors.Is(err, ErrUnreadableCapture) || got.Body != "" || strings.Contains(err.Error(), "sensitive-invalid-body") {
			t.Error("invalid rqlite body was returned or exposed in its error")
		}
	}
}
