package qa

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestWebhookHMACSHA256Check(t *testing.T) {
	// Public test vector from the published webhook signature reference.
	const digest = "757107ea0eb2509fc211221cce984b8a37570b6d7586c22c46f4379c8b043e17"
	assertion := WebhookHMACAssertion{Header: "x-signature", Secret: "It's a Secret to Everybody", Prefix: "sha256="}
	for _, tc := range []struct {
		name, body, headers, result string
		assertion                   WebhookHMACAssertion
		err                         error
	}{
		{"published vector", "Hello, World!", `{"X-Signature":["sha256=` + digest + `"]}`, "match", assertion, nil},
		{"uppercase hex", "Hello, World!", `{"X-Signature":["sha256=` + strings.ToUpper(digest) + `"]}`, "match", assertion, nil},
		{"changed body", "Hello, World!\n", `{"X-Signature":["sha256=` + digest + `"]}`, "mismatch", assertion, nil},
		{"wrong secret", "Hello, World!", `{"X-Signature":["sha256=` + digest + `"]}`, "mismatch", WebhookHMACAssertion{Header: "X-Signature", Secret: "different", Prefix: "sha256="}, nil},
		{"missing", "Hello, World!", `{"Other":["data"]}`, "missing", assertion, nil},
		{"wrong prefix", "Hello, World!", `{"X-Signature":["SHA256=` + digest + `"]}`, "mismatch", assertion, nil},
		{"malformed hex", "Hello, World!", `{"X-Signature":["sha256=invalid"]}`, "mismatch", assertion, nil},
		{"multiple values", "Hello, World!", `{"X-Signature":["sha256=` + digest + `","wrong"]}`, "", assertion, ErrInvalidHeaderDocument},
		{"case-variant values", "Hello, World!", `{"X-Signature":["sha256=` + digest + `"],"x-signature":["wrong"]}`, "", assertion, ErrInvalidHeaderDocument},
		{"invalid stored header", "Hello, World!", `{"X-Signature":[42]}`, "", assertion, ErrInvalidHeaderDocument},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CheckWebhookHMAC(context.Background(), []byte(tc.body), []byte(tc.headers), tc.assertion)
			if got != tc.result || !errors.Is(err, tc.err) {
				t.Errorf("got %q, %v; want %q, %v", got, err, tc.result, tc.err)
			}
		})
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := CheckWebhookHMAC(canceled, nil, []byte(`{}`), assertion); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled check returned %v", err)
	}
}

func TestParseWebhookHMACRequest(t *testing.T) {
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{`{"header":"X-Signature","secret":"synthetic","prefix":"sha256="}`, true},
		{`{"header":"X-Signature","secret":"synthetic"}`, true},
		{`{"header":"bad header","secret":"synthetic"}`, false},
		{`{"header":"X-Signature","secret":""}`, false},
		{`{"header":"X-Signature","secret":"one","secret":"two"}`, false},
		{`{"header":"X-Signature","secret":"synthetic","extra":1}`, false},
		{`{"header":"X-Signature","secret":"` + strings.Repeat("x", 1025) + `"}`, false},
	} {
		_, err := ParseWebhookHMACRequest(context.Background(), []byte(tc.body))
		if (err == nil) != tc.ok {
			t.Fatalf("valid=%t, err=%v", tc.ok, err)
		}
	}
	// Invalid UTF-8 must not be silently normalized into another secret.
	data, _ := json.Marshal(map[string]string{"header": "X-Signature", "secret": "synthetic"})
	data = append(data[:len(data)-2], 0xff, '"', '}')
	if _, err := ParseWebhookHMACRequest(context.Background(), data); err == nil {
		t.Fatal("invalid UTF-8 accepted")
	}
}
