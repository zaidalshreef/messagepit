package storage

import (
	"errors"
	"testing"
)

func TestEmailStreamsLifecycleAndIsolation(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newClientLifecycleFixture(t, mode)
			items, err := ListEmailStreams(f.ctx, f.env)
			if err != nil || len(items) != 1 || items[0].ID != DefaultEmailStream || items[0].Archived {
				t.Fatalf("default stream missing: %#v, %v", items, err)
			}
			stream, err := CreateEmailStream(f.ctx, f.env, EmailStream{ID: "notifications", Name: "تنبيهات", Description: "Synthetic"})
			if err != nil || stream.Revision != 1 || stream.Archived {
				t.Fatalf("create failed: %#v, %v", stream, err)
			}
			if _, err := CreateEmailStream(f.ctx, f.env, EmailStream{ID: "notifications", Name: "Duplicate"}); !errors.Is(err, ErrEmailStreamConflict) {
				t.Fatalf("duplicate ID: %v", err)
			}
			other, err := ListEmailStreams(f.ctx, f.other)
			if err != nil || len(other) != 1 || other[0].ID != DefaultEmailStream {
				t.Fatalf("stream crossed environments: %#v, %v", other, err)
			}
			stream.Name, stream.Archived = "Alerts", true
			updated, err := UpdateEmailStream(f.ctx, f.env, stream)
			if err != nil || updated.Revision != 2 || !updated.Archived || updated.Name != "Alerts" {
				t.Fatalf("archive/update failed: %#v, %v", updated, err)
			}
			if updated.ArchivedAt == nil || updated.ArchivedAt.Before(updated.Created) {
				t.Fatal("archive time was not recorded")
			}
			if _, err := UpdateEmailStream(f.ctx, f.env, stream); !errors.Is(err, ErrEmailStreamConflict) {
				t.Fatalf("stale revision returned %v", err)
			}
			updated.Archived = false
			restored, err := UpdateEmailStream(f.ctx, f.env, updated)
			if err != nil || restored.Archived || restored.ArchivedAt != nil || restored.Revision != 3 {
				t.Fatalf("restore failed: %#v, %v", restored, err)
			}
			defaultStream := items[0]
			defaultStream.Archived = true
			if _, err := UpdateEmailStream(f.ctx, f.env, defaultStream); !errors.Is(err, ErrEmailStreamDefault) {
				t.Fatalf("default archive returned %v", err)
			}
			if mode == "local" {
				if _, err := CreateEmailStream(f.ctx, f.other, EmailStream{ID: "other", Name: "Other"}); !errors.Is(err, ErrEnvironmentNotFound) {
					t.Fatalf("cross-environment write returned %v", err)
				}
				if _, err := db.Exec(`UPDATE service_tokens SET Revoked = 1 WHERE ID = ?`, f.token.ID); err != nil {
					t.Fatal(err)
				}
				if _, err := CreateEmailStream(f.ctx, f.env, EmailStream{ID: "revoked", Name: "Revoked"}); !errors.Is(err, ErrEnvironmentNotFound) {
					t.Fatalf("revoked write returned %v", err)
				}
			}
			if _, err := db.Exec(`DELETE FROM project_environments WHERE ID = ?`, f.env); err != nil {
				t.Fatal(err)
			}
			var count int
			if err := db.QueryRow(`SELECT COUNT(*) FROM email_streams WHERE EnvironmentID = ?`, f.env).Scan(&count); err != nil || count != 0 {
				t.Fatal("environment deletion left stream records")
			}
		})
	}
}

