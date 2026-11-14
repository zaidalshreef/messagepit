package mailtemplate

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestArrayLoopCurrentItem(t *testing.T) {
	definition := Definition{
		Subject: "Items: {{#each items}}{{this}} {{/each}}",
		Text:    "{{#each items}}[{{this}}]{{/each}}",
		HTML:    "{{#each items}}<b>{{this}}</b><i>{{{this}}}</i><u>{{& this}}</u>{{/each}}",
	}
	model := json.RawMessage(`{"items":["<bread>","قهوة"]}`)
	if err := Validate(definition); err != nil {
		t.Fatalf("current-item template was rejected: %v", err)
	}
	result, err := Render(definition, model)
	if err != nil || result.Subject != "Items: <bread> قهوة " || result.Text != "[<bread>][قهوة]" ||
		result.HTML != "<b>&lt;bread&gt;</b><i><bread></i><u><bread></u><b>قهوة</b><i>قهوة</i><u>قهوة</u>" {
		t.Fatalf("current-item content or escaping differed: %#v, %v", result, err)
	}
}

func TestArrayLoopEachCurrentItemAndElse(t *testing.T) {
	definition := Definition{
		Subject: "Groups",
		Text:    "{{#each groups}}({{#each this}}[{{this}}]{{else}}empty for {{owner}}{{/each}}){{/each}}",
	}
	result, err := Render(definition, json.RawMessage(`{"owner":"QA","groups":[["A","B"],[],["علي"]]}`))
	if err != nil || result.Text != "([A][B])(empty for QA)([علي])" {
		t.Fatalf("nested current-item arrays differed: %#v, %v", result, err)
	}
	if _, err := Render(definition, json.RawMessage(`{"groups":[["ok"],"invalid"]}`)); err == nil {
		t.Fatal("non-array current-item loop was accepted")
	}
	if result, err := Render(definition, json.RawMessage(`{"groups":[["recovered"]]}`)); err != nil || result.Text != "([recovered])" {
		t.Fatalf("valid nested loop did not recover: %#v, %v", result, err)
	}
}

func TestArrayLoopCurrentItemPreservesExistingContexts(t *testing.T) {
	for _, body := range []string{
		"{{#each items}}[{{this}}]{{/each}}",
		"{{#each items}}{{#this}}yes={{this}}{{/this}}{{^this}}empty{{/this}}{{/each}}",
		"{{#each items}}{{#detail}}[{{this}}]{{/detail}}{{/each}}",
		"{{#each items}}{{#each this}}{{this}}{{else}}none{{/each}}{{/each}}",
	} {
		dot := strings.ReplaceAll(body, "this", ".")
		for _, model := range []json.RawMessage{
			json.RawMessage(`{"items":["one",0,false,null,""]}`),
			json.RawMessage(`{"items":[{"detail":"child"},{"detail":null}]}`),
			json.RawMessage(`{"items":[["one"],[],["two"]]}`),
		} {
			current, currentErr := Render(Definition{Subject: "Test", Text: body}, model)
			baseline, baselineErr := Render(Definition{Subject: "Test", Text: dot}, model)
			if (currentErr != nil) != (baselineErr != nil) || currentErr == nil && current != baseline {
				t.Fatalf("current item differed from existing dot context for %q and %s: %#v %v / %#v %v", body, model, current, currentErr, baseline, baselineErr)
			}
		}
	}
	legacy := Definition{Subject: "Legacy", Text: "{{this}}/{{#each}}{{this}}{{/each}}"}
	if result, err := Render(legacy, json.RawMessage(`{"this":"original","each":[{"this":"child"}]}`)); err != nil || result.Text != "original/child" {
		t.Fatalf("legacy this variable changed outside explicit loops: %#v, %v", result, err)
	}
	for _, unsupported := range []string{"{{#each items}}{{this.name}}{{/each}}", "{{#each items}}{{@index}}{{/each}}", "{{#each items}}{{#each this.name}}x{{/each}}{{/each}}"} {
		if err := Validate(Definition{Subject: "Test", Text: unsupported}); err == nil {
			t.Fatalf("unsupported path or index was accepted: %s", unsupported)
		}
	}
}

func TestArrayLoopCurrentItemRemainsBounded(t *testing.T) {
	definition := Definition{Subject: "Test", Text: "{{#each items}}{{#each this}}" + strings.Repeat("{{this}}", 300) + "{{/each}}{{/each}}"}
	large := json.RawMessage(`{"items":[["` + strings.Repeat("x", 4096) + `"]]}`)
	if _, err := Render(definition, large); err == nil {
		t.Fatal("oversized output was accepted")
	}
	if _, err := Render(definition, json.RawMessage(`{"items":[["ok"]]}`)); err != nil {
		t.Fatalf("bounded input did not recover: %v", err)
	}
}
