package storage

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMessageReadsStopWaitingForDatabaseOnCancellation(t *testing.T) {
	setup("message_read_context")
	defer Close()
	raw := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Verification\r\n\r\nOTP: 004201\r\n")
	email, err := Store(&raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	sms, err := StoreSMS("sender", "recipient", "OTP: 004201", "")
	if err != nil {
		t.Fatal(err)
	}
	hook, err := StoreWebhook("POST", "/synthetic", "", nil, []byte("synthetic body"), "text/plain", "")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for name, read := range map[string]func(context.Context) error{
		"email":   func(ctx context.Context) error { _, err := ReadMessageContext(ctx, email); return err },
		"sms":     func(ctx context.Context) error { _, err := GetSMSContext(ctx, sms); return err },
		"webhook": func(ctx context.Context) error { _, err := GetWebhookContext(ctx, hook); return err },
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		err := read(ctx)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s read while database is busy returned %v", name, err)
		}
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadMessageContext(context.Background(), email); err != nil {
		t.Fatalf("email read after cancellation: %v", err)
	}
	if _, err := GetSMSContext(context.Background(), sms); err != nil {
		t.Fatalf("SMS read after cancellation: %v", err)
	}
	if _, err := GetWebhookContext(context.Background(), hook); err != nil {
		t.Fatalf("webhook read after cancellation: %v", err)
	}
}
