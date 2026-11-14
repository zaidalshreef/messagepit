package mailtemplate

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRenderExplicitArrayLoops(t *testing.T) {
	definition := Definition{
		Subject: "Orders {{#each orders}}{{id}} {{/each}}",
		Text:    "{{#each orders}}[{{id}}:{{#each items}}{{.}};{{/each}}]{{/each}}",
		HTML:    "{{#each orders}}<h2>{{id}}</h2>{{#each items}}<b>{{.}}</b>{{/each}}{{/each}}",
	}
	model := json.RawMessage(`{"orders":[{"id":"A","items":["<bread>","قهوة"]},{"id":"B","items":["tea"]}]}`)
	if err := Validate(definition); err != nil {
		t.Fatalf("array-loop template rejected: %v", err)
	}
	result, err := Render(definition, model)
	if err != nil {
		t.Fatalf("array-loop rendering failed: %v", err)
	}
	if result.Subject != "Orders A B " || result.Text != "[A:<bread>;قهوة;][B:tea;]" || result.HTML != "<h2>A</h2><b>&lt;bread&gt;</b><b>قهوة</b><h2>B</h2><b>tea</b>" {
		t.Fatalf("unexpected array-loop result: %#v", result)
	}
}

func TestExplicitArrayLoopsRespectScopesAndEmptyValues(t *testing.T) {
	definition := Definition{
		Subject: "Items",
		Text:    "{{#groups}}{{group}}={{#each data.items}}[{{.}}/{{group}}]{{/each}};{{/groups}}|{{#each missing}}bad{{/each}}|{{#each absent}}bad{{/each}}",
	}
	model := json.RawMessage(`{"groups":[{"group":"A","data":{"items":["one","two"]}},{"group":"B","data":{"items":[]}}],"missing":null}`)
	result, err := Render(definition, model)
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "A=[one/A][two/A];B=;||" {
		t.Fatalf("loop scope or empty arrays rendered incorrectly: %q", result.Text)
	}

	legacy := Definition{Subject: "Legacy", Text: "{{#each}}[{{.}}]{{/each}}/{{this}}/{{else}}"}
	result, err = Render(legacy, json.RawMessage(`{"each":["one","two"],"this":"old","else":"value"}`))
	if err != nil || result.Text != "[one][two]/old/value" {
		t.Fatalf("existing sections or variables changed: %#v, %v", result, err)
	}
}

