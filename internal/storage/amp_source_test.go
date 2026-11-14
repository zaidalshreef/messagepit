package storage

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mimeparser"
	"github.com/jhillyerd/enmime/v2"
)

func TestAMPSourceStoredMessage(t *testing.T) {
	oldDB, oldTenant, oldMax := config.Database, config.TenantID, config.MaxMessages
	config.Database, config.TenantID, config.MaxMessages = filepath.Join(t.TempDir(), "amp.db"), "", 0
	t.Cleanup(func() { config.Database, config.TenantID, config.MaxMessages = oldDB, oldTenant, oldMax })
	if err := InitDB(); err != nil {
		t.Fatal(err)
	}
	defer Close()
	body := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Synthetic AMP\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=B\r\n\r\n--B\r\nContent-Type: text/plain\r\n\r\nFallback\r\n--B\r\nContent-Type: text/x-amp-html; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\nPGh0bWw+QU1QPC9odG1sPg==\r\n--B\r\nContent-Type: text/html\r\n\r\n<p>HTML fallback</p>\r\n--B--\r\n")
	id, err := StoreInEnvironment(context.Background(), LegacyEnvironmentID, &body, nil)
	if err != nil {
		t.Fatal(err)
	}
	message, err := ReadMessage(id)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	var detail struct{ AMPSource *string }
	if err := json.Unmarshal(b, &detail); err != nil {
		t.Fatal(err)
	}
	if detail.AMPSource == nil || *detail.AMPSource != "<html>AMP</html>" {
		t.Fatalf("decoded AMP source missing from detail: %s", b)
	}
	if message.Text != "Fallback" || message.HTML != "<p>HTML fallback</p>" {
		t.Fatal("regular fallback changed")
	}
	// Older or damaged records may contain data that could not be captured today.
	for _, damaged := range []string{"", "bad header\r\n\r\nbody", "Content-Type: multipart/alternative; boundary=missing\r\n\r\nbody"} {
		if _, err := db.Exec("UPDATE "+tenant("mailbox_data")+" SET Email = ?, Compressed = 0 WHERE ID = ?", damaged, id); err != nil {
			t.Fatal(err)
		}
		item, err := ReadMessage(id)
		if err == nil && item.AMPSource != nil {
			t.Fatal("damaged record unexpectedly exposed AMP source")
		}
	}
	if _, err := db.Exec("UPDATE "+tenant("mailbox_data")+" SET Email = ?, Compressed = 0 WHERE ID = ?", string(body), id); err != nil {
		t.Fatal(err)
	}
	message, err = ReadMessage(id)
	if err != nil || message.AMPSource == nil || *message.AMPSource != "<html>AMP</html>" {
		t.Fatal("AMP source did not recover after restoring the message")
	}
}