func TestEmailStreamIdentifiersAndLimit(t *testing.T) {
	f := newClientLifecycleFixture(t, "open")
	for _, id := range []string{"", "1bad", "bad id", "bad/id", "ümlaut", "bad\nname", "abcdefghijklmnopqrstuvwxyzabcde"} {
		if _, err := CreateEmailStream(f.ctx, f.env, EmailStream{ID: id, Name: "Synthetic"}); !errors.Is(err, ErrInvalidEmailStream) {
			t.Fatalf("invalid ID %q: %v", id, err)
		}
	}
	for _, id := range []string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine"} {
		if _, err := CreateEmailStream(f.ctx, f.env, EmailStream{ID: id, Name: id}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := CreateEmailStream(f.ctx, f.env, EmailStream{ID: "overflow", Name: "Overflow"}); !errors.Is(err, ErrEmailStreamLimit) {
		t.Fatalf("limit returned %v", err)
	}
}

func TestEmailStreamSuppressionsRemainIndependent(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newClientLifecycleFixture(t, mode)
			stream, err := CreateEmailStream(f.ctx, f.env, EmailStream{ID: "alerts", Name: "Alerts"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"default@example.test"}, false); err != nil {
				t.Fatal(err)
			}
			if _, err := ChangeEmailStreamSuppressions(f.ctx, f.env, stream.ID, []string{"alert@example.test"}, false); err != nil {
				t.Fatal(err)
			}
			defaults, err := ListEmailSuppressions(f.ctx, f.env)
			if err != nil || len(defaults) != 1 || defaults[0].Email != "default@example.test" {
				t.Fatal("default list changed")
			}
			alerts, err := ListEmailStreamSuppressions(f.ctx, f.env, stream.ID)
			if err != nil || len(alerts) != 1 || alerts[0].Email != "alert@example.test" {
				t.Fatal("named list changed")
			}
			if _, err := ListEmailStreamSuppressions(f.ctx, f.other, stream.ID); !errors.Is(err, ErrEmailStreamNotFound) {
				t.Fatalf("foreign stream returned %v", err)
			}
			stream.Archived = true
			stream, err = UpdateEmailStream(f.ctx, f.env, stream)
			if err != nil {
				t.Fatal(err)
			}
			stream.Archived = false
			if _, err := UpdateEmailStream(f.ctx, f.env, stream); err != nil {
				t.Fatal(err)
			}
			if alerts, err = ListEmailStreamSuppressions(f.ctx, f.env, stream.ID); err != nil || len(alerts) != 1 {
				t.Fatal("archive lost the named list")
			}
			if _, err := db.Exec(`DELETE FROM project_environments WHERE ID = ?`, f.env); err != nil {
				t.Fatal(err)
			}
			var count int
			if err := db.QueryRow(`SELECT COUNT(*) FROM email_stream_suppressions WHERE EnvironmentID = ?`, f.env).Scan(&count); err != nil || count != 0 {
				t.Fatal("environment deletion left named suppressions")
			}
		})
	}
}

func TestEmailStreamCaptureIsolationAndArchive(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newClientLifecycleFixture(t, mode)
			stream, err := CreateEmailStream(f.ctx, f.env, EmailStream{ID: "alerts", Name: "Alerts"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"default@example.test"}, false); err != nil {
				t.Fatal(err)
			}
			if _, err := ChangeEmailStreamSuppressions(f.ctx, f.env, stream.ID, []string{"alerts@example.test"}, false); err != nil {
				t.Fatal(err)
			}
			body := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic\r\n\r\nBody")
			captures := []EmailCapture{
				{Body: body, CallbackRecipients: []string{"default@example.test"}},
				{Body: body, EmailStream: "alerts", CallbackRecipients: []string{"default@example.test"}},
				{Body: body, EmailStream: "alerts", CallbackRecipients: []string{"alerts@example.test"}},
				{Body: body, EmailStream: "unknown", CallbackRecipients: []string{"recipient@example.test"}},
			}
			send := func(items []EmailCapture) ([]EmailCaptureSuppressionResult, error) {
				if mode == "open" {
					return StoreEmailCapturesInEnvironmentWithSuppressions(f.ctx, f.env, items, nil)
				}
				return StoreServiceEmailCapturesWithSuppressions(f.ctx, f.token, items, nil)
			}
			results, err := send(captures)
			if err != nil || len(results) != 4 || !results[0].Suppressed || results[0].ID != "" || results[1].ID == "" || results[1].Suppressed || !results[2].Suppressed || !results[3].StreamUnavailable || results[3].ID != "" {
				t.Fatalf("stream isolation: %#v, %v", results, err)
			}
			stored, err := ReadMessageContext(f.ctx, results[1].ID)
			if err != nil || stored.EmailStream != "alerts" {
				t.Fatalf("captured stream: %#v, %v", stored, err)
			}
			stream.Archived = true
			if _, err := UpdateEmailStream(f.ctx, f.env, stream); err != nil {
				t.Fatal(err)
			}
			results, err = send(captures[1:2])
			if err != nil || len(results) != 1 || !results[0].StreamUnavailable || results[0].ID != "" {
				t.Fatalf("archived stream: %#v, %v", results, err)
			}
		})
	}
}

