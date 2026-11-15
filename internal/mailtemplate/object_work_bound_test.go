package mailtemplate

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestObjectContextsDoNotMultiplyUnrelatedArrays(t *testing.T) {
	items := make([]string, 100)
	for i := range items {
		items[i] = "x"
	}
	model, err := json.Marshal(map[string]any{
		"order":     map[string]any{"address": map[string]any{"details": map[string]any{"name": "علي"}, "items": items}},
		"unrelated": items,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, body, want string }{
		{"nested objects", "{{#with order}}{{#with address}}{{#with details}}{{name}}{{/with}}{{/with}}{{/with}}", "علي"},
		{"object and indexed loop", "{{#with order}}{{#with address}}{{#each items}}{{@index}}:{{this}},{{/each}}{{/with}}{{/with}}", "0:x,"},
		{"fallback", "{{#with absent}}{{#with order}}{{#with address}}not used{{/with}}{{/with}}{{else}}No address{{/with}}", "No address"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := Render(Definition{Subject: "Test", Text: tc.body}, model)
			if err != nil {
				t.Fatalf("valid object context was rejected: %v", err)
			}
			if tc.name == "object and indexed loop" {
				if !strings.HasPrefix(result.Text, tc.want) || !strings.HasSuffix(result.Text, "99:x,") {
					t.Fatalf("indexed loop returned incorrect content: %q", result.Text)
				}
			} else if result.Text != tc.want {
				t.Fatalf("got %q, want %q", result.Text, tc.want)
			}
		})
	}
}

func TestObjectContextsStillBoundArrayExpansion(t *testing.T) {
	body := "{{#with order}}{{#each items}}{{#each items}}{{#each items}}{{@index}}{{/each}}{{/each}}{{/each}}{{/with}}"
	large := json.RawMessage(`{"order":{"items":[` + strings.TrimSuffix(strings.Repeat(`1,`, 30), ",") + `]}}`)
	if _, err := Render(Definition{Subject: "Test", Text: body}, large); err == nil {
		t.Fatal("excessive nested array expansion was accepted")
	}
	result, err := Render(Definition{Subject: "Test", Text: body}, json.RawMessage(`{"order":{"items":[1,2]}}`))
	if err != nil || result.Text != "01010101" {
		t.Fatalf("bounded nested loops did not recover: %#v, %v", result, err)
	}
	ordinary := "{{#with order}}{{#items}}{{#items}}{{#items}}{{.}}{{/items}}{{/items}}{{/items}}{{/with}}"
	if _, err := Render(Definition{Subject: "Test", Text: ordinary}, large); err == nil {
		t.Fatal("excessive ordinary array sections were accepted")
	}
}

func TestIndexedLoopWorkIncludesPrivateFrame(t *testing.T) {
	model := json.RawMessage(`{"items":[` + strings.TrimSuffix(strings.Repeat(`1,`, 100), ",") + `]}`)
	definition := func(copies int) Definition {
		return Definition{Subject: "Test", Text: "{{#each items}}{{@index}}" + strings.Repeat("{{this}}", copies) + "{{/each}}"}
	}
	if _, err := Render(definition(98), model); err == nil {
		t.Fatal("indexed loop exceeded the work budget")
	}
	if result, err := Render(definition(97), model); err != nil || !strings.HasSuffix(result.Text, "99"+strings.Repeat("1", 97)) {
		t.Fatalf("bounded indexed loop did not recover: %v", err)
	}
}
