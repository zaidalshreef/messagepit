package push

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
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
	devicePrivate, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	devicePublic := base64.RawURLEncoding.EncodeToString(devicePrivate.PublicKey().Bytes())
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
		plaintext, err := decryptTestPush(body, devicePrivate, auth)
		if err != nil {
			t.Fatalf("synthetic receiver could not decrypt push: %v", err)
		}
		var payload map[string]string
		if err := json.Unmarshal(plaintext, &payload); err != nil || len(payload) != 3 || payload["environment"] != "synthetic-environment" || payload["activation"] != "0123456789abcdef0123456789abcdef" || payload["code"] != "123456" {
			t.Fatal("synthetic receiver got an unexpected scoped payload")
		}
		tampered := bytes.Clone(body)
		tampered[len(tampered)-1] ^= 1
		if _, err := decryptTestPush(tampered, devicePrivate, auth); err == nil {
			t.Fatal("synthetic receiver accepted a tampered encrypted payload")
		}
		wrongAuth := bytes.Clone(auth)
		wrongAuth[0] ^= 1
		if _, err := decryptTestPush(body, devicePrivate, wrongAuth); err == nil {
			t.Fatal("synthetic receiver decrypted the payload with the wrong authentication secret")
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

// decryptTestPush implements the single-record receiver described by RFC 8291.
// It uses the synthetic device's private key, which the sender never receives.
func decryptTestPush(body []byte, devicePrivate *ecdh.PrivateKey, auth []byte) ([]byte, error) {
	const headerPrefix = 21 // 16-byte salt, four-byte record size, one-byte key length
	if len(body) < headerPrefix {
		return nil, errors.New("short content header")
	}
	keyLength := int(body[20])
	if keyLength != 65 || len(body) < headerPrefix+keyLength+16 {
		return nil, errors.New("invalid sender key or record")
	}
	salt, senderPublic := body[:16], body[headerPrefix:headerPrefix+keyLength]
	record := body[headerPrefix+keyLength:]
	if int(binary.BigEndian.Uint32(body[16:20])) < len(record) {
		return nil, errors.New("record exceeds declared size")
	}
	peer, err := ecdh.P256().NewPublicKey(senderPublic)
	if err != nil {
		return nil, err
	}
	shared, err := devicePrivate.ECDH(peer)
	if err != nil {
		return nil, err
	}
	hash := func(key, message []byte) []byte {
		mac := hmac.New(sha256.New, key)
		_, _ = mac.Write(message)
		return mac.Sum(nil)
	}
	keyInfo := append([]byte("WebPush: info\x00"), devicePrivate.PublicKey().Bytes()...)
	keyInfo = append(keyInfo, senderPublic...)
	keyInfo = append(keyInfo, 1)
	ikm := hash(hash(auth, shared), keyInfo)
	prk := hash(salt, ikm)
	key := hash(prk, []byte("Content-Encoding: aes128gcm\x00\x01"))[:16]
	nonce := hash(prk, []byte("Content-Encoding: nonce\x00\x01"))[:12]
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plaintext, err := gcm.Open(nil, nonce, record, nil)
	if err != nil {
		return nil, err
	}
	plaintext = bytes.TrimRight(plaintext, "\x00")
	if len(plaintext) == 0 || plaintext[len(plaintext)-1] != 2 {
		return nil, errors.New("invalid final-record delimiter")
	}
	return plaintext[:len(plaintext)-1], nil
}

func TestReceiverDecryptsRFC8291Example(t *testing.T) {
	// Public test vector from https://www.rfc-editor.org/rfc/rfc8291#section-5.
	decode := func(value string) []byte {
		t.Helper()
		result, err := base64.RawURLEncoding.DecodeString(value)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	private, err := ecdh.P256().NewPrivateKey(decode("q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94"))
	if err != nil {
		t.Fatal(err)
	}
	auth := decode("BTBZMqHH6r4Tts7J_aSIgg")
	body := decode("DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27ml" +
		"mlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPT" +
		"pK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN")
	plaintext, err := decryptTestPush(body, private, auth)
	if err != nil || string(plaintext) != "When I grow up, I want to be a watermelon" {
		t.Fatalf("RFC 8291 receiver example failed: %v", err)
	}
}
