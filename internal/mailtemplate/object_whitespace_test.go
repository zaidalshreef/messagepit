package mailtemplate

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestObjectHelperStandaloneElseWhitespace(t *testing.T) {
	for _, ending := range []string{"\n", "\r\n"} {
		for _, indent := range []string{"", "  ", "\t"} {
			body := strings.Join([]string{"start", indent + "{{#with user}}", "present {{this.name}}", indent + "{{else}}  ", "no user", indent + "{{/with}}", "end"}, ending)
			for _, tc := range []struct{ data, middle string }{
				{`{"user":{"name":"علي"}}`, "present علي"},
				{`{"user":null}`, "no user"},
			} {
				result, err := Render(Definition{Subject: "Test", Text: body}, json.RawMessage(tc.data))
				want := "start" + ending + tc.middle + ending + "end"
				if err != nil || result.Text != want {
					t.Fatalf("standalone fallback whitespace = %q, want %q, error %v", result.Text, want, err)
				}
			}
		}
	}
}

func TestObjectHelperStandaloneElseWithIndexedLoops(t *testing.T) {
	for _, ending := range []string{"\n", "\r\n"} {
		body := strings.Join([]string{
			"start", "{{#each groups}}", "item {{@index}}", "  {{#with this.owner}}", "name={{this.name}}", "  {{else}}", "name=none", "  {{/with}}", "{{else}}", "no groups", "{{/each}}", "end",
		}, ending)
		for _, tc := range []struct{ data, lines string }{
			{`{"groups":[{"owner":{"name":"A"}},{"owner":null}]}`, "item 0\nname=A\nitem 1\nname=none"},
			{`{"groups":[]}`, "no groups"},
		} {
			result, err := Render(Definition{Subject: "Test", Text: body}, json.RawMessage(tc.data))
			want := "start" + ending + strings.ReplaceAll(tc.lines, "\n", ending) + ending + "end"
			if err != nil || result.Text != want {
				t.Fatalf("nested indexed fallback whitespace = %q, want %q, error %v", result.Text, want, err)
			}
		}
	}
	inline := Definition{Subject: "Test", Text: "before {{#with user}}yes{{else}}no{{/with}} after"}
	if result, err := Render(inline, json.RawMessage(`{"user":{}}`)); err != nil || result.Text != "before yes after" {
		t.Fatalf("inline helper changed: %#v, %v", result, err)
	}
	if result, err := Render(inline, json.RawMessage(`{}`)); err != nil || result.Text != "before no after" {
		t.Fatalf("inline fallback changed: %#v, %v", result, err)
	}
	partialLine := Definition{Subject: "Test", Text: "start\n{{#with user}}A\nprefix {{else}} suffix\nB{{/with}}\nend"}
	if result, err := Render(partialLine, json.RawMessage(`{"user":{}}`)); err != nil || result.Text != "start\nA\nprefix \nend" {
		t.Fatalf("inline prefix changed: %#v, %v", result, err)
	}
	if result, err := Render(partialLine, json.RawMessage(`{}`)); err != nil || result.Text != "start\n suffix\nB\nend" {
		t.Fatalf("inline suffix changed: %#v, %v", result, err)
	}
}
