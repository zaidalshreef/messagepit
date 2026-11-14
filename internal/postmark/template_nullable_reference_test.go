package postmark

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestTemplateNullableIDClientRequests(t *testing.T) {
	for _, mode := range []string{"standalone", "open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			ctx := context.Background()
			var clientID int64
			if mode == "standalone" {
				config.SendGridAPIKey = "synthetic-key"
				f.writer = "synthetic-key"
			} else {
				actor := websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
				if mode == "local" {
					actor = websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
				}
				template, err := storage.CreateEmailTemplate(actor, f.env, storage.EmailTemplate{Name: "Welcome", Reference: "welcome", Subject: "Hello {{name}}", Text: "Synthetic {{name}}"})
				if err != nil {
					t.Fatal(err)
				}
				if err := f.db.QueryRow(`SELECT ClientID FROM template_client_identities WHERE EnvironmentID = ? AND TemplateID = ?`, f.env, template.ID).Scan(&clientID); err != nil {
					t.Fatal(err)
				}
			}
			// These nullable fields and their spelling reflect the official .NET client.
			payload := `{"From":"sender@example.test","To":"recipient@example.test","Cc":null,"Bcc":null,"ReplyTo":null,"Tag":null,"TrackOpens":null,"TrackLinks":"None","MessageStream":null,"Headers":[],"Attachments":[],"Metadata":null,"TemplateId":null,"TemplateAlias":"welcome","TemplateModel":{"name":"علي"},"InlineCss":true}`
			request := func(batch bool, body, environment, secret string) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(http.MethodPost, "/email/withTemplate", strings.NewReader(body))
				r.RemoteAddr = "127.0.0.1:1234"
				r.Header.Set("Content-Type", "application/json; charset=utf-8")
				if mode == "open" {
					r.Header.Set("X-DevLab-Environment", environment)
				}
				if secret != "" {
					r.Header.Set(tokenHeader, secret)
				}
				w := httptest.NewRecorder()
				if batch {
					CreateTemplateBatch(w, r)
				} else {
					CreateTemplateMessage(w, r)
				}
				return w
			}
			if mode == "standalone" {
				if w := request(false, payload, "", f.writer); w.Code != http.StatusUnprocessableEntity {
					t.Fatalf("standalone accepted an unavailable template: %d", w.Code)
				}
				f.assertEmpty(t)
				return
			}
			if mode == "local" {
				if w := request(false, payload, f.env, f.viewer); w.Code != http.StatusUnauthorized {
					t.Fatalf("viewer sent a template: %d", w.Code)
				}
			}
			otherSecret := ""
			if mode == "local" {
				_, secret, err := storage.IssueServiceToken(ctx, f.other, "other developer", access.Developer, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				otherSecret = secret
			}
			if w := request(false, payload, f.other, otherSecret); w.Code != http.StatusUnprocessableEntity {
				t.Fatalf("other environment used a template: %d", w.Code)
			}
			f.assertEmpty(t)
			for _, id := range []string{"0", "-1", "1.0", "1e0", `"42"`, `"null"`, "true", "[]", "{}"} {
				invalid := strings.Replace(payload, `"TemplateId":null`, `"TemplateId":`+id, 1)
				w := request(false, invalid, f.env, f.writer)
				var response result
				if w.Code != http.StatusUnprocessableEntity || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.ErrorCode != 1101 {
					t.Fatalf("invalid template ID %s returned %d", id, w.Code)
				}
			}
			missing := strings.Replace(payload, `"TemplateAlias":"welcome"`, `"TemplateAlias":null`, 1)
			if w := request(false, missing, f.env, f.writer); w.Code != http.StatusUnprocessableEntity {
				t.Fatalf("missing template reference returned %d", w.Code)
			}
			f.assertEmpty(t)
			w := request(false, payload, f.env, f.writer)
			var sent result
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &sent) != nil || sent.ErrorCode != 0 || sent.MessageID == "" {
				t.Fatalf("nullable template ID was rejected: %d %s", w.Code, w.Body.String())
			}
			byID := strings.Replace(payload, `"TemplateId":null`, fmt.Sprintf(`"TemplateId":%d`, clientID), 1)
			byID = strings.Replace(byID, `"TemplateAlias":"welcome"`, `"TemplateAlias":"missing"`, 1)
			invalid := strings.Replace(payload, `"TemplateId":null`, `"TemplateId":0`, 1)
			batch := `{"Messages":[` + payload + `,` + invalid + `,` + byID + `]}`
			w = request(true, batch, f.env, f.writer)
			var responses []result
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &responses) != nil || len(responses) != 3 || responses[0].ErrorCode != 0 || responses[1].ErrorCode != 1101 || responses[2].ErrorCode != 0 {
				t.Fatalf("mixed template batch returned %d: %s", w.Code, w.Body.String())
			}
			items, err := storage.ListEnvironmentMessages(f.env, 0, 0, 100)
			if err != nil || len(items) != 3 {
				t.Fatalf("wrong scoped capture count %d: %v", len(items), err)
			}
			for _, item := range items {
				if item.Subject != "Hello علي" {
					t.Fatal("template reference selected the wrong content")
				}
			}
			other, err := storage.ListEnvironmentMessages(f.other, 0, 0, 100)
			if err != nil || len(other) != 0 {
				t.Fatal("captures crossed environments")
			}
			if mode == "local" {
				if err := storage.RevokeServiceToken(ctx, f.env, f.tokenID); err != nil {
					t.Fatal(err)
				}
				if w := request(false, payload, f.env, f.writer); w.Code != http.StatusUnauthorized {
					t.Fatalf("revoked credential sent a template: %d", w.Code)
				}
			}
		})
	}
}
