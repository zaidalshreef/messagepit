package sendgrid

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
)

func captureMetadataResponse(t *testing.T, id string) map[string]json.RawMessage {
	t.Helper()
	message, err := storage.ReadMessage(id)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]json.RawMessage
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSendGridCustomArgumentsAppearAsApplicationMetadata(t *testing.T) {
	setup()
	defer storage.Close()
	payload := validPayload(t, map[string]any{
		"custom_args": map[string]string{"shared": "global-value", "override": "global-value"},
		"personalizations": []map[string]any{
			{"to": []map[string]string{{"email": "first@example.test"}}, "custom_args": map[string]string{"override": "first-only", "arabic": "تجربة"}},
			{"to": []map[string]string{{"email": "second@example.test"}}, "custom_args": map[string]string{"override": "second-only"}},
		},
	})
	if response := makeRequest(t, payload, ""); response.Code != http.StatusAccepted {
		t.Fatalf("send returned %d", response.Code)
	}
	items := listMessages(t)
	if len(items) != 2 {
		t.Fatalf("got %d messages", len(items))
	}
	want := map[string]map[string]string{
		"first@example.test":  {"shared": "global-value", "override": "first-only", "arabic": "تجربة"},
		"second@example.test": {"shared": "global-value", "override": "second-only"},
	}
	for _, item := range items {
		if len(item.To) != 1 {
			t.Fatal("capture lost its recipient")
		}
		var metadata map[string]string
		result := captureMetadataResponse(t, item.ID)
		if err := json.Unmarshal(result["CaptureMetadata"], &metadata); err != nil || !reflect.DeepEqual(metadata, want[item.To[0].Address]) {
			t.Fatalf("capture metadata does not match personalization for %s: %v", item.To[0].Address, err)
		}
		if len(result["CaptureMetadataUnavailable"]) != 0 {
			t.Fatal("representable metadata was marked unavailable")
		}
		raw, err := storage.GetMessageRaw(item.ID)
		if err != nil || !strings.Contains(string(raw), "X-SMTPAPI:") || !strings.Contains(string(raw), `"unique_args"`) {
			t.Fatal("existing compatibility header was not preserved")
		}
	}
	items, count, err := storage.Search("first-only", "UTC", 0, 0, 10)
	if err != nil || count != 1 || len(items) != 1 || items[0].To[0].Address != "first@example.test" {
		t.Fatalf("metadata search returned %d results: %v", count, err)
	}
	id := items[0].ID
	storage.ReindexAll()
	items, count, err = storage.Search("first-only", "UTC", 0, 0, 10)
	if err != nil || count != 1 || len(items) != 1 || items[0].ID != id {
		t.Fatalf("reindex lost metadata search: %v", err)
	}
}

func TestSendGridUnrepresentableArgumentsRemainCapturable(t *testing.T) {
	for _, tc := range []struct {
		name, key, value string
	}{
		{"empty name", "", "synthetic"},
		{"control", "synthetic", "before\x00after"},
		{"oversized", "synthetic", strings.Repeat("x", storage.MaxCaptureMetadataBytes)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup()
			defer storage.Close()
			payload := validPayload(t, map[string]any{"custom_args": map[string]string{tc.key: tc.value}})
			if response := makeRequest(t, payload, ""); response.Code != http.StatusAccepted {
				t.Fatalf("existing capture contract returned %d", response.Code)
			}
			items := listMessages(t)
			if len(items) != 1 {
				t.Fatalf("got %d captures", len(items))
			}
			result := captureMetadataResponse(t, items[0].ID)
			if string(result["CaptureMetadataUnavailable"]) != "true" || len(result["CaptureMetadata"]) != 0 {
				t.Fatal("unrepresentable arguments were not identified")
			}
			raw, err := storage.GetMessageRaw(items[0].ID)
			if err != nil || !strings.Contains(string(raw), "X-SMTPAPI:") || !strings.Contains(string(raw), `"unique_args"`) {
				t.Fatal("the original compatibility header was not retained")
			}
			storage.ReindexAll()
			if string(captureMetadataResponse(t, items[0].ID)["CaptureMetadataUnavailable"]) != "true" {
				t.Fatal("reindex lost the unavailable status")
			}
		})
	}
}
