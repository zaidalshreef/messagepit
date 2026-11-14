package tools

import (
	"bytes"
	"errors"
	"io"
	"net/mail"
	"strings"
	"testing"
)

// headerFixture deliberately includes both duplicate Bcc fields and a body
// that resembles a header, so a header edit cannot satisfy the test by
// modifying the message body or only the first occurrence of a field.
func headerFixture(endings []string) ([]byte, []byte) {
	lines := []string{
		"From: Sender <sender@example.test>",
		"bCc: First <first@example.test>,",
		"\tSecond <second@example.test>",
		"BCC: Third <third@example.test>",
		"X-Bcc: untouched",
		"Subject: Synthetic message",
	}
	var result strings.Builder
	for i, line := range lines {
		result.WriteString(line)
		result.WriteString(endings[i%len(endings)])
	}
	result.WriteString(endings[len(lines)%len(endings)])
	body := []byte("Synthetic body\nBcc: this is body text\r\n\x00end")
	result.Write(body)
	return []byte(result.String()), body
}

func parseHeaderFixture(t *testing.T, message []byte) (mail.Header, []byte) {
	t.Helper()
	parsed, err := mail.ReadMessage(bytes.NewReader(message))
	if err != nil {
		t.Fatalf("parse message: %v", err)
	}
	body, err := io.ReadAll(parsed.Body)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Header, body
}

func TestMessageHeaderEditsPreserveBodiesAcrossLineEndings(t *testing.T) {
	for _, tc := range []struct {
		name    string
		endings []string
	}{
		{"CRLF", []string{"\r\n"}},
		{"LF", []string{"\n"}},
		{"mixed", []string{"\r\n", "\n", "\r\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			message, wantBody := headerFixture(tc.endings)
			const replacement = "First <first@example.test>, new@example.test"

			t.Run("set folded header", func(t *testing.T) {
				edited, err := SetMessageHeader(message, "Bcc", replacement)
				if err != nil {
					t.Fatal(err)
				}
				header, body := parseHeaderFixture(t, edited)
				if got := header["Bcc"]; len(got) != 2 || got[0] != replacement || got[1] != "Third <third@example.test>" {
					t.Fatalf("Bcc after replacement = %q", got)
				}
				if header.Get("X-Bcc") != "untouched" || header.Get("Subject") != "Synthetic message" || !bytes.Equal(body, wantBody) {
					t.Fatal("setting the header changed unrelated content")
				}
			})

			t.Run("remove all case-insensitive occurrences", func(t *testing.T) {
				edited, err := RemoveMessageHeaders(message, []string{"bcc"})
				if err != nil {
					t.Fatal(err)
				}
				header, body := parseHeaderFixture(t, edited)
				if got := header["Bcc"]; len(got) != 0 {
					t.Fatalf("Bcc remained after removal: %q", got)
				}
				if header.Get("X-Bcc") != "untouched" || header.Get("Subject") != "Synthetic message" || !bytes.Equal(body, wantBody) {
					t.Fatal("removing the header changed unrelated content")
				}
			})

			t.Run("override sender", func(t *testing.T) {
				edited, err := OverrideFromHeader(message, "relay@example.test")
				if err != nil {
					t.Fatal(err)
				}
				header, body := parseHeaderFixture(t, edited)
				from, err := mail.ParseAddress(header.Get("From"))
				if err != nil || from.Name != "Sender" || from.Address != "relay@example.test" {
					t.Fatalf("overridden From = %q, err = %v", header.Get("From"), err)
				}
				if header.Get("X-Original-From") != "sender@example.test" || !bytes.Equal(body, wantBody) {
					t.Fatal("overriding the sender lost the original or changed the body")
				}
			})
		})
	}
}

func TestSetMessageHeaderReplacesEmptyField(t *testing.T) {
	message := []byte("From: sender@example.test\nBcc:\nSubject: Empty\n\nbody")
	edited, err := SetMessageHeader(message, "Bcc", "hidden@example.test")
	if err != nil {
		t.Fatal(err)
	}
	header, body := parseHeaderFixture(t, edited)
	if got := header["Bcc"]; len(got) != 1 || got[0] != "hidden@example.test" || string(body) != "body" {
		t.Fatalf("empty Bcc was not replaced once: %q", got)
	}
}

func TestMessageHeaderEditsAtEndOfFile(t *testing.T) {
	for _, message := range []string{"From: sender@example.test\nBcc: hidden@example.test", "From: sender@example.test\nBcc: hidden@example.test\n"} {
		edited, err := SetMessageHeader([]byte(message), "Bcc", "new@example.test")
		if err != nil {
			t.Fatal(err)
		}
		header, body := parseHeaderFixture(t, edited)
		if header.Get("Bcc") != "new@example.test" || len(body) != 0 {
			t.Fatal("header-only message was not updated")
		}
		edited, err = RemoveMessageHeaders([]byte(message), []string{"Bcc"})
		if err != nil {
			t.Fatal(err)
		}
		header, body = parseHeaderFixture(t, edited)
		if len(header["Bcc"]) != 0 || header.Get("From") != "sender@example.test" || len(body) != 0 {
			t.Fatal("header-only message was not preserved after removal")
		}
	}
	result, err := RemoveMessageHeaders([]byte("Bcc: hidden@example.test"), []string{"Bcc"})
	if err != nil {
		t.Fatal(err)
	}
	header, body := parseHeaderFixture(t, result)
	if len(header) != 0 || len(body) != 0 {
		t.Fatal("removing the only header did not produce an empty message")
	}
}

