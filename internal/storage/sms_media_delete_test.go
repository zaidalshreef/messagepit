package storage

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/scopedevents"
)

func TestSMSMediaOrdinalsValidation(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		count     int
		want      []int
		valid     bool
	}{
		{"legacy", "", 3, []int{0, 1, 2}, true},
		{"preserved", "[0,2,9]", 3, []int{0, 2, 9}, true},
		{"empty", "[]", 0, []int{}, true},
		{"null", "null", 0, nil, false},
		{"null member", "[null]", 1, nil, false},
		{"embedded null", "[null,1]", 2, nil, false},
		{"misaligned", "[]", 1, nil, false},
		{"duplicates", "[1,1]", 2, nil, false},
		{"unsorted", "[3,2]", 2, nil, false},
		{"negative", "[-1]", 1, nil, false},
		{"too large", "[10]", 1, nil, false},
		{"fraction", "[1.0]", 1, nil, false},
		{"bad json", "synthetic-private", 1, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeSMSMediaOrdinals(tc.raw, tc.count)
			if tc.valid && (err != nil || !reflect.DeepEqual(got, tc.want)) {
				t.Fatalf("valid ordinal mapping rejected: %v", err)
			}
			if !tc.valid && (!errors.Is(err, ErrUnreadableCapture) || strings.Contains(err.Error(), "synthetic-private")) {
				t.Fatal("invalid ordinal mapping accepted or exposed")
			}
		})
	}
}

func TestDeleteTwilioSMSMediaScoped(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "delete-media.db"))
	config.LocalAuth, config.OpenWorkspace = true, false
	setup("delete_media")
	defer Close()
	ctx := context.Background()
	group, err := CreateGroup(ctx, "Synthetic media deletion")
	if err != nil {
		t.Fatal(err)
	}
	var environments []string
	for _, name := range []string{"One", "Other"} {
		project, err := CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		envs, err := ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(envs) != 1 {
			t.Fatal("environment unavailable")
		}
		environments = append(environments, envs[0].ID)
	}
	writer, _, err := IssueServiceToken(ctx, environments[0], "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := IssueServiceToken(ctx, environments[1], "other", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	viewer, _, err := IssueServiceToken(ctx, environments[0], "viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	links := []string{"https://media.example.test/first", "https://media.example.test/deleted?token=synthetic-private", "https://media.example.test/first"}
	id, err := StoreServiceSMS(ctx, writer, "from", "to", "body", "account", "", false, links...)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := GetSMS(id)
	if err != nil || !reflect.DeepEqual(snapshot.MediaOrdinals, []int{0, 1, 2}) {
		t.Fatal("legacy ordinals missing")
	}
	for _, tc := range []struct {
		name    string
		token   ServiceToken
		account string
	}{
		{"other environment", other, "account"}, {"viewer", viewer, "account"}, {"wrong account", writer, "wrong"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := DeleteTwilioSMSMedia(ctx, tc.token, tc.account, snapshot, 1, 1); !errors.Is(err, ErrRecordNotFound) {
				t.Fatalf("unauthorized deletion: %v", err)
			}
		})
	}
	updates, stop, err := scopedevents.Subscribe(environments[0])
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	captures, stopCaptures, err := scopedevents.SubscribeCaptures(environments[0])
	if err != nil {
		t.Fatal(err)
	}
	defer stopCaptures()
	if err := DeleteTwilioSMSMedia(ctx, writer, "account", snapshot, 1, 1); err != nil {
		t.Fatal(err)
	}
	select {
	case <-updates:
	default:
		t.Fatal("environment was not notified")
	}
	select {
	case <-captures:
		t.Fatal("deletion emitted a capture notification")
	default:
	}
	if err := DeleteTwilioSMSMedia(ctx, writer, "account", snapshot, 0, 1); !errors.Is(err, ErrSMSMediaConflict) {
		t.Fatalf("stale snapshot accepted: %v", err)
	}
	message, err := GetSMS(id)
	if err != nil || !reflect.DeepEqual(message.MediaURLs, []string{links[0], links[2]}) || !reflect.DeepEqual(message.MediaOrdinals, []int{0, 2}) || message.OriginalSegments != 1 {
		t.Fatal("deleted reference or stable ordinals incorrect")
	}
	var raw string
	if err := db.QueryRow(`SELECT MediaURLs FROM delete_media_sms_mailbox WHERE ID = ?`, id).Scan(&raw); err != nil || strings.Contains(raw, "synthetic-private") {
		t.Fatal("deleted private reference remained in capture")
	}
	list, err := ListEnvironmentSMS(environments[0], 0, 10)
	if err != nil || len(list) != 1 || list[0].MediaCount != 2 {
		t.Fatal("list count differs after deletion")
	}
	found, total, err := SearchEnvironmentSMS(environments[0], "body", 0, 10)
	if err != nil || total != 1 || len(found) != 1 || found[0].MediaCount != 2 {
		t.Fatal("search count differs after deletion")
	}
	page, err := ListTwilioSMSPage(ctx, environments[0], "account", "", "", "", "", nil, 10)
	if err != nil || len(page.Messages) != 1 || !reflect.DeepEqual(page.Messages[0].MediaOrdinals, []int{0, 2}) {
		t.Fatal("client list lost stable ordinals")
	}
	if _, err := db.Exec(`UPDATE delete_media_sms_mailbox SET MediaOrdinals = '[]' WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := GetSMS(id); !errors.Is(err, ErrUnreadableCapture) {
		t.Fatal("detail accepted misaligned ordinals")
	}
	if _, err := ListEnvironmentSMS(environments[0], 0, 10); !errors.Is(err, ErrUnreadableCapture) {
		t.Fatal("inbox accepted misaligned ordinals")
	}
	if _, err := ListTwilioSMSPage(ctx, environments[0], "account", "", "", "", "", nil, 10); !errors.Is(err, ErrUnreadableCapture) {
		t.Fatal("client list accepted misaligned ordinals")
	}
	if _, err := db.Exec(`UPDATE delete_media_sms_mailbox SET MediaOrdinals = '[0,2]' WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE delete_media_sms_mailbox SET Body = 'changed' WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	if err := DeleteTwilioSMSMedia(ctx, writer, "account", message, 2, 1); !errors.Is(err, ErrSMSMediaConflict) {
		t.Fatal("stale segment input was accepted")
	}
	if _, err := db.Exec(`UPDATE delete_media_sms_mailbox SET Body = 'body' WHERE ID = ?`, id); err != nil {
		t.Fatal(err)
	}
	Close()
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	message, err = GetSMS(id)
	if err != nil || !reflect.DeepEqual(message.MediaOrdinals, []int{0, 2}) {
		t.Fatal("ordinals not persisted after reopening")
	}
	if err := DeleteTwilioSMSMedia(ctx, writer, "account", message, 2, 1); err != nil {
		t.Fatal(err)
	}
	message, err = GetSMS(id)
	if err != nil || !reflect.DeepEqual(message.MediaOrdinals, []int{0}) {
		t.Fatal("second deletion changed remaining ID")
	}
	if err := RevokeServiceToken(ctx, environments[0], writer.ID); err != nil {
		t.Fatal(err)
	}
	if err := DeleteTwilioSMSMedia(ctx, writer, "account", message, 0, 1); !errors.Is(err, ErrRecordNotFound) {
		t.Fatal("revoked writer deleted media")
	}
}

