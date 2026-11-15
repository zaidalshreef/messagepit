package apiv1

import (
	"context"
	"errors"
	"testing"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/scopedevents"
)

func TestOTPPushIsScopedAndStopsOnDisableOrSessionEnd(t *testing.T) {
	manager := newOTPPushManager()
	lifetime, end := context.WithCancel(context.Background())
	defer end()
	delivered := make(chan string, 4)
	delivery := otpDelivery{
		authorized: func(context.Context) bool { return true },
		lookup: func(_ context.Context, record scopedevents.Capture) (string, error) {
			if record.ID == "no-code" {
				return "", errors.New("no code")
			}
			return "123456", nil
		},
		send: func(_ context.Context, _ webpush.Subscription, code string) error {
			delivered <- code
			return nil
		},
	}
	if err := manager.enable(lifetime, "env-a", delivery); err != nil {
		t.Fatal(err)
	}
	scopedevents.NotifyCapture("env-b", "sms", "wrong-environment")
	scopedevents.NotifyCapture("env-a", "sms", "no-code")
	scopedevents.NotifyCapture("env-a", "sms", "valid")
	select {
	case code := <-delivered:
		if code != "123456" {
			t.Fatal("unexpected notification content")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("authorized OTP notification not delivered")
	}
	manager.disable(lifetime, "env-a")
	scopedevents.NotifyCapture("env-a", "sms", "after-disable")
	select {
	case <-delivered:
		t.Fatal("notification delivered after disable")
	case <-time.After(100 * time.Millisecond):
	}
	if manager.enabled(lifetime, "env-a") {
		t.Fatal("disabled subscription remains active")
	}
	if err := manager.enable(lifetime, "env-a", delivery); err != nil {
		t.Fatal(err)
	}
	end()
	scopedevents.NotifyCapture("env-a", "sms", "after-session")
	select {
	case <-delivered:
		t.Fatal("notification delivered after session ended")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestOTPPushSkipsUnrelatedArabicReference(t *testing.T) {
	manager := newOTPPushManager()
	lifetime, end := context.WithCancel(context.Background())
	defer end()
	delivered := make(chan string, 2)
	err := manager.enable(lifetime, "arabic-otp-env", otpDelivery{
		authorized: func(context.Context) bool { return true },
		lookup: func(_ context.Context, record scopedevents.Capture) (string, error) {
			if record.ID == "order" {
				return qa.VerificationCode("رمز الدخول سيتغير. رقم الطلب 123456")
			}
			return qa.VerificationCode("رمز التأكيد: 654321")
		},
		send: func(_ context.Context, _ webpush.Subscription, code string) error {
			delivered <- code
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	scopedevents.NotifyCapture("arabic-otp-env", "sms", "order")
	scopedevents.NotifyCapture("arabic-otp-env", "sms", "valid")
	select {
	case code := <-delivered:
		if code != "654321" {
			t.Fatal("an unrelated order number was sent as a notification")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("valid notification did not follow the ignored capture")
	}
}

func TestOTPPushRechecksAuthorizationBeforeDelivery(t *testing.T) {
	manager := newOTPPushManager()
	lifetime, end := context.WithCancel(context.Background())
	defer end()
	checked := make(chan struct{}, 1)
	delivered := make(chan struct{}, 1)
	err := manager.enable(lifetime, "revoked-env", otpDelivery{
		authorized: func(context.Context) bool {
			checked <- struct{}{}
			return false
		},
		lookup: func(context.Context, scopedevents.Capture) (string, error) {
			t.Error("record was read after access was revoked")
			return "123456", nil
		},
		send: func(context.Context, webpush.Subscription, string) error {
			delivered <- struct{}{}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	scopedevents.NotifyCapture("revoked-env", "email", "record")
	select {
	case <-checked:
	case <-time.After(2 * time.Second):
		t.Fatal("authorization was not checked")
	}
	select {
	case <-delivered:
		t.Fatal("push delivered after authorization was revoked")
	case <-time.After(100 * time.Millisecond):
	}
}
