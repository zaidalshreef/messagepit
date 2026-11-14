package inboundemail

import (
	"bytes"
	"encoding/json"
	"errors"
	"mime"
	"strings"
	"testing"
)

const syntheticEmail = "From: =?UTF-8?Q?Lina_=D8=B1=D9=8A=D8=A7=D8=B6?= <sender@example.test>\r\n" +
	"To: Team <team+case42@example.test>, second@example.test\r\n" +
	"Cc: Copy <copy@example.test>\r\n" +
	"Bcc: Hidden <hidden@example.test>\r\n" +
	"Reply-To: replies@example.test\r\n" +
	"Subject: =?UTF-8?B?2YXYsdit2KjYpw==?=\r\n" +
	"Date: Thu, 5 Nov 2026 16:33:54 -0500\r\n" +
	"X-Trace: one\r\nX-Trace: two\r\n" +
	"MIME-Version: 1.0\r\n" +
	"Content-Type: multipart/mixed; boundary=outer\r\n\r\n" +
	"--outer\r\nContent-Type: multipart/alternative; boundary=inner\r\n\r\n" +
	"--inner\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nHello مرحبا\r\n" +
	"--inner\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>Hello مرحبا</p>\r\n" +
	"--inner--\r\n" +
	"--outer\r\nContent-Type: image/png; name=inline.png\r\n" +
	"Content-Disposition: inline; filename=inline.png\r\nContent-ID: <image@example.test>\r\n" +
	"Content-Transfer-Encoding: base64\r\n\r\nAQIDBAU=\r\n" +
	"--outer\r\nContent-Type: application/octet-stream; name=sample.bin\r\n" +
	"Content-Disposition: attachment; filename=sample.bin\r\n" +
	"Content-Transfer-Encoding: base64\r\n\r\nAAH+/w==\r\n--outer--\r\n"

const syntheticEventID = "12345678-1234-4234-8234-123456789abc"

func TestBuildIncludesParsedMessageAndAttachments(t *testing.T) {
	first, err := Build([]byte(syntheticEmail), "team+case42@example.test", syntheticEventID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Build([]byte(syntheticEmail), "team+case42@example.test", syntheticEventID)
	if err != nil || !bytes.Equal(first, second) {
		t.Fatal("the same incoming event did not produce a stable payload")
	}
	var message struct {
		FromName, MessageStream, From, To, Cc, Bcc, OriginalRecipient, Subject, MessageID, ReplyTo, MailboxHash, Date, TextBody, HtmlBody, StrippedTextReply string
		FromFull                                                                                                                                             struct{ Email, Name, MailboxHash string }
		ToFull, CcFull, BccFull                                                                                                                              []struct{ Email, Name, MailboxHash string }
		Headers                                                                                                                                              []struct{ Name, Value string }
		Attachments                                                                                                                                          []struct {
			Name, ContentType, ContentID string
			Content                      []byte
			ContentLength                int
		}
	}
	if err := json.Unmarshal(first, &message); err != nil {
		t.Fatal(err)
	}
	if message.From != "sender@example.test" || message.FromFull.Email != message.From || message.FromName != "Lina رياض" || message.FromFull.Name != message.FromName {
		t.Fatal("sender was not preserved")
	}
	if message.MessageStream != "inbound" || message.MessageID != syntheticEventID || message.OriginalRecipient != "team+case42@example.test" || message.MailboxHash != "case42" {
		t.Fatal("incoming identity or plus-address hash is incorrect")
	}
	if len(message.ToFull) != 2 || message.ToFull[0].Email != message.OriginalRecipient || message.ToFull[0].MailboxHash != "case42" || len(message.CcFull) != 1 || len(message.BccFull) != 1 || message.BccFull[0].Email != "hidden@example.test" {
		t.Fatal("recipient lists were not preserved")
	}
	if message.Subject != "مرحبا" || message.ReplyTo != "replies@example.test" || !strings.Contains(message.TextBody, "Hello مرحبا") || !strings.Contains(message.HtmlBody, "<p>Hello مرحبا</p>") || message.StrippedTextReply != "" || message.Date != "Thu, 5 Nov 2026 16:33:54 -0500" {
		t.Fatal("message content was not preserved")
	}
	var traces []string
	for _, header := range message.Headers {
		if strings.EqualFold(header.Name, "X-Trace") {
			traces = append(traces, header.Value)
		}
	}
	if len(traces) != 2 || traces[0] != "one" || traces[1] != "two" {
		t.Fatal("repeated message headers were not preserved")
	}
	if len(message.Attachments) != 2 {
		t.Fatalf("expected inline and regular attachments, got %d", len(message.Attachments))
	}
	byName := make(map[string][]byte)
	for _, part := range message.Attachments {
		if part.ContentLength != len(part.Content) {
			t.Fatal("attachment length does not match its decoded bytes")
		}
		if part.Name == "inline.png" {
			mediaType, _, err := mime.ParseMediaType(part.ContentType)
			if err != nil || part.ContentID != "image@example.test" || mediaType != "image/png" {
				t.Fatal("inline attachment metadata was lost")
			}
		}
		byName[part.Name] = part.Content
	}
	if !bytes.Equal(byName["inline.png"], []byte{1, 2, 3, 4, 5}) || !bytes.Equal(byName["sample.bin"], []byte{0, 1, 254, 255}) {
		t.Fatal("attachment bytes changed")
	}
}

func TestBuildRejectsInvalidInputAndOversizedRawMessage(t *testing.T) {
	for _, recipient := range []string{"", "not an address", "Name <person@example.test>", "person@example.test\r\nBcc: other@example.test"} {
		if _, err := Build([]byte(syntheticEmail), recipient, syntheticEventID); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid recipient accepted: %q", recipient)
		}
	}
	if _, err := Build([]byte(syntheticEmail), "person@example.test", "not-a-uuid"); !errors.Is(err, ErrInvalid) {
		t.Fatal("invalid event ID accepted")
	}
	if _, err := Build([]byte("To: person@example.test\r\n\r\nbody"), "person@example.test", syntheticEventID); !errors.Is(err, ErrInvalid) {
		t.Fatal("message without a sender accepted")
	}
	if _, err := Build(bytes.Repeat([]byte("a"), MaxRawBytes+1), "person@example.test", syntheticEventID); !errors.Is(err, ErrTooLarge) {
		t.Fatal("oversized captured message accepted")
	}
}

