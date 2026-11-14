package mailtemplate

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestArrayLoopIndexNestedAndEscaping(t *testing.T) {
	definition := Definition{
		Subject: "{{#each groups}}{{@index}} {{/each}}",
		Text: "{{#each groups}}[{{@index}}:{{name}}:{{#detail}}{{@index}}/{{this}}{{/detail}}:" +
			"{{#each this.items}}({{@index}}={{this}}){{else}}empty-{{@index}}{{/each}}:{{@index}}]{{/each}}",
		HTML: "{{#each items}}<b>{{@index}}:{{this}}</b><i>{{{@index}}}:{{{this}}}</i><u>{{& @index}}</u>{{/each}}",
	}
	model := json.RawMessage(`{"groups":[{"name":"A","detail":"one","items":["x","y"]},{"name":"B","items":[]}],"items":["<x>","&"]}`)
	result, err := Render(definition, model)
	if err != nil || result.Subject != "0 1 " || result.Text != "[0:A:0/one:(0=x)(1=y):0][1:B::empty-1:1]" ||
		result.HTML != "<b>0:&lt;x&gt;</b><i>0:<x></i><u>0</u><b>1:&amp;</b><i>1:&</i><u>1</u>" {
		t.Fatalf("nested index or escaping differed: %#v, %v", result, err)
	}
}

func TestArrayLoopIndexPreservesContextAndFalseValues(t *testing.T) {
	definition := Definition{Subject: "Test", Text: "{{#each items}}[{{@index}}={{this}}/{{name}}/{{#this}}yes{{/this}}{{^this}}no{{/this}}]{{/each}}"}
	result, err := Render(definition, json.RawMessage(`{"name":"root","items":[false,0,null,"",{"name":"inner"}]}`))
	if err != nil || result.Text != "[0=false/root/no][1=0/root/yes][2=/root/no][3=/root/no][4=map[name:inner]/inner/yes]" {
		t.Fatalf("iteration context changed: %#v, %v", result, err)
	}
}

func TestArrayLoopIndexFallbackAndCollision(t *testing.T) {
	definition := Definition{Subject: "Test", Text: "{{Darr}}/{{Dctx}}|{{#each groups}}[{{@index}}/{{this.Darr}}/{{Darr}}:{{#each items}}({{@index}}:{{this}}/{{name}}){{else}}empty-{{@index}}{{/each}}]{{/each}}"}
	model := json.RawMessage(`{"Darr":"root-arr","Dctx":"root-ctx","name":"root","items":["parent"],"groups":[{"Darr":"child","items":["<x>","y"]},{"Darr":"other"},{"items":null}]}`)
	result, err := Render(definition, model)
	if err != nil || result.Text != "root-arr/root-ctx|[0/child/child:(0:<x>/root)(1:y/root)][1/other/other:(0:parent/root)][2//root-arr:empty-2]" {
		t.Fatalf("index collided with model keys or fallback: %#v, %v", result, err)
	}
}

func TestArrayLoopIndexPrivateFrameCannotBeShadowed(t *testing.T) {
	definition := Definition{Subject: "Test", Text: "{{#each items}}[{{@index}}/{{#detail}}{{@index}}:{{.}}{{/detail}}/{{.}}]{{/each}}"}
	model := json.RawMessage(`{"@devlab_index":"root","items":[{"@devlab_index":"item","detail":{"@devlab_index":"detail","name":"test"}},{"@devlab_value":"other"}]}`)
	result, err := Render(definition, model)
	if err != nil || !strings.Contains(result.Text, "[0/0:map[@devlab_index:detail name:test]/map[") ||
		!strings.Contains(result.Text, "][1//map[@devlab_value:other]]") {
		t.Fatalf("model shadowed index or lost original data: %#v, %v", result, err)
	}
}

