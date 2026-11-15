package twilio

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func TestSimulatedInboundUsesSeparatePolicyAndRetriesSignedEvent(t *testing.T) {
	_, _ = scopedCallbackSetup(t, true)
	oldPolicy := config.ScopedInboundSMSPolicyFile
	t.Cleanup(func() { config.ScopedInboundSMSPolicyFile = oldPolicy })
	config.TwilioAuthToken = "synthetic-inbound-signing-key"
	var attempts atomic.Int32
	type event struct {
		id, from, to, body, status, simulation, signature string
	}
	events := make(chan event, 2)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		signed := "invalid"
		if validSignature(r, config.TwilioAuthToken) {
			signed = "valid"
		}
		events <- event{r.FormValue("MessageSid"), r.FormValue("From"), r.FormValue("To"), r.FormValue("Body"), r.FormValue("SmsStatus"), r.Header.Get("X-MIM-DevLab-Simulation"), signed}
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	target := receiver.URL + "/incoming"
	path := setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	ctx := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	input := SimulatedInboundSMS{From: "+15550001111", To: "+15550002222", Body: "Synthetic reply", AccountSID: "ACsynthetic", CallbackURL: target}
	if _, err := SimulateInboundSMS(ctx, storage.LegacyEnvironmentID, input); !errors.Is(err, ErrInboundSMSUnavailable) {
		t.Fatalf("outbound policy incorrectly authorized incoming message bodies: %v", err)
	}
	config.ScopedInboundSMSPolicyFile, config.ScopedCallbackPolicyFile = path, ""
	id, err := SimulateInboundSMS(ctx, storage.LegacyEnvironmentID, input)
	if err != nil {
		t.Fatal(err)
	}
	var received []event
	for range 2 {
		select {
		case item := <-events:
			received = append(received, item)
		case <-time.After(5 * time.Second):
			t.Fatal("incoming message did not reach the receiver twice")
		}
	}
	want := event{id, input.From, input.To, input.Body, "received", "true", "valid"}
	if !reflect.DeepEqual(received, []event{want, want}) {
		t.Fatalf("incoming callback fields or retries were incorrect: %+v", received)
	}
	waitForScopedCallbacks(t)
	report, err := storage.ReadSMSCallbackReport(ctx, storage.LegacyEnvironmentID, id)
	if err != nil || report == nil || report.State != storage.CallbackCompleted || len(report.Attempts) != 2 {
		t.Fatalf("incoming callback activity was not recorded: %v", err)
	}
	r := httptest.NewRequest(http.MethodGet, "/2010-04-01/Accounts/ACsynthetic/Messages/"+id+".json", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("X-DevLab-Environment", storage.LegacyEnvironmentID)
	r = mux.SetURLVars(r, map[string]string{"AccountSid": input.AccountSID, "MessageSid": id})
	w := httptest.NewRecorder()
	FetchMessage(w, r)
	var fetched twilioMessageResponse
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &fetched) != nil || fetched.Direction != "inbound" || fetched.Status != "received" {
		t.Fatalf("incoming message fetch returned the wrong direction or state: %d %s", w.Code, w.Body.String())
	}
}

