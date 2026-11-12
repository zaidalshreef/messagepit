package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestScopedSearchAPIsMatchLiteralSpecialCharacters(t *testing.T) {
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Literal search API")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	for _, subject := range []string{"alice", "bob"} {
		if err := storage.AddGroupMember(ctx, group.ID, "test-issuer", subject); err != nil {
			t.Fatal(err)
		}
	}
	if err := storage.GrantProjectRole(ctx, project.ID, "test-issuer", "alice", access.Viewer); err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("project environment: %v", err)
	}
	want := make(map[string]string)
	for _, body := range []string{"marker_100%", "markerX100okay"} {
		message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: " + body + "\r\n\r\n" + body)
		emailID, err := storage.StoreInEnvironment(ctx, envs[0].ID, &message, nil)
		if err != nil {
			t.Fatal(err)
		}
		smsID, err := storage.StoreSMSInEnvironment(ctx, envs[0].ID, "sender", "recipient", body, "", "")
		if err != nil {
			t.Fatal(err)
		}
		hookID, err := storage.StoreWebhookInEnvironment(ctx, envs[0].ID, "POST", "/capture", "", nil, []byte(body), "text/plain", "")
		if err != nil {
			t.Fatal(err)
		}
		if body == "marker_100%" {
			want["email"], want["sms"], want["webhooks"] = emailID, smsID, hookID
		}
	}
	base := "/api/v1/environments/" + envs[0].ID
	router := apiRoutes()
	request := func(path, subject string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, base+path+"?query="+url.QueryEscape("marker_100%"), nil)
		r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: "test-issuer", Subject: subject}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	type matches struct {
		Messages []struct{ ID string } `json:"messages"`
		Total    int                   `json:"total"`
	}
	for _, channel := range []struct{ path, key string }{{"messages", "email"}, {"sms", "sms"}, {"webhooks", "webhooks"}} {
		w := request("/"+channel.path, "alice")
		var result matches
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Total != 1 || len(result.Messages) != 1 || result.Messages[0].ID != want[channel.key] {
			t.Errorf("%s search returned %d %s", channel.path, w.Code, w.Body.String())
		}
		if denied := request("/"+channel.path, "bob"); denied.Code != http.StatusNotFound {
			t.Errorf("ungranted %s search returned %d", channel.path, denied.Code)
		}
	}
	w := request("/search", "alice")
	var combined struct {
		Email, SMS, Webhooks matches
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &combined) != nil {
		t.Fatalf("combined search returned %d", w.Code)
	}
	for key, result := range map[string]matches{"email": combined.Email, "sms": combined.SMS, "webhooks": combined.Webhooks} {
		if result.Total != 1 || len(result.Messages) != 1 || result.Messages[0].ID != want[key] {
			t.Errorf("combined %s search returned %+v", key, result)
		}
	}
	if denied := request("/search", "bob"); denied.Code != http.StatusNotFound {
		t.Fatalf("ungranted combined search returned %d", denied.Code)
	}
}
