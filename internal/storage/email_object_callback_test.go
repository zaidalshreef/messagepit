package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/websession"
)

func objectCallbackFixture(t *testing.T) (context.Context, string, *EmailEventSource, int64) {
	t.Helper()
	emailCallbackWorkspace(t)
	config.ScopedEmailCallbackPolicyFile = ""
	raw := []byte("From: sender@example.test\r\nTo: original@example.test\r\nMessage-ID: <original@example.test>\r\nSubject: Synthetic\r\n\r\nPrivate body")
	record, err := StoreInEnvironment(context.Background(), LegacyEnvironmentID, &raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	actor := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	source, err := ReadEmailEventSource(actor, LegacyEnvironmentID, record)
	if err != nil {
		t.Fatal(err)
	}
	serverID, err := EmailClientServerID(actor, LegacyEnvironmentID)
	if err != nil {
		t.Fatal(err)
	}
	return actor, record, source, serverID
}

func objectCallbackEvent(t *testing.T, serverID int64, name string) mailevents.PreparedEvent {
	t.Helper()
	payload := map[string]any{
		"RecordType": "Delivery", "MessageStream": "outbound", "ServerID": serverID,
		"MessageID": "original@example.test", "Tag": "", "Details": "Simulated",
		"Metadata": map[string]string{}, "Recipient": "selected@example.test", "DeliveredAt": time.Now().UTC().Format(time.RFC3339Nano),
	}
	if name == "bounce" || name == "spamreport" {
		delete(payload, "Recipient")
		delete(payload, "DeliveredAt")
		payload["RecordType"], payload["Email"], payload["BouncedAt"] = "Bounce", "selected@example.test", time.Now().UTC().Format(time.RFC3339Nano)
		payload["ID"], payload["Type"], payload["TypeCode"], payload["Name"] = 5, "HardBounce", 1, "Hard bounce"
		payload["Description"], payload["From"], payload["Subject"] = "Simulated", "sender@example.test", "Synthetic"
		payload["DumpAvailable"], payload["Inactive"], payload["CanActivate"] = false, true, true
		if name == "spamreport" {
			payload["RecordType"], payload["Type"], payload["TypeCode"], payload["Name"] = "SpamComplaint", "SpamComplaint", 100001, "Spam complaint"
			payload["CanActivate"] = false
		}
	}
	if name == "open" || name == "click" {
		delete(payload, "ServerID")
		delete(payload, "DeliveredAt")
		delete(payload, "Details")
		payload["RecordType"] = "Open"
		payload["ReceivedAt"] = time.Now().UTC().Format(time.RFC3339Nano)
		payload["Platform"], payload["UserAgent"] = "Unknown", ""
		payload["Client"] = map[string]string{"Name": "", "Company": "", "Family": ""}
		payload["OS"] = map[string]string{"Name": "", "Company": "", "Family": ""}
		payload["Geo"] = map[string]string{"CountryISOCode": "", "Country": "", "RegionISOCode": "", "Region": "", "City": "", "Zip": "", "Coords": "", "IP": ""}
		if name == "open" {
			payload["FirstOpen"], payload["ReadSeconds"] = true, 0
		} else {
			payload["RecordType"], payload["ClickLocation"], payload["OriginalLink"] = "Click", "HTML", "https://example.com/"
		}
	}
	if name == "unsubscribe" || name == "group_resubscribe" {
		delete(payload, "DeliveredAt")
		delete(payload, "Details")
		payload["RecordType"], payload["ChangedAt"] = "SubscriptionChange", time.Now().UTC().Format(time.RFC3339Nano)
		payload["Origin"], payload["SuppressSending"], payload["SuppressionReason"] = "Recipient", true, "ManualSuppression"
		if name == "group_resubscribe" {
			payload["Origin"], payload["SuppressSending"] = "Admin", false
			payload["MessageID"], payload["Tag"], payload["SuppressionReason"] = nil, nil, nil
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return mailevents.PreparedEvent{Name: name, Format: mailevents.FormatObject, Body: body}
}

func TestObjectEmailCallbackQueueAndRecovery(t *testing.T) {
	actor, record, source, serverID := objectCallbackFixture(t)
	oldSigning, oldKey := config.EmailWebhookSigningKey, config.EmailWebhookPrivateKey()
	t.Cleanup(func() { config.EmailWebhookSigningKey = oldSigning; config.SetEmailWebhookPrivateKey(oldKey) })
	config.EmailWebhookSigningKey = "synthetic-configured-key"
	config.SetEmailWebhookPrivateKey(nil)
	for _, name := range []string{"delivered", "bounce", "open", "click", "spamreport", "unsubscribe", "group_resubscribe"} {
		event := objectCallbackEvent(t, serverID, name)
		id, err := QueueSimulatedEmailObjectEvent(actor, LegacyEnvironmentID, record, "http://127.0.0.1:19081/events", "selected@example.test", event, source, serverID)
		if err != nil || id == "" {
			t.Fatalf("queue %s: %v", name, err)
		}
		now := time.Now().Add(time.Second)
		job, err := ClaimEmailCallbackJob(actor, now)
		if err != nil || job == nil || job.ID != id || job.KeyFingerprint != "" || len(job.Events) != 1 || job.Events[0].Format != mailevents.FormatObject || string(job.Events[0].Body) != string(event.Body) {
			t.Fatalf("claim %s: %#v, %v", name, job, err)
		}
		// A lease can expire after a process interruption; the exact payload and
		// job ID remain available to the next worker.
		recovered, err := ClaimEmailCallbackJob(actor, now.Add(31*time.Second))
		if err != nil || recovered == nil || recovered.ID != id || string(recovered.Events[0].Body) != string(event.Body) {
			t.Fatalf("recover %s: %v", name, err)
		}
		if err := MarkEmailCallbackRunning(actor, recovered); err != nil {
			t.Fatal(err)
		}
		attempt := EmailCallbackAttempt{Event: name, Attempt: 1, Outcome: CallbackHTTPError, HTTPStatus: 503}
		if finished, err := RecordEmailCallbackAttempt(actor, recovered, attempt, true, now.Add(31*time.Second)); err != nil || finished {
			t.Fatalf("retry %s: %v", name, err)
		}
		attempt = EmailCallbackAttempt{Event: name, Attempt: 2, Outcome: CallbackAccepted, HTTPStatus: 204}
		if finished, err := RecordEmailCallbackAttempt(actor, recovered, attempt, false, now.Add(32*time.Second)); err != nil || !finished {
			t.Fatalf("complete %s: %v", name, err)
		}
	}
}

func TestObjectEmailCallbackRejectsAmbiguousPayloads(t *testing.T) {
	actor, record, source, serverID := objectCallbackFixture(t)
	event := objectCallbackEvent(t, serverID, "delivered")
	for _, body := range []string{
		strings.Replace(string(event.Body), `"RecordType":"Delivery"`, `"RecordType":"Delivery","RecordType":"Bounce"`, 1),
		strings.Replace(string(event.Body), `"RecordType":"Delivery"`, `"recordtype":"Delivery"`, 1),
		strings.Replace(string(event.Body), `"Metadata":{}`, `"Metadata":{"key":null}`, 1),
		strings.Replace(string(event.Body), `selected@example.test`, `other@example.test`, 1),
		string(event.Body) + ` {}`,
	} {
		invalid := event
		invalid.Body = json.RawMessage(body)
		if _, err := QueueSimulatedEmailObjectEvent(actor, LegacyEnvironmentID, record, "http://127.0.0.1/events", "selected@example.test", invalid, source, serverID); err == nil {
			t.Fatal("accepted an ambiguous or mismatched object")
		}
	}
	job := EmailCallbackJob{ID: "synthetic", RecordID: record, EnvironmentID: LegacyEnvironmentID, CallbackURL: "http://127.0.0.1/events", Recipient: "selected@example.test", Events: []mailevents.PreparedEvent{event, {Name: "delivered", Body: event.Body}}}
	if validEmailCallbackJob(&job) {
		t.Fatal("accepted mixed object and legacy formats")
	}
	job.Events = job.Events[:1]
	job.KeyFingerprint = strings.Repeat("0", 64)
	if validEmailCallbackJob(&job) {
		t.Fatal("accepted a signed object event")
	}
}

func TestObjectEmailCallbackRejectsInvalidNewEvents(t *testing.T) {
	cases := []struct {
		name, scenario string
		change         func(map[string]any)
	}{
		{"open wrong recipient", "open", func(p map[string]any) { p["Recipient"] = "other@example.test" }},
		{"open missing time", "open", func(p map[string]any) { delete(p, "ReceivedAt") }},
		{"open invalid time", "open", func(p map[string]any) { p["ReceivedAt"] = "yesterday" }},
		{"open null first flag", "open", func(p map[string]any) { p["FirstOpen"] = nil }},
		{"open false first flag", "open", func(p map[string]any) { p["FirstOpen"] = false }},
		{"open nonnumeric duration", "open", func(p map[string]any) { p["ReadSeconds"] = "0" }},
		{"open duration", "open", func(p map[string]any) { p["ReadSeconds"] = 1 }},
		{"open foreign server field", "open", func(p map[string]any) { p["ServerID"] = 1 }},
		{"open fake user agent", "open", func(p map[string]any) { p["UserAgent"] = "synthetic browser" }},
		{"open fake client", "open", func(p map[string]any) { p["Client"].(map[string]any)["Name"] = "browser" }},
		{"open null client property", "open", func(p map[string]any) { p["Client"].(map[string]any)["Name"] = nil }},
		{"open extra client property", "open", func(p map[string]any) { p["Client"].(map[string]any)["IP"] = "" }},
		{"open missing OS property", "open", func(p map[string]any) { delete(p["OS"].(map[string]any), "Family") }},
		{"open fake location", "open", func(p map[string]any) { p["Geo"].(map[string]any)["IP"] = "192.0.2.10" }},
		{"open null metadata value", "open", func(p map[string]any) { p["Metadata"] = map[string]any{"key": nil} }},
		{"click unsafe scheme", "click", func(p map[string]any) { p["OriginalLink"] = "javascript:alert(1)" }},
		{"click missing host", "click", func(p map[string]any) { p["OriginalLink"] = "https:///path" }},
		{"click wrong location", "click", func(p map[string]any) { p["ClickLocation"] = "Text" }},
		{"click foreign first flag", "click", func(p map[string]any) { p["FirstOpen"] = true }},
		{"complaint wrong type", "spamreport", func(p map[string]any) { p["TypeCode"] = 1 }},
		{"complaint active", "spamreport", func(p map[string]any) { p["Inactive"] = false }},
		{"complaint reactivatable", "spamreport", func(p map[string]any) { p["CanActivate"] = true }},
		{"complaint exposes content", "spamreport", func(p map[string]any) { p["Content"] = "private" }},
		{"complaint foreign recipient", "spamreport", func(p map[string]any) { p["Email"] = "other@example.test" }},
		{"unsubscribe wrong origin", "unsubscribe", func(p map[string]any) { p["Origin"] = "Admin" }},
		{"unsubscribe wrong flag", "unsubscribe", func(p map[string]any) { p["SuppressSending"] = false }},
		{"unsubscribe null reason", "unsubscribe", func(p map[string]any) { p["SuppressionReason"] = nil }},
		{"resubscribe message ID is not null", "group_resubscribe", func(p map[string]any) { p["MessageID"] = "" }},
		{"resubscribe tag is not null", "group_resubscribe", func(p map[string]any) { p["Tag"] = "" }},
		{"resubscribe reason is not null", "group_resubscribe", func(p map[string]any) { p["SuppressionReason"] = "" }},
		{"resubscribe metadata", "group_resubscribe", func(p map[string]any) { p["Metadata"] = map[string]any{"key": "value"} }},
		{"resubscribe wrong flag", "group_resubscribe", func(p map[string]any) { p["SuppressSending"] = true }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			event := objectCallbackEvent(t, 42, tc.scenario)
			if !validEmailObjectEvent(event, "selected@example.test") {
				t.Fatal("valid fixture was rejected")
			}
			var body map[string]any
			if err := json.Unmarshal(event.Body, &body); err != nil {
				t.Fatal(err)
			}
			tc.change(body)
			var err error
			event.Body, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			if validEmailObjectEvent(event, "selected@example.test") {
				t.Fatal("invalid event was accepted")
			}
		})
	}
	for _, scenario := range []string{"open", "click", "spamreport", "unsubscribe", "group_resubscribe"} {
		event := objectCallbackEvent(t, 42, scenario)
		body := string(event.Body)
		if !strings.Contains(body, `"RecordType":`) {
			t.Fatal("fixture has no record type")
		}
		// Exact duplicate keys and case-variant foreign keys are both rejected.
		for _, replacement := range []string{`"RecordType":"foreign","RecordType":`, `"recordtype":"foreign","RecordType":`} {
			invalid := event
			invalid.Body = json.RawMessage(strings.Replace(body, `"RecordType":`, replacement, 1))
			if validEmailObjectEvent(invalid, "selected@example.test") {
				t.Fatalf("%s accepted an ambiguous record type", scenario)
			}
		}
	}
	// The clicked link is data, never fetched here. Valid HTTP(S) userinfo is
	// accepted just like the shared click-link validator permits it.
	event := objectCallbackEvent(t, 42, "click")
	event.Body = json.RawMessage(strings.Replace(string(event.Body), "https://example.com/", "https://user:pass@example.test/", 1))
	if !validEmailObjectEvent(event, "selected@example.test") {
		t.Fatal("valid click link with userinfo was rejected")
	}
}

func TestObjectEmailCallbackServerlessIdentityAndRollback(t *testing.T) {
	actor, record, source, serverID := objectCallbackFixture(t)
	open := objectCallbackEvent(t, serverID, "open")
	queue := func(event mailevents.PreparedEvent, expected int64) error {
		_, err := QueueSimulatedEmailObjectEvent(actor, LegacyEnvironmentID, record, "http://127.0.0.1/events", "selected@example.test", event, source, expected)
		return err
	}
	if err := queue(open, serverID+1000); !errors.Is(err, ErrEmailEventSourceChanged) {
		t.Fatalf("foreign expected server was accepted: %v", err)
	}
	if _, err := db.Exec(`UPDATE template_client_environments SET ServerID=? WHERE EnvironmentID=?`, serverID+1000, LegacyEnvironmentID); err != nil {
		t.Fatal(err)
	}
	if err := queue(open, serverID); !errors.Is(err, ErrEmailEventSourceChanged) {
		t.Fatalf("changed server was accepted: %v", err)
	}
	if _, err := db.Exec(`UPDATE template_client_environments SET ServerID=? WHERE EnvironmentID=?`, serverID, LegacyEnvironmentID); err != nil {
		t.Fatal(err)
	}
	foreign := objectCallbackEvent(t, serverID+1000, "unsubscribe")
	if err := queue(foreign, serverID); !errors.Is(err, ErrEmailEventSourceChanged) {
		t.Fatalf("foreign payload server was accepted: %v", err)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER change_event_server AFTER INSERT ON email_callback_jobs BEGIN UPDATE template_client_environments SET ServerID=%d WHERE EnvironmentID='%s'; END`, serverID+1000, LegacyEnvironmentID)
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if err := queue(open, serverID); !errors.Is(err, ErrEmailEventSourceChanged) {
		t.Fatalf("concurrent identity change was accepted: %v", err)
	}
	var jobs, reports int
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs`).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatal("failed enqueue left a job")
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_reports`).Scan(&reports); err != nil || reports != 0 {
		t.Fatal("failed enqueue left a report")
	}
	if _, err := db.Exec(`DROP TRIGGER change_event_server`); err != nil {
		t.Fatal(err)
	}
	if err := queue(open, serverID); err != nil {
		t.Fatalf("serverless event did not recover: %v", err)
	}
}

func TestObjectEmailCallbackServerlessRevocationHidesIdentityChange(t *testing.T) {
	actor, record, _, serverID := objectCallbackFixture(t)
	writer, _, err := IssueServiceToken(actor, LegacyEnvironmentID, "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	service := websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: writer.ID, EnvironmentID: writer.EnvironmentID, Role: writer.Role})
	source, err := ReadEmailEventSource(service, LegacyEnvironmentID, record)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE service_tokens SET Revoked=1 WHERE ID=?`, writer.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE template_client_environments SET ServerID=? WHERE EnvironmentID=?`, serverID+1000, LegacyEnvironmentID); err != nil {
		t.Fatal(err)
	}
	event := objectCallbackEvent(t, serverID, "open")
	if _, err := QueueSimulatedEmailObjectEvent(service, LegacyEnvironmentID, record, "http://127.0.0.1/events", "selected@example.test", event, source, serverID); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("revoked writer observed identity or queued event: %v", err)
	}
	var jobs int
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs`).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatal("revoked enqueue left a job")
	}
}

