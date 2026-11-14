package mailevents

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"
)

func TestPrepareKeepsStableRecipientSpecificEventPayloads(t *testing.T) {
	message := Message{Email: "case+click@example.test", MessageID: "<synthetic@example.test>", Categories: []string{"test"}, UniqueArgs: map[string]string{"request_id": "synthetic"}}
	events, err := Prepare(message)
	if err != nil || len(events) != 4 {
		t.Fatalf("prepared events = %d, %v", len(events), err)
	}
	seen := map[string]bool{}
	messageID := ""
	for i, event := range events {
		var body []map[string]any
		if err := json.Unmarshal(event.Body, &body); err != nil || len(body) != 1 {
			t.Fatalf("event %d is not a single-event JSON array", i)
		}
		item := body[0]
		if item["event"] != []string{"processed", "delivered", "open", "click"}[i] || item["email"] != message.Email || item["request_id"] != "synthetic" || item["smtp-id"] != "<synthetic@example.test>" {
			t.Fatalf("event %d has unexpected fields", i)
		}
		id, ok := item["sg_event_id"].(string)
		if !ok || id == "" || seen[id] {
			t.Fatal("event IDs are missing or not unique")
		}
		seen[id] = true
		if i == 0 {
			messageID, _ = item["sg_message_id"].(string)
		}
		if messageID == "" || item["sg_message_id"] != messageID || event.Name != item["event"] {
			t.Fatal("events do not retain one message identity and ordered names")
		}
	}
}

func TestSignUsesExactTimestampAndRawPayload(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("[{\"email\":\"user@example.test\"}]\n")
	signature, err := Sign(key, body, "1234567890")
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		t.Fatal(err)
	}
	valid := sha256.Sum256(append([]byte("1234567890"), body...))
	changed := sha256.Sum256(append([]byte("1234567891"), body...))
	if !ecdsa.VerifyASN1(&key.PublicKey, valid[:], decoded) || ecdsa.VerifyASN1(&key.PublicKey, changed[:], decoded) {
		t.Fatal("signature did not cover the exact timestamp and body")
	}
	if _, err := Sign(nil, body, "1234567890"); err == nil {
		t.Fatal("missing signing key was accepted")
	}
}
