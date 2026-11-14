package postmark

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestJSONFieldDuplicatesUseUnicodeCaseFolding(t *testing.T) {
	for _, tc := range []struct {
		name, payload string
		valid         bool
	}{
		{"long s", `{"Subject":"one","ſubject":"two"}`, false},
		{"escaped long s", `{"Subject":"one","\u017fubject":"two"}`, false},
		{"kelvin", `{"Key":"one","Key":"two"}`, false},
		{"sigma in nested model", `{"TemplateModel":{"σ":"one","ς":"two"}}`, false},
		{"plain duplicates", `{"x":1,"x":2}`, false},
		{"same name in separate objects", `{"left":{"σ":"one"},"right":{"ς":"two"}}`, true},
		{"distinct unicode names", `{"TemplateModel":{"اسم":"one","اسم2":"two","ς":"three"}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := uniqueJSONFields([]byte(tc.payload)); got != tc.valid {
				t.Fatalf("uniqueJSONFields() = %t, want %t", got, tc.valid)
			}
		})
	}
	deep := strings.Repeat("[", 33) + `0` + strings.Repeat("]", 33)
	many := `[` + strings.Repeat(`0,`, 99999) + `0]`
	if uniqueJSONFields([]byte(deep)) || uniqueJSONFields([]byte(many)) || !uniqueJSONFields([]byte(`{"Subject":"ok"}`)) {
		t.Fatal("JSON validation limits or recovery changed")
	}
}

func TestFoldedDuplicateEmailFieldsAreRejectedInEachMode(t *testing.T) {
	const duplicate = `{"From":"sender@example.test","To":"recipient@example.test","Subject":"first","ſubject":"override","TextBody":"Synthetic"}`
	const duplicateMetadata = `{"From":"sender@example.test","To":"recipient@example.test","TextBody":"Synthetic","Metadata":{"σ":"one","ς":"two"}}`
	const unicodeMessage = `{"From":"sender@example.test","To":"recipient@example.test","Subject":"مرحبا","TextBody":"أهلاً","Metadata":{"المرحلة":"تجربة"}}`
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			for _, payload := range []string{duplicate, duplicateMetadata} {
				if w := f.request("/email", payload, f.writer); w.Code != http.StatusUnprocessableEntity || strings.Contains(w.Body.String(), "override") {
					t.Fatalf("duplicate field returned %d", w.Code)
				}
			}
			f.assertEmpty(t)
			if mode == "local" {
				if w := f.request("/email", duplicate, f.viewer); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer request returned %d", w.Code)
				}
			}
			batch := `[` + validValidationMessage + `,` + duplicate + `,` + unicodeMessage + `]`
			w := f.request("/email/batch", batch, f.writer)
			var results []result
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != 3 || results[0].ErrorCode != 0 || results[1].ErrorCode != 300 || results[2].ErrorCode != 0 {
				t.Fatalf("batch returned %d with unexpected results", w.Code)
			}
			if storage.CountTotal() != 2 {
				t.Fatalf("batch captured %d messages", storage.CountTotal())
			}
			var unicodeCount int
			if err := f.db.QueryRow(`SELECT COUNT(*) FROM mailbox WHERE Subject = ?`, "مرحبا").Scan(&unicodeCount); err != nil || unicodeCount != 1 {
				t.Fatal("valid Arabic message was not preserved")
			}
			if f.other != "" {
				items, err := storage.ListEnvironmentMessages(f.other, 0, 0, 10)
				if err != nil || len(items) != 0 {
					t.Fatal("batch crossed the environment boundary")
				}
			}
		})
	}
}

func TestFoldedDuplicateTemplateFieldsAreRejectedPerMessage(t *testing.T) {
	f := newValidationFixture(t, "local")
	actor := websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
	if _, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Hello {{name}}", Text: "Synthetic"}); err != nil {
		t.Fatal(err)
	}
	const valid = `{"From":"sender@example.test","To":"recipient@example.test","TemplateAlias":"welcome","TemplateModel":{"name":"test"}}`
	const duplicate = `{"From":"sender@example.test","To":"recipient@example.test","TemplateAlias":"welcome","TemplateAliaſ":"welcome","TemplateModel":{"name":"test"}}`
	const duplicateModel = `{"From":"sender@example.test","To":"recipient@example.test","TemplateAlias":"welcome","TemplateModel":{"name":"test","σ":"one","ς":"two"}}`
	for _, payload := range []string{duplicate, duplicateModel} {
		if w := f.request("/email/withTemplate", payload, f.writer); w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("duplicate template field returned %d", w.Code)
		}
	}
	f.assertEmpty(t)
	batch := `{"Messages":[` + valid + `,` + duplicate + `,` + valid + `]}`
	r := httptest.NewRequest(http.MethodPost, "/email/batchWithTemplates", strings.NewReader(batch))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set(tokenHeader, f.writer)
	w := httptest.NewRecorder()
	CreateTemplateBatch(w, r)
	var results []result
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != 3 || results[0].ErrorCode != 0 || results[1].ErrorCode != 300 || results[2].ErrorCode != 0 {
		t.Fatalf("template batch returned %d with unexpected results", w.Code)
	}
	if storage.CountTotal() != 2 {
		t.Fatalf("template batch captured %d messages", storage.CountTotal())
	}
}