func TestSimulatedInboundRecoversAfterAmbiguousPolicyIsCorrected(t *testing.T) {
	oldDB, oldInbound := config.Database, config.ScopedInboundSMSPolicyFile
	config.Database = filepath.Join(t.TempDir(), "ambiguous-inbound.db")
	t.Cleanup(func() { config.Database, config.ScopedInboundSMSPolicyFile = oldDB, oldInbound })
	_, _ = scopedCallbackSetup(t, true)
	events := make(chan string, 1)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		events <- r.FormValue("Body")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	target := receiver.URL + "/incoming"
	path := setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	config.ScopedInboundSMSPolicyFile, config.ScopedCallbackPolicyFile = path, ""
	valid, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ambiguous := strings.Replace(string(valid), `{"targets":`, `{"TARGETS":[],"targets":`, 1)
	if err := os.WriteFile(path, []byte(ambiguous), 0600); err != nil {
		t.Fatal(err)
	}
	actor := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	input := SimulatedInboundSMS{From: "sender", To: "recipient", Body: "Synthetic reply", AccountSID: "ACsynthetic", CallbackURL: target}
	if _, err := SimulateInboundSMS(actor, storage.LegacyEnvironmentID, input); !errors.Is(err, ErrInboundSMSUnavailable) {
		t.Fatalf("ambiguous policy returned %v", err)
	}
	if stats, err := storage.GetSMSMailboxStats(); err != nil || stats.Total != 0 {
		t.Fatal("ambiguous incoming policy left a capture")
	}
	if err := os.WriteFile(path, valid, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := SimulateInboundSMS(actor, storage.LegacyEnvironmentID, input); err != nil {
		t.Fatalf("corrected incoming policy did not recover: %v", err)
	}
	select {
	case body := <-events:
		if body != input.Body {
			t.Fatal("corrected policy delivered the wrong message")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("corrected incoming policy did not deliver")
	}
	waitForScopedCallbacks(t)
}

func TestSimulatedInboundSegments(t *testing.T) {
	for _, tc := range []struct {
		body string
		want int
	}{
		{strings.Repeat("a", 160), 1},
		{strings.Repeat("a", 161), 2},
		{strings.Repeat("^", 80), 1},
		{strings.Repeat("^", 81), 2},
		{strings.Repeat("a", 152) + "^" + strings.Repeat("a", 152), 3},
		{strings.Repeat("م", 70), 1},
		{strings.Repeat("م", 71), 2},
		{strings.Repeat("😀", 35), 1},
		{strings.Repeat("😀", 36), 2},
		{strings.Repeat("م", 66) + "😀" + strings.Repeat("م", 66), 3},
	} {
		if got := simulatedSMSSegments(tc.body); got != tc.want {
			t.Errorf("segment count = %d, want %d", got, tc.want)
		}
	}
}

func TestSimulatedInboundStopsWhenApprovalIsWithdrawn(t *testing.T) {
	_, _ = scopedCallbackSetup(t, true)
	oldPolicy := config.ScopedInboundSMSPolicyFile
	t.Cleanup(func() { config.ScopedInboundSMSPolicyFile = oldPolicy })
	var attempts atomic.Int32
	var policyPath string
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		if err := os.WriteFile(policyPath, []byte(`{"targets":[]}`), 0600); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer receiver.Close()
	target := receiver.URL + "/incoming"
	policyPath = setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	config.ScopedInboundSMSPolicyFile = policyPath
	ctx := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	id, err := SimulateInboundSMS(ctx, storage.LegacyEnvironmentID, SimulatedInboundSMS{From: "sender", To: "recipient", Body: "Synthetic reply", AccountSID: "ACsynthetic", CallbackURL: target, Media: []SimulatedInboundMedia{{URL: "https://example.test/image", ContentType: "image/png"}}})
	if err != nil {
		t.Fatal(err)
	}
	waitForScopedCallbacks(t)
	report, err := storage.ReadSMSCallbackReport(ctx, storage.LegacyEnvironmentID, id)
	if err != nil || report == nil || report.State != storage.CallbackStopped || attempts.Load() != 1 {
		t.Fatalf("withdrawn approval did not stop the retry: %v", err)
	}
}

func TestSimulatedInboundSupportsUnsignedScopedServiceRequests(t *testing.T) {
	_, token := scopedCallbackSetup(t, false)
	oldPolicy := config.ScopedInboundSMSPolicyFile
	t.Cleanup(func() { config.ScopedInboundSMSPolicyFile = oldPolicy })
	config.TwilioAuthToken = ""
	events := make(chan bool, 1)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		events <- r.Header.Get("X-Twilio-Signature") == ""
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	target := receiver.URL + "/incoming"
	config.ScopedInboundSMSPolicyFile = setScopedPolicy(t, token.EnvironmentID, target)
	ctx := websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role})
	id, err := SimulateInboundSMS(ctx, token.EnvironmentID, SimulatedInboundSMS{From: "sender", To: "recipient", Body: "Synthetic reply", AccountSID: "ACsynthetic", CallbackURL: target})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case unsigned := <-events:
		if !unsigned {
			t.Fatal("unconfigured signing key was used")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("unsigned incoming event did not reach the receiver")
	}
	waitForScopedCallbacks(t)
	report, err := storage.ReadSMSCallbackReport(ctx, token.EnvironmentID, id)
	if err != nil || report == nil || report.State != storage.CallbackCompleted {
		t.Fatalf("unsigned service callback did not complete: %v", err)
	}
}

