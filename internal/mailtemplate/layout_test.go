package mailtemplate

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLayoutCompositionUsesModelAndEscapesOnce(t *testing.T) {
	body := Definition{Subject: "Hello {{name}}", Text: "Dear {{name}}", HTML: "<b>{{name}}</b>"}
	layout := Definition{Text: "{{company}}: {{{ @content }}}!", HTML: "<header>{{company}}</header>{{{ @content }}}<footer>{{company}}</footer>"}
	got, err := RenderWithLayout(body, &layout, json.RawMessage(`{"name":"<Ali>","company":"<MIM>"}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.Subject != "Hello <Ali>" || got.Text != "<MIM>: Dear <Ali>!" || got.HTML != "<header>&lt;MIM&gt;</header><b>&lt;Ali&gt;</b><footer>&lt;MIM&gt;</footer>" {
		t.Fatalf("unexpected composition: %#v", got)
	}
}

func TestLayoutBodyRendersInItsOwnContext(t *testing.T) {
	body := Definition{Subject: "Subject", Text: "{{name}}"}
	layout := Definition{Text: `{{#wrapper}}[{{{ @content }}}] {{name}}{{/wrapper}}`}
	got, err := RenderWithLayout(body, &layout, json.RawMessage(`{"name":"outer","wrapper":{"name":"inner"}}`))
	if err != nil || got.Text != "[outer] inner" {
		t.Fatalf("unexpected scoped composition: %#v, %v", got, err)
	}
}

func TestLayoutValidationAndPreview(t *testing.T) {
	for _, layout := range []Definition{
		{Subject: "No subject", Text: "{{{ @content }}}"},
		{Text: "Missing"},
		{Text: "{{{ @content }}} {{{ @content }}}"},
		{Text: "{{@content}}"},
		{Text: "{{{ @content }}}", HTML: "Missing"},
		{Text: "{{{ @content }}} {{> partial}}"},
	} {
		if ValidateLayout(layout) == nil {
			t.Fatalf("invalid layout accepted: %#v", layout)
		}
	}
	layout := Definition{Text: "Before {{{@content}}} {{name}}", HTML: "<p>{{{ @content }}}</p>"}
	got, err := PreviewLayout(layout, json.RawMessage(`{"name":"Ali"}`))
	if err != nil || got.Text != "Before [Template @content goes here] Ali" || got.HTML != "<p>[Template @content goes here]</p>" {
		t.Fatalf("unexpected preview: %#v, %v", got, err)
	}
}

func TestLayoutCompositionBoundsAndAbsentPart(t *testing.T) {
	layout := Definition{HTML: "<main>{{{ @content }}}</main>"}
	body := Definition{Subject: "Subject", Text: "Plain {{name}}", HTML: "<p>{{name}}</p>"}
	got, err := RenderWithLayout(body, &layout, json.RawMessage(`{"name":"Ali"}`))
	if err != nil || got.Text != "Plain Ali" || got.HTML != "<main><p>Ali</p></main>" {
		t.Fatalf("missing part: %#v, %v", got, err)
	}
	got, err = RenderWithLayout(Definition{Subject: "Subject", Text: "{{missing}}"}, &Definition{Text: "Before {{{ @content }}} After"}, json.RawMessage(`{}`))
	if err != nil || got.Text != "Before  After" {
		t.Fatalf("empty rendered body lost its layout: %#v, %v", got, err)
	}
	layout = Definition{Text: "{{#items}}{{{ @content }}}{{/items}}"}
	body = Definition{Subject: "Subject", Text: strings.Repeat("x", 64<<10)}
	model := json.RawMessage(`{"items":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20]}`)
	if _, err := RenderWithLayout(body, &layout, model); err == nil {
		t.Fatal("layout expansion exceeded output limit")
	}
}
