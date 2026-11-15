package twilio

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

func simulatedStatusSetup(t *testing.T) (context.Context, string) {
	t.Helper()
	oldDB := config.Database
	config.Database = filepath.Join(t.TempDir(), "manual-status.db")
	t.Cleanup(func() { config.Database = oldDB })
	scopedCallbackSetup(t, true)
	config.TwilioAuthToken = "synthetic-simulator-signing-key"
	id, err := storage.StoreTwilioSMS(context.Background(), storage.LegacyEnvironmentID, nil, "", false, storage.SMSMessage{From: "+15550001111", To: "+15550002222", AccountSID: "ACsynthetic", Body: "private-body"})
	if err != nil {
		t.Fatal(err)
	}
	actor := websession.WithPrincipal(context.Background(), websession.Principal{Issuer: websession.OpenIssuer, Subject: "synthetic", Admin: true})
	return actor, id
}

func TestSimulatedSMSStatusRejectsScheduledCapture(t *testing.T) {
	actor, id := simulatedStatusSetup(t)
	db := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer db.Close()
	if _, err := db.Exec(`UPDATE sms_mailbox SET ScheduledAt = ? WHERE ID = ?`, time.Now().Add(time.Hour).UnixMilli(), id); err != nil {
		t.Fatal(err)
	}
	err := SimulateSMSStatus(actor, storage.LegacyEnvironmentID, id, SimulatedSMSStatus{AccountSID: "ACsynthetic", CallbackURL: "http://127.0.0.1/status", Scenario: "sent"})
	if !errors.Is(err, ErrInvalidSMSStatus) {
		t.Fatalf("scheduled manual simulation returned %v", err)
	}
}

