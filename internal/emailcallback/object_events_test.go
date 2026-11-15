package emailcallback

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/inboundemail"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/google/uuid"
)

func TestObjectEmailEventPayloadsAndProvenance(t *testing.T) {
	messageID := "123e4567-e89b-42d3-a456-426614174000"
	source := &storage.EmailEventSource{
		Raw:       []byte("From: Sender <sender@example.test>\r\nTo: hidden@example.test\r\nMessage-ID: <" + messageID + "@devlab.invalid>\r\nSubject: Synthetic subject\r\n\r\nprivate-body"),
		MessageID: messageID + "@devlab.invalid",
		Metadata:  storage.Metadata{Username: "postmark", CaptureMetadata: map[string]string{"order": "42"}},
		Tags:      []string{"release"},
	}
	for _, scenario := range []string{"delivered", "bounce"} {
		event, err := prepareObjectEmailEvent(source, 23, "selected@example.test", scenario, "")
		if err != nil || event.Name != scenario || event.Format != "object" {
			t.Fatalf("prepare %s event: %v", scenario, err)
		}
		var payload map[string]any
		if json.Unmarshal(event.Body, &payload) != nil || payload["MessageID"] != messageID || payload["ServerID"] != float64(23) || payload["MessageStream"] != "outbound" || payload["Tag"] != "release" || !reflect.DeepEqual(payload["Metadata"], map[string]any{"order": "42"}) {
			t.Fatalf("invalid %s payload: %s", scenario, event.Body)
		}
		if strings.Contains(string(event.Body), "private-body") || strings.Contains(string(event.Body), "hidden@example.test") {
			t.Fatal("event leaked unselected message content")
		}
		if scenario == "delivered" {
			if payload["RecordType"] != "Delivery" || payload["Recipient"] != "selected@example.test" || payload["DeliveredAt"] == "" {
				t.Fatal("invalid delivery event fields")
			}
		} else if payload["RecordType"] != "Bounce" || payload["Email"] != "selected@example.test" || payload["From"] != "sender@example.test" || payload["Subject"] != "Synthetic subject" || payload["Type"] != "HardBounce" || payload["TypeCode"] != float64(1) || payload["ID"].(float64) <= 0 || payload["Inactive"] != true || payload["CanActivate"] != true || payload["DumpAvailable"] != false {
			t.Fatal("invalid bounce event fields")
		}
	}
	for _, tc := range []struct{ username, input, want string }{
		{"smtp", messageID + "@devlab.invalid", messageID + "@devlab.invalid"},
		{"postmark", "not-a-uuid@devlab.invalid", "not-a-uuid@devlab.invalid"},
		{"postmark", "original@example.test", "original@example.test"},
	} {
		source.Metadata.Username = tc.username
		source.MessageID = tc.input
		source.Raw = []byte("Message-ID: <" + tc.input + ">\r\n\r\n")
		event, err := prepareObjectEmailEvent(source, 23, "selected@example.test", "delivered", "")
		var payload objectDeliveryEvent
		if err != nil || json.Unmarshal(event.Body, &payload) != nil || payload.MessageID != tc.want {
			t.Fatalf("untrusted ID was changed: %q, %v", tc.input, err)
		}
	}
	source.Raw, source.MessageID = []byte("Subject: No ID\r\n\r\n"), ""
	event, err := prepareObjectEmailEvent(source, 23, "selected@example.test", "delivered", "")
	var payload objectDeliveryEvent
	if err != nil || json.Unmarshal(event.Body, &payload) != nil {
		t.Fatal("missing message ID did not receive a synthetic identity")
	}
	if _, err := uuid.Parse(payload.MessageID); err != nil {
		t.Fatal("synthetic message ID is not a UUID")
	}
}

func TestObjectEmailEventRejectsAmbiguousSource(t *testing.T) {
	valid := func() *storage.EmailEventSource {
		return &storage.EmailEventSource{Raw: []byte("From: sender@example.test\r\nMessage-ID: <a@example.test>\r\nSubject: Test\r\n\r\n"), MessageID: "a@example.test"}
	}
	for _, mutate := range []func(*storage.EmailEventSource){
		func(s *storage.EmailEventSource) { s.Metadata.CaptureMetadataUnavailable = true },
		func(s *storage.EmailEventSource) { s.Metadata.CaptureTagsUnavailable = true },
		func(s *storage.EmailEventSource) { s.Metadata.CaptureMetadata = map[string]string{"x": "bad\nvalue"} },
		func(s *storage.EmailEventSource) { s.Tags = []string{"one", "two"} },
		func(s *storage.EmailEventSource) { s.MessageID = "different@example.test" },
		func(s *storage.EmailEventSource) {
			s.Raw = []byte("Message-ID: <a@example.test>\r\nMessage-ID: <a@example.test>\r\n\r\n")
		},
		func(s *storage.EmailEventSource) {
			s.Raw = []byte("From: one@example.test, two@example.test\r\nMessage-ID: <a@example.test>\r\n\r\n")
		},
		func(s *storage.EmailEventSource) {
			s.Raw = []byte("Message-ID: <a@example.test>\r\nSubject: " + strings.Repeat("x", 8193) + "\r\n\r\n")
		},
	} {
		source := valid()
		mutate(source)
		if _, err := prepareObjectEmailEvent(source, 23, "selected@example.test", "bounce", ""); !errors.Is(err, inboundemail.ErrInvalid) {
			t.Fatalf("ambiguous source accepted: %v", err)
		}
	}
	if _, err := prepareObjectEmailEvent(valid(), 23, "selected@example.test", "group_unsubscribe", ""); !errors.Is(err, ErrEventSimulationInvalid) {
		t.Fatalf("unsupported object scenario accepted: %v", err)
	}
}

