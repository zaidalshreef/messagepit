package postmark

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func validateDraftRequest(f validationFixture, body, secret string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/templates/validate", strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", "application/json")
	if secret != "" {
		r.Header.Set(tokenHeader, secret)
	}
	if f.mode == "open" {
		r.Header.Set("X-DevLab-Environment", f.env)
	}
	w := httptest.NewRecorder()
	ValidateClientTemplate(w, r)
	return w
}

func TestClientTemplateValidationAndPreview(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			if mode == "standalone" {
				if w := validateDraftRequest(f, `{"Subject":"No key required"}`, ""); w.Code != http.StatusOK {
					t.Fatalf("unconfigured standalone preview returned %d", w.Code)
				}
				config.SendGridAPIKey = "synthetic-key"
				f.writer = "synthetic-key"
			}
			reader := f.writer
			if mode == "local" {
				reader = f.viewer
			}
			body := `{"Subject":"Hi {{name}}","TextBody":"{{customer.name}} / {{order}}","HtmlBody":"<style>p{color:red}</style><p>{{name}}</p>","TestRenderModel":{"name":"<علي>","customer":{"name":"Ada"},"amount":9007199254740993}}`
			w := validateDraftRequest(f, body, reader)
			var result clientTemplateValidationResult
			decoder := json.NewDecoder(strings.NewReader(w.Body.String()))
			decoder.UseNumber()
			if w.Code != http.StatusOK || decoder.Decode(&result) != nil || !result.AllContentIsValid || result.Subject.RenderedContent != "Hi <علي>" || result.TextBody.RenderedContent != "Ada / order_Value" || !strings.Contains(result.HtmlBody.RenderedContent, "&lt;علي&gt;") || !strings.Contains(strings.ReplaceAll(result.HtmlBody.RenderedContent, " ", ""), `style="color:red`) {
				t.Fatalf("valid preview returned %d: %s", w.Code, w.Body.String())
			}
			if result.SuggestedTemplateModel["order"] != "order_Value" || result.SuggestedTemplateModel["amount"] != json.Number("9007199254740993") || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-MIM-DevLab-Simulation") != "true" {
				t.Fatal("suggested model or response metadata changed")
			}
			var completeness struct{ SuggestedTemplateModelComplete *bool }
			if json.Unmarshal(w.Body.Bytes(), &completeness) != nil || completeness.SuggestedTemplateModelComplete == nil || !*completeness.SuggestedTemplateModelComplete {
				t.Fatal("flat-variable suggestions were not marked complete")
			}
			for _, section := range []clientTemplateValidationSection{result.Subject, result.TextBody, result.HtmlBody} {
				if !section.ContentIsValid || section.ValidationErrors == nil || len(section.ValidationErrors) != 0 {
					t.Fatal("valid section reported an error")
				}
			}
			withoutCSS := `{"HtmlBody":"<style>p{color:red}</style><p>{{customer.name}}</p>","InlineCssForHtmlTestRender":false}`
			w = validateDraftRequest(f, withoutCSS, reader)
			result = clientTemplateValidationResult{}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || !result.AllContentIsValid || !strings.Contains(result.HtmlBody.RenderedContent, "<style>") || !strings.Contains(result.HtmlBody.RenderedContent, "name_Value") {
				t.Fatalf("CSS opt-out or generated dotted value failed: %d", w.Code)
			}
			customer, ok := result.SuggestedTemplateModel["customer"].(map[string]any)
			if !ok || customer["name"] != "name_Value" {
				t.Fatal("dotted suggested value missing")
			}
			rawHTML := `{"HtmlBody":"<b>{{{rich}}}</b><i>{{text}}</i>","TestRenderModel":{"rich":"<u>safe</u>","text":"<tag>"}}`
			w = validateDraftRequest(f, rawHTML, reader)
			result = clientTemplateValidationResult{}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || !result.AllContentIsValid || result.HtmlBody.RenderedContent != "<b><u>safe</u></b><i>&lt;tag&gt;</i>" {
				t.Fatalf("raw or escaped variable preview returned %d", w.Code)
			}
			f.assertEmpty(t)
			var templates int
			if err := f.db.QueryRow(`SELECT COUNT(*) FROM email_templates`).Scan(&templates); err != nil || templates != 0 {
				t.Fatal("preview persisted a template")
			}
		})
	}
}

