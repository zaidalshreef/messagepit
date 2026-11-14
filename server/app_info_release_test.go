package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/stats"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/server/apiv1"
)

type rejectReleaseRequest struct{ calls int }

func (transport *rejectReleaseRequest) RoundTrip(*http.Request) (*http.Response, error) {
	transport.calls++
	return nil, errors.New("unexpected release lookup")
}

func TestAppInfoUsesLocalVersionWithoutReleaseLookup(t *testing.T) {
	oldDB, oldTenant, oldDisable, oldTransport := config.Database, config.TenantID, config.DisableVersionCheck, http.DefaultTransport
	t.Cleanup(func() {
		config.Database, config.TenantID, config.DisableVersionCheck, http.DefaultTransport = oldDB, oldTenant, oldDisable, oldTransport
	})
	config.Database, config.TenantID, config.DisableVersionCheck = filepath.Join(t.TempDir(), "info.db"), "", false
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	transport := &rejectReleaseRequest{}
	http.DefaultTransport = transport
	w := httptest.NewRecorder()
	apiv1.AppInfo(w, httptest.NewRequest(http.MethodGet, "/api/v1/info", nil))
	var result struct{ Version, LatestVersion string }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Version != config.Version || result.LatestVersion != "disabled" {
		t.Fatalf("unexpected information response: %d %s", w.Code, w.Body.String())
	}
	if transport.calls != 0 {
		t.Fatalf("information endpoint made %d release requests", transport.calls)
	}
	if stats.Load(true).LatestVersion != "disabled" || transport.calls != 0 {
		t.Fatal("legacy stats request performed an upstream lookup")
	}
}
