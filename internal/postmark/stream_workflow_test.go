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

func TestNamedStreamCaptureSearchAndSuppressions(t *testing.T) {
	for _, mode := range []string{"open", "local"} {
		t.Run(mode, func(t *testing.T) {
			f := newValidationFixture(t, mode)
			ctx := context.Background()
			if mode == "open" {
				ctx = websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "open-workspace", Admin: true})
			} else {
				ctx = websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: f.tokenID, EnvironmentID: f.env, Role: access.Developer})
			}
			stream, err := storage.CreateEmailStream(ctx, f.env, storage.EmailStream{ID: "alerts", Name: "Alerts"})
			if err != nil {
				t.Fatal(err)
			}
			entry := `{"Suppressions":[{"EmailAddress":"blocked@example.test"}]}`
			if w := suppressionRequest(f, http.MethodPost, "alerts", "", entry, f.writer, ""); w.Code != http.StatusOK {
				t.Fatalf("create list: %d %s", w.Code, w.Body.String())
			}
			if w := suppressionRequest(f, http.MethodGet, "outbound", "", "", f.viewer, ""); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "blocked@example.test") {
				t.Fatalf("default list leaked: %d %s", w.Code, w.Body.String())
			}
			base := `{"From":"sender@example.test","To":"blocked@example.test","TextBody":"Synthetic"`
			requireStreamError(t, f.request("/email", base+`,"MessageStream":"alerts"}`, f.writer), 406)
			if w := f.request("/email", base+`}`, f.writer); w.Code != http.StatusOK {
				t.Fatalf("default send: %d %s", w.Code, w.Body.String())
			}
			named := `{"From":"sender@example.test","To":"other@example.test","TextBody":"Synthetic","MessageStream":"alerts"}`
			if w := f.request("/email", named, f.writer); w.Code != http.StatusOK {
				t.Fatalf("named send: %d %s", w.Code, w.Body.String())
			}
			search := func(stream string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodGet, "/messages/outbound?messageStream="+stream, nil)
				r.RemoteAddr = "127.0.0.1:1234"
				if mode == "open" {
					r.Header.Set("X-DevLab-Environment", f.env)
				} else {
					r.Header.Set(tokenHeader, f.viewer)
				}
				w := httptest.NewRecorder()
				ListOutboundMessages(w, r)
				return w
			}
			for _, id := range []string{"outbound", "alerts"} {
				w := search(id)
				var response struct {
					TotalCount int
					Messages   []struct{ MessageStream string }
				}
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.TotalCount != 1 || len(response.Messages) != 1 || response.Messages[0].MessageStream != id {
					t.Fatalf("search %s: %d %s", id, w.Code, w.Body.String())
				}
			}
			stream.Archived = true
			if _, err := storage.UpdateEmailStream(ctx, f.env, stream); err != nil {
				t.Fatal(err)
			}
			requireStreamError(t, f.request("/email", named, f.writer), 1235)
			requireStreamError(t, f.request("/email", named, f.writer, "true"), 1235)
			if storage.CountTotal() != 2 {
				t.Fatalf("unexpected capture count: %d", storage.CountTotal())
			}
		})
	}
}

func TestNamedStreamSearchRejectsCorruptMetadata(t *testing.T) {
	f := newValidationFixture(t, "open")
	if w := f.request("/email", validValidationMessage, ""); w.Code != http.StatusOK {
		t.Fatalf("create capture: %d", w.Code)
	}
	var original string
	if err := f.db.QueryRow(`SELECT Metadata FROM mailbox LIMIT 1`).Scan(&original); err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(original), &fields) != nil {
		t.Fatal("invalid fixture metadata")
	}
	delete(fields, "EmailStream")
	base, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	for _, streamFields := range []string{
		`"EmailStream":null`, `"EmailStream":3`, `"EmailStream":"bad name"`,
		`"emailstream":"alerts"`, `"EmailStream":"alerts","EmailStream":"outbound"`,
		`"EmailStream":"alerts","emailstream":"outbound"`, `"Emailſtream":"alerts"`,
	} {
		metadata := strings.TrimSuffix(string(base), "}") + "," + streamFields + "}"
		if _, err := f.db.Exec(`UPDATE mailbox SET Metadata = ?`, metadata); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodGet, "/messages/outbound?messageStream=other", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-DevLab-Environment", f.env)
		w := httptest.NewRecorder()
		ListOutboundMessages(w, r)
		if w.Code == http.StatusOK {
			t.Fatalf("filtered search hid corrupt stream metadata: %s", streamFields)
		}
	}
	if _, err := f.db.Exec(`UPDATE mailbox SET Metadata = ?`, original); err != nil {
		t.Fatal(err)
	}
}
