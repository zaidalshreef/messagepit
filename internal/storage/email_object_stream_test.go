package storage

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/mailevents"
)

func TestObjectEmailCallbackStreamAndRecovery(t *testing.T) {
	actor, record, _, serverID := objectCallbackFixture(t)
	if _, err := db.Exec(`UPDATE mailbox SET Metadata = json_set(Metadata, '$.EmailStream', 'alerts') WHERE ID = ?`, record); err != nil {
		t.Fatal(err)
	}
	source, err := ReadEmailEventSource(actor, LegacyEnvironmentID, record)
	if err != nil {
		t.Fatal(err)
	}
	event := objectCallbackEvent(t, serverID, "delivered")
	queue := func(event mailevents.PreparedEvent) (string, error) {
		return QueueSimulatedEmailObjectEvent(actor, LegacyEnvironmentID, record, "http://127.0.0.1/events", "selected@example.test", event, source, serverID)
	}
	if _, err := queue(event); err == nil {
		t.Fatal("accepted an event for a different source stream")
	}
	event.Body = json.RawMessage(strings.Replace(string(event.Body), `"MessageStream":"outbound"`, `"MessageStream":"alerts"`, 1))
	id, err := queue(event)
	if err != nil || id == "" {
		t.Fatalf("queue named stream: %v", err)
	}
	now := time.Now().Add(time.Second)
	job, err := ClaimEmailCallbackJob(actor, now)
	if err != nil || job == nil || job.ID != id || string(job.Events[0].Body) != string(event.Body) {
		t.Fatalf("claim named stream: %v", err)
	}
	job, err = ClaimEmailCallbackJob(actor, now.Add(31*time.Second))
	if err != nil || job == nil || job.ID != id || string(job.Events[0].Body) != string(event.Body) {
		t.Fatalf("recover named stream: %v", err)
	}
	invalid := event
	invalid.Body = json.RawMessage(strings.Replace(string(event.Body), `"MessageStream":"alerts"`, `"MessageStream":"bad stream"`, 1))
	encoded, err := json.Marshal([]mailevents.PreparedEvent{invalid})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE email_callback_jobs SET Events = ? WHERE ID = ?`, string(encoded), id); err != nil {
		t.Fatal(err)
	}
	if _, err := ClaimEmailCallbackJob(actor, now.Add(62*time.Second)); err == nil {
		t.Fatal("recovery accepted an invalid stream")
	}
	encoded, err = json.Marshal([]mailevents.PreparedEvent{event})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE email_callback_jobs SET Events = ? WHERE ID = ?`, string(encoded), id); err != nil {
		t.Fatal(err)
	}
	if job, err := ClaimEmailCallbackJob(actor, now.Add(93*time.Second)); err != nil || job == nil || job.ID != id {
		t.Fatalf("job did not recover after repair: %v", err)
	}
}

func TestObjectEmailEventSourceStreamMetadata(t *testing.T) {
	for _, document := range []string{
		`{"EmailStream":"alerts","EmailStream":"outbound"}`,
		`{"EmailStream":"alerts","emailstream":"outbound"}`,
		`{"EmailStream":null}`,
		`{"EmailStream":"bad stream"}`,
	} {
		if err := validEmailEventSourceMetadata(context.Background(), []byte(document)); err == nil {
			t.Fatal("accepted ambiguous or invalid source stream")
		}
	}
	for _, document := range []string{`{}`, `{"EmailStream":""}`, `{"EmailStream":"alerts"}`} {
		if err := validEmailEventSourceMetadata(context.Background(), []byte(document)); err != nil {
			t.Fatalf("rejected valid source stream: %v", err)
		}
	}
}
