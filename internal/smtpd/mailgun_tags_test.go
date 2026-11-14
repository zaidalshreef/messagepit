package smtpd

import (
	"encoding/json"
	"fmt"
	"mime"
	"net/mail"
	"net/textproto"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSMTPRepeatedTagHeaders(t *testing.T) {
	encoded := mime.BEncoding.Encode("UTF-8", "مرحبا")
	for _, tc := range []struct {
		name        string
		headers     mail.Header
		want        []string
		unavailable bool
	}{
		{"absent", mail.Header{}, nil, false},
		{"repeated and duplicate", mail.Header{"X-Mailgun-Tag": {"One", "One", "two", encoded}}, []string{"One", "two", "مرحبا"}, false},
		{"merge sources", mail.Header{"X-Pm-Tag": {"one"}, "X-Smtpapi": {`{"category":["one","two"]}`}, "X-Mailgun-Tag": {"two", "three"}}, []string{"one", "two", "three"}, false},
		{"invalid category retains tag header", mail.Header{"X-Smtpapi": {`{"category":["one","one"]}`}, "X-Mailgun-Tag": {"valid"}}, []string{"valid"}, true},
		{"blank retains earlier tag", mail.Header{"X-Pm-Tag": {"existing"}, "X-Mailgun-Tag": {"valid", " "}}, []string{"existing"}, true},
		{"too many fields", mail.Header{"X-Pm-Tag": {"existing"}, "X-Mailgun-Tag": {"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"}}, []string{"existing"}, true},
		{"overlong value", mail.Header{"X-Mailgun-Tag": {strings.Repeat("x", 32769)}}, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, unavailable := smtpApplicationTags(tc.headers)
			if !reflect.DeepEqual(got, tc.want) || unavailable != tc.unavailable {
				t.Fatalf("tags=%v unavailable=%v, want %v %v", got, unavailable, tc.want, tc.unavailable)
			}
		})
	}
	categories := make([]string, 20)
	for i := range categories {
		categories[i] = fmt.Sprintf("tag-%02d", i)
	}
	value, _ := json.Marshal(categories)
	header := mail.Header{textproto.CanonicalMIMEHeaderKey("X-SMTPAPI"): {`{"category":` + string(value) + `}`}, "X-Mailgun-Tag": {"overflow"}}
	got, unavailable := smtpApplicationTags(header)
	if !unavailable || !reflect.DeepEqual(got, categories) {
		t.Fatal("combined limit discarded previously valid categories")
	}
}

func TestSMTPRepeatedTagCapture(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newSMTPScheduleFixture(t, mode)
			id, err := fixture.send("X-PM-Tag: baseline\r\nX-Mailgun-Tag: release\r\nx-mailgun-tag: release\r\nX-Mailgun-Tag: smoke\r\n")
			if err != nil {
				t.Fatal(err)
			}
			message, err := storage.ReadMessage(id)
			if err != nil || message.CaptureTagsUnavailable || len(message.Tags) != 3 || !slices.Contains(message.Tags, "release") || !slices.Contains(message.Tags, "smoke") || !slices.Contains(message.Tags, "baseline") {
				t.Fatalf("tags not stored: %+v %v", message, err)
			}
			raw, err := storage.GetMessageRaw(id)
			if err != nil || !strings.Contains(string(raw), "X-Mailgun-Tag: smoke") {
				t.Fatal("original tag headers were lost")
			}
			query := `tag-exact:"smoke"`
			var found []storage.MessageSummary
			if mode == "standalone" {
				found, _, err = storage.Search(query, "", 0, 0, 10)
			} else {
				found, _, err = storage.SearchEnvironmentMessages(fixture.environment, query, "", 0, 0, 10)
				other, _, otherErr := storage.SearchEnvironmentMessages(fixture.other, query, "", 0, 0, 10)
				if otherErr != nil || len(other) != 0 {
					t.Fatal("tag search crossed environments")
				}
			}
			if err != nil || len(found) != 1 || found[0].ID != id {
				t.Fatal("exact tag search failed")
			}
		})
	}
}
