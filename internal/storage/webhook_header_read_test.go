package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
)

func TestReadWebhookHeadersIsBoundedAndIndependentOfBody(t *testing.T) {
	setup("webhook_header_read")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Header read")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("fixture environment missing")
	}
	headers := map[string][]string{"X-Test": {"مرحبا"}}
	id, err := StoreWebhookInEnvironment(ctx, envs[0].ID, "POST", "/", "", headers, []byte("synthetic body"), "text/plain", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE `+tenant("webhook_requests")+` SET BodySize = 0 WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	want, err := json.Marshal(headers)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadWebhookHeadersJSONContext(ctx, id, len(want))
	if err != nil || string(got) != string(want) {
		t.Fatal("header-only read failed at its byte limit")
	}
	if got, err := ReadWebhookHeadersJSONContext(ctx, id, len(want)-1); !errors.Is(err, ErrWebhookHeadersTooLarge) || len(got) != 0 {
		t.Fatal("oversized headers were returned")
	}
	if _, err := ReadWebhookHeadersJSONContext(ctx, "missing", len(want)); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("missing record was not reported")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if got, err := ReadWebhookHeadersJSONContext(canceled, id, len(want)); !errors.Is(err, context.Canceled) || len(got) != 0 {
		t.Fatal("canceled read returned headers")
	}
	const authority = "example.test:8080"
	if _, err := db.Exec(`UPDATE `+tenant("webhook_requests")+` SET Authority = ? WHERE ID = ?`, authority, id); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadWebhookAuthorityContext(ctx, id, len(authority)); err != nil || got != authority {
		t.Fatal("authority read failed at its byte limit")
	}
	if got, err := ReadWebhookAuthorityContext(ctx, id, len(authority)-1); !errors.Is(err, ErrWebhookHeadersTooLarge) || got != "" {
		t.Fatal("oversized authority was returned")
	}
	if _, err := ReadWebhookAuthorityContext(ctx, "missing", len(authority)); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("missing authority record was not reported")
	}
	if got, err := ReadWebhookAuthorityContext(canceled, id, len(authority)); !errors.Is(err, context.Canceled) || got != "" {
		t.Fatal("canceled read returned authority")
	}
}
