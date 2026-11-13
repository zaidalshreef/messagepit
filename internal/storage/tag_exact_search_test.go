package storage

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/sirupsen/logrus"
)

func TestLiteralTagSearchAndBulkActions(t *testing.T) {
	setup("literal_tag_search")
	defer Close()
	exact := func(tag string) string { raw, _ := json.Marshal(tag); return "tag-exact:" + string(raw) }
	literal := `  مرحبا "quote" \ [a] % _  `
	long := strings.Repeat("ش", 1000)
	items := []struct{ subject, tag string }{{"Alpha", literal}, {"Upper", "Case"}, {"Lower", "case"}, {"Long", long}}
	ids := make(map[string]string)
	for _, item := range items {
		body := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: " + item.subject + "\r\n\r\nSynthetic body")
		id, err := StoreStandaloneEmailCapture(EmailCapture{Body: body, Tags: []string{item.tag}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		ids[item.subject] = id
	}
	for _, item := range items {
		messages, total, err := Search(exact(item.tag), "", 0, 0, 10)
		if err != nil || total != 1 || len(messages) != 1 || messages[0].ID != ids[item.subject] {
			t.Fatalf("literal search failed for %s", item.subject)
		}
		unread, err := SearchUnreadCount(exact(item.tag), "", 0)
		if err != nil || unread != 1 {
			t.Fatalf("literal unread count failed for %s", item.subject)
		}
	}
	if messages, total, err := Search("subject:Alpha "+exact(literal), "", 0, 0, 10); err != nil || total != 1 || len(messages) != 1 || messages[0].ID != ids["Alpha"] {
		t.Fatal("literal tag did not combine with other search terms")
	}
	if messages, total, err := Search("-"+exact(literal), "", 0, 0, 10); err != nil || total != 3 || len(messages) != 3 {
		t.Fatal("negative literal tag search failed")
	}
	if messages, total, err := Search(exact("Case")+" !"+exact("case"), "", 0, 0, 10); err != nil || total != 1 || len(messages) != 1 || messages[0].ID != ids["Upper"] {
		t.Fatal("combined positive and negative literal tags failed")
	}
	if messages, total, err := Search(strings.Replace(exact("Case"), "tag-exact:", "TAG-EXACT:", 1), "", 0, 0, 10); err != nil || total != 1 || len(messages) != 1 || messages[0].ID != ids["Upper"] {
		t.Fatal("literal search prefix did not ignore case")
	}
	if messages, total, err := Search("tag:CASE", "", 0, 0, 10); err != nil || total != 2 || len(messages) != 2 {
		t.Fatal("legacy case-insensitive tag search changed")
	}
	for _, invalid := range []string{`tag-exact:`, `tag-exact:123`, `tag-exact:"unclosed`, `tag-exact:"\ud800"`, `tag-exact:""`, `tag-exact:"Case"suffix`, `subject:Alpha tag-exact:"unclosed`, `subject:Alpha -tag-exact:123`} {
		if messages, total, err := Search(invalid, "", 0, 0, 10); err != nil || total != 0 || len(messages) != 0 {
			t.Fatal("invalid literal search matched captures")
		}
		if err := DeleteSearch(invalid, ""); err != nil || CountTotal() != 4 {
			t.Fatal("invalid literal search deleted captures")
		}
		if err := SetSearchReadStatus(invalid, "", true); err != nil || CountUnread() != 4 {
			t.Fatal("invalid literal search changed read status")
		}
	}
	if err := SetSearchReadStatus(exact(literal), "", true); err != nil {
		t.Fatal(err)
	}
	if unread, err := SearchUnreadCount(exact(literal), "", 0); err != nil || unread != 0 || CountUnread() != 3 {
		t.Fatal("literal bulk read affected the wrong messages")
	}
	if err := DeleteSearch(exact("Case"), ""); err != nil {
		t.Fatal(err)
	}
	if CountTotal() != 3 {
		t.Fatal("literal bulk deletion affected the wrong number of messages")
	}
	if messages, total, err := Search(exact("case"), "", 0, 0, 10); err != nil || total != 1 || len(messages) != 1 || messages[0].ID != ids["Lower"] {
		t.Fatal("literal bulk deletion changed a case variant")
	}
}

func TestLiteralTagSearchDoesNotLogTagNames(t *testing.T) {
	setup("literal_tag_log")
	defer Close()
	body := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	const tag = "synthetic-sensitive-tag-marker"
	if _, err := StoreStandaloneEmailCapture(EmailCapture{Body: body, Tags: []string{tag}}, nil); err != nil {
		t.Fatal(err)
	}
	log := logger.Log()
	oldLevel, oldOutput := log.GetLevel(), log.Out
	var output bytes.Buffer
	log.SetLevel(logrus.DebugLevel)
	log.SetOutput(&output)
	defer func() { log.SetLevel(oldLevel); log.SetOutput(oldOutput) }()
	query := `tag-exact:"` + tag + `"`
	if _, _, err := Search(query, "", 0, 0, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := SearchUnreadCount(query, "", 0); err != nil {
		t.Fatal(err)
	}
	if err := DeleteSearch(query, ""); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), tag) {
		t.Fatal("literal tag appeared in debug logs")
	}
}