func TestSimulatedObjectEmailEventRetryAndProtection(t *testing.T) {
	type delivery struct {
		body                                    []byte
		simulation, signature, timestamp, trace string
	}
	events := make(chan delivery, 2)
	var attempts atomic.Int32
	fixture := newCallbackFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		events <- delivery{body, r.Header.Get("X-MIM-DevLab-Simulation"), r.Header.Get("X-Twilio-Email-Event-Webhook-Signature"), r.Header.Get("X-Twilio-Email-Event-Webhook-Timestamp"), r.Header.Get("X-PM-Webhook-Trace-Id")}
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	config.ScopedEmailCallbackPolicyFile = ""
	messageID := "123e4567-e89b-42d3-a456-426614174000"
	raw := []byte("From: sender@example.test\r\nTo: original@example.test\r\nMessage-ID: <" + messageID + "@devlab.invalid>\r\nSubject: Synthetic\r\n\r\nprivate-body")
	username := "postmark"
	record, err := storage.StoreEmailCaptureInEnvironment(context.Background(), storage.LegacyEnvironmentID, storage.EmailCapture{Body: raw, Tags: []string{"release"}, CaptureMetadata: map[string]string{"order": "42"}}, &username)
	if err != nil {
		t.Fatal(err)
	}
	config.ScopedEmailCallbackPolicyFile = fixture.policy
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	config.EmailWebhookSigningKey = "synthetic-key"
	config.SetEmailWebhookPrivateKey(key)
	actor := openIncomingActor()
	if _, err := SimulateEmailEventsWithFormat(actor, storage.LegacyEnvironmentID, record, fixture.server.URL, "selected@example.test", "group_unsubscribe", "object"); !errors.Is(err, ErrEventSimulationInvalid) {
		t.Fatalf("unsupported scenario accepted: %v", err)
	}
	if _, err := SimulateEmailEventsWithFormat(actor, storage.LegacyEnvironmentID, record, fixture.server.URL, "selected@example.test", "bounce", "invalid"); !errors.Is(err, ErrEventSimulationInvalid) {
		t.Fatalf("unsupported format accepted: %v", err)
	}
	if _, err := SimulateEmailEventsWithFormat(actor, storage.LegacyEnvironmentID, record, fixture.server.URL+"/other", "selected@example.test", "bounce", "object"); !errors.Is(err, ErrEventSimulationDenied) {
		t.Fatalf("unapproved destination accepted: %v", err)
	}
	viewer, _, err := storage.IssueServiceToken(context.Background(), storage.LegacyEnvironmentID, "viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	viewerCtx := websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: viewer.ID, EnvironmentID: viewer.EnvironmentID, Role: viewer.Role})
	if _, err := SimulateEmailEventsWithFormat(viewerCtx, storage.LegacyEnvironmentID, record, fixture.server.URL, "selected@example.test", "bounce", "object"); !errors.Is(err, storage.ErrEnvironmentNotFound) {
		t.Fatalf("viewer queued object event: %v", err)
	}
	if _, err := SimulateEmailEventsWithFormat(actor, storage.LegacyEnvironmentID, record, fixture.server.URL, "selected@example.test", "bounce", "object"); err != nil {
		t.Fatal(err)
	}
	Start()
	var received [2]delivery
	for i := range received {
		select {
		case received[i] = <-events:
		case <-time.After(8 * time.Second):
			t.Fatal("object event and retry did not arrive")
		}
	}
	if !bytes.Equal(received[0].body, received[1].body) || received[0].trace == "" || received[0].trace != received[1].trace {
		t.Fatal("retry changed the object event body or trace ID")
	}
	for _, event := range received {
		var payload objectBounceEvent
		if event.simulation != "true" || event.signature != "" || event.timestamp != "" || json.Unmarshal(event.body, &payload) != nil || payload.MessageID != messageID || payload.Email != "selected@example.test" || payload.ID == 0 || payload.ServerID <= 0 || payload.Tag != "release" || payload.Metadata["order"] != "42" || strings.Contains(string(event.body), "private-body") || strings.Contains(string(event.body), "original@example.test") {
			t.Fatal("object event disclosed content, lost metadata or used a signature")
		}
	}
	fixture.waitState(t, record, "completed")
}
