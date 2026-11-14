package mailtemplate

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestArrayLoopElseRendersEmptyAndNonemptyLists(t *testing.T) {
	definition := Definition{
		Subject: "Receipt {{#each items}}{{.}} {{else}}empty{{/each}}",
		Text:    "{{#each items}}[{{.}}]{{else}}No items for {{name}}{{/each}}",
		HTML:    "{{#each items}}<b>{{.}}</b>{{else}}<p>{{name}}</p>{{/each}}",
	}
	for _, tc := range []struct{ name, data, subject, text, html string }{
		{"populated", `{"name":"<Ali>","items":["<one>","tea"]}`, "Receipt <one> tea ", "[<one>][tea]", "<b>&lt;one&gt;</b><b>tea</b>"},
		{"empty", `{"name":"<Ali>","items":[]}`, "Receipt empty", "No items for <Ali>", "<p>&lt;Ali&gt;</p>"},
		{"null", `{"name":"<Ali>","items":null}`, "Receipt empty", "No items for <Ali>", "<p>&lt;Ali&gt;</p>"},
		{"missing", `{"name":"<Ali>"}`, "Receipt empty", "No items for <Ali>", "<p>&lt;Ali&gt;</p>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := Render(definition, json.RawMessage(tc.data))
			if err != nil || result.Subject != tc.subject || result.Text != tc.text || result.HTML != tc.html {
				t.Fatalf("unexpected result: %#v, %v", result, err)
			}
		})
	}
}

func TestArrayLoopElseRespectsNestedScopesAndValidation(t *testing.T) {
	definition := Definition{Subject: "Groups", Text: "{{#each groups}}({{name}}:{{#each items}}{{.}}{{else}}empty {{name}}{{/each}}){{/each}}"}
	result, err := Render(definition, json.RawMessage(`{"groups":[{"name":"A","items":["one"]},{"name":"B","items":[]},{"name":"C"}]}`))
	if err != nil || result.Text != "(A:one)(B:empty B)(C:empty C)" {
		t.Fatalf("nested scopes rendered incorrectly: %#v, %v", result, err)
	}
	active := Definition{Subject: "Groups", Text: "{{#each groups}}{{#each items}}item{{else}}{{#each fallback}}{{.}}{{/each}}{{/each}}{{/each}}"}
	if result, err := Render(active, json.RawMessage(`{"groups":[{"items":[1],"fallback":"not an array"}]}`)); err != nil || result.Text != "item" {
		t.Fatalf("inactive fallback was evaluated: %#v, %v", result, err)
	}
	if _, err := Render(active, json.RawMessage(`{"groups":[{"items":[],"fallback":"not an array"}]}`)); err == nil {
		t.Fatal("active fallback accepted an invalid nested loop")
	}
	nested := Definition{Subject: "Groups", Text: "{{#each items}}item{{else}}{{#each fallback}}{{.}}{{else}}nothing for {{name}}{{/each}}{{/each}}"}
	for _, model := range []string{`{"name":"Ali"}`, `{"name":"Ali","items":null,"fallback":[]}`} {
		if result, err := Render(nested, json.RawMessage(model)); err != nil || result.Text != "nothing for Ali" {
			t.Fatalf("nested fallback rendered incorrectly: %#v, %v", result, err)
		}
	}
	for _, model := range []string{`{"items":false}`, `{"items":7}`, `{"items":{}}`, `{"items":"value"}`} {
		if _, err := Render(Definition{Subject: "Test", Text: "{{#each items}}item{{else}}none{{/each}}"}, json.RawMessage(model)); err == nil {
			t.Fatal("non-array input was accepted")
		}
	}
}

func TestArrayLoopElseRejectsInvalidSyntaxAndRemainsBounded(t *testing.T) {
	for _, text := range []string{
		"{{#each items}}a{{else}}b{{else}}c{{/each}}",
		"{{#each items}}{{#inside}}a{{else}}b{{/inside}}{{/each}}",
		"{{#each items}}a{{else if other}}b{{/each}}",
		"{{#each items}}a{{else}}b{{/items}}",
		"{{#each items}}a{{else}}b",
	} {
		if err := Validate(Definition{Subject: "Test", Text: text}); err == nil {
			t.Fatalf("invalid syntax accepted: %s", text)
		}
	}
	legacy := Definition{Subject: "Legacy", Text: "{{else}} {{#each}}[{{.}}]{{/each}}"}
	if result, err := Render(legacy, json.RawMessage(`{"else":"old","each":["one"]}`)); err != nil || result.Text != "old [one]" {
		t.Fatalf("existing variables or sections changed: %#v, %v", result, err)
	}
	oversized := Definition{Subject: "Test", Text: "{{#each items}}x{{else}}" + strings.Repeat("{{value}}", 300) + "{{/each}}"}
	if _, err := Render(oversized, json.RawMessage(`{"items":[],"value":"`+strings.Repeat("x", 4096)+`"}`)); err == nil {
		t.Fatal("oversized fallback output was accepted")
	}
	if result, err := Render(oversized, json.RawMessage(`{"items":["ok"]}`)); err != nil || result.Text != "x" {
		t.Fatalf("render did not recover after oversized fallback: %#v, %v", result, err)
	}
}
