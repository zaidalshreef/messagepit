package smtpd

import (
	"net/mail"
	"reflect"
	"testing"
)

func TestSMTPMailgunApplicationMetadata(t *testing.T) {
	headers := mail.Header{
		"X-Mailgun-Variables": {`{"campaign":"synthetic-mailing","count":123}`, `{"enabled":true,"empty":null}`},
		"X-Pm-Metadata-Trace": {"smtp-trace"},
	}
	got, unavailable := smtpApplicationMetadata(headers)
	want := map[string]string{"campaign": "synthetic-mailing", "count": "123", "enabled": "true", "empty": "", "trace": "smtp-trace"}
	if unavailable || !reflect.DeepEqual(got, want) {
		t.Fatalf("SMTP metadata: got %v, unavailable %v; want %v", got, unavailable, want)
	}
}

func TestSMTPMailgunMetadataUnavailable(t *testing.T) {
	for _, headers := range []mail.Header{
		{"X-Mailgun-Variables": {`{"broken":`}, "X-Pm-Metadata-Trace": {"keep-in-raw"}},
		{"X-Mailgun-Variables": {`{"trace":"other"}`}, "X-Pm-Metadata-Trace": {"first"}},
		{"X-Mailgun-Variables": {`{"a":"one"}`, `{"a":"two"}`}},
	} {
		if fields, unavailable := smtpApplicationMetadata(headers); !unavailable || len(fields) != 0 {
			t.Fatal("invalid or conflicting metadata was shown as complete")
		}
	}
}