func TestArrayLoopIndexCurrentArrayAndReservedPaths(t *testing.T) {
	definition := Definition{Subject: "Test", Text: "{{#each groups}}[{{@index}}={{#each this}}({{@index}}:{{this}}){{else}}empty-{{@index}}{{/each}}]{{/each}}|{{#each Darr}}<{{@index}}:{{this}}>{{/each}}"}
	result, err := Render(definition, json.RawMessage(`{"groups":[["a","b"],[],null],"Darr":["saved"]}`))
	if err != nil || result.Text != "[0=(0:a)(1:b)][1=empty-1][2=empty-2]|<0:saved>" {
		t.Fatalf("nested current array or reserved model path differed: %#v, %v", result, err)
	}
	if _, err := Render(definition, json.RawMessage(`{"groups":[["ok"],"wrong"],"Darr":[]}`)); err == nil {
		t.Fatal("non-array current value was accepted")
	}
}

func TestArrayLoopIndexKeepsLongPathsAndModelFields(t *testing.T) {
	key := strings.Repeat("x", 256)
	model, err := json.Marshal(map[string]any{key: []any{"long"}, "Darr": "root", "items": []any{map[string]any{"Darr": "child"}}})
	if err != nil {
		t.Fatal(err)
	}
	definition := Definition{Subject: "Test", Text: "{{Darr}}:{{#each " + key + "}}{{@index}}={{this}}{{/each}}/{{#each items}}{{this.Darr}}{{/each}}"}
	result, err := Render(definition, model)
	if err != nil || result.Text != "root:0=long/child" {
		t.Fatalf("long array path or model field changed: %#v, %v", result, err)
	}
}

