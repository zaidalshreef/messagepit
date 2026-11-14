package inboundemail

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestBuildExtractsIncomingReply(t *testing.T) {
	tests := []struct {
		name, headers, contentType, body, want string
	}{
		{
			name: "quoted reply", headers: "In-Reply-To: <previous@example.test>\r\n", contentType: "text/plain; charset=utf-8",
			body: "Thanks, team!\r\n\r\nOn Mon, 2 Nov 2026 at 10:00, A <a@example.test> wrote:\r\n> Older message\r\n", want: "Thanks, team!",
		},
		{
			name: "references and unicode", headers: "References: <previous@example.test>\r\n", contentType: "text/plain; charset=utf-8",
			body: "تفضل التحديث\r\n\r\nOn Mon, 2 Nov 2026 at 10:00, A <a@example.test> wrote:\r\n> Previous\r\n", want: "تفضل التحديث",
		},
		{
			name: "no reply header", contentType: "text/plain; charset=utf-8",
			body: "Thanks!\r\n\r\nOn Mon, 2 Nov 2026 at 10:00, A <a@example.test> wrote:\r\n> Older message\r\n",
		},
		{
			name: "html only", headers: "In-Reply-To: <previous@example.test>\r\n", contentType: "text/html; charset=utf-8",
			body: "<p>Thanks!</p>",
		},
		{
			name: "non-plain text", headers: "References: <previous@example.test>\r\n", contentType: "text/calendar; charset=utf-8",
			body: "BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n",
		},
		{
			name: "oversized reply", headers: "In-Reply-To: <previous@example.test>\r\n", contentType: "text/plain; charset=utf-8",
			body: strings.Repeat("a", (256<<10)+1),
		},
		{
			name: "excessive lines", headers: "In-Reply-To: <previous@example.test>\r\n", contentType: "text/plain; charset=utf-8",
			body: strings.Repeat("a\n", 10001),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := "From: sender@example.test\r\nTo: person@example.test\r\n" + tt.headers + "Content-Type: " + tt.contentType + "\r\n\r\n" + tt.body
			data, err := Build([]byte(raw), "person@example.test", syntheticEventID)
			if err != nil {
				t.Fatal(err)
			}
			var message struct{ TextBody, StrippedTextReply string }
			if err := json.Unmarshal(data, &message); err != nil {
				t.Fatal(err)
			}
			if message.StrippedTextReply != tt.want {
				t.Fatalf("reply = %q, want %q", message.StrippedTextReply, tt.want)
			}
			if strings.HasPrefix(tt.contentType, "text/plain") && !strings.Contains(message.TextBody, strings.TrimSpace(tt.body)) {
				t.Fatal("the original text body was changed")
			}
		})
	}
}

func TestIncomingPayloadVersionPreservesLegacyOutput(t *testing.T) {
	raw := []byte("From: sender@example.test\r\nTo: person@example.test\r\nIn-Reply-To: <previous@example.test>\r\n\r\nThanks!\r\n\r\nOn Mon, 2 Nov 2026 at 10:00, A <a@example.test> wrote:\r\n> Older message\r\n")
	for _, tt := range []struct {
		version PayloadVersion
		want    string
	}{{LegacyPayload, ""}, {ReplyPayload, "Thanks!"}} {
		data, err := BuildVersion(raw, "person@example.test", syntheticEventID, tt.version)
		if err != nil {
			t.Fatal(err)
		}
		var payload struct{ StrippedTextReply string }
		if err := json.Unmarshal(data, &payload); err != nil || payload.StrippedTextReply != tt.want {
			t.Fatalf("version %d did not preserve its reply output: %v", tt.version, err)
		}
		if tt.version == LegacyPayload && fmt.Sprintf("%x", sha256.Sum256(data)) != "9c01d6186ee3509a80aa208e284dcebd71a82741fbdb7b8596f6ab1f17b3c451" {
			t.Fatal("legacy payload differs from the pre-change synthetic fixture")
		}
	}
	if _, err := BuildVersion(raw, "person@example.test", syntheticEventID, PayloadVersion(99)); err != ErrInvalid {
		t.Fatalf("unsupported payload version returned %v", err)
	}
}

func TestBuildExtractsPlainReplyFromMultipart(t *testing.T) {
	raw := []byte("From: sender@example.test\r\nTo: person@example.test\r\nReferences: <previous@example.test>\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=test\r\n\r\n--test\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nYes, please.\r\n\r\nOn Mon, 2 Nov 2026 at 10:00, A <a@example.test> wrote:\r\n> Older message\r\n--test\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>Yes, please.</p>\r\n--test--\r\n")
	data, err := Build(raw, "person@example.test", syntheticEventID)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct{ TextBody, HtmlBody, StrippedTextReply string }
	if err := json.Unmarshal(data, &payload); err != nil || payload.StrippedTextReply != "Yes, please." || !strings.Contains(payload.TextBody, "Older message") || !strings.Contains(payload.HtmlBody, "Yes, please.") {
		t.Fatalf("multipart reply was not extracted from the plain-text part: %v", err)
	}
}