func TestObjectEmailCallbackCorruptQueueRecovery(t *testing.T) {
	actor, record, source, serverID := objectCallbackFixture(t)
	event := objectCallbackEvent(t, serverID, "delivered")
	id, err := QueueSimulatedEmailObjectEvent(actor, LegacyEnvironmentID, record, "http://127.0.0.1/events", "selected@example.test", event, source, serverID)
	if err != nil {
		t.Fatal(err)
	}
	var original string
	if err := db.QueryRow(`SELECT Events FROM email_callback_jobs WHERE ID=?`, id).Scan(&original); err != nil {
		t.Fatal(err)
	}
	corrupt := strings.Replace(original, `"format":"object"`, `"format":"array","format":"object"`, 1)
	if corrupt == original {
		t.Fatal("fixture did not alter stored format")
	}
	if _, err := db.Exec(`UPDATE email_callback_jobs SET Events=? WHERE ID=?`, corrupt, id); err != nil {
		t.Fatal(err)
	}
	if job, err := ClaimEmailCallbackJob(actor, time.Now().Add(time.Second)); !errors.Is(err, errEmailCallbackInvalid) || job != nil {
		t.Fatalf("ambiguous stored event was claimed: %#v, %v", job, err)
	}
	if _, err := db.Exec(`UPDATE email_callback_jobs SET Events=?, LeaseToken='', LeaseUntil=0 WHERE ID=?`, original, id); err != nil {
		t.Fatal(err)
	}
	if job, err := ClaimEmailCallbackJob(actor, time.Now().Add(time.Second)); err != nil || job == nil || job.ID != id {
		t.Fatalf("repaired queue did not recover: %#v, %v", job, err)
	}
}

