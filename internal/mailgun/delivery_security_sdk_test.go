package mailgun

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/storage"
)

// Run the official client against a disposable isolated loopback fixture.
func TestDeliverySecuritySDKFixture(t *testing.T) {
	if os.Getenv("MIM_MAILGUN_SECURITY_SDK") != "1" {
		t.Skip("requires isolated official SDK fixture")
	}
	h := newTemplateHarness(t, "standalone")
	mux := http.NewServeMux()
	var form, mime atomic.Int64
	mux.HandleFunc("/v3/example.test/messages", func(w http.ResponseWriter, r *http.Request) { form.Add(1); CreateMessage(w, r) })
	mux.HandleFunc("/v3/example.test/messages.mime", func(w http.ResponseWriter, r *http.Request) { mime.Add(1); CreateMIMEMessage(w, r) })
	server := httptest.NewServer(mux)
	defer server.Close()
	fixture, err := json.Marshal(map[string]string{"endpoint": server.URL, "key": h.writer})
	if err != nil || os.WriteFile("/exchange/fixture.json", fixture, 0600) != nil {
		t.Fatal("could not publish isolated fixture")
	}
	deadline := time.Now().Add(45 * time.Second)
	for {
		if _, err := os.Stat("/exchange/done"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("SDK client did not complete")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if form.Load() < 2 || mime.Load() < 1 {
		t.Fatal("SDK did not exercise required paths")
	}
	items := batchCaptures(t, h)
	if len(items) != 2 {
		t.Fatalf("expected two captures, got %d", len(items))
	}
	for _, item := range items {
		message, err := storage.ReadMessage(item.ID)
		if err != nil || message.DeliverySecurityUnavailable || message.DeliverySecurity == nil || !equalBool(message.DeliverySecurity.RequireTLS, boolPointer(true)) || !equalBool(message.DeliverySecurity.SkipTLSVerification, boolPointer(false)) || !equalBool(message.DeliverySecurity.DKIM, boolPointer(true)) {
			t.Fatal("SDK security metadata was not preserved")
		}
	}
}
