package postmark

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestLargeExistingNumericTemplateReferenceStillSends(t *testing.T) {
	f := newValidationFixture(t, "local")
	actor := websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
	if _, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Large numeric reference", Reference: "9007199254740992", Subject: "Hello {{name}}", Text: "Synthetic"}); err != nil {
		t.Fatal(err)
	}
	payload := `{"From":"sender@example.test","To":"recipient@example.test","TemplateId":9007199254740992,"TemplateModel":{"name":"علي"}}`
	w := f.request("/email/withTemplate", payload, f.writer)
	var sent result
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &sent) != nil || sent.ErrorCode != 0 || sent.MessageID == "" {
		t.Fatalf("large numeric reference returned %d", w.Code)
	}
	items, err := storage.ListEnvironmentMessages(f.env, 0, 0, 10)
	if err != nil || len(items) != 1 || items[0].Subject != "Hello علي" {
		t.Fatal("legacy numeric reference did not produce the expected capture")
	}
}