func TestRemoveMessageHeadersRemovesEmptyAndRepeatedFields(t *testing.T) {
	message := []byte("From: sender@example.test\nBcc:\nBCC: hidden@example.test\nReturn-Path: <return@example.test>\n\nbody")
	edited, err := RemoveMessageHeaders(message, []string{"bcc", "return-path"})
	if err != nil {
		t.Fatal(err)
	}
	header, body := parseHeaderFixture(t, edited)
	if len(header["Bcc"]) != 0 || len(header["Return-Path"]) != 0 || string(body) != "body" {
		t.Fatalf("fields remained after removal: Bcc=%q Return-Path=%q", header["Bcc"], header["Return-Path"])
	}
}

func TestMessageHeaderEditsAfterLongUnrelatedHeader(t *testing.T) {
	message := []byte("X-Long: " + strings.Repeat("a", 70*1024) + "\r\nFrom: Sender <sender@example.test>\r\nBcc: hidden@example.test\r\n\r\nbody")
	t.Run("set", func(t *testing.T) {
		edited, err := SetMessageHeader(message, "Bcc", "other@example.test")
		if err != nil {
			t.Fatal(err)
		}
		header, body := parseHeaderFixture(t, edited)
		if got := header["Bcc"]; len(got) != 1 || got[0] != "other@example.test" || string(body) != "body" {
			t.Fatalf("Bcc after long header = %q", got)
		}
	})
	t.Run("remove", func(t *testing.T) {
		edited, err := RemoveMessageHeaders(message, []string{"Bcc"})
		if err != nil {
			t.Fatal(err)
		}
		header, body := parseHeaderFixture(t, edited)
		if len(header["Bcc"]) != 0 || string(body) != "body" {
			t.Fatal("Bcc remained or body changed after long header")
		}
	})
	t.Run("override sender", func(t *testing.T) {
		edited, err := OverrideFromHeader(message, "relay@example.test")
		if err != nil {
			t.Fatal(err)
		}
		header, body := parseHeaderFixture(t, edited)
		from, err := mail.ParseAddress(header.Get("From"))
		if err != nil || from.Address != "relay@example.test" || header.Get("X-Original-From") != "sender@example.test" || string(body) != "body" {
			t.Fatalf("sender after long header = %q, err = %v", header.Get("From"), err)
		}
	})
}

func TestMessageHeaderEditsRejectMalformedMessage(t *testing.T) {
	message := []byte("not a valid header\r\n\r\nbody")
	for name, edit := range map[string]func([]byte) ([]byte, error){
		"set":      func(msg []byte) ([]byte, error) { return SetMessageHeader(msg, "Bcc", "hidden@example.test") },
		"remove":   func(msg []byte) ([]byte, error) { return RemoveMessageHeaders(msg, []string{"Bcc"}) },
		"override": func(msg []byte) ([]byte, error) { return OverrideFromHeader(msg, "relay@example.test") },
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := edit(message); err == nil {
				t.Fatal("accepted malformed message")
			}
		})
	}
}

func TestRewriteMessageHeadersPreservesFieldsAndBody(t *testing.T) {
	for _, ending := range []string{"\r\n", "\n"} {
		message, body := headerFixture([]string{ending})
		count := 0
		edited, err := RewriteMessageHeaders(message, func(name string, field []byte) ([]byte, error) {
			if strings.EqualFold(name, "Bcc") {
				count++
				return nil, nil
			}
			if strings.EqualFold(name, "Subject") {
				return []byte("Subject: Changed" + ending), nil
			}
			return field, nil
		})
		if err != nil || count != 2 {
			t.Fatalf("rewrite failed: %v", err)
		}
		header, actualBody := parseHeaderFixture(t, edited)
		if header.Get("Subject") != "Changed" || len(header["Bcc"]) != 0 || header.Get("X-Bcc") != "untouched" || !bytes.Equal(body, actualBody) {
			t.Fatal("rewrite changed an untouched field or body")
		}
	}
	failure := errors.New("synthetic rewrite failure")
	if output, err := RewriteMessageHeaders([]byte("From: sender@example.test\r\n\r\nbody"), func(string, []byte) ([]byte, error) {
		return nil, failure
	}); !errors.Is(err, failure) || output != nil {
		t.Fatal("rewrite failure returned partial output")
	}
	if _, err := RewriteMessageHeaders([]byte("invalid header\r\n\r\nbody"), func(_ string, field []byte) ([]byte, error) {
		return field, nil
	}); err == nil {
		t.Fatal("rewrite accepted malformed headers")
	}
}