func TestSimulatedInboundStopsWhenServiceCredentialIsRevoked(t *testing.T) {
	_, token := scopedCallbackSetup(t, false)
	oldPolicy := config.ScopedInboundSMSPolicyFile
	t.Cleanup(func() { config.ScopedInboundSMSPolicyFile = oldPolicy })
	var attempts atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		if err := storage.RevokeServiceToken(context.Background(), token.EnvironmentID, token.ID); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer receiver.Close()
	target := receiver.URL + "/incoming"
	config.ScopedInboundSMSPolicyFile = setScopedPolicy(t, token.EnvironmentID, target)
	ctx := websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role})
	id, err := SimulateInboundSMS(ctx, token.EnvironmentID, SimulatedInboundSMS{From: "sender", To: "recipient", Body: "Synthetic reply", AccountSID: "ACsynthetic", CallbackURL: target, Media: []SimulatedInboundMedia{{URL: "https://example.test/image", ContentType: "image/png"}}})
	if err != nil {
		t.Fatal(err)
	}
	waitForScopedCallbacks(t)
	report, err := storage.ReadSMSCallbackReport(context.Background(), token.EnvironmentID, id)
	if err != nil || report == nil || report.State != storage.CallbackStopped || attempts.Load() != 1 {
		t.Fatalf("revoked service credential did not stop the retry: %v", err)
	}
}

func TestSimulatedInboundDoesNotFollowRedirects(t *testing.T) {
	_, _ = scopedCallbackSetup(t, true)
	oldPolicy := config.ScopedInboundSMSPolicyFile
	t.Cleanup(func() { config.ScopedInboundSMSPolicyFile = oldPolicy })
	var reached atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Store(true)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer other.Close()
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer receiver.Close()
	target := receiver.URL + "/incoming"
	config.ScopedInboundSMSPolicyFile = setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	ctx := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	id, err := SimulateInboundSMS(ctx, storage.LegacyEnvironmentID, SimulatedInboundSMS{From: "sender", To: "recipient", Body: "Synthetic reply", AccountSID: "ACsynthetic", CallbackURL: target})
	if err != nil {
		t.Fatal(err)
	}
	waitForScopedCallbacks(t)
	report, err := storage.ReadSMSCallbackReport(ctx, storage.LegacyEnvironmentID, id)
	if err != nil || report == nil || report.State != storage.CallbackFailed || reached.Load() || len(report.Attempts) != 1 || report.Attempts[0].HTTPStatus != http.StatusTemporaryRedirect {
		t.Fatalf("incoming callback followed a redirect or reported the wrong outcome: %v", err)
	}
}

func TestSimulatedInboundSharesCallbackCapacityAndRecovers(t *testing.T) {
	_, _ = scopedCallbackSetup(t, true)
	oldPolicy := config.ScopedInboundSMSPolicyFile
	t.Cleanup(func() { config.ScopedInboundSMSPolicyFile = oldPolicy })
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer receiver.Close()
	target := receiver.URL + "/incoming"
	config.ScopedInboundSMSPolicyFile = setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	ctx := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	for range storage.MaxSMSCallbackJobs {
		id, err := storage.NewTwilioSMSID(false)
		if err != nil {
			t.Fatal(err)
		}
		step := statusStep{Status: "queued"}
		event := storage.SMSCallbackEvent{Status: step.Status, Body: smsCallbackParams(id, "account", "recipient", "sender", "", false, step).Encode()}
		job := storage.SMSCallbackJob{RecordID: id, EnvironmentID: storage.LegacyEnvironmentID, CallbackURL: target, Events: []storage.SMSCallbackEvent{event}}
		if _, err := storage.StoreTwilioSMSWithCallback(ctx, storage.LegacyEnvironmentID, nil, "", storage.SMSMessage{From: "sender", To: "recipient", Body: "Synthetic"}, job); err != nil {
			t.Fatal(err)
		}
	}
	input := SimulatedInboundSMS{From: "sender", To: "recipient", Body: "Synthetic reply", AccountSID: "ACsynthetic", CallbackURL: target}
	if _, err := SimulateInboundSMS(ctx, storage.LegacyEnvironmentID, input); !errors.Is(err, ErrInboundSMSUnavailable) {
		t.Fatalf("full callback queue accepted incoming work: %v", err)
	}
	stats, err := storage.GetSMSMailboxStats()
	if err != nil || stats.Total != uint64(storage.MaxSMSCallbackJobs) {
		t.Fatal("full queue left a partial incoming capture")
	}
	if err := storage.DeleteAllSMS(); err != nil {
		t.Fatal(err)
	}
	if _, err := SimulateInboundSMS(ctx, storage.LegacyEnvironmentID, input); err != nil {
		t.Fatalf("incoming simulation did not recover after cleanup: %v", err)
	}
	waitForScopedCallbacks(t)
}

