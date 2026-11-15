package emailcallback

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/inboundemail"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestObjectEmailEventStream(t *testing.T) {
	source := &storage.EmailEventSource{
		Raw:       []byte("From: sender@example.test\r\nMessage-ID: <a@example.test>\r\n\r\n"),
		MessageID: "a@example.test",
	}
	for _, tc := range []struct{ stored, expected string }{{"", "outbound"}, {"outbound", "outbound"}, {"alerts", "alerts"}} {
		source.Metadata.EmailStream = tc.stored
		for _, scenario := range []string{"delivered", "bounce", "spamreport", "open", "click", "unsubscribe", "group_resubscribe"} {
			event, err := prepareObjectEmailEvent(source, 23, "selected@example.test", scenario, "")
			var payload struct{ MessageStream string }
			if err != nil || json.Unmarshal(event.Body, &payload) != nil || payload.MessageStream != tc.expected {
				t.Fatalf("stored stream %q, scenario %s: stream=%q, err=%v", tc.stored, scenario, payload.MessageStream, err)
			}
		}
	}
	source.Metadata.EmailStream = "bad stream"
	if _, err := prepareObjectEmailEvent(source, 23, "selected@example.test", "delivered", ""); !errors.Is(err, inboundemail.ErrInvalid) {
		t.Fatalf("invalid source stream accepted: %v", err)
	}
}

func TestSimulatedObjectEmailEventStreams(t *testing.T) {
	fixture := newCallbackFixture(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("a queued simulation unexpectedly made a request")
	}))
	actor := openIncomingActor()
	if _, err := storage.CreateEmailStream(actor, storage.LegacyEnvironmentID, storage.EmailStream{ID: "alerts", Name: "Alerts"}); err != nil {
		t.Fatal(err)
	}
	config.ScopedEmailCallbackPolicyFile = ""
	body := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nMessage-ID: <a@example.test>\r\n\r\nSynthetic")
	var records []string
	for _, stream := range []string{"", "alerts"} {
		id, err := storage.StoreEmailCaptureInEnvironment(context.Background(), storage.LegacyEnvironmentID, storage.EmailCapture{Body: body, EmailStream: stream}, nil)
		if err != nil {
			t.Fatal(err)
		}
		records = append(records, id)
	}
	config.ScopedEmailCallbackPolicyFile = fixture.policy
	for i, expected := range []string{"outbound", "alerts"} {
		id, err := SimulateEmailEventsWithFormat(actor, storage.LegacyEnvironmentID, records[i], fixture.server.URL, "selected@example.test", "delivered", "object")
		if err != nil {
			t.Fatalf("queue %s simulation: %v", expected, err)
		}
		job, err := storage.ClaimEmailCallbackJob(actor, time.Now().Add(time.Second))
		if err != nil || job == nil || job.ID != id || len(job.Events) != 1 {
			t.Fatalf("claim %s simulation: %v", expected, err)
		}
		var payload struct{ MessageStream string }
		if json.Unmarshal(job.Events[0].Body, &payload) != nil || payload.MessageStream != expected {
			t.Fatalf("simulation has stream %q, expected %q", payload.MessageStream, expected)
		}
	}
}
