package sendgrid

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
)

// Run only against the disposable loopback rqlite batch fixture.
func TestRqliteScheduledBatchProviderLifecycle(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_EMAIL_BATCH_TEST") != "1" {
		t.Skip("requires an isolated rqlite batch fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" || target.User != nil || target.RawQuery != "" || target.Fragment != "" || (target.Path != "" && target.Path != "/") {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldLogging, oldKey := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, logger.NoLogging, config.SendGridAPIKey
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages, logger.NoLogging, config.SendGridAPIKey = oldDB, oldTenant, oldLocal, oldOpen, oldMax, oldLogging, oldKey
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.MaxMessages = target.String(), config.DBTenantID("sendgrid_batch_rqlite"), false, false, 0
	setup()
	defer storage.Close()
	f := scheduledJSONFixture{mode: "standalone"}
	id := createTestBatch(t, f)
	if w := batchTestRequest(http.MethodGet, "/v3/mail/batch/"+id, "", "", ""); w.Code != http.StatusOK {
		t.Fatalf("issued rqlite batch returned %d", w.Code)
	}
	body := validPayload(t, map[string]any{"batch_id": id, "send_at": time.Now().Add(time.Hour).Unix()})
	if w := f.request(body); w.Code != http.StatusAccepted {
		t.Fatalf("rqlite batch send returned %d", w.Code)
	}
	control := fmt.Sprintf(`{"batch_id":%q,"status":"pause"}`, id)
	if w := batchTestRequest(http.MethodPost, "/v3/user/scheduled_sends", control, "", ""); w.Code != http.StatusCreated {
		t.Fatalf("rqlite batch pause returned %d", w.Code)
	}
	path := "/v3/user/scheduled_sends/" + id
	expectBatchControls(t, batchTestRequest(http.MethodGet, path, "", "", ""), id, "pause")
	if w := batchTestRequest(http.MethodDelete, path, "", "", ""); w.Code != http.StatusNoContent {
		t.Fatalf("rqlite batch resume returned %d", w.Code)
	}
	queued, err := storage.ListScheduledEmails(context.Background(), "")
	if err != nil || len(queued) != 1 || storage.CountTotal() != 0 {
		t.Fatal("rqlite batch did not retain the scheduled capture")
	}
}