func TestClientTemplateValidationFailuresAndRecovery(t *testing.T) {
	f := newValidationFixture(t, "local")
	for _, body := range []string{
		`{}`, `null`, `{"Subject":true}`, `{"Subject":"ok","extra":1}`,
		`{"Subject":"ok","subject":"duplicate"}`, `{"Subject":"ok","TestRenderModel":[]}`,
		`{"Subject":"ok","TestRenderModel":{"x":1,"x":2}}`, `{"Subject":"ok","TestRenderModel":{"bad":"\ud800"}}`,
		`{"TextBody":"Hi","LayoutTemplate":"layout"}`,
	} {
		if w := validateDraftRequest(f, body, f.writer); w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid or unsupported request returned %d", w.Code)
		}
	}
	invalidLayout := validateDraftRequest(f, `{"TextBody":"Hi","TemplateType":"Layout"}`, f.writer)
	var layoutResult clientTemplateValidationResult
	if invalidLayout.Code != http.StatusOK || json.Unmarshal(invalidLayout.Body.Bytes(), &layoutResult) != nil || layoutResult.AllContentIsValid || layoutResult.TextBody.ContentIsValid {
		t.Fatalf("invalid layout validation returned %d: %s", invalidLayout.Code, invalidLayout.Body.String())
	}
	tooLarge := `{"TextBody":"` + strings.Repeat("x", maxClientTemplateValidationBytes) + `"}`
	if w := validateDraftRequest(f, tooLarge, f.writer); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized request returned %d", w.Code)
	}
	var many strings.Builder
	for i := 0; i <= maxClientSuggestedFields; i++ {
		fmt.Fprintf(&many, "{{field%d}}", i)
	}
	if w := validateDraftRequest(f, `{"TextBody":"`+many.String()+`"}`, f.writer); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("oversized suggestion returned %d", w.Code)
	}
	w := validateDraftRequest(f, `{"Subject":"Hello {{broken","TextBody":"Text {{name}}"}`, f.writer)
	var result clientTemplateValidationResult
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.AllContentIsValid || result.SuggestedTemplateModelComplete || result.Subject.ContentIsValid || len(result.Subject.ValidationErrors) != 1 || result.Subject.ValidationErrors[0].Line != nil || result.Subject.ValidationErrors[0].CharacterPosition != nil || !result.TextBody.ContentIsValid || result.TextBody.RenderedContent != "Text name_Value" {
		t.Fatalf("field validation did not report the invalid section: %d %s", w.Code, w.Body.String())
	}
	if w := validateDraftRequest(f, `{"Subject":"Hello {{name}}"}`, "invalid"); w.Code != http.StatusUnauthorized {
		t.Fatalf("invalid credential returned %d", w.Code)
	}
	invalidTransport := httptest.NewRequest(http.MethodPost, "/templates/validate", strings.NewReader(`{"Subject":"Hello"}`))
	invalidTransport.RemoteAddr = "203.0.113.5:1234"
	invalidTransport.Header.Set("Content-Type", "application/json")
	invalidTransport.Header.Set(tokenHeader, f.writer)
	previousTransport := config.AllowInsecureHTTP
	config.AllowInsecureHTTP = false
	t.Cleanup(func() { config.AllowInsecureHTTP = previousTransport })
	w = httptest.NewRecorder()
	ValidateClientTemplate(w, invalidTransport)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("remote plaintext credentials returned %d", w.Code)
	}
	invalidType := httptest.NewRequest(http.MethodPost, "/templates/validate", strings.NewReader(`{"Subject":"Hello"}`))
	invalidType.RemoteAddr = "127.0.0.1:1234"
	invalidType.Header.Set(tokenHeader, f.writer)
	w = httptest.NewRecorder()
	ValidateClientTemplate(w, invalidType)
	if w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("missing content type returned %d", w.Code)
	}
	if w := validateDraftRequest(f, `{"Subject":"Hello {{name}}"}`, f.writer); w.Code != http.StatusOK {
		t.Fatalf("valid preview did not recover: %d", w.Code)
	}
	f.assertEmpty(t)
}

type gatedValidationBody struct {
	reader  io.Reader
	once    sync.Once
	entered chan struct{}
	release chan struct{}
}

func (body *gatedValidationBody) Read(p []byte) (int, error) {
	body.once.Do(func() {
		close(body.entered)
		<-body.release
	})
	return body.reader.Read(p)
}

func TestClientTemplateValidationRechecksRevocation(t *testing.T) {
	f := newValidationFixture(t, "local")
	body := &gatedValidationBody{reader: strings.NewReader(`{"Subject":"Private {{name}}","TestRenderModel":{"name":"synthetic"}}`), entered: make(chan struct{}), release: make(chan struct{})}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(body.release) }) }
	defer release()
	r := httptest.NewRequest(http.MethodPost, "/templates/validate", body)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set(tokenHeader, f.writer)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		ValidateClientTemplate(w, r)
		done <- w
	}()
	select {
	case <-body.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("validation did not reach the body")
	}
	if err := storage.RevokeServiceToken(context.Background(), f.env, f.tokenID); err != nil {
		release()
		t.Fatal(err)
	}
	release()
	select {
	case w := <-done:
		if w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "Private") || strings.Contains(w.Body.String(), "synthetic") {
			t.Fatalf("revoked preview returned %d or exposed content", w.Code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("validation did not complete")
	}
	if _, err := f.db.Exec(`UPDATE service_tokens SET Revoked = 0 WHERE ID = ?`, f.tokenID); err != nil {
		t.Fatal(err)
	}
	if w := validateDraftRequest(f, `{"Subject":"Hello {{name}}"}`, f.writer); w.Code != http.StatusOK {
		t.Fatalf("restored token did not recover: %d", w.Code)
	}
	f.assertEmpty(t)
}

func TestClientTemplateValidationCapacityRecovery(t *testing.T) {
	f := newValidationFixture(t, "local")
	for i := 0; i < cap(outboundReadSlots); i++ {
		outboundReadSlots <- struct{}{}
	}
	defer func() {
		for len(outboundReadSlots) > 0 {
			<-outboundReadSlots
		}
	}()
	if w := validateDraftRequest(f, `{"Subject":"Hello"}`, f.writer); w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" {
		t.Fatalf("busy validation returned %d", w.Code)
	}
	for i := 0; i < cap(outboundReadSlots); i++ {
		<-outboundReadSlots
	}
	if w := validateDraftRequest(f, `{"Subject":"Hello"}`, f.writer); w.Code != http.StatusOK {
		t.Fatalf("validation did not recover: %d", w.Code)
	}
	f.assertEmpty(t)
}