func TestEmailStreamMetadataRejectsAmbiguity(t *testing.T) {
	for _, metadata := range []string{`{}`, `{"EmailStream":""}`, `{"EmailStream":"alerts"}`, `null`} {
		if _, err := decodeEmailMetadata(metadata); err != nil {
			t.Fatalf("valid metadata %s: %v", metadata, err)
		}
	}
	for _, metadata := range []string{
		`{"EmailStream":null}`, `{"EmailStream":1}`, `{"EmailStream":"bad name"}`,
		`{"EmailStream":"alerts","EmailStream":"outbound"}`, `{"emailstream":"alerts"}`,
		`{"EmailStream":"alerts","emailstream":"outbound"}`, `{"Emailſtream":"alerts"}`,
	} {
		if _, err := decodeEmailMetadata(metadata); err == nil {
			t.Fatalf("ambiguous metadata accepted: %s", metadata)
		}
	}
}

func TestEmailStreamArchiveTimestampUpgradeAndRecovery(t *testing.T) {
	f := newClientLifecycleFixture(t, "open")
	stream, err := CreateEmailStream(f.ctx, f.env, EmailStream{ID: "alerts", Name: "Alerts"})
	if err != nil {
		t.Fatal(err)
	}
	stream.Archived = true
	stream, err = UpdateEmailStream(f.ctx, f.env, stream)
	if err != nil || stream.ArchivedAt == nil {
		t.Fatalf("archive: %v", err)
	}
	for _, query := range []string{
		`ALTER TABLE email_streams DROP COLUMN ArchivedAt`,
		`DELETE FROM schemas WHERE Version = '4.43.0'`,
		`CREATE TRIGGER fail_stream_time BEFORE INSERT ON schemas WHEN NEW.Version = '4.43.0' BEGIN SELECT RAISE(ABORT, 'synthetic marker failure'); END`,
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := dbApplySchemas(); err == nil {
		t.Fatal("migration accepted marker failure")
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('email_streams') WHERE name = 'ArchivedAt'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed migration left a column: %d %v", count, err)
	}
	if _, err := db.Exec(`DROP TRIGGER fail_stream_time`); err != nil {
		t.Fatal(err)
	}
	if err := dbApplySchemas(); err != nil {
		t.Fatal(err)
	}
	stream, err = GetEmailStream(f.ctx, f.env, "alerts")
	if err != nil || !stream.Archived || stream.ArchivedAt != nil {
		t.Fatalf("legacy archive time was invented: %#v %v", stream, err)
	}
	stream.Name = "Edited"
	stream, err = UpdateEmailStream(f.ctx, f.env, stream)
	if err != nil || stream.ArchivedAt != nil {
		t.Fatalf("edit invented archive time: %#v %v", stream, err)
	}
	stream.Archived = false
	stream, err = UpdateEmailStream(f.ctx, f.env, stream)
	if err != nil {
		t.Fatal(err)
	}
	stream.Archived = true
	stream, err = UpdateEmailStream(f.ctx, f.env, stream)
	if err != nil || stream.ArchivedAt == nil {
		t.Fatalf("new archive time missing: %#v %v", stream, err)
	}
}
