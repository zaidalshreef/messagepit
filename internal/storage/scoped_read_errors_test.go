package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/sirupsen/logrus"
)

type synchronizedReadLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *synchronizedReadLog) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *synchronizedReadLog) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestScopedListsAndSearchRejectUnreadableRows(t *testing.T) {
	for _, tc := range []struct {
		name, table, column, bad string
	}{
		{"email_read", "mailbox", "Read", "sensitive-synthetic-value"},
		{"email_metadata", "mailbox", "Metadata", `["sensitive-synthetic-value"]`},
		{"sms", "sms_mailbox", "Read", "sensitive-synthetic-value"},
		{"webhook", "webhook_requests", "Read", "sensitive-synthetic-value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup("unreadable_" + tc.name)
			defer Close()
			var logs synchronizedReadLog
			log := logger.Log()
			previousLevel, previousOutput := log.GetLevel(), log.Out
			log.SetOutput(&logs)
			log.SetLevel(logrus.WarnLevel)
			defer func() { log.SetLevel(previousLevel); log.SetOutput(previousOutput) }()
			ctx := context.Background()
			group, err := CreateGroup(ctx, "Synthetic search")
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
					t.Fatalf("default environment: %v", err)
				}
				envs = append(envs, environments[0].ID)
			}
			store := func(env string) string {
				t.Helper()
				var id string
				var err error
				switch tc.table {
				case "mailbox":
					message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: shared-marker\r\n\r\nshared-marker\r\n")
					id, err = StoreInEnvironment(ctx, env, &message, nil)
				case "sms_mailbox":
					id, err = StoreSMSInEnvironment(ctx, env, "a", "b", "shared-marker", "", "")
				case "webhook_requests":
					id, err = StoreWebhookInEnvironment(ctx, env, "POST", "/shared-marker", "", nil, []byte("shared-marker"), "text/plain", "")
				}
				if err != nil {
					t.Fatal(err)
				}
				return id
			}
			bad, good, other := store(envs[0]), store(envs[0]), store(envs[1])
			var original any
			if err := db.QueryRow(fmt.Sprintf(`SELECT %s FROM %s WHERE ID = ?`, tc.column, tenant(tc.table)), bad).Scan(&original); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET %s = ?, Created = 1 WHERE ID = ?`, tenant(tc.table), tc.column), tc.bad, bad); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET Created = 2 WHERE ID = ?`, tenant(tc.table)), good); err != nil {
				t.Fatal(err)
			}
			list := func(env string) ([]string, error) {
				var ids []string
				switch tc.table {
				case "mailbox":
					items, err := ListEnvironmentMessages(env, 0, 0, 10)
					for _, item := range items {
						ids = append(ids, item.ID)
					}
					return ids, err
				case "sms_mailbox":
					items, err := ListEnvironmentSMS(env, 0, 10)
					for _, item := range items {
						ids = append(ids, item.ID)
					}
					return ids, err
				default:
					items, err := ListEnvironmentWebhooks(env, 0, 10)
					for _, item := range items {
						ids = append(ids, item.ID)
					}
					return ids, err
				}
			}
			search := func(env string) ([]string, int, error) {
				var ids []string
				switch tc.table {
				case "mailbox":
					items, count, err := SearchEnvironmentMessages(env, "subject:shared-marker", "", 0, 0, 10)
					for _, item := range items {
						ids = append(ids, item.ID)
					}
					return ids, count, err
				case "sms_mailbox":
					items, count, err := SearchEnvironmentSMS(env, "shared-marker", 0, 10)
					for _, item := range items {
						ids = append(ids, item.ID)
					}
					return ids, count, err
				default:
					items, count, err := SearchEnvironmentWebhooks(env, "shared-marker", 0, 10)
					for _, item := range items {
						ids = append(ids, item.ID)
					}
					return ids, count, err
				}
			}
			if ids, err := list(envs[0]); !errors.Is(err, ErrUnreadableCapture) || len(ids) != 0 || strings.Contains(err.Error(), "sensitive-synthetic-value") {
				t.Errorf("unreadable list should fail without partial data or stored values: ids=%d error=%v", len(ids), err)
			}
			if ids, count, err := search(envs[0]); !errors.Is(err, ErrUnreadableCapture) || len(ids) != 0 || count != 0 || strings.Contains(err.Error(), "sensitive-synthetic-value") {
				t.Errorf("unreadable search should fail without partial data or stored values: ids=%d count=%d error=%v", len(ids), count, err)
			}
			if strings.Contains(logs.String(), "sensitive-synthetic-value") || !strings.Contains(logs.String(), "unable to decode stored") {
				t.Error("unreadable-row logs omitted diagnostics or exposed stored values")
			}
			if ids, err := list(envs[1]); err != nil || len(ids) != 1 || ids[0] != other {
				t.Errorf("another environment's list was affected: ids=%v error=%v", ids, err)
			}
			if ids, count, err := search(envs[1]); err != nil || count != 1 || len(ids) != 1 || ids[0] != other {
				t.Errorf("another environment's search was affected: ids=%v count=%d error=%v", ids, count, err)
			}
			if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET %s = ? WHERE ID = ?`, tenant(tc.table), tc.column), original, bad); err != nil {
				t.Fatal(err)
			}
			if ids, err := list(envs[0]); err != nil || len(ids) != 2 {
				t.Errorf("repaired list: count=%d error=%v", len(ids), err)
			}
			if ids, count, err := search(envs[0]); err != nil || len(ids) != 2 || count != 2 {
				t.Errorf("repaired search: count=%d returned=%d error=%v", count, len(ids), err)
			}
		})
	}
}

func TestStandaloneListsAndSearchRejectUnreadableRows(t *testing.T) {
	for _, tc := range []struct {
		name, table, column, bad string
	}{
		{"email_read", "mailbox", "Read", "sensitive-synthetic-value"},
		{"email_metadata", "mailbox", "Metadata", `["sensitive-synthetic-value"]`},
		{"sms", "sms_mailbox", "Read", "sensitive-synthetic-value"},
		{"webhook", "webhook_requests", "Read", "sensitive-synthetic-value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup("standalone_unreadable_" + tc.name)
			defer Close()
			if err := DeleteAllSMS(); err != nil {
				t.Fatal(err)
			}
			if err := DeleteAllWebhooks(); err != nil {
				t.Fatal(err)
			}
			var id string
			var err error
			switch tc.table {
			case "mailbox":
				message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: shared-marker\r\n\r\nshared-marker\r\n")
				id, err = Store(&message, nil)
			case "sms_mailbox":
				id, err = StoreSMS("a", "b", "shared-marker", "")
			case "webhook_requests":
				id, err = StoreWebhook("POST", "/shared-marker", "", nil, []byte("shared-marker"), "text/plain", "")
			}
			if err != nil {
				t.Fatal(err)
			}
			var original any
			if err := db.QueryRow(fmt.Sprintf(`SELECT %s FROM %s WHERE ID = ?`, tc.column, tenant(tc.table)), id).Scan(&original); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET %s = ? WHERE ID = ?`, tenant(tc.table), tc.column), tc.bad, id); err != nil {
				t.Fatal(err)
			}
			read := func() (int, error, int, int, error) {
				switch tc.table {
				case "mailbox":
					listed, listErr := List(0, 0, 10)
					found, count, searchErr := Search("subject:shared-marker", "", 0, 0, 10)
					return len(listed), listErr, len(found), count, searchErr
				case "sms_mailbox":
					listed, listErr := ListSMS(0, 10)
					found, count, searchErr := SearchSMS("shared-marker", 0, 10)
					return len(listed), listErr, len(found), count, searchErr
				default:
					listed, listErr := ListWebhooks(0, 10)
					found, count, searchErr := SearchWebhooks("shared-marker", 0, 10)
					return len(listed), listErr, len(found), count, searchErr
				}
			}
			listed, listErr, found, count, searchErr := read()
			if listed != 0 || found != 0 || count != 0 || !errors.Is(listErr, ErrUnreadableCapture) || !errors.Is(searchErr, ErrUnreadableCapture) {
				t.Errorf("unreadable standalone result: listed=%d found=%d count=%d list error=%v search error=%v", listed, found, count, listErr, searchErr)
			}
			if strings.Contains(fmt.Sprint(listErr, searchErr), "sensitive-synthetic-value") {
				t.Error("standalone error exposed a stored value")
			}
			if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET %s = ? WHERE ID = ?`, tenant(tc.table), tc.column), original, id); err != nil {
				t.Fatal(err)
			}
			listed, listErr, found, count, searchErr = read()
			if listed != 1 || found != 1 || count != 1 || listErr != nil || searchErr != nil {
				t.Errorf("repaired standalone result: listed=%d found=%d count=%d list error=%v search error=%v", listed, found, count, listErr, searchErr)
			}
		})
	}
}