func TestObjectEmailCallbackSourceChangesAndRollback(t *testing.T) {
	for _, change := range []string{"body", "metadata", "tags", "server", "trigger", "deleted", "moved"} {
		t.Run(change, func(t *testing.T) {
			actor, record, source, serverID := objectCallbackFixture(t)
			event := objectCallbackEvent(t, serverID, "bounce")
			switch change {
			case "body":
				if _, err := db.Exec(`UPDATE mailbox_data SET Email='changed', Compressed=0 WHERE ID=?`, record); err != nil {
					t.Fatal(err)
				}
			case "metadata":
				if _, err := db.Exec(`UPDATE mailbox SET Metadata=json_set(Metadata, '$.Username', 'changed') WHERE ID=?`, record); err != nil {
					t.Fatal(err)
				}
			case "tags":
				if _, err := addMessageTag(record, "changed", ""); err != nil {
					t.Fatal(err)
				}
			case "server":
				if _, err := db.Exec(`UPDATE template_client_environments SET ServerID=? WHERE EnvironmentID=?`, serverID+1000, LegacyEnvironmentID); err != nil {
					t.Fatal(err)
				}
			case "trigger":
				query := fmt.Sprintf(`CREATE TRIGGER change_event_source AFTER INSERT ON email_callback_jobs WHEN NEW.RecordID='%s' BEGIN UPDATE mailbox SET Metadata=json_set(Metadata, '$.Username', 'changed') WHERE ID=NEW.RecordID; END`, record)
				if _, err := db.Exec(query); err != nil {
					t.Fatal(err)
				}
			case "deleted":
				if _, err := db.Exec(`DELETE FROM mailbox WHERE ID=?`, record); err != nil {
					t.Fatal(err)
				}
			case "moved":
				group, err := CreateGroup(actor, "Other group")
				if err != nil {
					t.Fatal(err)
				}
				project, err := CreateProject(actor, group.ID, "Other project")
				if err != nil {
					t.Fatal(err)
				}
				environments, err := ListProjectEnvironments(actor, project.ID)
				if err != nil || len(environments) != 1 {
					t.Fatal("other environment missing")
				}
				if _, err := db.Exec(`UPDATE message_ownership SET EnvironmentID=? WHERE Kind='email' AND RecordID=?`, environments[0].ID, record); err != nil {
					t.Fatal(err)
				}
			}
			want := ErrEmailEventSourceChanged
			if change == "deleted" || change == "moved" {
				want = ErrRecordNotFound
			}
			if _, err := QueueSimulatedEmailObjectEvent(actor, LegacyEnvironmentID, record, "http://127.0.0.1/events", "selected@example.test", event, source, serverID); !errors.Is(err, want) {
				t.Fatalf("changed source returned %v", err)
			}
			var jobs, reports int
			if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs`).Scan(&jobs); err != nil || jobs != 0 {
				t.Fatal("failed enqueue left a job")
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_reports`).Scan(&reports); err != nil || reports != 0 {
				t.Fatal("failed enqueue left a report")
			}
			if change == "trigger" {
				if _, err := db.Exec(`DROP TRIGGER change_event_source`); err != nil {
					t.Fatal(err)
				}
				if _, err := QueueSimulatedEmailObjectEvent(actor, LegacyEnvironmentID, record, "http://127.0.0.1/events", "selected@example.test", event, source, serverID); err != nil {
					t.Fatalf("enqueue did not recover after rollback: %v", err)
				}
			}
		})
	}
}