func TestScopedSMSFailureEventsAreLabeledAndDelayed(t *testing.T) {
	_, _ = scopedCallbackSetup(t, true)
	config.TwilioCallbackDelay = 150 * time.Millisecond
	type event struct {
		status, code, simulated string
		when                    time.Time
	}
	events := make(chan event, 3)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		events <- event{r.FormValue("MessageStatus"), r.FormValue("ErrorCode"), r.Header.Get("X-MIM-DevLab-Simulation"), time.Now()}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	setScopedPolicy(t, storage.LegacyEnvironmentID, receiver.URL+"/status")
	if response := scopedSend(t, receiver.URL+"/status", "", "+15005550011"); response.Code != http.StatusCreated {
		t.Fatalf("failure scenario returned %d", response.Code)
	}
	var received []event
	for range 3 {
		select {
		case item := <-events:
			received = append(received, item)
		case <-time.After(5 * time.Second):
			t.Fatal("failure scenario did not finish")
		}
	}
	if received[0].status != "queued" || received[1].status != "sent" || received[2].status != "undelivered" || received[2].code != "30003" {
		t.Fatal("failure scenario had the wrong progression")
	}
	for i, item := range received {
		if item.simulated != "true" || i > 0 && item.when.Sub(received[i-1].when) < 100*time.Millisecond {
			t.Fatal("failure event was not labeled or its delay was skipped")
		}
	}
}

func TestSimulatedInboundCallbackCannotCrossWorkspaceModes(t *testing.T) {
	_, _ = scopedCallbackSetup(t, true)
	oldPolicy := config.ScopedInboundSMSPolicyFile
	t.Cleanup(func() { config.ScopedInboundSMSPolicyFile = oldPolicy })
	target := "http://127.0.0.1:19080/incoming"
	config.ScopedInboundSMSPolicyFile = setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	ctx := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	id, err := storage.NewTwilioSMSID(false)
	if err != nil {
		t.Fatal(err)
	}
	message := storage.SMSMessage{ID: id, From: "sender", To: "recipient", Body: "Synthetic reply", AccountSID: "ACsynthetic"}
	params := url.Values{"MessageSid": {id}, "SmsSid": {id}, "SmsMessageSid": {id}, "SmsStatus": {"received"}, "AccountSid": {message.AccountSID}, "From": {message.From}, "To": {message.To}, "Body": {message.Body}, "NumMedia": {"0"}, "NumSegments": {"1"}}
	job := storage.SMSCallbackJob{RecordID: id, EnvironmentID: storage.LegacyEnvironmentID, CallbackURL: target, Events: []storage.SMSCallbackEvent{{Status: "received", Body: params.Encode(), Origin: storage.SMSCallbackOriginOpen}}}
	if err := storage.StoreSimulatedInboundSMS(ctx, storage.LegacyEnvironmentID, message, job); err != nil {
		t.Fatal(err)
	}
	claimed, err := storage.ClaimSMSCallbackJob(ctx, id, time.Now().Add(time.Second))
	if err != nil || claimed == nil {
		t.Fatalf("incoming job was not claimed: %v", err)
	}
	if _, err := authorizeScopedCallback(ctx, claimed); err != nil {
		t.Fatalf("open workspace did not authorize its own incoming callback: %v", err)
	}
	config.OpenWorkspace, config.LocalAuth = false, true
	if _, err := authorizeScopedCallback(ctx, claimed); !errors.Is(err, errCallbackDenied) {
		t.Fatalf("an open-workspace simulation was authorized in local-account mode: %v", err)
	}
	config.LocalAuth = false
	if _, err := authorizeScopedCallback(ctx, claimed); !errors.Is(err, errCallbackDenied) {
		t.Fatalf("a simulated callback was authorized in standalone mode: %v", err)
	}
}

