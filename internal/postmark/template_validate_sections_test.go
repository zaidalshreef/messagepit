package postmark

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

type validationWithCompleteness struct {
	clientTemplateValidationResult
	SuggestedTemplateModelComplete *bool
}

func TestClientTemplateValidationSectionsAndLoops(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			model := map[string]any{
				"user": map[string]any{"name": "<علي>"},
				"groups": []any{
					map[string]any{"name": "A", "items": []any{"<x>", "y"}},
					map[string]any{"name": "B", "items": []any{}},
				},
			}
			payload, err := json.Marshal(map[string]any{
				"Subject":         "Hello {{missing}}",
				"TextBody":        `{{#user}}owner={{name}}{{/user}}{{^user}}no owner{{/user}} {{#each groups}}[{{@index}}={{this.name}}:{{#each this.items}}({{@index}}={{this}}){{else}}empty{{/each}}]{{else}}no groups{{/each}}`,
				"HtmlBody":        `{{#each groups}}<p>{{this.name}} {{#each this.items}}<b>{{this}}</b>{{else}}empty{{/each}}</p>{{/each}}`,
				"TestRenderModel": model,
			})
			if err != nil {
				t.Fatal(err)
			}
			w := validateDraftRequest(f, string(payload), f.writer)
			var result validationWithCompleteness
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || !result.AllContentIsValid || result.SuggestedTemplateModelComplete == nil || *result.SuggestedTemplateModelComplete {
				t.Fatalf("nested loop preview failed: %d %s", w.Code, w.Body.String())
			}
			if result.Subject.RenderedContent != "Hello " || result.TextBody.RenderedContent != "owner=<علي> [0=A:(0=<x>)(1=y)][1=B:empty]" || result.HtmlBody.RenderedContent != "<p>A <b>&lt;x&gt;</b><b>y</b></p><p>B empty</p>" {
				t.Fatalf("nested loop output differed: %s", w.Body.String())
			}
			if !reflect.DeepEqual(result.SuggestedTemplateModel, model) {
				t.Fatal("incomplete suggestions changed caller test data")
			}
			empty := `{"Subject":"Preview","TextBody":"{{#each items}}[{{this}}]{{else}}no items{{/each}}"}`
			w = validateDraftRequest(f, empty, f.writer)
			result = validationWithCompleteness{}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || !result.AllContentIsValid || result.SuggestedTemplateModelComplete == nil || *result.SuggestedTemplateModelComplete || len(result.SuggestedTemplateModel) != 0 || result.TextBody.RenderedContent != "no items" {
				t.Fatalf("empty-loop preview failed: %d %s", w.Code, w.Body.String())
			}
			invalidData := `{"Subject":"Preview","TextBody":"{{#each items}}{{this}}{{/each}}","TestRenderModel":{"items":"not-an-array"}}`
			w = validateDraftRequest(f, invalidData, f.writer)
			result = validationWithCompleteness{}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.AllContentIsValid || result.TextBody.ContentIsValid || result.SuggestedTemplateModelComplete == nil || *result.SuggestedTemplateModelComplete {
				t.Fatalf("invalid loop data was not reported: %d %s", w.Code, w.Body.String())
			}
			for _, tc := range []struct {
				body string
				want map[string]any
			}{
				{`{"TextBody":"Prefix {{added}} {{x.y}}","TestRenderModel":{"x":"scalar"}}`, map[string]any{"x": "scalar"}},
				{`{"TextBody":"Prefix {{x}} {{x.y}}"}`, map[string]any{}},
			} {
				w = validateDraftRequest(f, tc.body, f.writer)
				result = validationWithCompleteness{}
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || !result.AllContentIsValid || result.SuggestedTemplateModelComplete == nil || *result.SuggestedTemplateModelComplete || !reflect.DeepEqual(result.SuggestedTemplateModel, tc.want) {
					t.Fatalf("conflicting model path was not marked incomplete: %d %s", w.Code, w.Body.String())
				}
			}
			large := strings.TrimSuffix(strings.Repeat("1,", 11), ",")
			tooMuchWork := fmt.Sprintf(`{"Subject":"Preview","TextBody":"{{#each items}}{{#each items}}{{#each items}}{{#each items}}x{{/each}}{{/each}}{{/each}}{{/each}}","TestRenderModel":{"items":[%s]}}`, large)
			w = validateDraftRequest(f, tooMuchWork, f.writer)
			result = validationWithCompleteness{}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.AllContentIsValid || result.TextBody.ContentIsValid {
				t.Fatalf("excessive loop work was accepted: %d", w.Code)
			}
			combined, err := json.Marshal(map[string]any{
				"Subject":         strings.Repeat("{{x}}", 500),
				"TextBody":        strings.Repeat("{{x}}", 4800),
				"HtmlBody":        strings.Repeat("{{x}}", 4800),
				"TestRenderModel": map[string]any{"x": "v"},
			})
			if err != nil {
				t.Fatal(err)
			}
			if w := validateDraftRequest(f, string(combined), f.writer); w.Code != http.StatusUnprocessableEntity {
				t.Fatalf("combined render work was accepted: %d", w.Code)
			}
			if w := validateDraftRequest(f, empty, f.writer); w.Code != http.StatusOK {
				t.Fatalf("preview did not recover after bounded failure: %d", w.Code)
			}
			f.assertEmpty(t)
		})
	}
}