func TestObjectEmailCallbackRevocationAndUnsupportedStorage(t *testing.T) {
	actor, record, _, serverID := objectCallbackFixture(t)
	viewer, _, err := IssueServiceToken(actor, LegacyEnvironmentID, "viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	service := func(token ServiceToken) context.Context {
		return websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role})
	}
	if _, err := ReadEmailEventSource(service(viewer), LegacyEnvironmentID, record); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("viewer read source: %v", err)
	}
	writer, _, err := IssueServiceToken(actor, LegacyEnvironmentID, "writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	source, err := ReadEmailEventSource(service(writer), LegacyEnvironmentID, record)
	if err != nil {
		t.Fatal(err)
	}
	query := fmt.Sprintf(`CREATE TRIGGER revoke_event_writer AFTER INSERT ON email_callback_jobs BEGIN UPDATE service_tokens SET Revoked=1 WHERE ID='%s'; END`, writer.ID)
	if _, err := db.Exec(query); err != nil {
		t.Fatal(err)
	}
	event := objectCallbackEvent(t, serverID, "delivered")
	if _, err := QueueSimulatedEmailObjectEvent(service(writer), LegacyEnvironmentID, record, "http://127.0.0.1/events", "selected@example.test", event, source, serverID); !errors.Is(err, ErrEnvironmentNotFound) {
		t.Fatalf("revoked writer queued event: %v", err)
	}
	var jobs, reports int
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_jobs`).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatal("revoked enqueue left a job")
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM email_callback_reports`).Scan(&reports); err != nil || reports != 0 {
		t.Fatal("revoked enqueue left a report")
	}
	if _, err := db.Exec(`DROP TRIGGER revoke_event_writer`); err != nil {
		t.Fatal(err)
	}
	if _, err := QueueSimulatedEmailObjectEvent(service(writer), LegacyEnvironmentID, record, "http://127.0.0.1/events", "selected@example.test", event, source, serverID); err != nil {
		t.Fatalf("enqueue did not recover after rollback: %v", err)
	}
	oldDriver := sqlDriver
	sqlDriver = "rqlite"
	defer func() { sqlDriver = oldDriver }()
	if _, err := ReadEmailEventSource(actor, LegacyEnvironmentID, record); !errors.Is(err, ErrEmailCallbackUnavailable) {
		t.Fatalf("unsupported storage returned %v", err)
	}
}