func TestArrayLoopIndexPrivateAliasesPreserveNamedFields(t *testing.T) {
	definition := Definition{Subject: "Test", Text: "{{Darr}}/{{Dctx}}|{{#each items}}{{@index}}={{this.Darr}}/{{this.Dctx}}{{/each}}"}
	first, second := contextAliases(definition)
	model, err := json.Marshal(map[string]any{
		"Darr": "root-arr", "Dctx": "root-ctx", first: "unaddressed-one", second: "unaddressed-two",
		"items": []any{map[string]any{"Darr": "child-arr", "Dctx": "child-ctx", first: "other-one", second: "other-two"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ { // map iteration order must not overwrite an alias
		result, err := Render(definition, model)
		if err != nil || result.Text != "root-arr/root-ctx|0=child-arr/child-ctx" {
			t.Fatalf("private aliases changed user fields: %#v, %v", result, err)
		}
	}
}

func TestArrayLoopIndexDetectionIgnoresTextAndComments(t *testing.T) {
	for _, body := range []string{"literal @index", "{{! @index}}", "{{#each items}}{{! @index }}{{this}}{{/each}}"} {
		if usesLoopIndex(body) {
			t.Fatalf("literal or comment triggered indexed loops: %q", body)
		}
	}
}

func TestArrayLoopIndexAdapterPreservesExistingTemplates(t *testing.T) {
	data := json.RawMessage(`{"name":"root","Darr":"root-arr","Dctx":"root-ctx","items":[{"name":"child","Darr":"item-arr","items":["<x>","two"]},[],false,0,null]}`)
	for _, body := range []string{
		"{{name}}/{{Darr}}/{{Dctx}}",
		"{{#each items}}[{{.}}/{{this}}/{{name}}/{{Darr}}]{{/each}}",
		"{{#each items}}{{#this}}[{{this}}]{{/this}}{{^this}}empty{{/this}}{{/each}}",
		"{{#each items}}[{{this.name}}/{{#each this.items}}{{this}}{{else}}none{{/each}}]{{/each}}",
		"{{#items}}[{{.}}/{{name}}]{{/items}}",
		"{{#each missing}}never{{else}}[{{name}}]{{/each}}",
	} {
		base, baseErr := Render(Definition{Subject: "Test", Text: body}, data)
		indexed, indexedErr := Render(Definition{Subject: "Test", Text: body + "{{#each missing}}{{@index}}{{/each}}"}, data)
		if (baseErr != nil) != (indexedErr != nil) || baseErr == nil && base != indexed {
			t.Fatalf("index adapter changed %q: %#v %v / %#v %v", body, base, baseErr, indexed, indexedErr)
		}
	}
}

func TestArrayLoopIndexPreservesStandaloneSections(t *testing.T) {
	for _, body := range []string{
		"Before\n  {{#each items}}\n  {{name}}\n  {{/each}}\nAfter\n",
		"Before\r\n\t{{#each items}} \r\n{{#detail}}\r\n{{.}}\r\n{{/detail}}\r\n\t{{/each}}\r\nAfter",
		"{{#each items}}\n{{name}}\n{{else}}\nempty\n{{/each}}\n",
		"inline {{#each items}} \n{{name}}\n {{/each}}\n",
	} {
		for _, model := range []json.RawMessage{json.RawMessage(`{"items":[{"name":"A","detail":"x"}]} `), json.RawMessage(`{"items":[]}`)} {
			base, err := Render(Definition{Subject: "Test", Text: body}, model)
			if err != nil {
				t.Fatal(err)
			}
			indexed, err := Render(Definition{Subject: "Test", Text: body + "{{#each missing}}{{@index}}{{/each}}"}, model)
			if err != nil || indexed.Text != base.Text {
				t.Fatalf("standalone sections changed for %q: %q / %q, %v", body, base.Text, indexed.Text, err)
			}
		}
	}
	for _, lineEnding := range []string{"\n", "\r\n"} {
		for _, prefix := range []string{"", " ", "\t", "label "} {
			for _, suffix := range []string{"", "  ", " text"} {
				body := "before" + lineEnding + prefix + "{{#each items}}" + suffix + lineEnding + "{{name}}" + lineEnding + prefix + "{{/each}}" + suffix + lineEnding + "after"
				model := json.RawMessage(`{"items":[{"name":"one"},{"name":"two"}]}`)
				base, baseErr := Render(Definition{Subject: "Test", Text: body}, model)
				indexed, indexedErr := Render(Definition{Subject: "Test", Text: body + "{{#each missing}}{{@index}}{{/each}}"}, model)
				if baseErr != nil || indexedErr != nil || base.Text != indexed.Text {
					t.Fatalf("standalone mismatch for %q: %q / %q, %v / %v", body, base.Text, indexed.Text, baseErr, indexedErr)
				}
			}
		}
	}
}

func TestArrayLoopIndexRejectsUnsupportedForms(t *testing.T) {
	for _, body := range []string{
		"{{@index}}", "{{#each}}{{@index}}{{/each}}", "{{#each items}}{{@../index}}{{/each}}",
		"{{#each items}}{{#@index}}x{{/@index}}{{/each}}", "{{@devlab_index}}", "{{#@devlab_value}}x{{/@devlab_value}}",
	} {
		if err := Validate(Definition{Subject: "Test", Text: body}); err == nil {
			t.Fatalf("unsupported index syntax accepted: %q", body)
		}
	}
}

func TestArrayLoopIndexBoundsAndRecovery(t *testing.T) {
	definition := Definition{Subject: "Test", Text: "{{#each items}}{{@index}},{{/each}}"}
	data := json.RawMessage(`{"items":[` + strings.TrimSuffix(strings.Repeat("1,", 100), ",") + `]}`)
	result, err := Render(definition, data)
	if err != nil || !strings.HasPrefix(result.Text, "0,1,") || !strings.HasSuffix(result.Text, "98,99,") {
		t.Fatalf("bounded maximum array failed: %#v, %v", result, err)
	}
	tooLarge := Definition{Subject: "Test", Text: "{{#each items}}" + strings.Repeat("{{@index}}"+strings.Repeat("x", 1200), 40) + "{{/each}}"}
	if _, err := Render(tooLarge, data); err == nil {
		t.Fatal("oversized indexed output accepted")
	}
	if result, err := Render(definition, json.RawMessage(`{"items":[1]}`)); err != nil || result.Text != "0," {
		t.Fatalf("indexed rendering did not recover: %#v, %v", result, err)
	}
	deep := Definition{Subject: "Test", Text: strings.Repeat("{{#each items}}", 4) + "{{@index}}" + strings.Repeat("{{/each}}", 4)}
	if result, err := Render(deep, json.RawMessage(`{"items":[{}]}`)); err != nil || result.Text != "0" {
		t.Fatalf("maximum section depth changed: %#v, %v", result, err)
	}
	if _, err := Render(deep, json.RawMessage(fmt.Sprintf(`{"items":[%s]}`, strings.TrimSuffix(strings.Repeat("{},", 11), ",")))); err == nil {
		t.Fatal("excessive indexed loop work accepted")
	}
}
