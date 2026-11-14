package twilio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/sirupsen/logrus"
)

func scopedCallbackSetup(t *testing.T, open bool) (string, storage.ServiceToken) {
	t.Helper()
	oldOpen, oldLocal, oldInsecure := config.OpenWorkspace, config.LocalAuth, config.AllowInsecureHTTP
	oldPolicy, oldDelay, oldToken := config.ScopedCallbackPolicyFile, config.TwilioCallbackDelay, config.TwilioAuthToken
	config.OpenWorkspace, config.LocalAuth, config.AllowInsecureHTTP = open, !open, true
	config.ScopedCallbackPolicyFile, config.TwilioCallbackDelay = "", 0
	setup()
	t.Cleanup(func() {
		waitForScopedCallbacks(t)
		storage.Close()
		config.OpenWorkspace, config.LocalAuth, config.AllowInsecureHTTP = oldOpen, oldLocal, oldInsecure
		config.ScopedCallbackPolicyFile, config.TwilioCallbackDelay, config.TwilioAuthToken = oldPolicy, oldDelay, oldToken
	})
	if open {
		return "", storage.ServiceToken{}
	}
	token, secret, err := storage.IssueServiceToken(context.Background(), storage.LegacyEnvironmentID, "test sender", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return secret, token
}

func waitForScopedCallbacks(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(9 * time.Second)
	for len(scopedCallbackSlots) != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(scopedCallbackSlots) != 0 {
		t.Error("scoped callback workers did not finish")
	}
}

func setScopedPolicy(t *testing.T, environment, destination string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "callbacks.json")
	content, err := json.Marshal(map[string]any{"targets": []any{map[string]any{
		"environment_id": environment, "url": destination, "allowed_ips": []string{"127.0.0.1/32"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	config.ScopedCallbackPolicyFile = path
	return path
}

func scopedSend(t *testing.T, target, secret, to string) *httptest.ResponseRecorder {
	t.Helper()
	return makeRequest(t, "ACsynthetic", url.Values{
		"From": {"+15550001111"}, "To": {to}, "Body": {"Synthetic code 123456"}, "StatusCallback": {target},
	}, secret)
}

func TestScopedCallbackDeliversSignedOrderedStatusAndRetries(t *testing.T) {
	secret, _ := scopedCallbackSetup(t, false)
	type event struct {
		status string
		signed bool
	}
	events := make(chan event, 5)
	var attempts atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		events <- event{r.FormValue("MessageStatus"), validSignature(r, secret)}
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	setScopedPolicy(t, storage.LegacyEnvironmentID, receiver.URL+"/status")
	response := scopedSend(t, receiver.URL+"/status", secret, "+15552223333")
	if response.Code != http.StatusCreated {
		t.Fatalf("send returned %d: %s", response.Code, response.Body.String())
	}
	var got []string
	for range 4 {
		select {
		case item := <-events:
			if !item.signed {
				t.Error("callback signature did not match the scoped credential")
			}
			got = append(got, item.status)
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for callbacks: %v", got)
		}
	}
	if want := []string{"queued", "queued", "sent", "delivered"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("callbacks %v, want %v", got, want)
	}
	waitForScopedCallbacks(t)
	var message struct {
		SID string `json:"sid"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &message); err != nil {
		t.Fatal(err)
	}
	report, err := storage.ReadSMSCallbackReport(context.Background(), storage.LegacyEnvironmentID, message.SID)
	wantAttempts := []storage.SMSCallbackAttempt{
		{Status: "queued", Attempt: 1, Outcome: storage.CallbackHTTPError, HTTPStatus: 503},
		{Status: "queued", Attempt: 2, Outcome: storage.CallbackAccepted, HTTPStatus: 204},
		{Status: "sent", Attempt: 1, Outcome: storage.CallbackAccepted, HTTPStatus: 204},
		{Status: "delivered", Attempt: 1, Outcome: storage.CallbackAccepted, HTTPStatus: 204},
	}
	if err != nil || report == nil || report.State != storage.CallbackCompleted || !reflect.DeepEqual(report.Attempts, wantAttempts) {
		t.Fatalf("callback report: %+v, %v", report, err)
	}
}

func TestScopedCallbackRejectsUnapprovedTargetBeforeCapture(t *testing.T) {
	_, _ = scopedCallbackSetup(t, true)
	receiver := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unapproved callback was sent") }))
	defer receiver.Close()
	setScopedPolicy(t, "different-environment", receiver.URL+"/status")
	response := scopedSend(t, receiver.URL+"/status", "", "+15552223333")
	if response.Code != http.StatusForbidden {
		t.Fatalf("unapproved callback returned %d: %s", response.Code, response.Body.String())
	}
	stats, err := storage.GetSMSMailboxStats()
	if err != nil || stats.Total != 0 {
		t.Fatalf("unapproved callback stored a message: %+v, %v", stats, err)
	}
}

func TestScopedCallbackDoesNotFollowRedirects(t *testing.T) {
	_, _ = scopedCallbackSetup(t, true)
	var followed atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed.Store(true) }))
	defer other.Close()
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/other", http.StatusTemporaryRedirect)
	}))
	defer receiver.Close()
	setScopedPolicy(t, storage.LegacyEnvironmentID, receiver.URL+"/status")
	response := scopedSend(t, receiver.URL+"/status", "", "+15552223333")
	if response.Code != http.StatusCreated {
		t.Fatalf("send returned %d", response.Code)
	}
	waitForScopedCallbacks(t)
	if followed.Load() {
		t.Fatal("callback followed a redirect")
	}
}

func TestScopedCallbackRejectsUntrustedTLS(t *testing.T) {
	_, _ = scopedCallbackSetup(t, true)
	var received atomic.Bool
	receiver := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { received.Store(true) }))
	defer receiver.Close()
	setScopedPolicy(t, storage.LegacyEnvironmentID, receiver.URL+"/status")
	response := scopedSend(t, receiver.URL+"/status", "", "+15552223333")
	if response.Code != http.StatusCreated {
		t.Fatalf("send returned %d", response.Code)
	}
	waitForScopedCallbacks(t)
	if received.Load() {
		t.Fatal("callback accepted an untrusted TLS certificate")
	}
}

func TestScopedCallbackLimitsReceiverResponseHeaders(t *testing.T) {
	_, _ = scopedCallbackSetup(t, true)
	var attempts atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.Header().Set("X-Synthetic-Large-Header", strings.Repeat("x", 70<<10))
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	setScopedPolicy(t, storage.LegacyEnvironmentID, receiver.URL+"/status")
	response := scopedSend(t, receiver.URL+"/status", "", "+15552223333")
	if response.Code != http.StatusCreated {
		t.Fatalf("send returned %d", response.Code)
	}
	waitForScopedCallbacks(t)
	if got := attempts.Load(); got != 2 {
		t.Fatalf("got %d attempts for oversized response headers, want 2", got)
	}
}

func TestScopedCallbackCapacityIsBoundedBeforeCapture(t *testing.T) {
	_, _ = scopedCallbackSetup(t, true)
	setScopedPolicy(t, storage.LegacyEnvironmentID, "http://127.0.0.1:1/status")
	for range cap(scopedCallbackSlots) {
		scopedCallbackSlots <- struct{}{}
	}
	t.Cleanup(func() {
		for range cap(scopedCallbackSlots) {
			<-scopedCallbackSlots
		}
	})
	response := scopedSend(t, "http://127.0.0.1:1/status", "", "+15552223333")
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("full callback capacity returned %d", response.Code)
	}
	stats, err := storage.GetSMSMailboxStats()
	if err != nil || stats.Total != 0 {
		t.Fatalf("message was captured despite full callback capacity: %+v, %v", stats, err)
	}
}

func TestScopedCallbackTimeoutHasBoundedAttempts(t *testing.T) {
	_, _ = scopedCallbackSetup(t, true)
	var attempts atomic.Int32
	release := make(chan struct{})
	receiver := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		<-release
	}))
	defer receiver.Close()
	defer close(release)
	setScopedPolicy(t, storage.LegacyEnvironmentID, receiver.URL+"/status")
	response := scopedSend(t, receiver.URL+"/status", "", "+15552223333")
	if response.Code != http.StatusCreated {
		t.Fatalf("send returned %d", response.Code)
	}
	waitForScopedCallbacks(t)
	if got := attempts.Load(); got != 2 {
		t.Fatalf("got %d timed-out attempts, want 2", got)
	}
	var message struct {
		SID string `json:"sid"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &message); err != nil {
		t.Fatal(err)
	}
	report, err := storage.ReadSMSCallbackReport(context.Background(), storage.LegacyEnvironmentID, message.SID)
	if err != nil || report == nil || report.State != storage.CallbackFailed || len(report.Attempts) != 2 || report.Attempts[0].Outcome != storage.CallbackTimeout || report.Attempts[1].Outcome != storage.CallbackTimeout {
		t.Fatalf("timeout report: %+v, %v", report, err)
	}
}

func TestScopedCallbackRemainsDisabledWithoutPolicy(t *testing.T) {
	_, _ = scopedCallbackSetup(t, true)
	var received atomic.Bool
	receiver := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { received.Store(true) }))
	defer receiver.Close()
	response := scopedSend(t, receiver.URL+"/status", "", "+15552223333")
	if response.Code != http.StatusCreated {
		t.Fatalf("send returned %d", response.Code)
	}
	if received.Load() || len(scopedCallbackSlots) != 0 {
		t.Fatal("callback was scheduled without an administrator policy")
	}
}

func TestOpenWorkspaceCallbackSigningIsOptional(t *testing.T) {
	for _, key := range []string{"", "synthetic-open-signing-key"} {
		t.Run(fmt.Sprintf("signing-enabled-%t", key != ""), func(t *testing.T) {
			_, _ = scopedCallbackSetup(t, true)
			config.TwilioAuthToken = key
			verified := make(chan bool, 3)
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				if key == "" {
					verified <- r.Header.Get("X-Twilio-Signature") == ""
				} else {
					verified <- validSignature(r, key)
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer receiver.Close()
			setScopedPolicy(t, storage.LegacyEnvironmentID, receiver.URL+"/status")
			response := scopedSend(t, receiver.URL+"/status", "", "+15552223333")
			if response.Code != http.StatusCreated {
				t.Fatalf("send returned %d", response.Code)
			}
			for range 3 {
				select {
				case valid := <-verified:
					if !valid {
						t.Fatal("open-workspace callback signing did not match its configuration")
					}
				case <-time.After(5 * time.Second):
					t.Fatal("open-workspace callback did not arrive")
				}
			}
		})
	}
}

func TestScopedCallbackDeliversSimulatedFailure(t *testing.T) {
	_, _ = scopedCallbackSetup(t, true)
	type event struct{ status, code string }
	events := make(chan event, 3)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		events <- event{r.FormValue("MessageStatus"), r.FormValue("ErrorCode")}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	setScopedPolicy(t, storage.LegacyEnvironmentID, receiver.URL+"/status")
	response := scopedSend(t, receiver.URL+"/status", "", "+15005550011")
	if response.Code != http.StatusCreated {
		t.Fatalf("send returned %d", response.Code)
	}
	var got []event
	for range 3 {
		select {
		case item := <-events:
			got = append(got, item)
		case <-time.After(5 * time.Second):
			t.Fatalf("simulated failure callbacks were incomplete: %v", got)
		}
	}
	want := []event{{"queued", ""}, {"sent", ""}, {"undelivered", "30003"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("failure callbacks %v, want %v", got, want)
	}
}

func TestScopedCallbackFailsClosedWhenPolicyBecomesUnavailable(t *testing.T) {
	_, _ = scopedCallbackSetup(t, true)
	path := setScopedPolicy(t, storage.LegacyEnvironmentID, "http://127.0.0.1:1/status")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	response := scopedSend(t, "http://127.0.0.1:1/status", "", "+15552223333")
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing policy returned %d", response.Code)
	}
	stats, err := storage.GetSMSMailboxStats()
	if err != nil || stats.Total != 0 {
		t.Fatalf("message was captured with an unavailable policy: %+v, %v", stats, err)
	}
}

func TestScopedCallbackRecoversAfterAmbiguousPolicyIsCorrected(t *testing.T) {
	oldDB := config.Database
	config.Database = filepath.Join(t.TempDir(), "ambiguous-policy.db")
	t.Cleanup(func() { config.Database = oldDB })
	_, _ = scopedCallbackSetup(t, true)
	var received atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		received.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	target := receiver.URL + "/status"
	path := setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	valid, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ambiguous := fmt.Sprintf(`{"targets":[],"targets":[{"environment_id":%q,"url":%q,"allowed_ips":["127.0.0.1/32"]}]}`, storage.LegacyEnvironmentID, target)
	if err := os.WriteFile(path, []byte(ambiguous), 0600); err != nil {
		t.Fatal(err)
	}
	if response := scopedSend(t, target, "", "+15552223333"); response.Code != http.StatusServiceUnavailable {
		t.Fatalf("ambiguous policy returned %d", response.Code)
	}
	stats, err := storage.GetSMSMailboxStats()
	if err != nil || stats.Total != 0 || received.Load() != 0 {
		t.Fatal("ambiguous policy allowed a capture or callback")
	}
	if err := os.WriteFile(path, valid, 0600); err != nil {
		t.Fatal(err)
	}
	if response := scopedSend(t, target, "", "+15552223333"); response.Code != http.StatusCreated {
		t.Fatalf("corrected policy returned %d", response.Code)
	}
	waitForScopedCallbacks(t)
	if received.Load() != 3 {
		t.Fatalf("corrected policy delivered %d events, want 3", received.Load())
	}
}

func TestScopedCallbackFailureLogDoesNotExposeMessageOrSecrets(t *testing.T) {
	secret, _ := scopedCallbackSetup(t, false)
	var logs callbackLogBuffer
	log := logger.Log()
	oldLevel, oldOutput := log.GetLevel(), log.Out
	log.SetOutput(&logs)
	log.SetLevel(logrus.DebugLevel)
	defer func() { log.SetLevel(oldLevel); log.SetOutput(oldOutput) }()
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer receiver.Close()
	target := receiver.URL + "/private-path?token=private-query"
	setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	response := scopedSend(t, target, secret, "+15552223333")
	if response.Code != http.StatusCreated {
		t.Fatalf("send returned %d", response.Code)
	}
	waitForScopedCallbacks(t)
	output := logs.String()
	for _, sensitive := range []string{"private-path", "private-query", secret, "+15552223333", "123456"} {
		if strings.Contains(output, sensitive) {
			t.Fatal("callback failure log exposed message or destination data")
		}
	}
	if !strings.Contains(output, "scoped queued delivery did not complete") {
		t.Fatal("callback failure was not logged")
	}
}

func TestScopedCallbackStopsAfterTokenPolicyOrRecordRevocation(t *testing.T) {
	for _, revoke := range []string{"token", "policy", "record"} {
		t.Run(revoke, func(t *testing.T) {
			secret, token := scopedCallbackSetup(t, false)
			entered := make(chan string, 3)
			release := make(chan struct{})
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				entered <- r.FormValue("MessageStatus")
				<-release
				w.WriteHeader(http.StatusNoContent)
			}))
			defer receiver.Close()
			var releaseOnce sync.Once
			defer releaseOnce.Do(func() { close(release) })
			path := setScopedPolicy(t, storage.LegacyEnvironmentID, receiver.URL+"/status")
			response := scopedSend(t, receiver.URL+"/status", secret, "+15552223333")
			if response.Code != http.StatusCreated {
				t.Fatalf("send returned %d: %s", response.Code, response.Body.String())
			}
			select {
			case status := <-entered:
				if status != "queued" {
					t.Fatalf("first status was %q", status)
				}
			case <-time.After(5 * time.Second):
				releaseOnce.Do(func() { close(release) })
				t.Fatal("first callback did not arrive")
			}
			if revoke == "token" {
				if err := storage.RevokeServiceToken(context.Background(), token.EnvironmentID, token.ID); err != nil {
					t.Fatal(err)
				}
			} else if revoke == "policy" {
				if err := os.WriteFile(path, []byte(`{"targets":[]}`), 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				var message struct {
					SID string `json:"sid"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &message); err != nil {
					t.Fatal(err)
				}
				if err := storage.DeleteEnvironmentRecord(context.Background(), "sms", message.SID, storage.LegacyEnvironmentID); err != nil {
					t.Fatal(err)
				}
			}
			releaseOnce.Do(func() { close(release) })
			waitForScopedCallbacks(t)
			select {
			case status := <-entered:
				t.Fatalf("callback continued after revocation: %s", status)
			default:
			}
			var message struct {
				SID string `json:"sid"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &message); err != nil {
				t.Fatal(err)
			}
			report, err := storage.ReadSMSCallbackReport(context.Background(), storage.LegacyEnvironmentID, message.SID)
			if revoke == "record" {
				if err != nil || report != nil {
					t.Fatalf("deleted capture retained a report: %+v, %v", report, err)
				}
			} else if err != nil || report == nil || report.State != storage.CallbackStopped || len(report.Attempts) != 2 || report.Attempts[1].Outcome != storage.CallbackBlocked {
				t.Fatalf("revocation report: %+v, %v", report, err)
			}
		})
	}
}