func TestObjectEmailEventSourceRejectsAmbiguousMetadataAndRecovers(t *testing.T) {
	actor, record, _, _ := objectCallbackFixture(t)
	var original string
	if err := db.QueryRow(`SELECT Metadata FROM mailbox WHERE ID=?`, record).Scan(&original); err != nil {
		t.Fatal(err)
	}
	for _, fields := range []string{
		`,"CaptureMetadata":{"key":"first","key":"second"}`,
		`,"CaptureMetadata":{"key":"first"},"capturemetadata":{"key":"second"}`,
		`,"CaptureMetadataUnavailable":true,"CaptureMetadataUnavailable":false`,
		`,"CaptureTagsUnavailable":true,"capturetagsunavailable":false`,
		`,"Username":"first","username":"second"`,
		`,"CaptureMetadata":{"key":null}`,
		`,"CaptureMetadata":null`,
		`,"CaptureMetadataUnavailable":null`,
	} {
		metadata := strings.TrimSuffix(original, "}") + fields + "}"
		if _, err := db.Exec(`UPDATE mailbox SET Metadata=? WHERE ID=?`, metadata, record); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadEmailEventSource(actor, LegacyEnvironmentID, record); !errors.Is(err, ErrUnreadableCapture) || strings.Contains(err.Error(), "first") || strings.Contains(err.Error(), "second") {
			t.Fatalf("ambiguous metadata returned %v", err)
		}
	}
	// Case-distinct application keys are valid, and unrelated historical
	// fields do not affect this targeted source check.
	metadata := strings.TrimSuffix(original, "}") + `,"CaptureMetadata":{"Key":"first","key":"second"},"LegacyField":1,"LegacyField":2}`
	if _, err := db.Exec(`UPDATE mailbox SET Metadata=? WHERE ID=?`, metadata, record); err != nil {
		t.Fatal(err)
	}
	source, err := ReadEmailEventSource(actor, LegacyEnvironmentID, record)
	if err != nil || source.Metadata.CaptureMetadata["Key"] != "first" || source.Metadata.CaptureMetadata["key"] != "second" {
		t.Fatalf("valid metadata did not recover: %v", err)
	}
}
