package mailtemplate

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestHeaderFieldsRender(t *testing.T) {
	fields, err := CompileHeaderFields([]string{
		"support+{{user.id}}@example.test", "{{name}} & {{symbol}}", "{{#with profile}}{{this.name}}{{else}}missing{{/with}}",
		"{{#each items}}{{@index}}={{this.value}};{{/each}}", "literal", "",
	})
	if err != nil {
		t.Fatal(err)
	}
	model := json.RawMessage(`{"user":{"id":"42"},"name":"<بدر>","symbol":"&","profile":{"name":"QA"},"items":[{"value":"A"},{"value":"B"}]}`)
	got, err := fields.Render(model, 1000)
	want := []string{"support+42@example.test", "<بدر> & &", "QA", "0=A;1=B;", "literal", ""}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("rendered fields = %#v, error %v", got, err)
	}
	other, err := fields.Render(json.RawMessage(`{"user":{"id":"7"},"name":"Second","items":[]}`), 1000)
	if err != nil || other[0] != "support+7@example.test" || other[1] != "Second & " || other[2] != "missing" || other[3] != "" {
		t.Fatal("reusing compiled fields leaked data or failed to render a second model")
	}
}

func TestHeaderFieldsValidation(t *testing.T) {
	for _, source := range []string{"bad\r\nBcc: test", "{{#name}}", "{{>../../private}}", "{{=<% %>=}}", "{{#unknown value}}x{{/unknown}}"} {
		if _, err := CompileHeaderFields([]string{source}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("unsafe header template accepted: %q", source)
		}
	}
	fields, err := CompileHeaderFields([]string{"{{name}}"})
	if err != nil {
		t.Fatal(err)
	}
	for _, model := range []string{`null`, `[]`, `{"name":"a","name":"b"}`, `{"name":"\ud800"}`, `{"name":"bad\r\nBcc: victim@example.test"}`} {
		if got, err := fields.Render(json.RawMessage(model), 1024); !errors.Is(err, ErrInvalid) || got != nil {
			t.Fatalf("unsafe model or output was accepted: %q", model)
		}
	}
}

func TestHeaderFieldsLimits(t *testing.T) {
	fields, err := CompileHeaderFields([]string{"literal", "{{name}}"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := fields.Render(json.RawMessage(`{"name":"value"}`), len("literalvalue"))
	if err != nil || !reflect.DeepEqual(got, []string{"literal", "value"}) {
		t.Fatal("exact output boundary was rejected")
	}
	if got, err := fields.Render(json.RawMessage(`{"name":"value"}`), len("literalvalue")-1); !errors.Is(err, ErrOutputLimit) || got != nil {
		t.Fatal("output limit was not reported without partial results")
	}
	if got, err := fields.Render(json.RawMessage(`{}`), -1); !errors.Is(err, ErrOutputLimit) || got != nil {
		t.Fatal("negative output allowance was accepted")
	}
	if _, err := CompileHeaderFields(make([]string, 2001)); !errors.Is(err, ErrInvalid) {
		t.Fatal("too many header fields were accepted")
	}
	if _, err := CompileHeaderFields([]string{strings.Repeat("{{name}}", 6000), strings.Repeat("{{name}}", 4001)}); !errors.Is(err, ErrInvalid) {
		t.Fatal("the combined tag budget was exceeded before parsing")
	}
	if _, err := CompileHeaderFields([]string{strings.Repeat("x", 10<<20) + "x"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("header source exceeding the request bound was accepted")
	}
	if _, err := CompileHeaderFields([]string{strings.Repeat("x", 5000), "{{name}}"}); err != nil {
		t.Fatal("a long literal header within the request bound was rejected")
	}
}

func TestHeaderFieldsContextAliasesAndWorkLimit(t *testing.T) {
	fields, err := CompileHeaderFields([]string{"Qaaa Qaab {{#each items}}{{this.Dctx}}/{{this.Darr}}/{{@index}};{{/each}}", "{{Qaaa}}"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := fields.Render(json.RawMessage(`{"Qaaa":"root","items":[{"Dctx":"context","Darr":"array"}]}`), 1024)
	if err != nil || !reflect.DeepEqual(got, []string{"Qaaa Qaab context/array/0;", "root"}) {
		t.Fatalf("header context aliases changed values: %#v, %v", got, err)
	}
	work, err := CompileHeaderFields([]string{`{{#items}}{{#items}}{{#items}}{{#items}}x{{/items}}{{/items}}{{/items}}{{/items}}`})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := work.Render(json.RawMessage(`{"items":[1,1,1,1,1,1,1,1,1,1,1]}`), 1<<20); !errors.Is(err, ErrInvalid) || got != nil {
		t.Fatal("nested header rendering exceeded the work limit")
	}
}
