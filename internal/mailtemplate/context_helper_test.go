package mailtemplate

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestObjectContextHelperRendersAndEscapes(t *testing.T) {
	definition := Definition{
		Subject: "{{#with user}}Hello {{name}}{{else}}Hello visitor{{/with}}",
		Text:    "{{#with user}}{{this.name}}/{{name}}/{{city}}{{else}}Missing {{name}}{{/with}}",
		HTML:    "{{#with user}}<p>{{this.name}} / {{{this.name}}}</p>{{else}}<i>Missing</i>{{/with}}",
	}
	for _, tc := range []struct{ model, subject, text, html string }{
		{`{"name":"root","city":"Riyadh","user":{"name":"<علي>"}}`, "Hello <علي>", "<علي>/<علي>/Riyadh", "<p>&lt;علي&gt; / <علي></p>"},
		{`{"name":"root","user":{}}`, "Hello root", "/root/", "<p> / </p>"},
		{`{"name":"root"}`, "Hello visitor", "Missing root", "<i>Missing</i>"},
		{`{"name":"root","user":null}`, "Hello visitor", "Missing root", "<i>Missing</i>"},
	} {
		result, err := Render(definition, json.RawMessage(tc.model))
		if err != nil || result.Subject != tc.subject || result.Text != tc.text || result.HTML != tc.html {
			t.Fatalf("unexpected object context: %#v, %v", result, err)
		}
	}
}

func TestObjectContextHelperNestedWithLoopsAndFallback(t *testing.T) {
	definition := Definition{Subject: "Groups", Text: "{{#each groups}}[{{@index}}:{{#with this.owner}}{{this.name}}/{{#each this.items}}{{@index}}={{this}}{{else}}none{{/each}}{{else}}missing={{this.name}}{{/with}}]{{/each}}"}
	data := json.RawMessage(`{"name":"root","groups":[{"name":"A","owner":{"name":"Ali","items":["one","two"]}},{"name":"B"},{"owner":{"name":"Sara","items":[]}}]}`)
	result, err := Render(definition, data)
	if err != nil || result.Text != "[0:Ali/0=one1=two][1:missing=B][2:Sara/none]" {
		t.Fatalf("unexpected nested context: %#v, %v", result, err)
	}
	if _, err := Render(definition, json.RawMessage(`{"groups":[{"owner":{"items":"wrong"}}]}`)); err == nil {
		t.Fatal("active nested loop accepted a non-array")
	}
	if result, err := Render(definition, json.RawMessage(`{"groups":[{"name":"recover"}]}`)); err != nil || result.Text != "[0:missing=recover]" {
		t.Fatalf("object helper did not recover: %#v, %v", result, err)
	}
	inactive := Definition{Subject: "Test", Text: "{{#with user}}{{name}}{{else}}{{#each invalid}}{{this}}{{/each}}{{/with}}"}
	if result, err := Render(inactive, json.RawMessage(`{"user":{"name":"safe"},"invalid":"not an array"}`)); err != nil || result.Text != "safe" {
		t.Fatalf("inactive fallback was evaluated: %#v, %v", result, err)
	}
	if _, err := Render(inactive, json.RawMessage(`{"invalid":"not an array"}`)); err == nil {
		t.Fatal("active fallback accepted an invalid loop")
	}
}

func TestObjectContextHelperPreservesWhitespaceAndNamedFields(t *testing.T) {
	definition := Definition{Subject: "Test", Text: "{{Dctx}}\n{{#with user}}\n{{this.Dctx}}/{{Dctx}}\n{{/with}}\n{{#each missing}}{{@index}}{{/each}}"}
	first, second := contextAliases(definition)
	model, err := json.Marshal(map[string]any{"Dctx": "root", first: "one", second: "two", "user": map[string]any{"Dctx": "child", first: "other"}})
	if err != nil {
		t.Fatal(err)
	}
	if result, err := Render(definition, model); err != nil || result.Text != "root\nchild/child\n" {
		t.Fatalf("whitespace or application fields changed: %#v, %v", result, err)
	}
}

func TestObjectContextHelperRejectsInvalidAndRemainsBounded(t *testing.T) {
	definition := Definition{Subject: "Test", Text: "{{#with user}}{{name}}{{else}}none{{/with}}"}
	for _, data := range []string{`{"user":false}`, `{"user":42}`, `{"user":"x"}`, `{"user":[]}`} {
		if _, err := Render(definition, json.RawMessage(data)); err == nil {
			t.Fatalf("non-object accepted: %s", data)
		}
	}
	for _, body := range []string{
		"{{#with user extra}}x{{/with}}", "{{#with user}}x{{else}}a{{else}}b{{/with}}",
		"{{#with user}}x{{/user}}", "{{#with user}}{{@index}}{{/with}}", "{{#with user}}x{{else if other}}y{{/with}}",
	} {
		if err := Validate(Definition{Subject: "Test", Text: body}); err == nil {
			t.Fatalf("invalid helper syntax accepted: %s", body)
		}
	}
	large := Definition{Subject: "Test", Text: "{{#with user}}" + strings.Repeat("{{value}}", 300) + "{{/with}}"}
	if _, err := Render(large, json.RawMessage(`{"user":{"value":"`+strings.Repeat("x", 4096)+`"}}`)); err == nil {
		t.Fatal("oversized helper output accepted")
	}
	if result, err := Render(large, json.RawMessage(`{"user":{"value":"ok"}}`)); err != nil || len(result.Text) != 600 {
		t.Fatalf("bounded rendering did not recover: %#v, %v", result, err)
	}
	legacy := Definition{Subject: "Test", Text: "{{with}}/{{#with}}{{this}}{{/with}}/{{this.name}}"}
	if result, err := Render(legacy, json.RawMessage(`{"with":{"this":"legacy"},"this":{"name":"old"}}`)); err != nil || !strings.HasSuffix(result.Text, "/legacy/old") {
		t.Fatalf("legacy with field changed: %#v, %v", result, err)
	}
}