func TestExplicitArrayLoopsRejectInvalidDataAndSyntax(t *testing.T) {
	valid := Definition{Subject: "Test", Text: "{{#each items}}[{{.}}]{{/each}}"}
	for name, data := range map[string]string{
		"object": `{"items":{"name":"test"}}`,
		"string": `{"items":"test"}`,
		"number": `{"items":3}`,
		"false":  `{"items":false}`,
		"true":   `{"items":true}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Render(valid, json.RawMessage(data)); err == nil {
				t.Fatal("a non-array loop input was accepted")
			}
		})
	}
	for name, body := range map[string]string{
		"extra argument": "{{#each items other}}x{{/each}}",
		"wrong close":    "{{#each items}}x{{/items}}",
		"duplicate else": "{{#each items}}x{{else}}y{{else}}z{{/each}}",
		"this path":      "{{#each items}}{{this.name}}{{/each}}",
		"this value":     "{{#each items}}{{this}}{{/each}}",
		"index":          "{{#each items}}{{@index}}{{/each}}",
		"parent path":    "{{#each items}}{{../name}}{{/each}}",
	} {
		t.Run(name, func(t *testing.T) {
			if err := Validate(Definition{Subject: "Test", Text: body}); err == nil {
				t.Fatal("invalid or unsupported loop syntax was accepted")
			}
		})
	}

	// Invalid input in a branch that is not rendered must not affect another branch.
	skipped := Definition{Subject: "Test", Text: "{{#active}}{{#each items}}bad{{/each}}{{/active}}ok"}
	result, err := Render(skipped, json.RawMessage(`{"active":false,"items":"not a list"}`))
	if err != nil || result.Text != "ok" {
		t.Fatalf("an inactive branch was evaluated: %#v, %v", result, err)
	}
}

func TestExplicitArrayLoopsRemainBoundedAndRecover(t *testing.T) {
	definition := Definition{Subject: "Test", Text: strings.Repeat("{{#each items}}", 4) + "x" + strings.Repeat("{{/each}}", 4)}
	large := json.RawMessage(`{"items":[` + strings.TrimSuffix(strings.Repeat("1,", 11), ",") + `]}`)
	if _, err := Render(definition, large); err == nil {
		t.Fatal("excessive nested rendering work was accepted")
	}
	result, err := Render(definition, json.RawMessage(`{"items":[1]}`))
	if err != nil || result.Text != "x" {
		t.Fatalf("a bounded request did not recover: %#v, %v", result, err)
	}

	largeOutput := Definition{Subject: "Test", Text: "{{#each items}}" + strings.Repeat("x", 16<<10) + "{{/each}}"}
	manyItems := json.RawMessage(`{"items":[` + strings.TrimSuffix(strings.Repeat("1,", 100), ",") + `]}`)
	if _, err := Render(largeOutput, manyItems); err == nil {
		t.Fatal("oversized rendered loop output was accepted")
	}
	if _, err := Render(largeOutput, json.RawMessage(`{"items":[1]}`)); err != nil {
		t.Fatalf("a smaller loop did not recover after the output limit: %v", err)
	}
}

func TestExplicitArrayLoopsMatchExistingSectionsForArrays(t *testing.T) {
	for _, body := range []string{
		"Before {{#each items}}[{{.}}]{{/each}} after",
		"Before\n  {{#each items}}\n  {{.}}\n  {{/each}}\nAfter\n",
		"{{#each items}}{{! comment}}{{{name}}}{{/each}}",
		"{{#each items}}{{#name}}{{.}}{{/name}}{{^name}}missing{{/name}}{{/each}}",
	} {
		legacyBody := strings.ReplaceAll(strings.ReplaceAll(body, "#each items", "#items"), "/each", "/items")
		for _, model := range []json.RawMessage{
			json.RawMessage(`{"items":["a","b"]}`),
			json.RawMessage(`{"items":[{"name":"<علي>"},{"name":null}]}`),
			json.RawMessage(`{"items":[]}`),
			json.RawMessage(`{"items":null}`),
			json.RawMessage(`{}`),
		} {
			explicit, explicitErr := Render(Definition{Subject: "Test", Text: body}, model)
			legacy, legacyErr := Render(Definition{Subject: "Test", Text: legacyBody}, model)
			if explicitErr != nil || legacyErr != nil || explicit != legacy {
				t.Fatalf("explicit loop differed from section for %q and %s: %#v %v / %#v %v", body, model, explicit, explicitErr, legacy, legacyErr)
			}
		}
	}
}

func TestExplicitArrayLoopsValidateOnlyActiveResolvedValues(t *testing.T) {
	definition := Definition{Subject: "Test", Text: "{{#groups}}{{#each items}}[{{.}}]{{/each}}{{/groups}}"}
	for name, test := range map[string]struct {
		model string
		want  string
		bad   bool
	}{
		"parent fallback":       {`{"items":["parent"],"groups":[{}]}`, "[parent]", false},
		"null shadows parent":   {`{"items":["parent"],"groups":[{"items":null}]}`, "", false},
		"scalar shadows parent": {`{"items":["parent"],"groups":[{"items":"wrong"}]}`, "", true},
		"later invalid element": {`{"groups":[{"items":["ok"]},{"items":{}}]}`, "", true},
		"inactive group":        {`{"items":"wrong","groups":[]}`, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			result, err := Render(definition, json.RawMessage(test.model))
			if (err != nil) != test.bad || !test.bad && result.Text != test.want {
				t.Fatalf("unexpected active loop result: %#v, %v", result, err)
			}
		})
	}
}
