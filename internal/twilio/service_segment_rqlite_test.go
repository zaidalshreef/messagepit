package twilio

import (
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestRqliteSenderlessServiceSegmentTiming(t *testing.T) {
	if os.Getenv("MIM_DEVLAB_RQLITE_SERVICE_SEGMENTS_TEST") != "1" {
		t.Skip("requires an isolated rqlite fixture")
	}
	target, err := url.Parse(os.Getenv("MP_TEST_DATABASE"))
	if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:4001" {
		t.Fatal("fixture must use the isolated loopback rqlite node")
	}
	oldDB, oldTenant, oldLocal, oldOpen, oldDelay, oldToken := config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.TwilioCallbackDelay, config.TwilioAuthToken
	t.Cleanup(func() {
		config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.TwilioCallbackDelay, config.TwilioAuthToken = oldDB, oldTenant, oldLocal, oldOpen, oldDelay, oldToken
	})
	config.Database, config.TenantID, config.LocalAuth, config.OpenWorkspace, config.TwilioCallbackDelay = target.String(), "service_segments_rqlite", false, false, time.Hour
	setup()
	defer storage.Close()
	f := smsListFixture{mode: "standalone"}
	created := checkServiceSegmentResponse(t, "rqlite create", createSMSBodyForLimitTest(f, strings.Repeat("a", 161), "", url.Values{"From": {""}, "MessagingServiceSid": {"MG0123456789abcdef0123456789abcdef"}}), "accepted", "0")
	accepted := checkServiceSegmentResponse(t, "rqlite accepted fetch", fetchSMSBodyForLimitTest(f, created.SID, ""), "accepted", "0")
	if created.From != nil || accepted.From != nil {
		t.Fatal("rqlite initial response claimed a selected sender")
	}
	storage.Close()
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	recovered := checkServiceSegmentResponse(t, "rqlite recovered fetch", fetchSMSBodyForLimitTest(f, created.SID, ""), "accepted", "0")
	if recovered.From != nil {
		t.Fatal("rqlite reconnect claimed a selected sender")
	}
	config.TwilioCallbackDelay = 0
	sent := checkServiceSegmentResponse(t, "rqlite zero-delay fetch", fetchSMSBodyForLimitTest(f, created.SID, ""), "delivered", "2")
	if sent.From != nil {
		t.Fatal("rqlite response claimed a selected sender")
	}
}