func TestLocalInboundCallbackCannotRunInOpenWorkspace(t *testing.T) {
	_, _ = scopedCallbackSetup(t, false)
	oldPolicy := config.ScopedInboundSMSPolicyFile
	t.Cleanup(func() { config.ScopedInboundSMSPolicyFile = oldPolicy })
	target := "http://127.0.0.1:19080/incoming"
	config.ScopedInboundSMSPolicyFile = setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	ctx := context.Background()
	if err := storage.CreateLocalUser(ctx, "inbound-writer", "synthetic-writer-password"); err != nil {
		t.Fatal(err)
	}
	principal, err := storage.AuthenticateLocalUser(ctx, "inbound-writer", "synthetic-writer-password")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AddGroupMember(ctx, storage.LegacyGroupID, principal.Issuer, principal.Subject); err != nil {
		t.Fatal(err)
	}
	if err := storage.GrantProjectRole(ctx, storage.LegacyProjectID, principal.Issuer, principal.Subject, access.Developer); err != nil {
		t.Fatal(err)
	}
	ctx = websession.WithPrincipal(ctx, principal)
	id, err := storage.NewTwilioSMSID(false)
	if err != nil {
		t.Fatal(err)
	}
	message := storage.SMSMessage{ID: id, From: "sender", To: "recipient", Body: "Synthetic reply", AccountSID: "ACsynthetic"}
	params := url.Values{"MessageSid": {id}, "SmsSid": {id}, "SmsMessageSid": {id}, "SmsStatus": {"received"}, "AccountSid": {message.AccountSID}, "From": {message.From}, "To": {message.To}, "Body": {message.Body}, "NumMedia": {"0"}, "NumSegments": {"1"}}
	job := storage.SMSCallbackJob{RecordID: id, EnvironmentID: storage.LegacyEnvironmentID, CallbackURL: target, Events: []storage.SMSCallbackEvent{{Status: "received", Body: params.Encode(), Origin: storage.SMSCallbackOriginLocal}}}
	if err := storage.StoreSimulatedInboundSMS(ctx, storage.LegacyEnvironmentID, message, job); err != nil {
		t.Fatal(err)
	}
	claimed, err := storage.ClaimSMSCallbackJob(ctx, id, time.Now().Add(time.Second))
	if err != nil || claimed == nil {
		t.Fatalf("local incoming job was not claimed: %v", err)
	}
	if _, err := authorizeScopedCallback(ctx, claimed); err != nil {
		t.Fatalf("local workspace did not authorize its own incoming callback: %v", err)
	}
	config.LocalAuth, config.OpenWorkspace = false, true
	if _, err := authorizeScopedCallback(ctx, claimed); !errors.Is(err, errCallbackDenied) {
		t.Fatalf("local simulation was authorized in open mode: %v", err)
	}
}

