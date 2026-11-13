package storage

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/coreydaley/messagepit/config"
)

func TestSMSCallbackReportIsScopedAndRemovedWithCapture(t *testing.T) {
	for _, tenantID := range []string{"", "team"} {
		t.Run("tenant-"+tenantID, func(t *testing.T) {
			setup(tenantID)
			defer Close()
			ctx := context.Background()
			group, err := CreateGroup(ctx, "Other callback group")
			if err != nil {
				t.Fatal(err)
			}
			project, err := CreateProject(ctx, group.ID, "Other callback project")
			if err != nil {
				t.Fatal(err)
			}
			envs, err := ListProjectEnvironments(ctx, project.ID)
			if err != nil || len(envs) != 1 {
				t.Fatalf("other environment: %v", err)
			}
			id, err := StoreSMSWithCallbackInEnvironment(ctx, LegacyEnvironmentID, "sender", "recipient", "synthetic body", "account", "")
			if err != nil {
				t.Fatal(err)
			}
			report, err := ReadSMSCallbackReport(ctx, LegacyEnvironmentID, id)
			if err != nil || report == nil || report.State != CallbackPending || len(report.Attempts) != 0 || report.UpdatedAt == nil {
				t.Fatalf("initial report: %+v, %v", report, err)
			}
			attempts := []SMSCallbackAttempt{{Status: "queued", Attempt: 1, Outcome: CallbackAccepted, HTTPStatus: 204}}
			if err := UpdateSMSCallbackReport(ctx, LegacyEnvironmentID, id, CallbackRunning, attempts); err != nil {
				t.Fatal(err)
			}
			report, err = ReadSMSCallbackReport(ctx, LegacyEnvironmentID, id)
			if err != nil || report.State != CallbackRunning || !reflect.DeepEqual(report.Attempts, attempts) {
				t.Fatalf("updated report: %+v, %v", report, err)
			}
			other, err := ReadSMSCallbackReport(ctx, envs[0].ID, id)
			if err != nil || other != nil {
				t.Fatalf("other environment read report: %+v, %v", other, err)
			}
			if err := UpdateSMSCallbackReport(ctx, envs[0].ID, id, CallbackCompleted, attempts); !errors.Is(err, ErrRecordNotFound) {
				t.Fatalf("other environment updated report: %v", err)
			}
			if err := DeleteEnvironmentRecord(ctx, "sms", id, LegacyEnvironmentID); err != nil {
				t.Fatal(err)
			}
			if err := UpdateSMSCallbackReport(ctx, LegacyEnvironmentID, id, CallbackCompleted, attempts); !errors.Is(err, ErrRecordNotFound) {
				t.Fatalf("deleted capture report was recreated: %v", err)
			}
			var count int
			if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tenant("sms_callback_reports")).Scan(&count); err != nil || count != 0 {
				t.Fatalf("report remained after deletion: %d, %v", count, err)
			}
		})
	}
}

func TestSMSCallbackReportCreationRollsBackWithCapture(t *testing.T) {
	setup("")
	defer Close()
	if _, err := db.Exec(`CREATE TRIGGER reject_test_callback BEFORE INSERT ON sms_callback_reports BEGIN SELECT RAISE(ABORT, 'synthetic'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreSMSWithCallbackInEnvironment(context.Background(), LegacyEnvironmentID, "a", "b", "synthetic", "", ""); err == nil {
		t.Fatal("capture succeeded despite report creation failure")
	}
	stats, err := GetSMSMailboxStats()
	if err != nil || stats.Total != 0 {
		t.Fatalf("partial SMS capture: %+v, %v", stats, err)
	}
}

func TestSMSCallbackReportsAreRemovedByBulkDeletion(t *testing.T) {
	setup("")
	defer Close()
	ctx := context.Background()
	for range 2 {
		if _, err := StoreSMSWithCallbackInEnvironment(ctx, LegacyEnvironmentID, "a", "b", "synthetic", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := DeleteAllSMS(); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sms_callback_reports`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("bulk deletion left %d reports: %v", count, err)
	}
}

func TestSMSCallbackReportUpdateCannotResurrectConcurrentDeletion(t *testing.T) {
	setup("")
	defer Close()
	ctx := context.Background()
	attempts := []SMSCallbackAttempt{{Status: "queued", Attempt: 1, Outcome: CallbackAccepted, HTTPStatus: 204}}
	for range 10 {
		id, err := StoreSMSWithCallbackInEnvironment(ctx, LegacyEnvironmentID, "a", "b", "synthetic", "", "")
		if err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		updated, deleted := make(chan error, 1), make(chan error, 1)
		go func() {
			<-start
			updated <- UpdateSMSCallbackReport(ctx, LegacyEnvironmentID, id, CallbackRunning, attempts)
		}()
		go func() {
			<-start
			deleted <- DeleteEnvironmentRecord(ctx, "sms", id, LegacyEnvironmentID)
		}()
		close(start)
		deleteErr, updateErr := <-deleted, <-updated
		if err := deleteErr; err != nil {
			t.Fatalf("concurrent deletion failed: %v", err)
		}
		if err := updateErr; err != nil && !errors.Is(err, ErrRecordNotFound) {
			t.Fatalf("concurrent update failed unexpectedly: %v", err)
		}
		if report, err := ReadSMSCallbackReport(ctx, LegacyEnvironmentID, id); err != nil || report != nil {
			t.Fatalf("concurrent update left a report after deletion: %+v, %v", report, err)
		}
	}
}

