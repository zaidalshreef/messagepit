package mailtemplate

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRenderPersonalizedEmail(t *testing.T) {
	definition := Definition{
		Subject: "Welcome {{user.name}}",
		Text:    "Hello {{#user}}{{name}}{{/user}} {{#items}}[{{.}}]{{/items}}{{^items}}none{{/items}}",
		HTML:    `<p>{{user.name}}</p>{{#items}}<b>{{.}}</b>{{/items}} {{{raw}}}`,
	}
	model := json.RawMessage(`{"user":{"name":"<علي>"},"items":["<one>","two"],"raw":"<em>safe example</em>"}`)
	result, err := Render(definition, model)
	if err != nil {
		t.Fatal(err)
	}
	if result.Subject != "Welcome <علي>" || result.Text != "Hello <علي> [<one>][two]" || result.HTML != `<p>&lt;علي&gt;</p><b>&lt;one&gt;</b><b>two</b> <em>safe example</em>` {
		t.Fatalf("personalized content did not match: %#v", result)
	}
	if err := Validate(definition); err != nil {
		t.Fatalf("valid template rejected: %v", err)
	}
}

func TestRenderMissingAndNullValues(t *testing.T) {
	definition := Definition{
		Subject: "Hello {{missing}}/{{name}}",
		Text:    "{{name}}|{{#name}}present{{/name}}{{^name}}absent{{/name}}|{{#items}}[{{.}}]{{/items}}",
	}
	result, err := Render(definition, json.RawMessage(`{"name":null,"items":[null,"value"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.Subject != "Hello /" || result.Text != "|absent|[][value]" {
		t.Fatalf("missing or null values rendered incorrectly: %#v", result)
	}
}

func TestRejectUnsafeTemplatesAndModels(t *testing.T) {
	valid := Definition{Subject: "Hello {{name}}", Text: "Test {{name}}"}
	for name, template := range map[string]Definition{
		"missing subject": {Text: "hello"}, "missing body": {Subject: "hello"},
		"unclosed section":   {Subject: "hello", Text: "{{#name}}"},
		"partial":            {Subject: "hello", Text: "{{>../../private}}"},
		"delimiter":          {Subject: "hello", Text: "{{=<% %>=}}<%name%>"},
		"unsupported helper": {Subject: "hello", Text: "{{#each items}}{{.}}{{/each}}"},
		"deep nesting":       {Subject: "hello", Text: strings.Repeat("{{#x}}", 5) + "x" + strings.Repeat("{{/x}}", 5)},
		"deep path":          {Subject: "hello", Text: "{{" + strings.Repeat("a.", 17) + "a}}"},
		"long path":          {Subject: "hello", Text: "{{" + strings.Repeat("a", 257) + "}}"},
		"oversized":          {Subject: "hello", Text: strings.Repeat("x", 65537)},
	} {
		t.Run(name, func(t *testing.T) {
			if err := Validate(template); err == nil {
				t.Error("invalid template accepted")
			}
		})
	}
	for name, model := range map[string]string{
		"not object": `[]`, "null": `null`, "duplicate": `{"name":"a","name":"b"}`,
		"nested duplicate": `{"nested":{"x":1,"x":2}}`, "surrogate": `{"name":"\ud800"}`,
		"invalid utf8": "{\"name\":\"\xff\"}", "long value": `{"name":"` + strings.Repeat("x", 4097) + `"}`,
		"header injection": `{"name":"bad\r\nBcc: hidden@example.test"}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Render(valid, json.RawMessage(model)); err == nil {
				t.Error("invalid model accepted")
			}
		})
	}
	work := Definition{Subject: "Test", Text: `{{#items}}{{#items}}{{#items}}{{#items}}x{{/items}}{{/items}}{{/items}}{{/items}}`}
	var items []string
	for i := 0; i < 11; i++ {
		items = append(items, `1`)
	}
	model := `{"items":[` + strings.Join(items, ",") + `]}`
	if _, err := Render(work, json.RawMessage(model)); err == nil {
		t.Error("unbounded nested work accepted")
	}
}

func TestRenderedOutputBound(t *testing.T) {
	definition := Definition{Subject: "Hello", Text: strings.Repeat("{{name}}", 300)}
	model := json.RawMessage(`{"name":"` + strings.Repeat("x", 4096) + `"}`)
	if _, err := Render(definition, model); err == nil {
		t.Error("oversized rendered output accepted")
	}
}
