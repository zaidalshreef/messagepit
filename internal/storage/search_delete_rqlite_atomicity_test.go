package storage

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestRqliteSearchDeleteRollsBackOnDataFailure(t *testing.T) {
	if os.Getenv("MIM_TEST_RQLITE_SEARCH_DELETE") != "1" {
		t.Skip("requires an isolated loopback rqlite node")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" || target.Path != "" {
		t.Fatal("fixture must use its isolated loopback rqlite node")
	}
	setup("pop3_search_atomicity")
	defer Close()
	var selected []string
	for _, subject := range []string{"POP3 search one", "POP3 search two", "untouched"} {
		body := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: " + subject + "\r\n\r\nSynthetic\r\n")
		id, err := Store(&body, nil)
		if err != nil || id == "" {
			t.Fatal("synthetic email could not be stored")
		}
		selected = append(selected, id)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER fail_pop3_search_data BEFORE DELETE ON %s BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`, tenant("mailbox_data"))
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TRIGGER IF EXISTS fail_pop3_search_data`)
	before := DeletedCount()
	if err := DeleteSearch("subject:POP3 search", "UTC"); err == nil || errors.Is(err, ErrSearchDeleteTooLarge) || !strings.Contains(err.Error(), "synthetic failure") {
		t.Fatalf("search deletion did not preserve its injected storage failure: %v", err)
	}
	for _, id := range selected {
		var summary, data int
		if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE ID = ?`, tenant("mailbox")), id).Scan(&summary); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE ID = ?`, tenant("mailbox_data")), id).Scan(&data); err != nil {
			t.Fatal(err)
		}
		if summary != 1 || data != 1 {
			t.Fatal("failed search deletion partially removed message records")
		}
	}
	if DeletedCount() != before {
		t.Fatal("failed search deletion changed deletion accounting")
	}
	if _, err := db.Exec(`DROP TRIGGER fail_pop3_search_data`); err != nil {
		t.Fatal(err)
	}
	if err := DeleteSearch("subject:POP3 search", "UTC"); err != nil {
		t.Fatalf("search deletion did not recover: %v", err)
	}
	if DeletedCount() != before+2 {
		t.Fatal("search retry reported the wrong deletion count")
	}
	for i, id := range selected {
		var count int
		if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE ID = ?`, tenant("mailbox")), id).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if (i < 2 && count != 0) || (i == 2 && count != 1) {
			t.Fatal("search retry deleted the wrong messages")
		}
		if _, err := GetMessageRaw(id); (i < 2 && err == nil) || (i == 2 && err != nil) {
			t.Fatal("search retry left the wrong message data")
		}
	}
	if err := DeleteSearch("subject:no-such-synthetic-subject", "UTC"); err != nil || DeletedCount() != before+2 {
		t.Fatal("empty search deletion changed state")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := deleteRqliteSelectedMessages(ctx, "SELECT '' WHERE 0", nil, maxRqliteSearchDeleteMessages, pinFail); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled search deletion did not preserve its context error: %v", err)
	}
}

func TestRqliteSearchDeleteBoundIsAtomic(t *testing.T) {
	if os.Getenv("MIM_TEST_RQLITE_SEARCH_DELETE") != "1" {
		t.Skip("requires an isolated loopback rqlite node")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" || target.Path != "" {
		t.Fatal("fixture must use its isolated loopback rqlite node")
	}
	setup("pop3_search_bound")
	defer Close()
	body := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: POP3 bounded match\r\n\r\nSynthetic\r\n")
	seed, err := Store(&body, nil)
	if err != nil || seed == "" {
		t.Fatal("synthetic email could not be stored")
	}
	other := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: unaffected\r\n\r\nSynthetic\r\n")
	unmatched, err := Store(&other, nil)
	if err != nil || unmatched == "" {
		t.Fatal("unmatched email could not be stored")
	}
	sequence := `WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n < 1000) `
	cloneSummary := sequence + fmt.Sprintf(`INSERT INTO %s (Created,ID,MessageID,Subject,Metadata,Size,Inline,Attachments,Read,SearchText,Snippet)
		SELECT m.Created, printf('synthetic-%%04d', seq.n), m.MessageID, m.Subject, m.Metadata, m.Size, m.Inline, m.Attachments, m.Read, m.SearchText, m.Snippet
		FROM %s AS m CROSS JOIN seq WHERE m.ID = ?`, tenant("mailbox"), tenant("mailbox"))
	if _, err := db.Exec(cloneSummary, seed); err != nil {
		t.Fatalf("synthetic summaries could not be seeded: %v", err)
	}
	cloneData := sequence + fmt.Sprintf(`INSERT INTO %s (ID,Email,Compressed)
		SELECT printf('synthetic-%%04d', seq.n), d.Email, d.Compressed FROM %s AS d CROSS JOIN seq WHERE d.ID = ?`, tenant("mailbox_data"), tenant("mailbox_data"))
	if _, err := db.Exec(cloneData, seed); err != nil {
		t.Fatalf("synthetic message data could not be seeded: %v", err)
	}
	before := DeletedCount()
	if err := DeleteSearch("subject:POP3 bounded", "UTC"); !errors.Is(err, ErrSearchDeleteTooLarge) {
		t.Fatalf("oversized search did not return its limit error: %v", err)
	}
	for _, table := range []string{"mailbox", "mailbox_data"} {
		var count int
		if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s`, tenant(table))).Scan(&count); err != nil || count != 1002 {
			t.Fatal("oversized search partially changed message records")
		}
	}
	if DeletedCount() != before {
		t.Fatal("oversized search changed deletion accounting")
	}
	for _, table := range []string{"mailbox_data", "mailbox"} {
		if _, err := db.Exec(fmt.Sprintf(`DELETE FROM %s WHERE ID = ?`, tenant(table)), "synthetic-1000"); err != nil {
			t.Fatal(err)
		}
	}
	if err := DeleteSearch("subject:POP3 bounded", "UTC"); err != nil {
		t.Fatalf("search at the limit did not recover: %v", err)
	}
	if DeletedCount() != before+maxRqliteSearchDeleteMessages {
		t.Fatal("search at the limit reported the wrong deletion count")
	}
	if _, err := GetMessageRaw(unmatched); err != nil {
		t.Fatal("search at the limit deleted an unrelated message")
	}
	for _, table := range []string{"mailbox", "mailbox_data"} {
		var count int
		if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s`, tenant(table))).Scan(&count); err != nil || count != 1 {
			t.Fatal("search at the limit left unexpected message records")
		}
	}
}

func TestRqliteSearchDeleteRejectsMalformedSummary(t *testing.T) {
	if os.Getenv("MIM_TEST_RQLITE_SEARCH_DELETE") != "1" {
		t.Skip("requires an isolated loopback rqlite node")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" || target.Path != "" {
		t.Fatal("fixture must use its isolated loopback rqlite node")
	}
	for _, field := range []string{"Metadata", "Created", "Attachments", "Read"} {
		t.Run(field, func(t *testing.T) {
			setup("pop3_bad_search_" + field)
			defer Close()
			body := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic malformed\r\n\r\nSynthetic\r\n")
			badID, err := Store(&body, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Store(&body, nil); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET %s = ? WHERE ID = ?`, tenant("mailbox"), field), "invalid", badID); err != nil {
				t.Fatal(err)
			}
			before := DeletedCount()
			if err := DeleteSearch("subject:Synthetic", "UTC"); err == nil {
				t.Error("search deletion accepted a malformed matching summary")
			}
			for _, table := range []string{"mailbox", "mailbox_data"} {
				var count int
				if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s`, tenant(table))).Scan(&count); err != nil || count != 2 {
					t.Errorf("malformed summary caused partial deletion: %s count=%d error=%v", table, count, err)
				}
			}
			if DeletedCount() != before {
				t.Error("malformed summary changed deletion accounting")
			}
		})
	}
}
