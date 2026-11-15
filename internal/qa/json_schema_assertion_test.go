package qa

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestWebhookJSONSchemaValidation(t *testing.T) {
	const schema = `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","properties":{"event":{"type":"string","enum":["created","updated"]},"attempts":{"type":"integer","minimum":9007199254740993},"payload":{"type":"object","properties":{"items":{"type":"array","items":{"type":"string","minLength":2}}},"required":["items"],"additionalProperties":false}},"required":["event","attempts","payload"],"additionalProperties":false}`
	for _, tc := range []struct {
		name, body, schema, want string
		wantErr                  error
	}{
		{"match", `{"event":"created","attempts":9007199254740993,"payload":{"items":["ab","سلام"]}}`, schema, "match", nil},
		{"precise number mismatch", `{"event":"created","attempts":9007199254740992,"payload":{"items":["ab"]}}`, schema, "mismatch", nil},
		{"missing property", `{"attempts":9007199254740993,"payload":{"items":[]}}`, schema, "mismatch", nil},
		{"wrong nested type", `{"event":"created","attempts":9007199254740993,"payload":{"items":[1]}}`, schema, "mismatch", nil},
		{"additional property", `{"event":"created","attempts":9007199254740993,"payload":{"items":[],"extra":true}}`, schema, "mismatch", nil},
		{"unicode length", `{"event":"created","attempts":9007199254740993,"payload":{"items":["🙂"]}}`, schema, "mismatch", nil},
		{"boolean schema", `42`, `false`, "mismatch", nil},
		{"unsupported ref", `{}`, `{"$ref":"https://example.test/secret"}`, "", ErrInvalidJSONSchema},
		{"nested ref", `{"a":1}`, `{"properties":{"a":{"$ref":"file:///etc/passwd"}}}`, "", ErrInvalidJSONSchema},
		{"duplicate schema key", `{}`, `{"type":"object","type":"string"}`, "", ErrInvalidJSONSchema},
		{"complex enum unsupported", `{}`, `{"enum":[{}]}`, "", ErrInvalidJSONSchema},
		{"fractional multiple", `0.3`, `{"multipleOf":0.1}`, "match", nil},
		{"invalid zero multiple", `1`, `{"multipleOf":0}`, "", ErrInvalidJSONSchema},
		{"invalid negative multiple", `1`, `{"multipleOf":-1}`, "", ErrInvalidJSONSchema},
		{"fractional mismatch", `0.3`, `{"multipleOf":0.2}`, "mismatch", nil},
		{"integer decimal", `12.0`, `{"type":"integer"}`, "match", nil},
		{"additional schema mismatch", `{"extra":2}`, `{"additionalProperties":{"type":"string"}}`, "mismatch", nil},
		{"unsupported format", `"x"`, `{"type":"string","format":"email"}`, "", ErrInvalidJSONSchema},
		{"unknown keyword", `{}`, `{"requiredProperty":["missing"]}`, "", ErrInvalidJSONSchema},
		{"wrong dialect", `{}`, `{"$schema":"https://json-schema.org/draft-07/schema","type":"object"}`, "", ErrInvalidJSONSchema},
		{"schema URI is object", `{}`, `{"$schema":{"private":"value"}}`, "", ErrInvalidJSONSchema},
		{"schema URI is array", `{}`, `{"$schema":["value"]}`, "", ErrInvalidJSONSchema},
		{"invalid keyword", `{}`, `{"required":"private"}`, "", ErrInvalidJSONSchema},
		{"extreme schema exponent", `1`, `{"minimum":1e100000}`, "", ErrInvalidJSONSchema},
		{"extreme data exponent", `1e100000`, `{"type":"number"}`, "", ErrInvalidJSONDocument},
		{"duplicate data keys", `{"a":1,"a":2}`, `{}`, "", ErrInvalidJSONDocument},
		{"large data", `"` + strings.Repeat("x", 65536) + `"`, `{}`, "", ErrInvalidJSONDocument},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CheckJSONSchema(context.Background(), []byte(tc.body), []byte(tc.schema))
			if got != tc.want || !errors.Is(err, tc.wantErr) {
				t.Fatalf("got %q, %v; want %q, %v", got, err, tc.want, tc.wantErr)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := CheckJSONSchema(ctx, []byte(`{}`), []byte(`{}`)); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled check returned %v", err)
	}
}

func TestParseWebhookJSONSchemaRequest(t *testing.T) {
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{`{"schema_json":"{\"type\":\"object\"}"}`, true},
		{`{"schema_json":"{}","schema_json":"false"}`, false},
		{`{"schema_json":"{}","extra":true}`, false},
		{`{"schema_json":{}}`, false},
		{`{"schema_json":"` + strings.Repeat("x", MaxJSONSchemaAssertionRequestBytes) + `"}`, false},
	} {
		_, err := ParseJSONSchemaAssertionRequest(context.Background(), []byte(tc.body))
		if (err == nil) != tc.ok {
			t.Fatalf("valid=%v, got %v", tc.ok, err)
		}
	}
}

func TestWebhookSchemaBoundsPreventAmplificationAndIntegerOverflow(t *testing.T) {
	for _, name := range []string{"minLength", "maxLength", "minItems", "maxItems", "minProperties", "maxProperties"} {
		t.Run(name, func(t *testing.T) {
			for _, limit := range []string{"18446744073709551616", "1e100", "-1", "1.1", "65537"} {
				schema := []byte(`{"` + name + `":` + limit + `}`)
				if result, err := CheckJSONSchema(context.Background(), []byte(`"text"`), schema); !errors.Is(err, ErrInvalidJSONSchema) {
					t.Fatalf("%s=%s returned %q, %v", name, limit, result, err)
				}
			}
			for _, limit := range []string{"0", "1.0", "65536"} {
				schema := []byte(`{"` + name + `":` + limit + `}`)
				if _, err := CheckJSONSchema(context.Background(), []byte(`"text"`), schema); err != nil {
					t.Fatalf("valid %s=%s failed: %v", name, limit, err)
				}
			}
		})
	}
	names := make([]string, 65)
	for i := range names {
		names[i] = fmt.Sprintf(`"field%d"`, i)
	}
	schema := []byte(`{"items":{"required":[` + strings.Join(names, ",") + `]}}`)
	if result, err := CheckJSONSchema(context.Background(), []byte(`[{},{}]`), schema); !errors.Is(err, ErrInvalidJSONSchema) {
		t.Fatalf("oversized required list returned %q, %v", result, err)
	}
	schema = []byte(`{"items":{"required":[` + strings.Join(names[:64], ",") + `]}}`)
	if result, err := CheckJSONSchema(context.Background(), []byte(`[{},{}]`), schema); err != nil || result != "mismatch" {
		t.Fatalf("bounded required list returned %q, %v", result, err)
	}
}
