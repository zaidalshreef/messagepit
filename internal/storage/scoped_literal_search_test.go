package storage

import (
	"context"
	"fmt"
	"mime"
	"testing"
)

func TestScopedSearchTreatsTextLiterally(t *testing.T) {
	setup("scoped_literal_search")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Search fixtures")
	if err != nil {
		t.Fatal(err)
	}
	var environments []string
	for index := range 2 {
		project, err := CreateProject(ctx, group.ID, fmt.Sprintf("Project %d", index))
		if err != nil {
			t.Fatal(err)
		}
		envs, err := ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatalf("project environments: %v", err)
		}
		environments = append(environments, envs[0].ID)
	}
	const target = `status حالة_100% \تم`
	const decoy = `status حالةX100okay`
	storeEmail := func(environment, body string) string {
		t.Helper()
		separator := "_"
		if body == decoy {
			separator = "X"
		}
		message := []byte(fmt.Sprintf("From: sender%smarker@example.test\r\nTo: recipient%smarker@example.test\r\nCc: copy%smarker@example.test\r\nBcc: blind%smarker@example.test\r\nReply-To: reply%smarker@example.test\r\nMessage-ID: <message%smarker@example.test>\r\nSubject: %s\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s", separator, separator, separator, separator, separator, separator, mime.QEncoding.Encode("utf-8", body), body))
		id, err := StoreInEnvironment(ctx, environment, &message, nil)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	emailTarget := storeEmail(environments[0], target)
	emailDecoy := storeEmail(environments[0], decoy)
	storeEmail(environments[1], target)
	smsTarget, err := StoreSMSInEnvironment(ctx, environments[0], "sender", "recipient", target, "", "")
	if err != nil {
		t.Fatal(err)
	}
	smsDecoy, err := StoreSMSInEnvironment(ctx, environments[0], "sender", "recipient", decoy, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := StoreSMSInEnvironment(ctx, environments[1], "sender", "recipient", target, "", ""); err != nil {
		t.Fatal(err)
	}
	hookTarget, err := StoreWebhookInEnvironment(ctx, environments[0], "POST", "/capture", "", nil, []byte(target), "text/plain", "")
	if err != nil {
		t.Fatal(err)
	}
	hookDecoy, err := StoreWebhookInEnvironment(ctx, environments[0], "POST", "/capture", "", nil, []byte(decoy), "text/plain", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := StoreWebhookInEnvironment(ctx, environments[1], "POST", "/capture", "", nil, []byte(target), "text/plain", ""); err != nil {
		t.Fatal(err)
	}
	type searchFunc func(string, int, int) ([]string, int, error)
	searches := []struct {
		name, target, decoy string
		search              searchFunc
	}{
		{"email", emailTarget, emailDecoy, func(query string, start, limit int) ([]string, int, error) {
			items, total, err := SearchEnvironmentMessages(environments[0], query, "", start, 0, limit)
			ids := make([]string, len(items))
			for i, item := range items {
				ids[i] = item.ID
			}
			return ids, total, err
		}},
		{"sms", smsTarget, smsDecoy, func(query string, start, limit int) ([]string, int, error) {
			items, total, err := SearchEnvironmentSMS(environments[0], query, start, limit)
			ids := make([]string, len(items))
			for i, item := range items {
				ids[i] = item.ID
			}
			return ids, total, err
		}},
		{"webhook", hookTarget, hookDecoy, func(query string, start, limit int) ([]string, int, error) {
			items, total, err := SearchEnvironmentWebhooks(environments[0], query, start, limit)
			ids := make([]string, len(items))
			for i, item := range items {
				ids[i] = item.ID
			}
			return ids, total, err
		}},
	}
	for _, fixture := range searches {
		t.Run(fixture.name, func(t *testing.T) {
			for _, query := range []string{"%", "_", `\`, "حالة_100%"} {
				ids, total, err := fixture.search(query, 0, 10)
				if err != nil || total != 1 || len(ids) != 1 || ids[0] != fixture.target {
					t.Errorf("literal search %q returned %v total=%d err=%v", query, ids, total, err)
				}
			}
			first, total, err := fixture.search("STATUS", 0, 1)
			second, nextTotal, nextErr := fixture.search("STATUS", 1, 1)
			if err != nil || nextErr != nil || total != 2 || nextTotal != 2 || len(first) != 1 || len(second) != 1 || first[0] == second[0] {
				t.Fatalf("case-insensitive pagination: %v %v totals=%d,%d errors=%v,%v", first, second, total, nextTotal, err, nextErr)
			}
			if first[0] != fixture.target && first[0] != fixture.decoy || second[0] != fixture.target && second[0] != fixture.decoy {
				t.Fatal("search returned a record from another environment")
			}
		})
	}
	emailSearch := searches[0].search
	for _, query := range []string{"subject:حالة_100%", "from:sender_marker", "to:recipient_marker", "cc:copy_marker", "bcc:blind_marker", "reply-to:reply_marker", "addressed:recipient_marker", "message-id:message_marker"} {
		for _, tc := range []struct{ query, want string }{{query, emailTarget}, {"-" + query, emailDecoy}} {
			ids, total, err := emailSearch(tc.query, 0, 10)
			if err != nil || total != 1 || len(ids) != 1 || ids[0] != tc.want {
				t.Errorf("email filter %q returned %v total=%d err=%v", tc.query, ids, total, err)
			}
		}
	}
}

func TestStandaloneSearchPreservesWildcardBehavior(t *testing.T) {
	setup("standalone_wildcard_search")
	defer Close()
	for _, text := range []string{"marker_one", "markerXone"} {
		message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: " + text + "\r\n\r\n" + text)
		if _, err := Store(&message, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := StoreSMS("sender", "recipient", text, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := StoreWebhook("POST", "/capture", "", nil, []byte(text), "text/plain", ""); err != nil {
			t.Fatal(err)
		}
	}
	if items, total, err := Search("subject:marker_one", "", 0, 0, 10); err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("standalone email wildcard: count=%d err=%v", total, err)
	}
	if items, total, err := SearchSMS("marker_one", 0, 10); err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("standalone SMS wildcard: count=%d err=%v", total, err)
	}
	if items, total, err := SearchWebhooks("marker_one", 0, 10); err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("standalone webhook wildcard: count=%d err=%v", total, err)
	}
}
