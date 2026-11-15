package mailgun

import (
	"net/http"
	"net/mail"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
)

func TestMIMEMessageTagsCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			h := newTemplateHarness(t, mode)
			raw := "From: sender@example.test\r\nTo: one@example.test\r\nSubject: Synthetic\r\n" +
				"x-SeS-MesSaGe-TaGs: campaign=synthetic_run,\r\n flow=qa-1\r\n" +
				"X-Mailgun-Variables: {\"original\":\"source\"}\r\n\r\nBody"
			fields := []testField{textField("to", "one@example.test"), {name: "message", data: []byte(raw)}, textField("v:form", "value"), textField("h:X-SES-MESSAGE-TAGS", "origin=synthetic")}
			if mode == "local" && requestPersonalizedMIME(t, h, fields, h.env, h.viewer).Code != http.StatusUnauthorized {
				t.Fatal("viewer submitted a message")
			}
			if response := requestPersonalizedMIME(t, h, fields, h.env, h.writer); response.Code != http.StatusOK {
				t.Fatalf("capture returned %d", response.Code)
			}
			items := batchCaptures(t, h)
			if len(items) != 1 {
				t.Fatalf("got %d captures", len(items))
			}
			message, err := storage.ReadMessage(items[0].ID)
			if err != nil || message.CaptureMetadataUnavailable || len(message.CaptureMetadata) != 5 ||
				message.CaptureMetadata["campaign"] != "synthetic_run" || message.CaptureMetadata["flow"] != "qa-1" ||
				message.CaptureMetadata["original"] != "source" || message.CaptureMetadata["form"] != "value" || message.CaptureMetadata["origin"] != "synthetic" {
				t.Fatalf("incorrect captured metadata: %+v, %v", message.CaptureMetadata, err)
			}
			stored, err := storage.GetMessageRaw(items[0].ID)
			if err != nil || !strings.Contains(string(stored), "x-SeS-MesSaGe-TaGs: campaign=synthetic_run") {
				t.Fatal("the original MIME header was changed or lost")
			}
			if mode != "standalone" {
				other, err := storage.ListEnvironmentMessages(h.other, 0, 0, 10)
				if err != nil || len(other) != 0 {
					t.Fatal("metadata capture crossed environments")
				}
			}
		})
	}
}