func TestSimulatedInboundMediaSignedCallbackAndRetry(t *testing.T) {
	for _, open := range []bool{true, false} {
		name := "local-service"
		if open {
			name = "open"
		}
		t.Run(name, func(t *testing.T) {
			oldDatabase := config.Database
			config.Database = filepath.Join(t.TempDir(), "incoming-media.db")
			t.Cleanup(func() { config.Database = oldDatabase })
			secret, token := scopedCallbackSetup(t, open)
			oldPolicy := config.ScopedInboundSMSPolicyFile
			t.Cleanup(func() { config.ScopedInboundSMSPolicyFile = oldPolicy })
			config.TwilioAuthToken = "synthetic-inbound-signing-key"
			var mediaFetches, attempts atomic.Int32
			mediaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				mediaFetches.Add(1)
				w.WriteHeader(http.StatusNoContent)
			}))
			defer mediaServer.Close()
			type received struct {
				values    url.Values
				signed    bool
				simulated string
			}
			events := make(chan received, 2)
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				events <- received{r.PostForm, validSignature(r, config.TwilioAuthToken), r.Header.Get("X-MIM-DevLab-Simulation")}
				if attempts.Add(1) == 1 {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer receiver.Close()
			target := receiver.URL + "/incoming"
			config.ScopedInboundSMSPolicyFile = setScopedPolicy(t, storage.LegacyEnvironmentID, target)
			ctx := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
			if !open {
				ctx = websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role})
			}
			input := SimulatedInboundSMS{From: "+15550001111", To: "+15550002222", AccountSID: "ACsynthetic", CallbackURL: target,
				Media: []SimulatedInboundMedia{{URL: mediaServer.URL + "/first?signature=synthetic", ContentType: "image/jpeg"}, {URL: mediaServer.URL + "/second", ContentType: "audio/mpeg"}}}
			if !open {
				input.Body = "Synthetic text and media"
			}
			id, err := SimulateInboundSMS(ctx, storage.LegacyEnvironmentID, input)
			if err != nil || !strings.HasPrefix(id, "MM") {
				t.Fatalf("incoming media was not queued: %v", err)
			}
			for range 2 {
				select {
				case event := <-events:
					if !event.signed || event.simulated != "true" || event.values.Get("MessageSid") != id || event.values.Get("Body") != input.Body || event.values.Get("NumMedia") != "2" || event.values.Get("NumSegments") != "1" || event.values.Get("MediaUrl0") != input.Media[0].URL || event.values.Get("MediaContentType0") != input.Media[0].ContentType || event.values.Get("MediaUrl1") != input.Media[1].URL || event.values.Get("MediaContentType1") != input.Media[1].ContentType {
						t.Fatalf("incoming media callback mismatch: %+v", event)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("media callback did not reach the receiver")
				}
			}
			waitForScopedCallbacks(t)
			if mediaFetches.Load() != 0 {
				t.Fatal("simulator fetched the media URL")
			}
			stored, err := storage.GetSMS(id)
			if err != nil || stored.Direction != "inbound" || !reflect.DeepEqual(stored.MediaURLs, []string{input.Media[0].URL, input.Media[1].URL}) {
				t.Fatalf("incoming media capture mismatch: %v", err)
			}
			report, err := storage.ReadSMSCallbackReport(ctx, storage.LegacyEnvironmentID, id)
			if err != nil || report == nil || report.State != storage.CallbackCompleted || len(report.Attempts) != 2 {
				t.Fatalf("retry was not recorded: %v", err)
			}
			storage.Close()
			if err := storage.InitDB(); err != nil {
				t.Fatalf("storage restart failed: %v", err)
			}
			stored, err = storage.GetSMS(id)
			if err != nil || !reflect.DeepEqual(stored.DeclaredMediaContentTypes, []string{"image/jpeg", "audio/mpeg"}) {
				t.Fatalf("declarations did not survive callback and restart: %v", err)
			}
			w := mediaRequest(smsListFixture{}, input.AccountSID, id, "", "", secret, storage.LegacyEnvironmentID, "list")
			var page struct {
				Items []simulatedMedia `json:"media_list"`
			}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 2 || page.Items[0].SourceURL != input.Media[0].URL || page.Items[0].ContentType != nil || page.Items[0].DeclaredContentType == nil || *page.Items[0].DeclaredContentType != "image/jpeg" || page.Items[1].DeclaredContentType == nil || *page.Items[1].DeclaredContentType != "audio/mpeg" {
				t.Fatal("incoming media metadata was not available")
			}
			detail := mediaRequest(smsListFixture{}, input.AccountSID, id, page.Items[0].SID, "", secret, storage.LegacyEnvironmentID, "detail")
			var item simulatedMedia
			if detail.Code != http.StatusOK || json.Unmarshal(detail.Body.Bytes(), &item) != nil || item.ContentType != nil || item.DeclaredContentType == nil || *item.DeclaredContentType != "image/jpeg" {
				t.Fatal("incoming media detail did not expose the declared type")
			}
			if w := mediaRequest(smsListFixture{}, "ACother", id, "", "", secret, storage.LegacyEnvironmentID, "list"); w.Code != http.StatusNotFound {
				t.Fatal("other account read incoming media declarations")
			}
			if err := storage.DeleteEnvironmentRecord(ctx, "sms", id, storage.LegacyEnvironmentID); err != nil {
				t.Fatalf("incoming media cleanup failed: %v", err)
			}
			if w := mediaRequest(smsListFixture{}, input.AccountSID, id, "", "", secret, storage.LegacyEnvironmentID, "list"); w.Code != http.StatusNotFound {
				t.Fatal("deleted incoming media remained accessible")
			}
		})
	}
}

