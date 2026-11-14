package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

type addressCheckReadHook struct {
	io.Reader
	onRead func()
}

func (r *addressCheckReadHook) Read(p []byte) (int, error) {
	if r.onRead != nil {
		r.onRead()
		r.onRead = nil
	}
	return r.Reader.Read(p)
}

func TestEmailAddressCheck(t *testing.T) {
	oldDB, oldTenant, oldRoot := config.Database, config.TenantID, config.Webroot
	oldLocal, oldOpen, oldMax := config.LocalAuth, config.OpenWorkspace, config.MaxMessages
	t.Cleanup(func() {
		config.Database, config.TenantID, config.Webroot = oldDB, oldTenant, oldRoot
		config.LocalAuth, config.OpenWorkspace, config.MaxMessages = oldLocal, oldOpen, oldMax
	})
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "address-check.db"))
	config.TenantID, config.Webroot, config.LocalAuth, config.OpenWorkspace = "", "/", false, false
	setup()
	defer storage.Close()
	router := apiRoutes()
	request := func(path, body string, principal *websession.ServicePrincipal, reader io.Reader) *httptest.ResponseRecorder {
		t.Helper()
		if reader == nil {
			reader = strings.NewReader(body)
		}
		r := httptest.NewRequest(http.MethodPost, path, reader)
		if principal != nil {
			r = r.WithContext(websession.WithServicePrincipal(r.Context(), *principal))
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}

	body := `{"addresses":["person@example.test","Synthetic Person <name@example.test>","bad@@example.test","one@example.test, two@example.test","x@example.test\nBcc: y@example.test",""]}`
	standalone := "/api/v1/email-address-check"
	checkResult := func(w *httptest.ResponseRecorder) {
		t.Helper()
		var response struct {
			Results []bool `json:"results"`
		}
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &response) != nil ||
			!reflect.DeepEqual(response.Results, []bool{true, true, false, false, false, false}) || strings.Contains(w.Body.String(), "example.test") {
			t.Fatalf("unexpected address check: %d %s", w.Code, w.Body.String())
		}
	}
	checkResult(request(standalone, body, nil, nil))

	tooMany := make([]string, 101)
	for i := range tooMany {
		tooMany[i] = "person@example.test"
	}
	tooManyJSON, err := json.Marshal(map[string]any{"addresses": tooMany})
	if err != nil {
		t.Fatal(err)
	}
	maxBatchJSON, err := json.Marshal(map[string]any{"addresses": tooMany[:100]})
	if err != nil {
		t.Fatal(err)
	}
	maxBatch := request(standalone, string(maxBatchJSON), nil, nil)
	var batchResult struct {
		Results []bool `json:"results"`
	}
	if maxBatch.Code != http.StatusOK || json.Unmarshal(maxBatch.Body.Bytes(), &batchResult) != nil || len(batchResult.Results) != 100 {
		t.Fatalf("100-address batch returned %d", maxBatch.Code)
	}
	for _, result := range batchResult.Results {
		if !result {
			t.Fatal("valid address in maximum batch was rejected")
		}
	}
	for _, invalid := range []string{
		`{}`, `{"addresses":[]}`, `{"addresses":null}`, `{"addresses":[null]}`,
		`{"addresses":[1]}`, `{"addresses":["a"],"other":true}`, `{"addresses":["a"],"addresses":["b"]}`,
		`{"addresses":["\ud800"]}`, `{"addresses":`, string(tooManyJSON),
		`{"addresses":["` + strings.Repeat("a", 1025) + `"]}`,
		strings.Repeat(" ", 128<<10+1),
	} {
		if w := request(standalone, invalid, nil, nil); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid input returned %d", w.Code)
		}
	}
	checkResult(request(standalone, body, nil, nil))
	if storage.CountTotal() != 0 {
		t.Fatal("address check created an email capture")
	}

	ctx := context.Background()
	group, err := storage.CreateGroup(ctx, "Synthetic address checks")
	if err != nil {
		t.Fatal(err)
	}
	var environments []string
	for _, name := range []string{"First", "Second"} {
		project, err := storage.CreateProject(ctx, group.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		items, err := storage.ListProjectEnvironments(ctx, project.ID)
		if err != nil || len(items) != 1 {
			t.Fatal("fixture environment missing")
		}
		environments = append(environments, items[0].ID)
	}
	token, _, err := storage.IssueServiceToken(ctx, environments[0], "Synthetic viewer", access.Viewer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	viewer := websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role}
	scoped := func(environment string) string { return "/api/v1/environments/" + environment + "/email-address-check" }
	config.LocalAuth = true
	checkResult(request(scoped(environments[0]), body, &viewer, nil))
	if w := request(scoped(environments[1]), body, &viewer, nil); w.Code != http.StatusNotFound {
		t.Fatalf("other environment returned %d", w.Code)
	}
	if w := request(scoped(environments[0]), body, nil, nil); w.Code != http.StatusNotFound {
		t.Fatalf("missing principal returned %d", w.Code)
	}
	if w := request(standalone, body, &viewer, nil); w.Code != http.StatusNotFound {
		t.Fatalf("standalone route exposed in workspace: %d", w.Code)
	}
	hook := &addressCheckReadHook{Reader: strings.NewReader(body), onRead: func() {
		if err := storage.RevokeServiceToken(ctx, environments[0], token.ID); err != nil {
			t.Fatal(err)
		}
	}}
	if w := request(scoped(environments[0]), "", &viewer, hook); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "results") {
		t.Fatalf("revoked token received a result: %d", w.Code)
	}
	config.LocalAuth, config.OpenWorkspace = false, true
	open := websession.NewOpen("/").WrapOpen(router)
	w := httptest.NewRecorder()
	open.ServeHTTP(w, httptest.NewRequest(http.MethodPost, scoped(environments[0]), strings.NewReader(body)))
	checkResult(w)
}
