package emailcallback

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/inboundemail"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/google/uuid"
)

func TestIncomingReplyPreservesQueuedLegacyPayloadAndRetry(t *testing.T) {
	received := make(chan []byte, 4)
	var attemptsMu sync.Mutex
	attempts := make(map[string]int)
	fixture := incomingEmailFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		var payload struct{ MessageID string }
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Error(err)
			return
		}
		attemptsMu.Lock()
		attempts[payload.MessageID]++
		attempt := attempts[payload.MessageID]
		attemptsMu.Unlock()
		received <- body
		if attempt == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	raw := []byte("From: sender@example.test\r\nTo: person@example.test\r\nIn-Reply-To: <previous@example.test>\r\n\r\nThanks!\r\n\r\nOn Mon, 2 Nov 2026 at 10:00, A <a@example.test> wrote:\r\n> Older message\r\n")
	record, err := storage.StoreInEnvironment(context.Background(), storage.LegacyEnvironmentID, &raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	actor := openIncomingActor()
	legacyID := uuid.NewString()
	legacyPayload, err := inboundemail.BuildVersion(raw, "person@example.test", legacyID, inboundemail.LegacyPayload)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(legacyPayload)
	metadata, err := json.Marshal(storage.IncomingEmailEvent{EventID: legacyID, Digest: hex.EncodeToString(digest[:]), Origin: storage.CallbackOriginOpen})
	if err != nil {
		t.Fatal(err)
	}
	legacyJob := storage.EmailCallbackJob{
		ID: legacyID, RecordID: record, EnvironmentID: storage.LegacyEnvironmentID, CallbackURL: fixture.server.URL, Recipient: "person@example.test",
		Events: []mailevents.PreparedEvent{{Name: storage.IncomingEmailEventName, Body: metadata}},
	}
	if err := storage.QueueIncomingEmailCallback(actor, legacyJob); err != nil {
		t.Fatal(err)
	}
	newID, err := SimulateIncomingEmail(actor, storage.LegacyEnvironmentID, record, fixture.server.URL, "person@example.test")
	if err != nil {
		t.Fatal(err)
	}
	Start()
	bodies := make(map[string][]byte)
	seen := make(map[string]int)
	for range 4 {
		select {
		case body := <-received:
			var payload struct{ MessageID, TextBody, StrippedTextReply string }
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Fatal(err)
			}
			want := "Thanks!"
			if payload.MessageID == legacyID {
				want = ""
			} else if payload.MessageID != newID {
				t.Fatal("received an unknown callback")
			}
			if payload.StrippedTextReply != want || !bytes.Contains([]byte(payload.TextBody), []byte("Older message")) {
				t.Fatal("callback did not preserve its version or full text")
			}
			if previous := bodies[payload.MessageID]; previous != nil && !bytes.Equal(previous, body) {
				t.Fatal("retry changed the queued payload")
			}
			bodies[payload.MessageID] = body
			seen[payload.MessageID]++
		case <-time.After(8 * time.Second):
			t.Fatal("legacy and new callbacks did not both retry")
		}
	}
	if seen[legacyID] != 2 || seen[newID] != 2 {
		t.Fatal("expected two attempts for each payload version")
	}
}