func TestSimulatedSMSStatusAllowsLocalProjectDeveloper(t *testing.T) {
	oldDB := config.Database
	config.Database = filepath.Join(t.TempDir(), "local-status.db")
	t.Cleanup(func() { config.Database = oldDB })
	scopedCallbackSetup(t, false)
	config.TwilioAuthToken = "synthetic-simulator-signing-key"
	ctx := context.Background()
	if err := storage.CreateLocalUser(ctx, "status-writer", "synthetic-writer-password"); err != nil {
		t.Fatal(err)
	}
	principal, err := storage.AuthenticateLocalUser(ctx, "status-writer", "synthetic-writer-password")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AddGroupMember(ctx, storage.LegacyGroupID, principal.Issuer, principal.Subject); err != nil {
		t.Fatal(err)
	}
	if err := storage.GrantProjectRole(ctx, storage.LegacyProjectID, principal.Issuer, principal.Subject, access.Developer); err != nil {
		t.Fatal(err)
	}
	actor := websession.WithPrincipal(ctx, principal)
	id, err := storage.StoreTwilioSMS(ctx, storage.LegacyEnvironmentID, nil, "", false, storage.SMSMessage{From: "a", To: "b", AccountSID: "account"})
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan [2]string, 3)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || !validSignature(r, "synthetic-simulator-signing-key") {
			t.Error("invalid signed callback")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		events <- [2]string{r.FormValue("MessageStatus"), r.FormValue("RawDlrDoneDate")}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	target := receiver.URL + "/status"
	setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	if err := SimulateSMSStatus(actor, storage.LegacyEnvironmentID, id, SimulatedSMSStatus{AccountSID: "account", CallbackURL: target, Scenario: "delivered", ReceiptTimeUTC: "2024-02-29T07:08"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range [][2]string{{"queued", ""}, {"sent", ""}, {"delivered", "2402290708"}} {
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("got %v, want %v", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("missing %v", want)
		}
	}
	waitForScopedCallbacks(t)
}

func TestSimulatedSMSStatusDeliversSelectedSignedEventsAndRetries(t *testing.T) {
	actor, id := simulatedStatusSetup(t)
	db := openFetchFixtureDB(t, config.Database, 5*time.Second)
	defer db.Close()
	const service = "MG0123456789abcdef0123456789abcdef"
	if _, err := db.Exec(`UPDATE sms_mailbox SET MessagingServiceSID = ? WHERE ID = ?`, service, id); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	var once sync.Once
	events := make(chan string, 10)
	var calls atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
			return
		}
		if !validSignature(r, "synthetic-simulator-signing-key") || r.Header.Get("X-MIM-DevLab-Simulation") != "true" || r.FormValue("MessageSid") != id || r.FormValue("AccountSid") != "ACsynthetic" || r.FormValue("MessagingServiceSid") != service || r.FormValue("From") != "+15550001111" || r.FormValue("To") != "+15550002222" || r.FormValue("Body") != "" {
			t.Error("wrong signature or callback fields")
		}
		status := r.FormValue("MessageStatus")
		if status == "undelivered" && r.FormValue("ErrorCode") != "30003" {
			t.Error("wrong simulated failure code")
		}
		events <- status
		if calls.Add(1) == 1 {
			<-release
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer func() { once.Do(func() { close(release) }); receiver.Close() }()
	target := receiver.URL + "/status"
	setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	input := SimulatedSMSStatus{AccountSID: "ACsynthetic", CallbackURL: target, Scenario: "unreachable"}
	wrong := input
	wrong.AccountSID = "ACother"
	if err := SimulateSMSStatus(actor, storage.LegacyEnvironmentID, id, wrong); !errors.Is(err, ErrInvalidSMSStatus) {
		t.Fatalf("mismatched account accepted: %v", err)
	}
	wrong = input
	wrong.CallbackURL = receiver.URL + "/other"
	if err := SimulateSMSStatus(actor, storage.LegacyEnvironmentID, id, wrong); !errors.Is(err, ErrSMSStatusDenied) {
		t.Fatalf("unapproved URL accepted: %v", err)
	}
	if err := SimulateSMSStatus(actor, storage.LegacyEnvironmentID, id, input); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-events:
		if got != "queued" {
			t.Fatalf("first callback %s", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first callback missing")
	}
	if err := SimulateSMSStatus(actor, storage.LegacyEnvironmentID, id, input); !errors.Is(err, storage.ErrSMSCallbackInProgress) {
		t.Fatalf("pending callback overwritten: %v", err)
	}
	once.Do(func() { close(release) })
	got := []string{"queued"}
	for range 3 {
		select {
		case status := <-events:
			got = append(got, status)
		case <-time.After(5 * time.Second):
			t.Fatalf("callbacks timed out: %v", got)
		}
	}
	if want := []string{"queued", "queued", "sent", "undelivered"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
	waitForScopedCallbacks(t)
	report, previous, err := storage.ReadSMSCallbackActivity(actor, storage.LegacyEnvironmentID, id)
	if err != nil || report == nil || report.State != storage.CallbackCompleted || len(report.Attempts) != 4 || len(previous) != 0 {
		t.Fatalf("report incorrect: %+v %+v %v", report, previous, err)
	}
	input.Scenario = "delivered"
	if err := SimulateSMSStatus(actor, storage.LegacyEnvironmentID, id, input); err != nil {
		t.Fatal(err)
	}
	waitForScopedCallbacks(t)
	report, previous, err = storage.ReadSMSCallbackActivity(actor, storage.LegacyEnvironmentID, id)
	if err != nil || report == nil || report.State != storage.CallbackCompleted || len(previous) != 1 || previous[0].Attempts[3].Status != "undelivered" {
		t.Fatalf("history incorrect: %+v %+v %v", report, previous, err)
	}
}

func TestSimulatedSMSStatusRejectsStandaloneAndRqliteWorkspaces(t *testing.T) {
	oldDB, oldOpen, oldLocal := config.Database, config.OpenWorkspace, config.LocalAuth
	t.Cleanup(func() { config.Database, config.OpenWorkspace, config.LocalAuth = oldDB, oldOpen, oldLocal })
	config.Database, config.OpenWorkspace, config.LocalAuth = "http://127.0.0.1:4001", false, false
	for _, mode := range []string{"standalone", "open", "local"} {
		config.OpenWorkspace, config.LocalAuth = mode == "open", mode == "local"
		if err := SimulateSMSStatus(context.Background(), "env", "id", SimulatedSMSStatus{}); !errors.Is(err, storage.ErrSMSStatusRequiresSQLite) {
			t.Fatalf("%s rqlite simulation was not explicitly rejected: %v", mode, err)
		}
	}
}

func TestSimulatedSMSStatusRecoversUncertainEventAfterRestart(t *testing.T) {
	actor, id := simulatedStatusSetup(t)
	release := make(chan struct{})
	var once sync.Once
	events := make(chan [2]string, 6)
	var calls atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if !validSignature(r, "synthetic-simulator-signing-key") {
			t.Error("signature changed during recovery")
		}
		events <- [2]string{r.FormValue("MessageStatus"), r.FormValue("RawDlrDoneDate")}
		if calls.Add(1) == 1 {
			<-release
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer func() { once.Do(func() { close(release) }); receiver.Close() }()
	target := receiver.URL + "/status"
	setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	if err := SimulateSMSStatus(actor, storage.LegacyEnvironmentID, id, SimulatedSMSStatus{AccountSID: "ACsynthetic", CallbackURL: target, Scenario: "delivered", ReceiptTimeUTC: "2024-02-29T07:08"}); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-events:
		if got != [2]string{"queued", ""} {
			t.Fatal(got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first event missing")
	}
	storage.Close()
	once.Do(func() { close(release) })
	if err := storage.InitDB(); err != nil {
		t.Fatal(err)
	}
	StartScopedCallbackWorker()
	for _, want := range [][2]string{{"queued", ""}, {"sent", ""}, {"delivered", "2402290708"}} {
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("recovered %v, want %v", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("recovered %v missing", want)
		}
	}
	waitForScopedCallbacks(t)
}

func TestSimulatedSMSStatusStopsWhenServiceWriterIsRevoked(t *testing.T) {
	oldDB := config.Database
	config.Database = filepath.Join(t.TempDir(), "revoked-status.db")
	t.Cleanup(func() { config.Database = oldDB })
	_, token := scopedCallbackSetup(t, false)
	config.TwilioAuthToken = "synthetic-simulator-signing-key"
	id, err := storage.StoreTwilioSMS(context.Background(), storage.LegacyEnvironmentID, nil, "", false, storage.SMSMessage{From: "a", To: "b", AccountSID: "account", Body: "private"})
	if err != nil {
		t.Fatal(err)
	}
	actor := websession.WithServicePrincipal(context.Background(), websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role})
	entered, release := make(chan struct{}, 1), make(chan struct{})
	var once sync.Once
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-release
		w.WriteHeader(http.StatusNoContent)
	}))
	defer func() { once.Do(func() { close(release) }); receiver.Close() }()
	target := receiver.URL + "/status"
	setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	if err := SimulateSMSStatus(actor, storage.LegacyEnvironmentID, id, SimulatedSMSStatus{AccountSID: "account", CallbackURL: target, Scenario: "delivered"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first event missing")
	}
	if err := storage.RevokeServiceToken(context.Background(), storage.LegacyEnvironmentID, token.ID); err != nil {
		t.Fatal(err)
	}
	once.Do(func() { close(release) })
	waitForScopedCallbacks(t)
	report, err := storage.ReadSMSCallbackReport(context.Background(), storage.LegacyEnvironmentID, id)
	if err != nil || report == nil || report.State != storage.CallbackStopped || len(report.Attempts) != 2 || report.Attempts[1].Outcome != storage.CallbackBlocked {
		t.Fatalf("revocation did not stop callback: %+v %v", report, err)
	}
	select {
	case <-entered:
		t.Fatal("subsequent event reached revoked receiver")
	default:
	}
}
