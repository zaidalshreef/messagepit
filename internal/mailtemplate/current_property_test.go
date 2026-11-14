package mailtemplate

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestCurrentItemPropertyDoesNotFallBack(t *testing.T) {
	definition := Definition{
		Subject: "Receipt",
		Text:    "{{#each items}}[{{this.name}}/{{name}}]{{/each}}",
		HTML:    "{{#each items}}<b>{{this.name}}</b><i>{{{this.name}}}</i>{{/each}}",
	}
	model := json.RawMessage(`{"name":"parent","items":[{"name":"<A>"},{},{"name":null},{"name":false},"scalar",[]]}`)
	result, err := Render(definition, model)
	if err != nil || result.Text != "[<A>/<A>][/parent][/][false/false][/parent][/parent]" ||
		result.HTML != "<b>&lt;A&gt;</b><i><A></i><b></b><i></i><b></b><i></i><b>false</b><i>false</i><b></b><i></i><b></b><i></i>" {
		t.Fatalf("current property or fallback differed: %#v, %v", result, err)
	}
}

func TestCurrentItemArrayPropertyNestedAndRecovery(t *testing.T) {
	definition := Definition{Subject: "Test", Text: "{{#each groups}}({{#each this.items}}[{{this}}]{{else}}empty{{/each}}){{/each}}"}
	result, err := Render(definition, json.RawMessage(`{"items":["parent"],"groups":[{"items":["one","two"]},{}, {"items":null}]}`))
	if err != nil || result.Text != "([one][two])(empty)(empty)" {
		t.Fatalf("nested current array used an incorrect context: %#v, %v", result, err)
	}
	if _, err := Render(definition, json.RawMessage(`{"groups":[{"items":[1]},{"items":"wrong"}]}`)); err == nil {
		t.Fatal("non-array current property was accepted")
	}
	if result, err := Render(definition, json.RawMessage(`{"groups":[{"items":["retry"]}]}`)); err != nil || result.Text != "([retry])" {
		t.Fatalf("nested array did not recover: %#v, %v", result, err)
	}
}

func TestCurrentPropertyAtRootOfExplicitLoop(t *testing.T) {
	definition := Definition{Subject: "Test", Text: "{{#each this.items}}[{{this.name}}]{{else}}empty{{/each}}"}
	if result, err := Render(definition, json.RawMessage(`{"items":[{"name":"one"}]}`)); err != nil || result.Text != "[one]" {
		t.Fatalf("root current-property loop differed: %#v, %v", result, err)
	}
	if result, err := Render(definition, json.RawMessage(`{"items":[]}`)); err != nil || result.Text != "empty" {
		t.Fatalf("root current-property fallback differed: %#v, %v", result, err)
	}
}

func TestCurrentPropertyDetectionPreservesLegacyPath(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   bool
	}{
		{"Text this.name", false},
		{"{{this.name}}", false},
		{"{{#each items}}{{! this.name }}{{name}}{{/each}}", false},
		{"{{#each items}}{{this.name}}{{/each}}", true},
		{"{{#each items}}{{{this.name}}}{{/each}}", true},
		{"{{#each items}}{{& this.name}}{{/each}}", true},
		{"{{#each this.items}}{{.}}{{/each}}", true},
		{"{{#each items}}{{#this.active}}{{name}}{{/this.active}}{{/each}}", true},
	} {
		if got := usesCurrentProperty(tc.source); got != tc.want {
			t.Errorf("context detection for %q = %v, want %v", tc.source, got, tc.want)
		}
	}
}

func TestCurrentItemReservedNameArrayKeepsScope(t *testing.T) {
	definition := Definition{Subject: "Test", Text: "{{#each groups}}({{#each this.Dctx}}[{{this}}]{{else}}empty{{/each}}){{/each}}"}
	result, err := Render(definition, json.RawMessage(`{"Dctx":["parent"],"groups":[{"Dctx":["child"]},{}, {"Dctx":null}]}`))
	if err != nil || result.Text != "([child])(empty)(empty)" {
		t.Fatalf("current reserved-name array used another context: %#v, %v", result, err)
	}
	if _, err := Render(definition, json.RawMessage(`{"groups":[{"Dctx":[1]},{"Dctx":"wrong"}]}`)); err == nil {
		t.Fatal("non-array current reserved-name property was accepted")
	}
}

func TestCurrentItemPropertyTracksNestedSectionContext(t *testing.T) {
	definition := Definition{Subject: "Test", Text: "{{#each items}}{{#detail}}[{{this.label}}/{{label}}]{{/detail}}{{/each}}"}
	model := json.RawMessage(`{"label":"root","items":[{"label":"outer","detail":{"label":"inner"}},{"label":"outer","detail":{"other":true}},{"detail":"scalar"}]}`)
	result, err := Render(definition, model)
	if err != nil || result.Text != "[inner/inner][/outer][/root]" {
		t.Fatalf("nested section used an incorrect current context: %#v, %v", result, err)
	}
}

