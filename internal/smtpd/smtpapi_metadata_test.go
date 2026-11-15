package smtpd

import (
	"bytes"
	"context"
	"encoding/json"
	"net/mail"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSMTPEventMetadataOrdinaryCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			header := "X-PM-Metadata-Team: quality\r\n" +
				"X-Mailgun-Variables: {\"campaign\":\"release\"}\r\n" +
				smtpAPIHeader(t, map[string]any{"unique_args": map[string]string{"scenario": "eventuniquemarker"}})
			id, err := fixture.send(header)
			if err != nil || id == "" {
				t.Fatalf("ordinary capture: %v", err)
			}
			message, err := storage.ReadMessage(id)
			want := map[string]string{"team": "quality", "campaign": "release", "scenario": "eventuniquemarker"}
			if err != nil || message.CaptureMetadataUnavailable || !reflect.DeepEqual(message.CaptureMetadata, want) {
				t.Fatalf("ordinary metadata = %v (unavailable %v), %v; want %v", message.CaptureMetadata, message.CaptureMetadataUnavailable, err, want)
			}
			raw, err := storage.GetMessageRaw(id)
			if err != nil || !strings.Contains(string(raw), "eventuniquemarker") {
				t.Fatal("original event argument was not retained")
			}
			var found []storage.MessageSummary
			if mode == "standalone" {
				found, _, err = storage.Search("eventuniquemarker", "", 0, 0, 10)
			} else {
				found, _, err = storage.SearchEnvironmentMessages(fixture.environment, "eventuniquemarker", "", 0, 0, 10)
				other, _, otherErr := storage.SearchEnvironmentMessages(fixture.other, "eventuniquemarker", "", 0, 0, 10)
				if otherErr != nil || len(other) != 0 {
					t.Fatal("event argument search crossed environments")
				}
			}
			if err != nil || len(found) != 1 || found[0].ID != id {
				t.Fatal("event argument was not searchable in its capture")
			}
		})
	}
}

func TestSMTPEventMetadataBoundsAndConflicts(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	minimal, err := json.Marshal(map[string]string{"team": "quality", "x": ""})
	if err != nil {
		t.Fatal(err)
	}
	atLimit := strings.Repeat("v", storage.MaxCaptureMetadataBytes-len(minimal))
	for _, test := range []struct {
		name        string
		header      string
		want        map[string]string
		unavailable bool
	}{
		{name: "empty", header: smtpAPIHeader(t, map[string]any{"unique_args": map[string]string{}}), want: map[string]string{"team": "quality"}},
		{name: "case insensitive field", header: smtpAPIHeader(t, map[string]any{"UNIQUE_ARGS": map[string]string{"event": "case-marker"}}), want: map[string]string{"team": "quality", "event": "case-marker"}},
		{name: "case sensitive keys", header: smtpAPIHeader(t, map[string]any{"unique_args": map[string]string{"Team": "separate"}}), want: map[string]string{"team": "quality", "Team": "separate"}},
		{name: "exact limit", header: smtpAPIHeader(t, map[string]any{"unique_args": map[string]string{"x": atLimit}}), want: map[string]string{"team": "quality", "x": atLimit}},
		{name: "combined limit", header: smtpAPIHeader(t, map[string]any{"unique_args": map[string]string{"x": strings.Repeat("x", storage.MaxCaptureMetadataBytes-12)}}), unavailable: true},
		{name: "other source collision", header: "X-Mailgun-Variables: {\"event\":\"other\"}\r\n" + smtpAPIHeader(t, map[string]any{"unique_args": map[string]string{"event": "value"}}), unavailable: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			id, err := fixture.send("X-PM-Metadata-Team: quality\r\n" + test.header)
			if err != nil {
				t.Fatal(err)
			}
			message, err := storage.ReadMessage(id)
			if err != nil || message.CaptureMetadataUnavailable != test.unavailable || !reflect.DeepEqual(message.CaptureMetadata, test.want) {
				t.Fatalf("metadata = %v (unavailable %v), %v", message.CaptureMetadata, message.CaptureMetadataUnavailable, err)
			}
		})
	}
	for _, header := range []string{
		"X-SMTPAPI: {\"unique_args\":{\"a\":\"one\",\"a\":\"two\"}}\r\n",
		"X-SMTPAPI: {\"unique_args\":{},\"UNIQUE_ARGS\":{}}\r\n",
	} {
		if _, err := fixture.send(header); err == nil || !strings.HasPrefix(err.Error(), "550 ") {
			t.Fatalf("ambiguous header must remain rejected: %v", err)
		}
	}
}