func TestMIMEMessageTagsPersonalized(t *testing.T) {
	h := newTemplateHarness(t, "local")
	raw := "From: sender@example.test\r\nTo: %recipient%\r\nSubject: Synthetic\r\n" +
		"X-SES-MESSAGE-TAGS: recipient=%recipient.name%, area=%recipient.city%\r\n\r\nBody"
	fields := []testField{
		textField("to", "alice@example.test, bob@example.test"),
		{name: "message", data: []byte(raw)},
		textField("recipient-variables", `{"alice@example.test":{"name":"Alice","city":"Riyadh","private":"alice-only"},"bob@example.test":{"name":"Bob,forged=tag","city":"Jeddah","private":"bob-only"}}`),
		textField("v:batch", "synthetic"),
		textField("h:X-SES-MESSAGE-TAGS", "source=%recipient.city%"),
	}
	if response := requestPersonalizedMIME(t, h, fields, h.env, h.writer); response.Code != http.StatusOK {
		t.Fatalf("personalized capture returned %d", response.Code)
	}
	items := batchCaptures(t, h)
	if len(items) != 2 {
		t.Fatalf("got %d captures", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || len(message.To) != 1 {
			t.Fatal("personalized capture is unreadable")
		}
		stored, err := storage.GetMessageRaw(item.ID)
		if err != nil || strings.Contains(strings.ToLower(string(stored)), "x-mailgun-recipient-variables") ||
			strings.Contains(string(stored), "alice-only") || strings.Contains(string(stored), "bob-only") {
			t.Fatal("private recipient variables were retained")
		}
		if message.To[0].Address == "alice@example.test" {
			if message.CaptureMetadataUnavailable || message.CaptureMetadata["recipient"] != "Alice" ||
				message.CaptureMetadata["area"] != "Riyadh" || message.CaptureMetadata["source"] != "Riyadh" || message.CaptureMetadata["batch"] != "synthetic" ||
				strings.Contains(string(stored), "bob@example.test") {
				t.Fatal("safe recipient metadata was not isolated")
			}
		} else if message.To[0].Address == "bob@example.test" {
			if !message.CaptureMetadataUnavailable || len(message.CaptureMetadata) != 0 ||
				!strings.Contains(string(stored), "recipient=Bob,forged=tag") || strings.Contains(string(stored), "alice@example.test") {
				t.Fatal("ambiguous recipient expansion was not preserved and flagged")
			}
		} else {
			t.Fatal("unexpected recipient")
		}
	}
}

func TestMIMEMessageTagsInvalidMetadataDoesNotReject(t *testing.T) {
	for _, personalized := range []bool{false, true} {
		for _, tc := range []struct{ name, headers string }{
			{"duplicate", "X-SES-MESSAGE-TAGS: id=first, id=second\r\n"},
			{"collision", "X-SES-MESSAGE-TAGS: id=second\r\nX-Mailgun-Variables: {\"id\":\"first\"}\r\n"},
			{"invalid syntax", "X-SES-MESSAGE-TAGS: no-equals\r\n"},
			{"unknown charset", "X-SES-MESSAGE-TAGS: =?unknown-charset?Q?id=3Dvalue?=\r\n"},
		} {
			name := tc.name
			if personalized {
				name += " personalized"
			}
			t.Run(name, func(t *testing.T) {
				h := newTemplateHarness(t, "open")
				raw := "From: sender@example.test\r\nTo: one@example.test\r\nSubject: Synthetic\r\n" + tc.headers + "\r\nBody"
				fields := []testField{textField("to", "one@example.test"), {name: "message", data: []byte(raw)}}
				if personalized {
					fields = append(fields, textField("recipient-variables", `{}`))
				}
				if response := requestPersonalizedMIME(t, h, fields, h.env, ""); response.Code != http.StatusOK {
					t.Fatalf("invalid metadata rejected the message: %d", response.Code)
				}
				items := batchCaptures(t, h)
				if len(items) != 1 {
					t.Fatal("message was not captured")
				}
				message, err := storage.ReadMessage(items[0].ID)
				if err != nil || !message.CaptureMetadataUnavailable || len(message.CaptureMetadata) != 0 {
					t.Fatal("invalid metadata was represented as complete")
				}
				stored, err := storage.GetMessageRaw(items[0].ID)
				if err != nil || !strings.Contains(string(stored), tc.headers) {
					t.Fatal("the original invalid header was not retained")
				}
			})
		}
	}
}

func TestMIMEMessageTagsEncodedHeader(t *testing.T) {
	h := newTemplateHarness(t, "open")
	raw := "From: sender@example.test\r\nTo: one@example.test\r\nSubject: Synthetic\r\n" +
		"X-SES-MESSAGE-TAGS: =?UTF-8?Q?campaign=3Dencoded?=\r\n\r\nBody"
	fields := []testField{textField("to", "one@example.test"), {name: "message", data: []byte(raw)}}
	if response := requestPersonalizedMIME(t, h, fields, h.env, ""); response.Code != http.StatusOK {
		t.Fatalf("encoded metadata returned %d", response.Code)
	}
	items := batchCaptures(t, h)
	if len(items) != 1 {
		t.Fatal("encoded message was not captured")
	}
	message, err := storage.ReadMessage(items[0].ID)
	if err != nil || message.CaptureMetadataUnavailable || message.CaptureMetadata["campaign"] != "encoded" {
		t.Fatal("encoded tag metadata was not decoded")
	}
}

func TestMIMEMessageTagsMetadataBudget(t *testing.T) {
	headers := mail.Header{"X-Ses-Message-Tags": {"id=tag"}}
	capture := storage.EmailCapture{Body: []byte("synthetic body"), CaptureMetadata: map[string]string{"id": "tag"}}
	boundary := storage.EmailCaptureWeight(capture)
	omitOversizedMIMEHeaderMetadata(&capture, headers, boundary)
	if capture.CaptureMetadataUnavailable || capture.CaptureMetadata["id"] != "tag" {
		t.Fatal("metadata at the batch limit was discarded")
	}
	omitOversizedMIMEHeaderMetadata(&capture, headers, boundary-1)
	if !capture.CaptureMetadataUnavailable || len(capture.CaptureMetadata) != 0 || string(capture.Body) != "synthetic body" {
		t.Fatal("derived metadata overflow did not preserve the MIME body")
	}
	legacy := storage.EmailCapture{Body: []byte("body"), CaptureMetadata: map[string]string{"legacy": "value"}}
	omitOversizedMIMEHeaderMetadata(&legacy, mail.Header{}, 0)
	if legacy.CaptureMetadataUnavailable || legacy.CaptureMetadata["legacy"] != "value" {
		t.Fatal("request without the new tag header changed its existing behavior")
	}
}

func TestMIMEMessageTagsAggregateMetadataBudget(t *testing.T) {
	headers := mail.Header{"X-Ses-Message-Tags": {"id=tag"}}
	captures := []storage.EmailCapture{
		{Body: []byte("first body"), CaptureMetadata: map[string]string{"id": "first"}},
		{Body: []byte("second body"), CaptureMetadata: map[string]string{"id": "second"}},
		{Body: []byte("legacy body"), CaptureMetadata: map[string]string{"legacy": "preserved"}},
	}
	firstWeight := storage.EmailCaptureWeight(captures[0])
	secondWeight := storage.EmailCaptureWeight(captures[1])
	var held mimeHeaderMetadataReservations
	held.hold(0, &captures[0], headers)
	held.hold(1, &captures[1], headers)
	held.hold(2, &captures[2], mail.Header{"X-Mailgun-Variables": {`{"legacy":"preserved"}`}})
	baseline := storage.EmailCaptureWeight(captures[0]) + storage.EmailCaptureWeight(captures[1]) + storage.EmailCaptureWeight(captures[2])
	firstMetadataWeight := firstWeight - storage.EmailCaptureWeight(captures[0])
	budget := baseline + firstMetadataWeight
	if firstWeight+secondWeight+storage.EmailCaptureWeight(captures[2]) <= budget {
		t.Fatal("fixture did not exceed the aggregate budget")
	}
	held.restore(captures, budget-baseline)
	if captures[0].CaptureMetadataUnavailable || captures[0].CaptureMetadata["id"] != "first" {
		t.Fatal("metadata that fit was not restored")
	}
	if !captures[1].CaptureMetadataUnavailable || len(captures[1].CaptureMetadata) != 0 || string(captures[1].Body) != "second body" {
		t.Fatal("optional metadata displaced a later MIME body")
	}
	if captures[2].CaptureMetadataUnavailable || captures[2].CaptureMetadata["legacy"] != "preserved" {
		t.Fatal("metadata without the new tag header changed")
	}
}