func TestCurrentItemPropertiesPreserveLegacyNamesAndRendering(t *testing.T) {
	definition := Definition{
		Subject: "Test",
		Text:    "{{this.name}}/{{Dctx}}|{{#each items}}[{{this.Dctx}}/{{Dctx}}/{{this.String}}/{{String}}/{{this.Format}}/{{Format}}/{{this}}]{{/each}}",
	}
	model := json.RawMessage(`{"this":{"name":"legacy"},"Dctx":"root","String":"root-string","Format":"root-format","items":[{"Dctx":"child","String":"child-string","Format":"child-format"},{}]}`)
	result, err := Render(definition, model)
	if err != nil || !strings.HasPrefix(result.Text, "legacy/root|[child/child/child-string/child-string/child-format/child-format/map[") ||
		!strings.HasSuffix(result.Text, "[/root//root-string//root-format/map[]]") || strings.Contains(result.Text, "devlab_original") {
		t.Fatalf("legacy names or object rendering changed: %#v, %v", result, err)
	}
}

func TestCurrentItemPropertiesRemainBounded(t *testing.T) {
	definition := Definition{Subject: "Test", Text: "{{#each items}}" + strings.Repeat("{{this.value}}", 300) + "{{/each}}"}
	large := json.RawMessage(`{"items":[{"value":"` + strings.Repeat("x", 4096) + `"}]}`)
	if _, err := Render(definition, large); err == nil {
		t.Fatal("oversized current-property output was accepted")
	}
	if _, err := Render(definition, json.RawMessage(`{"items":[{"value":"ok"}]}`)); err != nil {
		t.Fatalf("bounded current-property rendering did not recover: %v", err)
	}
}

func TestCurrentPropertySectionsAndPrivateAlias(t *testing.T) {
	definition := Definition{Subject: "Test", Text: "{{Dctx}} {{#each items}}{{#this.active}}{{name}}/{{this.name}}{{/this.active}}{{^this.active}}none{{/this.active}}/{{this.Dctx}}/{{Dctx}}/{{.}}{{/each}}"}
	alias, _ := contextAliases(definition)
	model, err := json.Marshal(map[string]any{
		"Dctx": "root", alias: "unaddressed", "items": []any{map[string]any{"active": true, "name": "yes", "Dctx": "child", alias: "other"}, map[string]any{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := Render(definition, model)
	if err != nil || !strings.HasPrefix(result.Text, "root yes//child/child/map[") || !strings.HasSuffix(result.Text, "none//root/map[]") || strings.Contains(result.Text, contextOriginalKey) {
		t.Fatalf("section or application keys changed: %#v, %v", result, err)
	}
	if !strings.Contains(result.Text, alias+":other") {
		t.Fatal("current object display lost the unrelated alias-named field")
	}
}

func TestCurrentPropertyAdapterPreservesExistingSyntax(t *testing.T) {
	data := json.RawMessage(`{"name":"root","String":"root-string","Dctx":"root-dctx","number":123,"items":[{"name":"one","Dctx":"child","Format":"field"},["a",1],false,0,null]}`)
	for _, body := range []string{
		"{{name}}/{{this.name}}/{{Dctx}}",
		"{{#each items}}[{{.}}/{{this}}/{{name}}/{{String}}/{{Dctx}}]{{/each}}",
		"{{#each items}}{{#this}}[{{.}}/{{Format}}]{{/this}}{{^this}}none{{/this}}{{/each}}",
		"{{#items}}[{{.}}/{{name}}/{{Dctx}}]{{/items}}",
		"{{#each items}}{{#each this}}[{{.}}]{{else}}empty{{/each}}{{/each}}",
		"{{number.String}}/{{number.Int64}}/{{#number}}{{String}}{{/number}}",
	} {
		// An inactive loop triggers the adapter without producing output; the
		// existing tags must otherwise remain exactly the same.
		base, baseErr := Render(Definition{Subject: "Test", Text: body}, data)
		adapted, adaptedErr := Render(Definition{Subject: "Test", Text: body + "{{#each missing}}{{this.value}}{{/each}}"}, data)
		if (baseErr != nil) != (adaptedErr != nil) || baseErr == nil && adapted.Text != base.Text {
			t.Fatalf("existing syntax changed for %q: %#v %v / %#v %v", body, base, baseErr, adapted, adaptedErr)
		}
	}

	key := strings.Repeat("a", 250)
	definition := Definition{Subject: "Test", Text: fmt.Sprintf("{{#each items}}{{this.%s}}{{/each}}", key)}
	encoded, err := json.Marshal(map[string]any{"items": []any{map[string]string{key: "long-key"}}})
	if err != nil {
		t.Fatal(err)
	}
	if result, err := Render(definition, encoded); err != nil || result.Text != "long-key" {
		t.Fatalf("bounded long property name was not preserved: %#v, %v", result, err)
	}
}

func TestCurrentPropertyDoesNotFallBackFromNumberMethodSections(t *testing.T) {
	definition := Definition{Subject: "Test", Text: "{{#each items}}{{#number.String}}[{{this.name}}/{{name}}/{{this}}]{{/number.String}}{{#number.Float64}}[{{this.name}}/{{name}}/{{this}}]{{/number.Float64}}{{#number.Int64}}[{{this.name}}/{{name}}/{{this}}]{{/number.Int64}}{{/each}}"}
	result, err := Render(definition, json.RawMessage(`{"name":"parent","items":[{"number":2}]}`))
	if err != nil || result.Text != "[/parent/2][/parent/2][/parent/2]" {
		t.Fatalf("numeric method section fell back to parent: %#v, %v", result, err)
	}
}