func TestSMTPEventMetadataScheduledRecipients(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "local")
	header := "X-SES-MESSAGE-TAGS: batch=scheduled_capture\r\n" + smtpAPIHeader(t, map[string]any{
		"to":           []string{"alice@example.test", "badr@example.test"},
		"sub":          map[string][]string{"-name-": {"Alice", "Badr"}, "-nested-": {"one", "two"}, "-private-": {"alicequeuedmarker", "badrqueuedmarker"}},
		"unique_args":  map[string]string{"recipient": "-private-"},
		"send_each_at": []int64{0, time.Now().Add(3 * time.Second).Unix()},
	})
	if _, err := smtpSubstitutionMessage(t, fixture, []string{"placeholder@example.test"}, header); err != nil {
		t.Fatal(err)
	}
	items := smtpAPIMessages(t, fixture.environment)
	if len(items) != 1 {
		t.Fatalf("got %d immediate captures, want 1", len(items))
	}
	message, err := storage.ReadMessage(items[0].ID)
	if err != nil || message.CaptureMetadata["recipient"] != "alicequeuedmarker" || message.CaptureMetadata["batch"] != "scheduled_capture" || message.CaptureMetadataUnavailable {
		t.Fatalf("immediate recipient metadata = %v, %v", message.CaptureMetadata, err)
	}
	storage.StartScheduledEmailWorker()
	deadline := time.Now().Add(12 * time.Second)
	for len(items) != 2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		items = smtpAPIMessages(t, fixture.environment)
	}
	if len(items) != 2 {
		t.Fatal("scheduled recipient did not enter the inbox")
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 {
			t.Fatal("scheduled recipient could not be read")
		}
		want, other := "alicequeuedmarker", "badrqueuedmarker"
		if message.To[0].Address == "badr@example.test" {
			want, other = other, want
		}
		if message.CaptureMetadataUnavailable || message.CaptureMetadata["recipient"] != want || message.CaptureMetadata["batch"] != "scheduled_capture" {
			t.Fatalf("scheduled metadata = %v, want %q", message.CaptureMetadata, want)
		}
		raw, err := storage.GetMessageRaw(item.ID)
		if err != nil || bytes.Contains(raw, []byte(other)) {
			t.Fatal("other recipient's metadata leaked in the scheduled capture")
		}
		found, _, err := storage.SearchEnvironmentMessages(fixture.environment, want, "", 0, 0, 10)
		if err != nil || len(found) != 1 || found[0].ID != item.ID {
			t.Fatal("scheduled metadata was not searchable")
		}
	}
	queued, err := storage.ListScheduledEmails(context.Background(), fixture.environment)
	if err != nil || len(queued) != 0 {
		t.Fatal("released scheduled recipient remains queued")
	}
}

func TestSMTPEventMetadataRespectsExpandedBatchLimit(t *testing.T) {
	addresses := []string{"one@example.test", "two@example.test", "three@example.test", "four@example.test"}
	header := smtpAPIHeader(t, map[string]any{"to": addresses, "unique_args": map[string]string{"event": strings.Repeat("z", 8<<10)}})
	raw := []byte("From: sender@example.test\r\nTo: original@example.test\r\nSubject: Synthetic\r\nX-PM-Metadata-Team: quality\r\n" + header + "\r\n")
	message, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	options, err := parseSMTPAPI(message.Header, []string{"original@example.test"}, time.Now(), false)
	if err != nil {
		t.Fatal(err)
	}
	small, err := smtpAPIRecipientCaptures(raw, message.Header, options, "")
	if err != nil || len(small) != len(addresses) {
		t.Fatalf("small baseline batch: %v", err)
	}
	baseline := 0
	for _, item := range small {
		item.Capture.CaptureMetadata = map[string]string{"team": "quality"}
		baseline += storage.EmailCaptureWeight(item.Capture)
	}
	padding := (storage.MaxEmailBatchBytes - baseline - 1024) / len(addresses)
	raw = append(raw, bytes.Repeat([]byte("x"), padding)...)
	message, err = mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	large, err := smtpAPIRecipientCaptures(raw, message.Header, options, "")
	if err != nil || len(large) != len(addresses) {
		t.Fatalf("optional metadata rejected an otherwise valid expanded batch: %v", err)
	}
	total := 0
	for _, item := range large {
		total += storage.EmailCaptureWeight(item.Capture)
		if !item.Capture.CaptureMetadataUnavailable || len(item.Capture.CaptureMetadata) != 0 {
			t.Fatal("expanded batch showed incomplete metadata instead of warning")
		}
		if !bytes.Contains(item.Capture.Body, []byte(`"event":"`)) {
			t.Fatal("bounded fallback lost the recipient's original event argument")
		}
	}
	if total > storage.MaxEmailBatchBytes {
		t.Fatalf("expanded batch weight %d exceeds limit", total)
	}
}

