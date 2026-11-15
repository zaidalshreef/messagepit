package twilio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/internal/storage"
)

func TestSimulatedSMSReceiptRetriesWithSignature(t *testing.T) {
	actor, _ := simulatedStatusSetup(t)
	id, err := storage.StoreTwilioSMS(context.Background(), storage.LegacyEnvironmentID, nil, "", false, storage.SMSMessage{From: "sender", To: "recipient", Body: "synthetic", AccountSID: "ACsynthetic", ForcedMMS: true})
	if err != nil {
		t.Fatal(err)
	}
	type event struct{ status, receipt, sentAs string }
	events := make(chan event, 4)
	var deliveries atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || !validSignature(r, "synthetic-simulator-signing-key") {
			t.Error("invalid callback signature or form")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		status := r.FormValue("MessageStatus")
		events <- event{status, r.FormValue("RawDlrDoneDate"), r.FormValue("SentAs")}
		if status == "delivered" && deliveries.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	target := receiver.URL + "/status"
	setScopedPolicy(t, storage.LegacyEnvironmentID, target)
	input := SimulatedSMSStatus{AccountSID: "ACsynthetic", CallbackURL: target, Scenario: "delivered", ReceiptTimeUTC: "2024-02-29T07:08"}
	if err := SimulateSMSStatus(actor, storage.LegacyEnvironmentID, id, input); err != nil {
		t.Fatal(err)
	}
	for _, want := range []event{{"queued", "", ""}, {"sent", "", ""}, {"delivered", "2402290708", "MMS"}, {"delivered", "2402290708", "MMS"}} {
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("received %+v, want %+v", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("callback missing")
		}
	}
	waitForScopedCallbacks(t)
	report, err := storage.ReadSMSCallbackReport(actor, storage.LegacyEnvironmentID, id)
	if err != nil || report == nil || report.State != storage.CallbackCompleted || len(report.Attempts) != 4 {
		t.Fatalf("callback retry report incorrect: %v", err)
	}
	for _, scenario := range []string{"unknown", "landline"} {
		input.Scenario = scenario
		if err := SimulateSMSStatus(actor, storage.LegacyEnvironmentID, id, input); err != nil {
			t.Fatal(err)
		}
		for _, want := range []event{{"queued", "", ""}, {"sent", "", ""}, {"undelivered", "2402290708", ""}} {
			select {
			case got := <-events:
				if got != want {
					t.Fatalf("%s callback %+v, want %+v", scenario, got, want)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("%s callback missing", scenario)
			}
		}
		waitForScopedCallbacks(t)
	}
}
