package push

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	webpush "github.com/SherClockHolmes/webpush-go"
)

func TestConfigAndEndpointValidation(t *testing.T) {
	private, public, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	valid := Config{PublicKey: public, PrivateKey: private, Subject: "operator@example.test"}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	otherPrivate, _, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []Config{{PublicKey: public}, {PublicKey: public, PrivateKey: otherPrivate, Subject: valid.Subject}, {PublicKey: public, PrivateKey: private, Subject: "not an address"}} {
		if invalid.Validate() == nil {
			t.Fatal("invalid push configuration was accepted")
		}
	}
	for _, endpoint := range []string{"https://fcm.googleapis.com/fcm/send/fixture", "https://abc.push.apple.com/fixture", "https://updates.push.services.mozilla.com/wpush/fixture"} {
		if err := ValidateEndpoint(endpoint); err != nil {
			t.Errorf("expected endpoint to be allowed: %v", err)
		}
	}
	for _, endpoint := range []string{"http://fcm.googleapis.com/fixture", "https://fcm.googleapis.com.evil.example/fixture", "https://127.0.0.1/fixture", "https://fcm.googleapis.com:8443/fixture", "https://user@fcm.googleapis.com/fixture"} {
		if ValidateEndpoint(endpoint) == nil {
			t.Error("unsafe push endpoint was accepted")
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSendEncryptsOTPAndBoundsDelivery(t *testing.T) {
	private, public, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	_, devicePublic, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		t.Fatal(err)
	}
	called := false
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		called = true
		body, err := io.ReadAll(r.Body)
		if err != nil || bytes.Contains(body, []byte("123456")) || r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("TTL") != "30" {
			t.Fatalf("unexpected push request: encrypted=%v ttl=%q error=%v", !bytes.Contains(body, []byte("123456")), r.Header.Get("TTL"), err)
		}
		return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})}
	sender := NewSender(Config{PublicKey: public, PrivateKey: private, Subject: "operator@example.test"}, client)
	subscription := webpush.Subscription{Endpoint: "https://fcm.googleapis.com/fcm/send/fixture", Keys: webpush.Keys{P256dh: devicePublic, Auth: base64.RawURLEncoding.EncodeToString(auth)}}
	if err := ValidateSubscription(subscription); err != nil {
		t.Fatal(err)
	}
	invalid := subscription
	invalid.Keys.Auth = "invalid"
	if ValidateSubscription(invalid) == nil {
		t.Fatal("invalid browser subscription key was accepted")
	}
	if err := sender.Send(context.Background(), subscription, "synthetic-environment", "0123456789abcdef0123456789abcdef", "123456"); err != nil || !called {
		t.Fatalf("push was not sent: %v", err)
	}
}