func TestDeleteTwilioSMSMediaWaitsForInboundCallback(t *testing.T) {
	ctx, input, job := simulatedInboundFixture(t)
	input.MediaURLs = []string{"https://example.test/one", "https://example.test/two"}
	values, _ := url.ParseQuery(job.Events[0].Body)
	values.Set("NumMedia", "2")
	for i, contentType := range []string{"image/jpeg", "audio/mpeg"} {
		values.Set(fmt.Sprintf("MediaUrl%d", i), input.MediaURLs[i])
		values.Set(fmt.Sprintf("MediaContentType%d", i), contentType)
	}
	job.Events[0].Body = values.Encode()
	if err := StoreSimulatedInboundSMS(ctx, LegacyEnvironmentID, input, job); err != nil {
		t.Fatal(err)
	}
	snapshot, err := GetSMS(input.ID)
	if err != nil {
		t.Fatal(err)
	}
	token := ServiceToken{EnvironmentID: LegacyEnvironmentID}
	if err := DeleteTwilioSMSMedia(ctx, token, input.AccountSID, snapshot, 0, 1); !errors.Is(err, ErrSMSMediaConflict) {
		t.Fatalf("pending callback did not block deletion: %v", err)
	}
	// A SQLite database can retain an inbound capture after switching modes.
	config.OpenWorkspace = false
	err = DeleteTwilioSMSMedia(ctx, ServiceToken{}, input.AccountSID, snapshot, 0, 1)
	config.OpenWorkspace = true
	if !errors.Is(err, ErrSMSMediaConflict) {
		t.Fatalf("standalone caller bypassed the inbound callback guard: %v", err)
	}
	claimed, err := ClaimSMSCallbackJob(ctx, input.ID, time.Now().Add(time.Second))
	if err != nil || claimed == nil {
		t.Fatal("unable to claim inbound callback")
	}
	if err := DeleteTwilioSMSMedia(ctx, token, input.AccountSID, snapshot, 0, 1); !errors.Is(err, ErrSMSMediaConflict) {
		t.Fatal("in-flight callback did not block deletion")
	}
	if err := MarkSMSCallbackRunning(ctx, claimed); err != nil {
		t.Fatal(err)
	}
	if done, err := RecordSMSCallbackAttempt(ctx, claimed, SMSCallbackAttempt{Status: "received", Attempt: 1, Outcome: CallbackAccepted, HTTPStatus: 204}, false, time.Now()); err != nil || !done {
		t.Fatal("callback could not finish")
	}
	if err := DeleteTwilioSMSMedia(ctx, token, input.AccountSID, snapshot, 0, 1); err != nil {
		t.Fatal(err)
	}
	got, err := GetSMS(input.ID)
	if err != nil || !reflect.DeepEqual(got.MediaURLs, []string{input.MediaURLs[1]}) || !reflect.DeepEqual(got.MediaOrdinals, []int{1}) || !reflect.DeepEqual(got.DeclaredMediaContentTypes, []string{"audio/mpeg"}) {
		t.Fatal("incoming media or declared type was not updated together")
	}
}

