package storage

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
)

func TestCaptureCursorOrdersEqualTimestampsAndRejectsOtherScopes(t *testing.T) {
	setup("capture_cursor_ties")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Cursor ties")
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
			t.Fatal("fixture environment unavailable")
		}
		environments = append(environments, envs[0].ID)
	}
	want := map[string][]string{"email": {}, "sms": {}, "webhook": {}}
	for _, env := range environments {
		for range 5 {
			message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: cursor-marker\r\n\r\ncursor-marker")
			email, err := StoreInEnvironment(ctx, env, &message, nil)
			if err != nil {
				t.Fatal(err)
			}
			sms, err := StoreSMSInEnvironment(ctx, env, "a", "b", "cursor-marker", "", "")
			if err != nil {
				t.Fatal(err)
			}
			hook, err := StoreWebhookInEnvironment(ctx, env, "POST", "/cursor-marker", "", nil, []byte("cursor-marker"), "text/plain", "")
			if err != nil {
				t.Fatal(err)
			}
			if env == environments[0] {
				want["email"] = append(want["email"], email)
				want["sms"] = append(want["sms"], sms)
				want["webhook"] = append(want["webhook"], hook)
			}
		}
	}
	for _, table := range []string{"mailbox", "sms_mailbox", "webhook_requests"} {
		if _, err := db.Exec(`UPDATE ` + tenant(table) + ` SET Created = 1700000000000`); err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []string{"email", "sms", "webhook"} {
		slices.Sort(want[kind])
		slices.Reverse(want[kind])
		for _, query := range []string{"", "cursor-marker"} {
			t.Run(kind+"/"+query, func(t *testing.T) {
				var ids []string
				cursor := ""
				for index := 0; index < 4; index++ {
					page, err := ListEnvironmentCapturePage(ctx, environments[0], kind, query, "UTC", cursor, 2)
					if err != nil {
						t.Fatal(err)
					}
					switch items := page.Messages.(type) {
					case []MessageSummary:
						for _, item := range items {
							ids = append(ids, item.ID)
						}
					case []SMSMessageSummary:
						for _, item := range items {
							ids = append(ids, item.ID)
						}
					case []WebhookRequestSummary:
						for _, item := range items {
							ids = append(ids, item.ID)
						}
					default:
						t.Fatal("unexpected page type")
					}
					if query != "" && (page.Total == nil || *page.Total != 5) {
						t.Fatal("search total changed with the cursor")
					}
					if cursor == "" && page.NextCursor != "" {
						for _, wrong := range []struct{ env, kind, query, timezone string }{
							{environments[1], kind, query, "UTC"},
							{environments[0], kind, "other", "UTC"},
							{environments[0], kind, query, "Asia/Riyadh"},
							{environments[0], "other", query, "UTC"},
						} {
							if _, err := ListEnvironmentCapturePage(ctx, wrong.env, wrong.kind, wrong.query, wrong.timezone, page.NextCursor, 2); !errors.Is(err, ErrInvalidCapturePage) {
								t.Fatal("a cursor was accepted for a different scope")
							}
						}
					}
					cursor = page.NextCursor
					if cursor == "" {
						break
					}
				}
				if !reflect.DeepEqual(ids, want[kind]) {
					t.Fatalf("unstable same-time order: got %v, want %v", ids, want[kind])
				}
			})
		}
	}
}
