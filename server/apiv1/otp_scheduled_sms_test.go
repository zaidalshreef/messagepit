package apiv1

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
)

func TestScheduledAndCanceledSMSOTPReads(t *testing.T) {
	oldLocal, oldOpen := config.LocalAuth, config.OpenWorkspace
	config.LocalAuth, config.OpenWorkspace = true, false
	t.Cleanup(func() { config.LocalAuth, config.OpenWorkspace = oldLocal, oldOpen })
	ctx := context.Background()
	f := newVerificationFixture(t, "sms", "no verification code")
	if err := storage.DeleteEnvironmentRecord(ctx, "sms", f.record, f.environment); err != nil {
		t.Fatal(err)
	}
	writer, _, err := storage.IssueServiceToken(ctx, f.environment, "scheduled writer", access.Developer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	id, err := storage.NewTwilioSMSID(false)
	if err != nil {
		t.Fatal(err)
	}
	message := storage.SMSMessage{
		From: "+155501", To: "+155502", Body: "OTP: ٠٠٤٢٠١",
		AccountSID: "ACsynthetic", MessagingServiceSID: "MGsynthetic",
	}
	if _, err := storage.StoreScheduledTwilioSMS(ctx, f.environment, &writer, "test-run", message, id, time.Now().Add(30*time.Minute), nil); err != nil {
		t.Fatal(err)
	}
	f.record = id

	check := func(state string) {
		t.Helper()
		stored, err := storage.GetSMS(id)
		if err != nil || stored.Schedule == nil || stored.Schedule.State != state || stored.ReleasedAt != 0 {
			t.Fatalf("SMS did not retain %s state", state)
		}
		for _, correlated := range []bool{false, true} {
			w := httptest.NewRecorder()
			if correlated {
				EnvironmentCorrelationCode(w, f.request(true, nil))
			} else {
				EnvironmentVerificationCode(w, f.request(false, nil))
			}
			if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || w.Body.String() != "{\"code\":\"004201\"}\n" {
				t.Fatalf("%s correlated=%t returned HTTP %d or the wrong code", state, correlated, w.Code)
			}
		}
	}
	check("scheduled")
	if err := storage.CancelScheduledTwilioSMS(ctx, writer, message.AccountSID, id); err != nil {
		t.Fatal(err)
	}
	check("canceled")
}