func TestSMSCallbackReportRejectsInvalidOrCorruptData(t *testing.T) {
	setup("")
	defer Close()
	ctx := context.Background()
	id, err := StoreSMSWithCallbackInEnvironment(ctx, LegacyEnvironmentID, "a", "b", "synthetic", "", "")
	if err != nil {
		t.Fatal(err)
	}
	invalid := []SMSCallbackAttempt{{Status: "queued", Attempt: 1, Outcome: CallbackOutcome("private-secret")}}
	if err := UpdateSMSCallbackReport(ctx, LegacyEnvironmentID, id, CallbackRunning, invalid); err == nil {
		t.Fatal("invalid callback outcome was stored")
	}
	if err := UpdateSMSCallbackReport(ctx, LegacyEnvironmentID, id, CallbackCompleted, nil); err == nil {
		t.Fatal("empty callback activity was presented as completed")
	}
	if _, err := db.Exec(`UPDATE sms_callback_reports SET Attempts = 'not-json' WHERE RecordID = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSMSCallbackReport(ctx, LegacyEnvironmentID, id); err == nil {
		t.Fatal("corrupt callback data was presented as a valid report")
	}
}

func TestSMSCallbackReportMigrationPreservesExistingCapture(t *testing.T) {
	oldDB, oldTenant := config.Database, config.TenantID
	t.Cleanup(func() { config.Database, config.TenantID = oldDB, oldTenant })
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "upgrade.db"))
	setup("")
	defer Close()
	ctx := context.Background()
	id, err := StoreSMSInEnvironment(ctx, LegacyEnvironmentID, "sender", "recipient", "existing synthetic body", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`DROP TRIGGER delete_sms_callback_report`,
		`DROP TABLE sms_callback_reports`,
		`DELETE FROM schemas WHERE Version = '4.10.0'`,
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	Close()
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	message, err := GetSMS(id)
	if err != nil || message.Body != "existing synthetic body" {
		t.Fatalf("existing capture changed during migration: %+v, %v", message, err)
	}
	if report, err := ReadSMSCallbackReport(ctx, LegacyEnvironmentID, id); err != nil || report != nil {
		t.Fatalf("legacy message received an invented report: %+v, %v", report, err)
	}
	if _, err := StoreSMSWithCallbackInEnvironment(ctx, LegacyEnvironmentID, "a", "b", "new synthetic body", "", ""); err != nil {
		t.Fatalf("callback report could not be created after migration: %v", err)
	}
}

func TestSMSCallbackReportMigrationRollsBackAndRetries(t *testing.T) {
	oldDB, oldTenant := config.Database, config.TenantID
	t.Cleanup(func() { config.Database, config.TenantID = oldDB, oldTenant })
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "migration-failure.db"))
	setup("")
	defer Close()
	ctx := context.Background()
	id, err := StoreSMSInEnvironment(ctx, LegacyEnvironmentID, "a", "b", "preserved synthetic", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`DROP TRIGGER delete_sms_callback_report`,
		`DROP TABLE sms_callback_reports`,
		`DELETE FROM schemas WHERE Version = '4.10.0'`,
		`CREATE TRIGGER reject_callback_marker BEFORE INSERT ON schemas WHEN NEW.Version = '4.10.0' BEGIN SELECT RAISE(ABORT, 'synthetic'); END`,
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("migration succeeded despite a rejected version marker")
	}
	var table, marker int
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='sms_callback_reports')`).Scan(&table); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM schemas WHERE Version = '4.10.0')`).Scan(&marker); err != nil {
		t.Fatal(err)
	}
	if table != 0 || marker != 0 {
		t.Fatal("failed migration left a partial table or version marker")
	}
	if _, err := db.Exec(`DROP TRIGGER reject_callback_marker`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatalf("migration retry failed: %v", err)
	}
	message, err := GetSMS(id)
	if err != nil || message.Body != "preserved synthetic" {
		t.Fatalf("migration retry changed the existing capture: %+v, %v", message, err)
	}
}

func TestSMSCallbackReportRemainsUnfinishedAfterRestart(t *testing.T) {
	oldDB, oldTenant := config.Database, config.TenantID
	t.Cleanup(func() { config.Database, config.TenantID = oldDB, oldTenant })
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "restart.db"))
	setup("")
	defer Close()
	ctx := context.Background()
	id, err := StoreSMSWithCallbackInEnvironment(ctx, LegacyEnvironmentID, "a", "b", "synthetic", "", "")
	if err != nil {
		t.Fatal(err)
	}
	attempts := []SMSCallbackAttempt{{Status: "queued", Attempt: 1, Outcome: CallbackAccepted, HTTPStatus: 204}}
	if err := UpdateSMSCallbackReport(ctx, LegacyEnvironmentID, id, CallbackRunning, attempts); err != nil {
		t.Fatal(err)
	}
	Close()
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	report, err := ReadSMSCallbackReport(ctx, LegacyEnvironmentID, id)
	if err != nil || report == nil || report.State != CallbackRunning || !reflect.DeepEqual(report.Attempts, attempts) {
		t.Fatalf("restart changed unfinished callback report: %+v, %v", report, err)
	}
}
