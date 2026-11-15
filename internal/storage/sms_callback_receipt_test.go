package storage

import (
	"net/url"
	"testing"
)

func TestSMSCallbackReceiptValidation(t *testing.T) {
	const id = "SM0123456789abcdef0123456789abcdef"
	for _, tc := range []struct {
		name, status string
		values       []string
		valid        bool
	}{
		{"legacy delivered", "delivered", nil, true},
		{"delivered leap date", "delivered", []string{"2402290708"}, true},
		{"year 2000 leap date", "delivered", []string{"0002290000"}, true},
		{"undelivered boundary", "undelivered", []string{"9912312359"}, true},
		{"invalid leap date", "delivered", []string{"2302290708"}, false},
		{"invalid month", "delivered", []string{"2413010708"}, false},
		{"invalid hour", "delivered", []string{"2402292400"}, false},
		{"invalid minute", "delivered", []string{"2402290760"}, false},
		{"extra digit", "delivered", []string{"24022907080"}, false},
		{"non ascii", "delivered", []string{"٢402290708"}, false},
		{"duplicate date", "delivered", []string{"2402290708", "2402290708"}, false},
		{"queued event", "queued", []string{"2402290708"}, false},
		{"sent event", "sent", []string{"2402290708"}, false},
		{"failed event", "failed", []string{"2402290708"}, false},
		{"canceled event", "canceled", []string{"2402290708"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := syntheticSMSCallbackEvent(id, tc.status)
			params, err := url.ParseQuery(event.Body)
			if err != nil {
				t.Fatal(err)
			}
			if tc.values != nil {
				params["RawDlrDoneDate"] = tc.values
			}
			event.Body = params.Encode()
			job := SMSCallbackJob{RecordID: id, EnvironmentID: LegacyEnvironmentID, CallbackURL: "http://127.0.0.1/status", Events: []SMSCallbackEvent{event}}
			if validSMSCallbackJob(job) != tc.valid {
				t.Fatalf("unexpected validation for %s", tc.name)
			}
		})
	}
}