func TestAMPSourceBoundariesAndMalformedParts(t *testing.T) {
	alternative := func(parts ...string) string {
		return "From: sender@example.test\r\nTo: recipient@example.test\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=B\r\n\r\n" + strings.Join(parts, "") + "--B--\r\n"
	}
	part := func(headers, content string) string {
		return "--B\r\n" + headers + "\r\n\r\n" + content + "\r\n"
	}
	text := part("Content-Type: text/plain; charset=utf-8", "Fallback")
	amp := func(headers, content string) string {
		return part("Content-Type: text/x-amp-html; charset=utf-8"+headers, content)
	}
	const source = `<html><script>doNotExecute()</script><img src="https://example.test/never-fetch"></html>`
	cases := []struct {
		name, raw   string
		want        *string
		unavailable bool
	}{
		{"normal", alternative(text, amp("", source)), ptrAMP(source), false},
		{"inline alternative", alternative(text, amp("\r\nContent-Disposition: inline", source)), ptrAMP(source), false},
		{"empty", alternative(text, amp("", "")), ptrAMP(""), false},
		{"no alternative", alternative(text), nil, false},
		{"decoded at limit", alternative(text, amp("", strings.Repeat("x", maxAMPSourceBytes))), ptrAMP(strings.Repeat("x", maxAMPSourceBytes)), false},
		{"decoded above limit", alternative(text, amp("", strings.Repeat("x", maxAMPSourceBytes+1))), nil, true},
		{"ambiguous parts", alternative(text, amp("", "one"), amp("", "two")), nil, true},
		{"malformed base64", alternative(text, amp("\r\nContent-Transfer-Encoding: base64", "PGh0bWw+!PC9odG1sPg==")), nil, true},
		{"unknown transfer encoding", alternative(text, amp("\r\nContent-Transfer-Encoding: invalid", source)), nil, true},
		{"unsupported charset", strings.Replace(alternative(text, amp("", source)), "text/x-amp-html; charset=utf-8", "text/x-amp-html; charset=no-such-charset", 1), nil, true},
		{"attachment", alternative(text, amp("\r\nContent-Disposition: attachment; filename=source.html", source)), nil, false},
		{"filename", alternative(text, part("Content-Type: text/x-amp-html; name=source.html", source)), nil, false},
		{"content id", alternative(text, amp("\r\nContent-ID: <file@example.test>", source)), nil, false},
		{"attached container", strings.Replace(alternative(text, amp("", source)), "Content-Type: multipart/alternative; boundary=B", "Content-Type: multipart/alternative; boundary=B\r\nContent-Disposition: attachment; filename=forwarded.eml", 1), nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env, err := mimeparser.New().ReadEnvelope(strings.NewReader(tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			got, unavailable := inspectAMPSource(env)
			if unavailable != tc.unavailable || (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
				t.Fatalf("AMP source present=%v unavailable=%v; want present=%v unavailable=%v", got != nil, unavailable, tc.want != nil, tc.unavailable)
			}
		})
	}
}

func ptrAMP(value string) *string { return &value }

func TestAMPSourceParserWarnings(t *testing.T) {
	raw := "From: sender@example.test\r\nTo: recipient@example.test\r\nContent-Type: multipart/alternative; boundary=B\r\n\r\n--B\r\nContent-Type: text/html\r\n\r\n<p>Fallback</p>\r\n--B\r\nContent-Type: text/x-amp-html\r\n\r\nAMP\r\n--B--\r\n"
	env, err := mimeparser.New().ReadEnvelope(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if source, unavailable := inspectAMPSource(env); source == nil || *source != "AMP" || unavailable {
		t.Fatal("generated plain-text fallback incorrectly hid valid AMP")
	}
	env.Root.Errors = append(env.Root.Errors, &enmime.Error{Name: enmime.ErrorPlainTextFromHTML, Severe: true})
	if source, unavailable := inspectAMPSource(env); source != nil || !unavailable {
		t.Fatal("severe parser error did not hide AMP")
	}
}

func TestAMPSourceMIMEPartLimit(t *testing.T) {
	body := "MIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=B\r\n\r\n" + strings.Repeat("--B\r\nContent-Type: text/plain\r\n\r\nx\r\n", mimeparser.MaxParts+1) + "--B--\r\n"
	if _, err := mimeparser.New().ReadEnvelope(strings.NewReader(body)); !mimeparser.IsPartLimitError(err) {
		t.Fatalf("too many parts error = %v", err)
	}
}

func TestAMPSourceEmptyOrMalformedMessage(t *testing.T) {
	for _, env := range []*enmime.Envelope{nil, {}} {
		if source, unavailable := inspectAMPSource(env); source != nil || unavailable {
			t.Fatal("empty MIME tree exposed AMP source")
		}
	}
	for _, raw := range []string{"", "invalid header\r\n\r\nbody", "MIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=missing\r\n\r\nno boundary"} {
		env, err := mimeparser.New().ReadEnvelope(strings.NewReader(raw))
		if err != nil {
			continue // The message is rejected by the existing parser.
		}
		if source, _ := inspectAMPSource(env); source != nil {
			t.Fatal("malformed MIME unexpectedly exposed AMP source")
		}
	}
}