func TestSMTPEventMetadataUnavailableOnlyForAffectedRecipient(t *testing.T) {
	fixture := newSMTPScheduleFixture(t, "open")
	header := "X-PM-Metadata-Team: quality\r\n" + smtpAPIHeader(t, map[string]any{
		"to":          []string{"alice@example.test", "badr@example.test"},
		"sub":         map[string][]string{"-name-": {"Alice", "Badr"}, "-nested-": {"one", "two"}, "-id-": {"goodrecipientmarker", "bad\nvalue"}},
		"unique_args": map[string]string{"recipient": "-id-"},
	})
	if _, err := smtpSubstitutionMessage(t, fixture, []string{"placeholder@example.test"}, header); err != nil {
		t.Fatal(err)
	}
	items := smtpAPIMessages(t, fixture.environment)
	if len(items) != 2 {
		t.Fatalf("got %d captures, want 2", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 {
			t.Fatal("recipient capture could not be read")
		}
		if message.To[0].Address == "alice@example.test" {
			if message.CaptureMetadataUnavailable || message.CaptureMetadata["recipient"] != "goodrecipientmarker" || message.CaptureMetadata["team"] != "quality" {
				t.Fatal("valid recipient lost its metadata")
			}
		} else if !message.CaptureMetadataUnavailable || len(message.CaptureMetadata) != 0 {
			t.Fatal("invalid recipient metadata was shown as complete")
		}
	}
}

func TestSMTPEventMetadataPersonalizedRecipients(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			header := "X-PM-Metadata-Team: quality\r\n" +
				"X-Mailgun-Variables: {\"campaign\":\"release\"}\r\n" +
				smtpAPIHeader(t, map[string]any{
					"to":          []string{"alice@example.test", "badr@example.test"},
					"sub":         map[string][]string{"-name-": {"Alice", "Badr"}, "-nested-": {"one", "two"}, "-private-": {"aliceprivatemarker", "badrprivatemarker"}},
					"unique_args": map[string]string{"recipient": "-private-"},
				})
			if _, err := smtpSubstitutionMessage(t, fixture, []string{"placeholder@example.test"}, header); err != nil {
				t.Fatal(err)
			}
			items := smtpAPIMessages(t, fixture.environment)
			if len(items) != 2 {
				t.Fatalf("got %d captures, want 2", len(items))
			}
			for _, item := range items {
				message, err := storage.ReadMessage(item.ID)
				if err != nil || len(message.To) != 1 {
					t.Fatalf("missing recipient: %v", err)
				}
				value, other := "aliceprivatemarker", "badrprivatemarker"
				if message.To[0].Address == "badr@example.test" {
					value, other = other, value
				}
				want := map[string]string{"team": "quality", "campaign": "release", "recipient": value}
				if message.CaptureMetadataUnavailable || !reflect.DeepEqual(message.CaptureMetadata, want) {
					t.Fatalf("recipient metadata = %v (unavailable %v), want %v", message.CaptureMetadata, message.CaptureMetadataUnavailable, want)
				}
				raw, err := storage.GetMessageRaw(item.ID)
				if err != nil || strings.Contains(string(raw), other) || !strings.Contains(string(raw), value) {
					t.Fatal("recipient event arguments were lost or crossed captures")
				}
				var found []storage.MessageSummary
				if mode == "standalone" {
					found, _, err = storage.Search(value, "", 0, 0, 10)
				} else {
					found, _, err = storage.SearchEnvironmentMessages(fixture.environment, value, "", 0, 0, 10)
					otherEnv, _, otherErr := storage.SearchEnvironmentMessages(fixture.other, value, "", 0, 0, 10)
					if otherErr != nil || len(otherEnv) != 0 {
						t.Fatal("recipient metadata search crossed environments")
					}
				}
				if err != nil || len(found) != 1 || found[0].ID != item.ID {
					t.Fatal("personalized metadata search found the wrong capture")
				}
			}
		})
	}
}

func TestSMTPEventMetadataUnavailableWithoutRejectingCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			for name, args := range map[string]any{
				"null object":   nil,
				"array":         []string{"one"},
				"number":        42,
				"numeric value": map[string]any{"invalid": 2},
				"null value":    map[string]any{"invalid": nil},
				"object value":  map[string]any{"invalid": map[string]string{"x": "y"}},
				"empty key":     map[string]string{"": "invalid"},
				"control value": map[string]string{"invalid": "line\nbreak"},
				"collision":     map[string]string{"team": "other"},
				"oversized":     map[string]string{"long": strings.Repeat("x", storage.MaxCaptureMetadataBytes)},
			} {
				t.Run(name, func(t *testing.T) {
					header := "X-PM-Metadata-Team: omitteduniquemarker\r\n" +
						smtpAPIHeader(t, map[string]any{"unique_args": args})
					id, err := fixture.send(header)
					if err != nil || id == "" {
						t.Fatalf("unrepresentable metadata rejected email: %v", err)
					}
					message, err := storage.ReadMessage(id)
					if err != nil || !message.CaptureMetadataUnavailable || len(message.CaptureMetadata) != 0 {
						t.Fatalf("incomplete metadata was shown as complete: %v (unavailable %v), %v", message.CaptureMetadata, message.CaptureMetadataUnavailable, err)
					}
					raw, err := storage.GetMessageRaw(id)
					if err != nil || !strings.Contains(string(raw), "X-SMTPAPI:") {
						t.Fatal("original unavailable metadata header was lost")
					}
				})
			}
			var found []storage.MessageSummary
			var err error
			if mode == "standalone" {
				found, _, err = storage.Search("omitteduniquemarker", "", 0, 0, 10)
			} else {
				found, _, err = storage.SearchEnvironmentMessages(fixture.environment, "omitteduniquemarker", "", 0, 0, 10)
			}
			if err != nil || len(found) != 0 {
				t.Fatal("unavailable partial metadata was searchable")
			}
		})
	}
}
