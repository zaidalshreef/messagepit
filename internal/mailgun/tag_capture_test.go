package mailgun

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
)

func verifyTagCaptureRollback(t *testing.T, db *sql.DB, send func() *httptest.ResponseRecorder, revoke bool) {
	t.Helper()
	counts := func() []int {
		t.Helper()
		var result []int
		for _, table := range []string{"mailbox", "mailbox_data", "tags", "message_tags", "message_ownership", "capture_correlations"} {
			var count int
			if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil {
				t.Fatal(err)
			}
			result = append(result, count)
		}
		return result
	}
	before := counts()
	if _, err := db.Exec(`CREATE TRIGGER reject_tag_capture BEFORE INSERT ON message_tags BEGIN SELECT RAISE(ABORT, 'synthetic tag failure'); END`); err != nil {
		t.Fatal(err)
	}
	if w := send(); w.Code != http.StatusInternalServerError || !reflect.DeepEqual(counts(), before) {
		t.Fatal("tag insertion failure left a partial capture")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_tag_capture`); err != nil {
		t.Fatal(err)
	}
	if revoke {
		if _, err := db.Exec(`CREATE TRIGGER revoke_during_tag_capture AFTER INSERT ON message_tags BEGIN UPDATE service_tokens SET Revoked = 1; END`); err != nil {
			t.Fatal(err)
		}
		if w := send(); w.Code != http.StatusUnauthorized || !reflect.DeepEqual(counts(), before) {
			t.Fatal("in-flight token revocation left a partial tagged capture")
		}
		if _, err := db.Exec(`DROP TRIGGER revoke_during_tag_capture`); err != nil {
			t.Fatal(err)
		}
	}
}

func verifyCapturedTagFilter(t *testing.T, mode, environment, other, id, tag string) {
	t.Helper()
	quoted, _ := json.Marshal(tag)
	query := "tag-exact:" + string(quoted)
	var messages []storage.MessageSummary
	var err error
	if mode == "standalone" {
		messages, _, err = storage.Search(query, "", 0, 0, 20)
	} else {
		messages, _, err = storage.SearchEnvironmentMessages(environment, query, "", 0, 0, 20)
	}
	if err != nil || len(messages) != 1 || messages[0].ID != id {
		t.Fatal("application tag did not match the exact filter")
	}
	if mode != "standalone" {
		messages, _, err = storage.SearchEnvironmentMessages(other, query, "", 0, 0, 20)
		if err != nil || len(messages) != 0 {
			t.Fatal("application tag search crossed environments")
		}
	}
}

func TestMailgunApplicationTagBoundaries(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	oldKey, oldLog, oldPlus := config.SendGridAPIKey, logger.NoLogging, config.TagsDisablePlus
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
		config.SendGridAPIKey, logger.NoLogging, config.TagsDisablePlus = oldKey, oldLog, oldPlus
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = filepath.Join(t.TempDir(), "tag-boundaries.db"), "", false, false, 0
	config.SendGridAPIKey, logger.NoLogging, config.TagsDisablePlus = "", true, true
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()

	for _, kind := range []string{"multipart", "mime"} {
		t.Run(kind, func(t *testing.T) {
			var base []testField
			handler := CreateMessage
			if kind == "multipart" {
				base = []testField{textField("from", "sender@example.test"), textField("to", "recipient@example.test"), textField("subject", "Synthetic"), textField("text", "Body")}
			} else {
				handler = CreateMIMEMessage
				base = []testField{textField("to", "recipient@example.test"), {name: "message", data: []byte("From: sender@example.test\r\nSubject: Synthetic\r\n\r\nBody")}}
			}
			send := func(options []testField) *httptest.ResponseRecorder {
				t.Helper()
				body, contentType := testMultipart(t, append(append([]testField{}, base...), options...))
				r := httptest.NewRequest(http.MethodPost, "/v3/example.test/messages", bytes.NewReader(body))
				r.Header.Set("Content-Type", contentType)
				w := httptest.NewRecorder()
				handler(w, r)
				return w
			}
			before := storage.CountTotal()
			invalid := [][]testField{
				{textField("o:tag", "")},
				{textField("o:tag", "   ")},
				{textField("o:tag", "line\nbreak")},
				{textField("o:tag", strings.Repeat("x", 1001))},
				{{name: "o:tag", data: []byte{0xff}}},
				{{name: "o:tag", filename: "tag.txt", data: []byte("tag")}},
			}
			many := make([]testField, 11)
			for i := range many {
				many[i] = textField("o:tag", fmt.Sprintf("tag-%d", i))
			}
			invalid = append(invalid, many)
			large := make([]testField, 8)
			for i := range large {
				large[i] = textField("o:tag", strings.Repeat("ش", 999)+string(rune('ا'+i)))
			}
			// The option budget still permits this, but the stored tag total does not.
			invalid = append(invalid, append(append([]testField{}, large...), textField("o:tag", "x")))
			for index, fields := range invalid {
				if w := send(fields); w.Code != http.StatusBadRequest || storage.CountTotal() != before {
					t.Fatalf("invalid case %d: HTTP %d or partial capture", index, w.Code)
				}
			}
			ten := send(many[:10])
			var tenResult struct{ ID string }
			if ten.Code != http.StatusOK || json.Unmarshal(ten.Body.Bytes(), &tenResult) != nil {
				t.Fatalf("ten tag fields returned %d", ten.Code)
			}
			tenList, err := storage.List(0, 0, 20)
			if err != nil || !slices.ContainsFunc(tenList, func(item storage.MessageSummary) bool {
				return item.MessageID == strings.Trim(tenResult.ID, "<>") && len(item.Tags) == 10
			}) {
				t.Fatal("ten tags were not all captured")
			}
			tags := []testField{textField("o:tag", "QA stage"), textField("o:tag", "qa stage"), textField("o:tag", "QA stage"), textField("o:tag", "مرحبا / <literal>")}
			w := send(tags)
			var accepted struct{ ID string }
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &accepted) != nil || accepted.ID == "" {
				t.Fatalf("valid tag request returned %d", w.Code)
			}
			list, err := storage.List(0, 0, 20)
			index := slices.IndexFunc(list, func(item storage.MessageSummary) bool { return item.MessageID == strings.Trim(accepted.ID, "<>") })
			if err != nil || index < 0 || len(list[index].Tags) != 3 || !slices.Contains(list[index].Tags, "QA stage") || !slices.Contains(list[index].Tags, "qa stage") || !slices.Contains(list[index].Tags, "مرحبا / <literal>") {
				t.Fatal("literal tags, case variants or exact deduplication were lost")
			}
			id := list[index].ID
			query, _ := json.Marshal("مرحبا / <literal>")
			matches, _, err := storage.Search("tag-exact:"+string(query), "", 0, 0, 20)
			if err != nil || !slices.ContainsFunc(matches, func(item storage.MessageSummary) bool { return item.ID == id }) {
				t.Fatal("captured tags were not available in exact search")
			}
			raw, err := storage.GetMessageRaw(id)
			if err != nil || bytes.Contains(raw, []byte("QA stage")) {
				t.Fatal("form tags unexpectedly appeared in generated raw MIME")
			}
			if w := send(large); w.Code != http.StatusOK {
				t.Fatalf("tag data at the shared 16000-byte limit returned %d", w.Code)
			}
			// The combined form-option budget includes each repeated tag field.
			used := 0
			for _, field := range large {
				used += len(field.name) + len(field.data)
			}
			name := "h:X-Budget"
			size := maxCustomHeaderBytes - used - len(name)
			boundary := append(append([]testField{}, large...), textField(name, strings.Repeat("h", size)))
			if w := send(boundary); w.Code != http.StatusOK {
				t.Fatalf("combined options at the limit returned %d", w.Code)
			}
			boundary[len(boundary)-1].data = append(boundary[len(boundary)-1].data, 'h')
			before = storage.CountTotal()
			if w := send(boundary); w.Code != http.StatusBadRequest || storage.CountTotal() != before {
				t.Fatalf("combined options beyond the limit returned %d or created a capture", w.Code)
			}
		})
	}
}