func TestBuildRejectsCorruptAttachmentAndOversizedEncodedPayload(t *testing.T) {
	broken := strings.Replace(syntheticEmail, "AAH+/w==", "not!base64", 1)
	if _, err := Build([]byte(broken), "person@example.test", syntheticEventID); !errors.Is(err, ErrInvalid) {
		t.Fatal("malformed attachment was accepted")
	}
	// JSON expands control characters even when the original MIME is within its limit.
	large := []byte("From: sender@example.test\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + strings.Repeat("\x01", MaxPayloadBytes/6))
	if _, err := Build(large, "person@example.test", syntheticEventID); !errors.Is(err, ErrTooLarge) {
		t.Fatal("oversized encoded payload was accepted")
	}
}

func TestBuildPreservesTextAttachmentBytesAcrossTransferEncodings(t *testing.T) {
	for _, test := range []struct {
		name, encoding, body string
	}{
		{name: "base64", encoding: "base64", body: "Y2Fm6Q=="},
		{name: "wrapped base64", encoding: "base64", body: " Y2Fm\r\n 6Q=="},
		{name: "unpadded base64", encoding: "base64", body: "Y2Fm6Q"},
		{name: "quoted-printable", encoding: "quoted-printable", body: "caf=E9"},
		{name: "8bit", encoding: "8bit", body: string([]byte{'c', 'a', 'f', 0xe9})},
	} {
		t.Run(test.name, func(t *testing.T) {
			part := "--outer\r\nContent-Type: text/plain; charset=iso-8859-1\r\n" +
				"Content-Disposition: attachment; filename=cafe.txt\r\nContent-Transfer-Encoding: " + test.encoding + "\r\n\r\n" + test.body + "\r\n--outer--\r\n"
			raw := strings.Replace(syntheticEmail, "--outer--\r\n", part, 1)
			encoded, err := Build([]byte(raw), "recipient@example.test", syntheticEventID)
			if err != nil {
				t.Fatal(err)
			}
			var payload struct {
				Attachments []struct {
					Name, ContentType string
					Content           []byte
				}
			}
			if err := json.Unmarshal(encoded, &payload); err != nil {
				t.Fatal(err)
			}
			for _, part := range payload.Attachments {
				if part.Name == "cafe.txt" {
					if !bytes.Equal(part.Content, []byte{'c', 'a', 'f', 0xe9}) {
						t.Fatal("text attachment bytes were transcoded")
					}
					mediaType, parameters, err := mime.ParseMediaType(part.ContentType)
					if err != nil || mediaType != "text/plain" || parameters["charset"] != "iso-8859-1" {
						t.Fatal("text attachment charset was lost")
					}
					return
				}
			}
			t.Fatal("text attachment was not included")
		})
	}
}
