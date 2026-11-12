package storage

import (
	"context"
	"errors"
	"testing"
)

func TestUnreadableEmailTagsFailWithoutPartialResults(t *testing.T) {
	setup("tag_read_integrity")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Tag integrity")
	if err != nil {
		t.Fatal(err)
	}
	var envs []string
	for _, name := range []string{"one", "two"} {
		project, err := CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		environments, err := ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(environments) != 1 {
			t.Fatalf("project environment: %v", err)
		}
		envs = append(envs, environments[0].ID)
	}
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: tag-integrity-marker\r\n\r\nSynthetic body")
	store := func(env, tag string) string {
		t.Helper()
		id, err := StoreInEnvironment(ctx, env, &message, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := SetMessageTags(id, []string{tag}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	bad := store(envs[0], "BrokenTag")
	store(envs[0], "GoodTag")
	other := store(envs[1], "OtherTag")
	var badTagID int
	if err := db.QueryRow(`SELECT ID FROM `+tenant("tags")+` WHERE Name = ?`, "BrokenTag").Scan(&badTagID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE `+tenant("tags")+` SET Name = NULL WHERE ID = ?`, badTagID); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := db.Exec(`UPDATE `+tenant("tags")+` SET Name = ? WHERE ID = ?`, "BrokenTag", badTagID); err != nil {
			t.Errorf("restore synthetic tag: %v", err)
		}
	}()
	if items, err := ListEnvironmentMessages(envs[0], 0, 0, 10); len(items) != 0 || !errors.Is(err, ErrUnreadableCapture) {
		t.Errorf("scoped list returned %d items and %v for unreadable tags", len(items), err)
	}
	if items, total, err := SearchEnvironmentMessages(envs[0], "tag-integrity-marker", "", 0, 0, 10); len(items) != 0 || total != 0 || !errors.Is(err, ErrUnreadableCapture) {
		t.Errorf("scoped search returned %d items, total %d and %v for unreadable tags", len(items), total, err)
	}
	if items, err := List(0, 0, 10); len(items) != 0 || !errors.Is(err, ErrUnreadableCapture) {
		t.Errorf("standalone list returned %d items and %v for unreadable tags", len(items), err)
	}
	if items, total, err := Search("tag-integrity-marker", "", 0, 0, 10); len(items) != 0 || total != 0 || !errors.Is(err, ErrUnreadableCapture) {
		t.Errorf("standalone search returned %d items, total %d and %v for unreadable tags", len(items), total, err)
	}
	if item, err := ReadMessage(bad); item != nil || !errors.Is(err, ErrUnreadableCapture) {
		t.Errorf("message detail returned data=%t and %v for unreadable tags", item != nil, err)
	}
	if item, err := GetMessage(bad); item != nil || !errors.Is(err, ErrUnreadableCapture) {
		t.Errorf("mark-read detail returned data=%t and %v for unreadable tags", item != nil, err)
	}
	var read int
	if err := db.QueryRow(`SELECT Read FROM `+tenant("mailbox")+` WHERE ID = ?`, bad).Scan(&read); err != nil || read != 0 {
		t.Errorf("failed detail changed read status: read=%d error=%v", read, err)
	}
	if _, err := SetMessageTags(bad, []string{"MustNotBeAdded"}); !errors.Is(err, ErrUnreadableCapture) {
		t.Errorf("tag update did not report unreadable existing tags: %v", err)
	}
	var added int
	if err := db.QueryRow(`SELECT COUNT(*) FROM `+tenant("tags")+` WHERE Name = ?`, "MustNotBeAdded").Scan(&added); err != nil || added != 0 {
		t.Errorf("failed tag update added a tag: count=%d error=%v", added, err)
	}
	if items, err := ListEnvironmentMessages(envs[1], 0, 0, 10); err != nil || len(items) != 1 || items[0].ID != other || len(items[0].Tags) != 1 || items[0].Tags[0] != "OtherTag" {
		t.Errorf("another environment was affected: items=%d error=%v", len(items), err)
	}
	if _, err := db.Exec(`UPDATE `+tenant("tags")+` SET Name = ? WHERE ID = ?`, "BrokenTag", badTagID); err != nil {
		t.Fatal(err)
	}
	if items, total, err := SearchEnvironmentMessages(envs[0], "tag-integrity-marker", "", 0, 0, 10); err != nil || total != 2 || len(items) != 2 {
		t.Errorf("repaired search returned %d items, total %d and %v", len(items), total, err)
	}
}

func TestOrphanedEmailTagFailsWithoutPartialResults(t *testing.T) {
	setup("orphaned_email_tag")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Orphaned tag")
	if err != nil {
		t.Fatal(err)
	}
	project, err := CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("project environment: %v", err)
	}
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: orphaned-tag-marker\r\n\r\nSynthetic body")
	id, err := StoreInEnvironment(ctx, envs[0].ID, &message, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SetMessageTags(id, []string{"ValidTag"}); err != nil {
		t.Fatal(err)
	}
	const missingTagID = 2147483647
	if _, err := db.Exec(`INSERT INTO `+tenant("message_tags")+` (ID, TagID) VALUES (?, ?)`, id, missingTagID); err != nil {
		t.Fatal(err)
	}
	if items, err := ListEnvironmentMessages(envs[0].ID, 0, 0, 10); len(items) != 0 || !errors.Is(err, ErrUnreadableCapture) {
		t.Errorf("list returned %d items and %v for an orphaned tag", len(items), err)
	}
	if items, total, err := SearchEnvironmentMessages(envs[0].ID, "orphaned-tag-marker", "", 0, 0, 10); len(items) != 0 || total != 0 || !errors.Is(err, ErrUnreadableCapture) {
		t.Errorf("search returned %d items, total %d and %v for an orphaned tag", len(items), total, err)
	}
	if item, err := ReadMessage(id); item != nil || !errors.Is(err, ErrUnreadableCapture) {
		t.Errorf("detail returned data=%t and %v for an orphaned tag", item != nil, err)
	}
	if _, err := db.Exec(`DELETE FROM `+tenant("message_tags")+` WHERE ID = ? AND TagID = ?`, id, missingTagID); err != nil {
		t.Fatal(err)
	}
	if item, err := ReadMessage(id); err != nil || item == nil || len(item.Tags) != 1 || item.Tags[0] != "ValidTag" {
		t.Errorf("repaired detail returned item=%t and %v", item != nil, err)
	}
}

func TestStandaloneUnreadableEmailTags(t *testing.T) {
	setup("standalone_tag_integrity")
	defer Close()
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: standalone-tag-marker\r\n\r\nSynthetic body")
	id, err := Store(&message, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SetMessageTags(id, []string{"SyntheticTag"}); err != nil {
		t.Fatal(err)
	}
	var tagID int
	if err := db.QueryRow(`SELECT ID FROM `+tenant("tags")+` WHERE Name = ?`, "SyntheticTag").Scan(&tagID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE `+tenant("tags")+` SET Name = NULL WHERE ID = ?`, tagID); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := db.Exec(`UPDATE `+tenant("tags")+` SET Name = ? WHERE ID = ?`, "SyntheticTag", tagID); err != nil {
			t.Errorf("restore synthetic tag: %v", err)
		}
	}()
	if items, err := List(0, 0, 10); len(items) != 0 || !errors.Is(err, ErrUnreadableCapture) {
		t.Errorf("standalone list returned %d items and %v", len(items), err)
	}
	if items, total, err := Search("standalone-tag-marker", "", 0, 0, 10); len(items) != 0 || total != 0 || !errors.Is(err, ErrUnreadableCapture) {
		t.Errorf("standalone search returned %d items, total %d and %v", len(items), total, err)
	}
	if item, err := GetMessage(id); item != nil || !errors.Is(err, ErrUnreadableCapture) {
		t.Errorf("standalone detail returned data=%t and %v", item != nil, err)
	}
	if _, err := db.Exec(`UPDATE `+tenant("tags")+` SET Name = ? WHERE ID = ?`, "SyntheticTag", tagID); err != nil {
		t.Fatal(err)
	}
	if item, err := ReadMessage(id); err != nil || item == nil || len(item.Tags) != 1 || item.Tags[0] != "SyntheticTag" {
		t.Errorf("repaired standalone detail returned item=%t and %v", item != nil, err)
	}
}
