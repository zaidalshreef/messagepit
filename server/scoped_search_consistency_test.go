package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestCombinedSearchCountsMatchReturnedCapturesDuringWrites(t *testing.T) {
	for _, mode := range []struct {
		name       string
		disableWAL bool
	}{{"wal", false}, {"rollback_journal", true}} {
		t.Run(mode.name, func(t *testing.T) {
			previous := config.DisableWAL
			config.DisableWAL = mode.disableWAL
			defer func() { config.DisableWAL = previous }()
			testCombinedSearchCountsMatchReturnedCapturesDuringWrites(t)
		})
	}
}

func testCombinedSearchCountsMatchReturnedCapturesDuringWrites(t *testing.T) {
	setup()
	defer storage.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Concurrent search API")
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
	env := envs[0].ID
	message := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: search-marker\r\n\r\nsearch-marker")
	stores := []struct {
		kind  string
		store func() (string, error)
	}{
		{"email", func() (string, error) { return storage.StoreInEnvironment(ctx, env, &message, nil) }},
		{"sms", func() (string, error) {
			return storage.StoreSMSInEnvironment(ctx, env, "a", "b", "search-marker", "", "")
		}},
		{"webhook", func() (string, error) {
			return storage.StoreWebhookInEnvironment(ctx, env, "POST", "/search-marker", "", nil, []byte("search-marker"), "text/plain", "")
		}},
	}
	for _, fixture := range stores {
		if _, err := fixture.store(); err != nil {
			t.Fatal(err)
		}
	}
	stop := make(chan struct{})
	done := make(chan error, 1)
	var writes atomic.Int64
	go func() {
		for {
			for _, fixture := range stores {
				select {
				case <-stop:
					done <- nil
					return
				default:
				}
				id, err := fixture.store()
				if err == nil {
					err = storage.DeleteEnvironmentRecord(ctx, fixture.kind, id, env)
				}
				if err != nil {
					done <- err
					return
				}
				writes.Add(1)
			}
		}
	}()
	defer func() {
		close(stop)
		if err := <-done; err != nil {
			t.Errorf("capture writer: %v", err)
		}
	}()
	router := apiRoutes()
	request := func(subject string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/environments/"+env+"/search?query=search-marker", nil)
		r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: "test-issuer", Subject: subject}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	if denied := request("bob"); denied.Code != http.StatusNotFound {
		t.Fatalf("ungranted search returned %d", denied.Code)
	}
	type matches struct {
		Messages []json.RawMessage `json:"messages"`
		Total    int               `json:"total"`
	}
	for range 400 {
		w := request("alice")
		var result struct{ Email, SMS, Webhooks matches }
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatalf("combined search failed: %d", w.Code)
		}
		for kind, found := range map[string]matches{"email": result.Email, "sms": result.SMS, "webhook": result.Webhooks} {
			if found.Total != len(found.Messages) || found.Total < 1 || found.Total > 2 {
				t.Fatalf("%s search returned %d records with total %d after %d writes", kind, len(found.Messages), found.Total, writes.Load())
			}
		}
	}
	if writes.Load() == 0 {
		t.Fatal("capture writer did not run")
	}
}
