package storage

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestCapturedTagBatchValidationAndAtomicity(t *testing.T) {
	setup("capture_tag_batch")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Synthetic capture tags")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	environments, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(environments) != 1 {
		t.Fatal("missing environment")
	}
	environment := environments[0].ID
	body := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	valid := EmailCapture{Body: body, Tags: []string{"Case", "case", "مرحبا / <tag>"}}
	for _, tags := range [][]string{{"duplicate", "duplicate"}, {"\n"}, {strings.Repeat("x", 1001)}, {strings.Repeat("😀", 1000), strings.Repeat("😁", 1000), strings.Repeat("😂", 1000), strings.Repeat("😃", 1000), "extra"}} {
		if _, err := StoreEmailCapturesInEnvironment(ctx, environment, []EmailCapture{valid, {Body: body, Tags: tags}}, nil); !errors.Is(err, ErrInvalidEmailTag) {
			t.Fatalf("invalid tag batch returned %v", err)
		}
		if messages, err := ListEnvironmentMessages(environment, 0, 0, 10); err != nil || len(messages) != 0 {
			t.Fatal("invalid tag batch left a partial capture")
		}
	}
	ids, err := StoreEmailCapturesInEnvironment(ctx, environment, []EmailCapture{valid, valid}, nil)
	if err != nil || len(ids) != 2 {
		t.Fatalf("valid tag batch failed: %v", err)
	}
	for _, id := range ids {
		message, err := ReadMessageContext(ctx, id)
		if err != nil || len(message.Tags) != len(valid.Tags) {
			t.Fatal("captured tags were lost")
		}
		for _, tag := range valid.Tags {
			if !slices.Contains(message.Tags, tag) {
				t.Fatal("captured tag changed")
			}
		}
	}
}

func TestLegacyBulkEditPreservesCapturedLiteralTags(t *testing.T) {
	setup("capture_tag_legacy_edit")
	defer Close()
	body := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: Synthetic\r\n\r\nBody")
	literal := "  مرحبا / <tag>  "
	long := strings.Repeat("ش", 1000)
	id, err := StoreStandaloneEmailCapture(EmailCapture{Body: body, Tags: []string{literal, long}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SetMessageTags(id, []string{literal, long, `Dirty! "Tag"`}); err != nil {
		t.Fatal(err)
	}
	message, err := GetMessage(id)
	if err != nil || len(message.Tags) != 3 || !slices.Contains(message.Tags, literal) || !slices.Contains(message.Tags, long) || !slices.Contains(message.Tags, "Dirty Tag") {
		t.Fatal("legacy edit changed captured literals or stopped normalizing newly entered tags")
	}
	if _, err := SetMessageTags(id, []string{long, "Dirty Tag"}); err != nil {
		t.Fatal(err)
	}
	message, err = GetMessage(id)
	if err != nil || len(message.Tags) != 2 || slices.Contains(message.Tags, literal) || !slices.Contains(message.Tags, long) {
		t.Fatal("legacy edit did not remove only the selected tag")
	}
}
