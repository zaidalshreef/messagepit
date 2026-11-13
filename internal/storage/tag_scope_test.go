package storage

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestEmailTagScopesPreserveLegacyIsolation(t *testing.T) {
	setup("tag_scope_isolation")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Synthetic tag scope")
	if err != nil {
		t.Fatal(err)
	}
	var environments []string
	for _, name := range []string{"First", "Second"} {
		project, err := CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		envs, err := ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatal("missing environment")
		}
		environments = append(environments, envs[0].ID)
	}
	body := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic scope\r\n\r\nBody")
	legacy, err := Store(&body, nil)
	if err != nil {
		t.Fatal(err)
	}
	first, err := StoreInEnvironment(ctx, environments[0], &body, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := StoreInEnvironment(ctx, environments[1], &body, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{legacy, first, second} {
		if _, err := SetMessageTags(id, []string{"Common"}); err != nil {
			t.Fatal(err)
		}
	}
	var distinct int
	if err := db.QueryRow(`SELECT count(DISTINCT TagID) FROM `+tenant("message_tags")+` WHERE ID IN (?, ?, ?)`, legacy, first, second).Scan(&distinct); err != nil || distinct != 3 {
		t.Fatal("equal tag names share an identity across environments")
	}
	if tags := GetAllTags(); !reflect.DeepEqual(tags, []string{"Common"}) {
		t.Fatalf("legacy tag list changed: %v", tags)
	}
	if err := RenameTag("Common", "Legacy renamed"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{first, second} {
		if tags := mustMessageTags(t, id); !reflect.DeepEqual(tags, []string{"Common"}) {
			t.Fatal("legacy rename changed another environment")
		}
	}
	if err := DeleteTag("Legacy renamed"); err != nil {
		t.Fatal(err)
	}
	if tags := mustMessageTags(t, legacy); len(tags) != 0 {
		t.Fatal("legacy tag was not removed")
	}
	if tags := mustMessageTags(t, first); !reflect.DeepEqual(tags, []string{"Common"}) {
		t.Fatal("legacy deletion changed another environment")
	}
	var foreignTagID int
	if err := db.QueryRow(`SELECT TagID FROM `+tenant("message_tags")+` WHERE ID = ?`, second).Scan(&foreignTagID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE `+tenant("message_tags")+` SET TagID = ? WHERE ID = ?`, foreignTagID, first); err != nil {
		t.Fatal(err)
	}
	if items, err := ListEnvironmentMessages(environments[0], 0, 0, 10); len(items) != 0 || !errors.Is(err, ErrUnreadableCapture) {
		t.Fatal("cross-scope tag link was exposed")
	}
	if items, err := ListEnvironmentMessages(environments[1], 0, 0, 10); err != nil || len(items) != 1 || !reflect.DeepEqual(items[0].Tags, []string{"Common"}) {
		t.Fatal("another environment was affected")
	}
}
