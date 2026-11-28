package entadmin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/accessctl"
	"github.com/coreydaley/messagepit/internal/entstore"
	"github.com/coreydaley/messagepit/internal/logger"
)

func init() { logger.NoLogging = true }

func TestAdminAccessAndAuditCSV(t *testing.T) {
	t.Parallel()
	db, err := entstore.Open(filepath.Join(t.TempDir(), "admin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	st := entstore.NewState()
	h := &Handler{State: st, DB: db, AdminToken: "secret"}
	mux := http.NewServeMux()
	h.Mount(mux, "/v1/admin")

	body, _ := json.Marshal(accessctl.Settings{
		SiteProtection: true, InviteOnly: true, DomainWhitelistEnabled: true,
		WhitelistedDomains: []string{"mim.gov.sa"},
	})
	req := httptest.NewRequest(http.MethodPut, "/v1/admin/access-control", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("X-Actor-Email", "admin@mim.gov.sa")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("%d %s", rr.Code, rr.Body.String())
	}

	req2 := httptest.NewRequest(http.MethodGet, "/v1/admin/audit.csv", nil)
	req2.Header.Set("Authorization", "Bearer secret")
	rr2 := httptest.NewRecorder()
	mux.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("%d", rr2.Code)
	}
	if !strings.Contains(rr2.Body.String(), "settings.access_control") {
		t.Fatalf("csv=%q", rr2.Body.String())
	}

	// Auth required
	rr3 := httptest.NewRecorder()
	mux.ServeHTTP(rr3, httptest.NewRequest(http.MethodGet, "/v1/admin/access-control", nil))
	if rr3.Code == http.StatusOK {
		t.Fatal("expected auth failure")
	}
}
