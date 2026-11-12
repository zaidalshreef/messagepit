package storage

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"testing"
)

func TestCorrelationPagesHandleTiesDeletionAndNewerCaptures(t *testing.T) {
	setup("correlation_pages")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Correlation pages")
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
	want := make(map[string]bool)
	for index := range 36 {
		var id, kind string
		switch index % 3 {
		case 0:
			kind = "messages"
			message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: Synthetic\r\nX-MessagePit-Correlation-ID: tied-run\r\n\r\nBody")
			id, err = StoreInEnvironment(ctx, environments[0], &message, nil)
		case 1:
			kind = "sms"
			id, err = StoreSMSInEnvironment(ctx, environments[0], "a", "b", "Synthetic", "", "tied-run")
		case 2:
			kind = "webhooks"
			id, err = StoreWebhookInEnvironment(ctx, environments[0], "POST", "/", "", map[string][]string{CorrelationHeader: {"tied-run"}}, []byte("body"), "text/plain", "")
		}
		if err != nil {
			t.Fatal(err)
		}
		want[kind+"/"+id] = true
	}
	otherID, err := StoreSMSInEnvironment(ctx, environments[1], "a", "b", "other project", "", "tied-run")
	if err != nil {
		t.Fatal(err)
	}
	const timestamp = int64(1_700_000_000_000)
	if _, err := db.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET Created = ?`, tenant("capture_correlations")), timestamp); err != nil {
		t.Fatal(err)
	}
	first, cursor, err := ListCorrelatedRecordsPage(ctx, environments[0], "tied-run", "", 7)
	if err != nil || len(first) != 7 || cursor == "" {
		t.Fatalf("first page: length=%d cursor=%t error=%v", len(first), cursor != "", err)
	}
	other, _, err := ListCorrelatedRecordsPage(ctx, environments[1], "tied-run", cursor, 7)
	if err != nil || len(other) != 1 || other[0].ID != otherID {
		t.Fatal("a cursor used with another environment exposed or lost its scoped record")
	}
	seen := make(map[string]bool)
	for _, record := range first {
		key := record.Kind + "/" + record.ID
		if !want[key] || seen[key] {
			t.Fatal("first page crossed scope or contained a duplicate")
		}
		seen[key] = true
	}
	last := first[len(first)-1]
	kind := last.Kind
	if kind == "messages" {
		kind = "email"
	} else if kind == "webhooks" {
		kind = "webhook"
	}
	if err := DeleteEnvironmentRecord(ctx, kind, last.ID, environments[0]); err != nil {
		t.Fatal(err)
	}
	newerID, err := StoreSMSInEnvironment(ctx, environments[0], "a", "b", "newer", "", "tied-run")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET Created = ? WHERE Kind = 'sms' AND RecordID = ?`, tenant("capture_correlations")), timestamp+1000, newerID); err != nil {
		t.Fatal(err)
	}
	for pageNumber := 0; cursor != "" && pageNumber < 10; pageNumber++ {
		page, next, err := ListCorrelatedRecordsPage(ctx, environments[0], "tied-run", cursor, 7)
		if err != nil || len(page) == 0 || len(page) > 7 || next == cursor {
			t.Fatalf("continuation page: length=%d error=%v", len(page), err)
		}
		for _, record := range page {
			key := record.Kind + "/" + record.ID
			if !want[key] || seen[key] {
				t.Fatal("page included a duplicate, newer record or another environment's record")
			}
			seen[key] = true
		}
		cursor = next
	}
	if cursor != "" || len(seen) != len(want) {
		t.Fatalf("continuation saw %d of %d original records", len(seen), len(want))
	}
	empty, next, err := ListCorrelatedRecordsPage(ctx, environments[0], "missing", "", 7)
	if err != nil || len(empty) != 0 || next != "" {
		t.Fatal("empty correlation page was not empty")
	}
}

func TestCorrelationPageRejectsInvalidCursors(t *testing.T) {
	setup("correlation_page_invalid")
	defer Close()
	encoded := func(value string) string { return base64.RawURLEncoding.EncodeToString([]byte(value)) }
	for _, cursor := range []string{"!", encoded("1:sms:id") + "\n", encoded("missing-fields"), encoded("x:email:id"), encoded("1:unknown:id"), encoded("1:email:"), encoded("1:sms:bad id")} {
		if _, _, err := ListCorrelatedRecordsPage(context.Background(), "env", "flow", cursor, 10); !errors.Is(err, ErrInvalidCorrelationPage) {
			t.Errorf("invalid cursor was accepted: %q", cursor)
		}
	}
	for _, limit := range []int{0, 101} {
		if _, _, err := ListCorrelatedRecordsPage(context.Background(), "env", "flow", "", limit); !errors.Is(err, ErrInvalidCorrelationPage) {
			t.Errorf("invalid limit was accepted: %d", limit)
		}
	}
}