func TestDeleteTwilioSMSMediaStandalone(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "standalone-media.db"))
	config.LocalAuth, config.OpenWorkspace = false, false
	setup("")
	defer Close()
	ctx := context.Background()
	id, err := StoreSMS("from", "to", "body", "account", "https://example.test/one", "https://example.test/two")
	if err != nil {
		t.Fatal(err)
	}
	for _, ordinal := range []int{0, 1} {
		snapshot, err := GetSMS(id)
		if err != nil {
			t.Fatal(err)
		}
		if err := DeleteTwilioSMSMedia(ctx, ServiceToken{}, "account", snapshot, ordinal, 1); err != nil {
			t.Fatal(err)
		}
	}
	message, err := GetSMS(id)
	if err != nil || len(message.MediaURLs) != 0 || len(message.MediaOrdinals) != 0 || message.OriginalSegments != 1 {
		t.Fatal("standalone did not retain empty media and segment count")
	}
	if err := DeleteTwilioSMSMedia(ctx, ServiceToken{}, "account", message, 1, 1); !errors.Is(err, ErrRecordNotFound) {
		t.Fatal("removed media was still addressable")
	}
}

func TestDeleteTwilioSMSMediaConcurrentSnapshot(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "concurrent-media.db"))
	config.LocalAuth, config.OpenWorkspace = false, false
	setup("")
	defer Close()
	ctx := context.Background()
	id, err := StoreSMS("from", "to", "body", "account", "https://example.test/one", "https://example.test/two")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := GetSMS(id)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for _, ordinal := range []int{0, 1} {
		workers.Add(1)
		go func(ordinal int) {
			defer workers.Done()
			<-start
			results <- DeleteTwilioSMSMedia(ctx, ServiceToken{}, "account", snapshot, ordinal, 1)
		}(ordinal)
	}
	close(start)
	workers.Wait()
	close(results)
	var succeeded, conflicted int
	for err := range results {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, ErrSMSMediaConflict):
			conflicted++
		default:
			t.Fatalf("unexpected concurrent outcome: %v", err)
		}
	}
	if succeeded != 1 || conflicted != 1 {
		t.Fatal("stale concurrent snapshot did not conflict")
	}
	got, err := GetSMS(id)
	if err != nil || len(got.MediaURLs) != 1 || len(got.MediaOrdinals) != 1 {
		t.Fatal("concurrent removal lost or corrupted a reference")
	}
}

func checkSMSMediaOrdinalMigrationRollback(t *testing.T, prefix, id string, original []string) {
	t.Helper()
	for _, query := range []string{
		fmt.Sprintf(`ALTER TABLE %ssms_mailbox DROP COLUMN MediaOrdinals`, prefix),
		fmt.Sprintf(`DELETE FROM %sschemas WHERE Version = '4.47.0'`, prefix),
		fmt.Sprintf(`CREATE TRIGGER %sreject_media_ordinal_marker BEFORE INSERT ON %sschemas WHEN NEW.Version = '4.47.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`, prefix, prefix),
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("migration accepted the rejected marker")
	}
	var columns, markers int
	if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM pragma_table_info('%ssms_mailbox') WHERE name = 'MediaOrdinals'`, prefix)).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %sschemas WHERE Version = '4.47.0'`, prefix)).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if columns != 0 || markers != 0 {
		t.Fatal("failed migration left a column or marker")
	}
	if _, err := db.Exec(fmt.Sprintf(`DROP TRIGGER %sreject_media_ordinal_marker`, prefix)); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("migration failed to recover: %v", err)
	}
	message, err := GetSMS(id)
	if err != nil || !reflect.DeepEqual(message.MediaURLs, original) || !reflect.DeepEqual(message.MediaOrdinals, []int{0, 1}) {
		t.Fatal("legacy capture changed during migration")
	}
}

func TestSMSMediaOrdinalMigrationRollback(t *testing.T) {
	oldDB, oldTenant, oldLocal, oldOpen, oldMax := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldDB, oldTenant, oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "media-migration.db"))
	config.LocalAuth, config.OpenWorkspace = false, false
	setup("")
	defer Close()
	links := []string{"https://example.test/one", "https://example.test/two"}
	id, err := StoreSMS("from", "to", "body", "account", links...)
	if err != nil {
		t.Fatal(err)
	}
	checkSMSMediaOrdinalMigrationRollback(t, "", id, links)
}
