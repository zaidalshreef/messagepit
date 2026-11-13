package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/ai"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func TestManagedAIProviderSettingsAndScopedUse(t *testing.T) {
	oldAI, oldCatalog, oldFile, oldOpen, oldLocal := config.AI, config.AICatalog, config.AIProvidersFile, config.OpenWorkspace, config.LocalAuth
	t.Cleanup(func() {
		config.AI, config.AICatalog, config.AIProvidersFile, config.OpenWorkspace, config.LocalAuth = oldAI, oldCatalog, oldFile, oldOpen, oldLocal
	})
	config.AI, config.AICatalog, config.AIProvidersFile, config.OpenWorkspace, config.LocalAuth = ai.Config{}, ai.Catalog{}, "", true, false
	t.Setenv("MP_AI_KEY_TEST", "synthetic-provider-secret")
	setup()
	defer storage.Close()
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer synthetic-provider-secret" || !bytes.Contains(body, []byte("synthetic capture")) {
			t.Error("managed provider received the wrong selected input or credentials")
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"Synthetic summary"}}]}`))
	}))
	defer provider.Close()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Managed AI")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("default environment unavailable")
	}
	id, err := storage.StoreSMSInEnvironment(ctx, envs[0].ID, "+155501", "+155502", "synthetic capture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	router := websession.NewOpen("/").WrapOpen(apiRoutes())
	request := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://devlab.test"+path, strings.NewReader(body))
		r.Header.Set("Origin", "http://devlab.test")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	type settings struct {
		Mode      string          `json:"mode"`
		Revision  string          `json:"revision"`
		Providers json.RawMessage `json:"providers"`
	}
	read := func() settings {
		t.Helper()
		w := request(http.MethodGet, "/api/v1/ai/providers", "")
		var value settings
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &value) != nil {
			t.Fatalf("provider settings returned %d", w.Code)
		}
		if strings.Contains(w.Body.String(), "synthetic-provider-secret") {
			t.Fatal("administrator settings exposed a credential value")
		}
		return value
	}
	initial := read()
	if initial.Mode != "managed" || initial.Revision == "" || string(initial.Providers) != "[]" {
		t.Fatal("new workspace did not expose an empty managed catalog")
	}
	for _, origin := range []string{"https://other.example.test", "null"} {
		r := httptest.NewRequest(http.MethodPut, "http://devlab.test/api/v1/ai/providers", strings.NewReader(`{"revision":"0","providers":[]}`))
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden || read().Revision != initial.Revision {
			t.Fatalf("cross-origin provider update returned %d", w.Code)
		}
	}
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		r := httptest.NewRequest(method, "http://devlab.test/api/v1/ai/providers", strings.NewReader(`{"revision":"0","providers":[]}`))
		r = r.WithContext(websession.WithPrincipal(r.Context(), websession.Principal{Issuer: websession.LocalIssuer, Subject: "viewer"}))
		w := httptest.NewRecorder()
		apiRoutes().ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatalf("non-administrator %s returned %d", method, w.Code)
		}
	}
	document := fmt.Sprintf(`[{"id":"local","name":"Local","type":"local","base_url":%q,"api_key_env":"MP_AI_KEY_TEST","models":[{"id":"model-one","name":"Model one"}]}]`, provider.URL+"/v1")
	update := func(revision, providers string) *httptest.ResponseRecorder {
		t.Helper()
		return request(http.MethodPut, "/api/v1/ai/providers", fmt.Sprintf(`{"revision":%q,"providers":%s}`, revision, providers))
	}
	if w := update(initial.Revision, document); w.Code != http.StatusOK {
		t.Fatalf("saving providers returned %d: %s", w.Code, w.Body.String())
	}
	current := read()
	if current.Revision == initial.Revision || !strings.Contains(string(current.Providers), "MP_AI_KEY_TEST") {
		t.Fatal("administrator settings did not persist the reference and revision")
	}
	if w := update(initial.Revision, `[]`); w.Code != http.StatusConflict {
		t.Fatalf("stale update returned %d", w.Code)
	}
	for _, invalid := range []string{
		`[{"id":"local","name":"Local","type":"api","base_url":"http://example.test/v1","models":[{"id":"one"}]}]`,
		`[{"id":"local","name":"Local","type":"api","base_url":"https://example.test/v1","api_key":"raw-secret","models":[{"id":"one"}]}]`,
		`[{"id":"local","name":"Local","type":"api","base_url":"https://example.test/v1","api_key_env":"HOME","models":[{"id":"one"}]}]`,
		`null`,
	} {
		if w := update(current.Revision, invalid); w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), "raw-secret") {
			t.Fatalf("invalid provider settings returned %d", w.Code)
		}
	}
	if read().Revision != current.Revision || calls.Load() != 0 {
		t.Fatal("validation changed settings or contacted a provider")
	}
	base := "/api/v1/environments/" + envs[0].ID
	status := request(http.MethodGet, base+"/ai", "")
	if status.Code != http.StatusOK || !strings.Contains(status.Body.String(), `"enabled":true`) || strings.Contains(status.Body.String(), "synthetic-provider-secret") || strings.Contains(status.Body.String(), "MP_AI_KEY_TEST") {
		t.Fatal("project users did not receive safe managed choices")
	}
	summary := request(http.MethodPost, base+"/sms/"+id+"/summary", `{"provider":"local","model":"model-one"}`)
	if summary.Code != http.StatusOK || !strings.Contains(summary.Body.String(), "Synthetic summary") || calls.Load() != 1 {
		t.Fatalf("approved managed model returned %d", summary.Code)
	}
	if w := request(http.MethodPost, base+"/sms/"+id+"/summary", `{"provider":"local","model":"unapproved"}`); w.Code != http.StatusBadRequest || calls.Load() != 1 {
		t.Fatal("an unapproved model reached the provider")
	}
	t.Setenv("MP_AI_KEY_TEST", "")
	if w := request(http.MethodGet, base+"/ai", ""); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing provider credential returned %d", w.Code)
	}
	if w := request(http.MethodGet, base+"/sms/"+id, ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "synthetic capture") {
		t.Fatal("a missing AI credential affected capture access")
	}
	if read().Revision != current.Revision || calls.Load() != 1 {
		t.Fatal("a missing AI credential changed the catalog or contacted a provider")
	}
	t.Setenv("MP_AI_KEY_TEST", "synthetic-provider-secret")
	if w := update(current.Revision, `[]`); w.Code != http.StatusOK {
		t.Fatalf("disabling managed providers returned %d", w.Code)
	}
	if w := request(http.MethodPost, base+"/sms/"+id+"/summary", `{"provider":"local","model":"model-one"}`); w.Code != http.StatusServiceUnavailable || calls.Load() != 1 {
		t.Fatal("disabled AI contacted a provider")
	}
	config.AI = ai.Config{BaseURL: provider.URL + "/v1", Model: "operator-model"}
	config.AICatalog, err = ai.LoadCatalog("", config.AI, nil)
	if err != nil {
		t.Fatal(err)
	}
	if external := read(); external.Mode != "external" || strings.Contains(string(external.Providers), "MP_AI_KEY_TEST") {
		t.Fatal("operator-managed configuration was not kept separate")
	}
	if w := update(read().Revision, document); w.Code != http.StatusConflict {
		t.Fatal("in-product settings replaced an operator-managed configuration")
	}
}

func TestManagedAISettingsDoNotChangeDuringAProviderRequest(t *testing.T) {
	oldAI, oldCatalog, oldFile, oldOpen, oldLocal := config.AI, config.AICatalog, config.AIProvidersFile, config.OpenWorkspace, config.LocalAuth
	t.Cleanup(func() {
		config.AI, config.AICatalog, config.AIProvidersFile, config.OpenWorkspace, config.LocalAuth = oldAI, oldCatalog, oldFile, oldOpen, oldLocal
	})
	config.AI, config.AICatalog, config.AIProvidersFile, config.OpenWorkspace, config.LocalAuth = ai.Config{}, ai.Catalog{}, "", true, false
	setup()
	defer storage.Close()
	entered, release := make(chan struct{}, 1), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		entered <- struct{}{}
		select {
		case <-release:
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"Synthetic result"}}]}`))
		case <-r.Context().Done():
		}
	}))
	defer func() { unblock(); provider.Close() }()
	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "AI update")
	if err != nil {
		t.Fatal(err)
	}
	project, err := storage.CreateProject(ctx, group.ID, "Project")
	if err != nil {
		t.Fatal(err)
	}
	envs, err := storage.ListProjectEnvironments(ctx, project.ID)
	if err != nil || len(envs) != 1 {
		t.Fatal("default environment unavailable")
	}
	id, err := storage.StoreSMSInEnvironment(ctx, envs[0].ID, "a", "b", "synthetic capture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	router := websession.NewOpen("/").WrapOpen(apiRoutes())
	request := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://devlab.test"+path, strings.NewReader(body))
		r.Header.Set("Origin", "http://devlab.test")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	initial := request(http.MethodGet, "/api/v1/ai/providers", "")
	var state struct {
		Revision string `json:"revision"`
	}
	if initial.Code != http.StatusOK || json.Unmarshal(initial.Body.Bytes(), &state) != nil {
		t.Fatal("initial AI settings unavailable")
	}
	update := fmt.Sprintf(`{"revision":%q,"providers":[{"id":"local","name":"Local","type":"local","base_url":%q,"models":[{"id":"model"}]}]}`, state.Revision, provider.URL+"/v1")
	saved := request(http.MethodPut, "/api/v1/ai/providers", update)
	if saved.Code != http.StatusOK || json.Unmarshal(saved.Body.Bytes(), &state) != nil {
		t.Fatal("initial provider settings could not be saved")
	}
	base := "/api/v1/environments/" + envs[0].ID + "/sms/" + id + "/summary"
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- request(http.MethodPost, base, `{"provider":"local","model":"model"}`) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("synthetic provider was not contacted")
	}
	disable := fmt.Sprintf(`{"revision":%q,"providers":[]}`, state.Revision)
	if blocked := request(http.MethodPut, "/api/v1/ai/providers", disable); blocked.Code != http.StatusServiceUnavailable || blocked.Header().Get("Retry-After") != "1" {
		t.Fatal("provider settings changed while an AI request was in flight")
	}
	unblock()
	select {
	case result := <-done:
		if result.Code != http.StatusOK {
			t.Fatalf("in-flight request returned %d", result.Code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight request did not finish")
	}
	if result := request(http.MethodPut, "/api/v1/ai/providers", disable); result.Code != http.StatusOK {
		t.Fatalf("provider settings could not be disabled after the request: %d", result.Code)
	}
	if result := request(http.MethodPost, base, `{"provider":"local","model":"model"}`); result.Code != http.StatusServiceUnavailable || calls.Load() != 1 {
		t.Fatal("a disabled provider received another request")
	}
}
