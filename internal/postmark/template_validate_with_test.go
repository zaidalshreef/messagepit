package postmark

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestClientTemplateObjectContextValidation(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			body := `{"Subject":"Preview","TextBody":"{{#with user}}{{this.name}}{{else}}No user{{/with}}","TestRenderModel":{"user":{"name":"<علي>"}}}`
			w := validateDraftRequest(f, body, f.writer)
			var result validationWithCompleteness
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || !result.AllContentIsValid || result.TextBody.RenderedContent != "<علي>" || result.SuggestedTemplateModelComplete == nil || *result.SuggestedTemplateModelComplete {
				t.Fatalf("object validation failed: %d", w.Code)
			}
			invalid := `{"Subject":"Preview","TextBody":"{{#with user}}{{name}}{{/with}}","TestRenderModel":{"user":[]}}`
			w = validateDraftRequest(f, invalid, f.writer)
			result = validationWithCompleteness{}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.AllContentIsValid || result.TextBody.ContentIsValid {
				t.Fatalf("invalid object was not reported: %d", w.Code)
			}
			f.assertEmpty(t)
		})
	}
}
