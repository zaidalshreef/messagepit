package qa

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestWebhookHMACBase64(t *testing.T) {
	// Base64 of the published HMAC-SHA256 vector for this key and body.
	const signature = "dXEH6g6yUJ/CESIczphLijdXC211hsIsRvQ3nIsEPhc="
	check := WebhookHMACAssertion{Header: "x-signature", Secret: "It's a Secret to Everybody", Encoding: "base64"}
	for _, tc := range []struct {
		name, signature, body, result string
		check                         WebhookHMACAssertion
	}{
		{"match", signature, "Hello, World!", "match", check},
		{"wrong body", signature, "Hello, World!\n", "mismatch", check},
		{"wrong key", signature, "Hello, World!", "mismatch", WebhookHMACAssertion{Header: "x-signature", Secret: "different", Encoding: "base64"}},
		{"prefix", "v1=" + signature, "Hello, World!", "match", WebhookHMACAssertion{Header: "x-signature", Secret: check.Secret, Encoding: "base64", Prefix: "v1="}},
		{"wrong prefix", signature, "Hello, World!", "mismatch", WebhookHMACAssertion{Header: "x-signature", Secret: check.Secret, Encoding: "base64", Prefix: "v1="}},
		{"missing padding", strings.TrimSuffix(signature, "="), "Hello, World!", "mismatch", check},
		{"nonzero padding bits", strings.TrimSuffix(signature, "c=") + "d=", "Hello, World!", "mismatch", check},
		{"URL alphabet", strings.ReplaceAll(signature, "/", "_"), "Hello, World!", "mismatch", check},
		{"invalid character", "!" + signature[1:], "Hello, World!", "mismatch", check},
		{"hex mode", signature, "Hello, World!", "mismatch", WebhookHMACAssertion{Header: "x-signature", Secret: check.Secret}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headers, err := json.Marshal(map[string][]string{"X-Signature": {tc.signature}})
			if err != nil {
				t.Fatal(err)
			}
			got, err := CheckWebhookHMAC(context.Background(), []byte(tc.body), headers, tc.check)
			if err != nil || got != tc.result {
				t.Fatalf("got %q, %v; want %q", got, err, tc.result)
			}
		})
	}
	for _, headers := range []string{
		`{"X-Signature":["one","two"]}`,
		`{"X-Signature":["one"],"x-signature":["two"]}`,
		`{"X-Signature":["invalid\nvalue"]}`,
	} {
		if _, err := CheckWebhookHMAC(context.Background(), nil, []byte(headers), check); !errors.Is(err, ErrInvalidHeaderDocument) {
			t.Fatalf("invalid captured headers returned %v", err)
		}
	}
	if got, err := CheckWebhookHMAC(context.Background(), nil, []byte(`{}`), check); err != nil || got != "missing" {
		t.Fatalf("missing signature returned %q, %v", got, err)
	}
}

func TestParseWebhookHMACEncoding(t *testing.T) {
	for _, tc := range []struct {
		body, encoding string
		valid          bool
	}{
		{`{"header":"X-Signature","secret":"synthetic"}`, "", true},
		{`{"header":"X-Signature","secret":"synthetic","encoding":"hex"}`, "hex", true},
		{`{"header":"X-Signature","secret":"synthetic","encoding":"base64"}`, "base64", true},
		{`{"header":"X-Signature","secret":"synthetic","encoding":"base64","prefix":"v1="}`, "base64", true},
		{`{"header":"X-Signature","secret":"synthetic","encoding":""}`, "", false},
		{`{"header":"X-Signature","secret":"synthetic","encoding":"BASE64"}`, "", false},
		{`{"header":"X-Signature","secret":"synthetic","encoding":null}`, "", false},
		{`{"header":"X-Signature","secret":"synthetic","encoding":12}`, "", false},
		{`{"header":"X-Signature","secret":"synthetic","encoding":"hex","encoding":"base64"}`, "", false},
		{`{"header":"X-Signature","secret":"synthetic","encoding":"base64","extra":1}`, "", false},
	} {
		got, err := ParseWebhookHMACRequest(context.Background(), []byte(tc.body))
		if (err == nil) != tc.valid || tc.valid && got.Encoding != tc.encoding {
			t.Fatalf("valid=%t, encoding=%q, err=%v", tc.valid, got.Encoding, err)
		}
	}
}