func TestSimulatedInboundMediaRejectsInvalidInputAndRecovers(t *testing.T) {
	t.Setenv("MP_TEST_DATABASE", filepath.Join(t.TempDir(), "incoming-media-invalid.db"))
	_, _ = scopedCallbackSetup(t, true)
	oldPolicy := config.ScopedInboundSMSPolicyFile
	t.Cleanup(func() { config.ScopedInboundSMSPolicyFile = oldPolicy })
	events := make(chan struct{}, 1)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		events <- struct{}{}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	target := receiver.URL + "/incoming"
	config.ScopedInboundSMSPolicyFile = setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	ctx := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	valid := SimulatedInboundSMS{From: "sender", To: "recipient", AccountSID: "ACsynthetic", CallbackURL: target, Media: []SimulatedInboundMedia{{URL: "https://example.test/image", ContentType: "image/png"}}}
	cases := []struct {
		name string
		edit func(*SimulatedInboundSMS)
	}{
		{"no text or media", func(i *SimulatedInboundSMS) { i.Media = nil }},
		{"bad scheme", func(i *SimulatedInboundSMS) { i.Media[0].URL = "file:///secret" }},
		{"missing MIME", func(i *SimulatedInboundSMS) { i.Media[0].ContentType = "" }},
		{"MIME parameters", func(i *SimulatedInboundSMS) { i.Media[0].ContentType = "image/png; charset=utf-8" }},
		{"too many", func(i *SimulatedInboundSMS) {
			for len(i.Media) < 11 {
				i.Media = append(i.Media, i.Media[0])
			}
		}},
		{"form budget", func(i *SimulatedInboundSMS) {
			i.Body = strings.Repeat("😀", 1600)
			for len(i.Media) < 10 {
				i.Media = append(i.Media, SimulatedInboundMedia{URL: "https://example.test/" + strings.Repeat("x", 1000), ContentType: "image/png"})
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := valid
			input.Media = append([]SimulatedInboundMedia(nil), valid.Media...)
			tc.edit(&input)
			if _, err := SimulateInboundSMS(ctx, storage.LegacyEnvironmentID, input); !errors.Is(err, ErrInvalidInboundSMS) {
				t.Fatalf("invalid request accepted: %v", err)
			}
		})
	}
	if stats, err := storage.GetSMSMailboxStats(); err != nil || stats.Total != 0 {
		t.Fatal("invalid input left a capture")
	}
	select {
	case <-events:
		t.Fatal("invalid input invoked receiver")
	default:
	}
	if _, err := SimulateInboundSMS(ctx, "", valid); !errors.Is(err, ErrInvalidInboundSMS) {
		t.Fatalf("unscoped simulation accepted: %v", err)
	}
	if _, err := SimulateInboundSMS(ctx, storage.LegacyEnvironmentID, valid); err != nil {
		t.Fatalf("valid input did not recover: %v", err)
	}
	select {
	case <-events:
	case <-time.After(5 * time.Second):
		t.Fatal("valid callback was not delivered")
	}
	waitForScopedCallbacks(t)
}

func TestSimulatedInboundMediaSignatureMatchesOfficialSDK(t *testing.T) {
	id := "MM00000000000000000000000000000001"
	params := url.Values{
		"MessageSid": {id}, "SmsSid": {id}, "SmsMessageSid": {id}, "SmsStatus": {"received"},
		"AccountSid": {"ACsynthetic"}, "From": {"+15550001111"}, "To": {"+15550002222"}, "Body": {""},
		"NumMedia": {"2"}, "NumSegments": {"1"}, "MediaUrl0": {"https://example.test/one?signature=synthetic"},
		"MediaContentType0": {"image/jpeg"}, "MediaUrl1": {"http://example.test/two"}, "MediaContentType1": {"audio/mpeg"},
	}
	// Independently calculated and validated with the official Node SDK 6.3.0.
	if got := smsCallbackSignature("http://127.0.0.1:9000/incoming", params, "synthetic-inbound-signing-key"); got != "ZMSTsZJHX9BvQhV7cUEUebhdVDQ=" {
		t.Fatalf("signature differs from the SDK: %s", got)
	}
}
