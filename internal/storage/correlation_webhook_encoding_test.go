package storage

import (
	"context"
	"encoding/json"
	"testing"
)

func TestCorrelationTimelineReportsWebhookSnippetEncoding(t *testing.T) {
	setup("timeline_encoding")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Timeline encoding")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("synthetic project has no environment")
	}
	headers := map[string][]string{CorrelationHeader: {"synthetic-run"}}
	for _, body := range [][]byte{{0xff, 0x00, 0x80}, []byte("مرحبا")} {
		if _, err := StoreWebhookInEnvironment(ctx, envs[0].ID, "POST", "/synthetic", "", headers, body, "application/octet-stream", ""); err != nil {
			t.Fatal(err)
		}
	}
	items, total, err := ListCorrelationTimeline(ctx, envs[0].ID, "synthetic-run", 0, 10)
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("timeline count=%d, error=%v", total, err)
	}
	var encoded []struct {
		Snippet       string `json:"snippet"`
		SnippetIsUTF8 *bool  `json:"snippet_is_utf8"`
	}
	data, err := json.Marshal(items)
	if err != nil || json.Unmarshal(data, &encoded) != nil {
		t.Fatal("timeline could not be encoded")
	}
	valid, invalid := 0, 0
	for _, item := range encoded {
		if item.SnippetIsUTF8 == nil {
			t.Fatal("timeline omitted snippet encoding")
		}
		if *item.SnippetIsUTF8 {
			valid++
		} else {
			invalid++
		}
	}
	if valid != 1 || invalid != 1 {
		t.Fatalf("timeline encoding states: valid=%d invalid=%d", valid, invalid)
	}
}
