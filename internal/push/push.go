// Package push sends encrypted, short-lived OTP notifications to supported web push services.
package push

import (
	"context"
	"crypto/elliptic"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/coreydaley/messagepit/internal/transport"
)

var (
	ErrInvalidConfig  = errors.New("invalid web push configuration")
	ErrEndpoint       = errors.New("unsupported web push endpoint")
	ErrSubscription   = errors.New("invalid web push subscription")
	ErrDelivery       = errors.New("web push delivery failed")
	ErrExpired        = errors.New("web push subscription expired")
	codePattern       = regexp.MustCompile(`^[0-9]{4,10}$`)
	activationPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

type Config struct {
	PublicKey  string
	PrivateKey string
	Subject    string
}

// ValidateSubscription checks the endpoint and browser encryption keys before registration.
func ValidateSubscription(subscription webpush.Subscription) error {
	if err := ValidateEndpoint(subscription.Endpoint); err != nil {
		return err
	}
	auth, err := base64.RawURLEncoding.DecodeString(subscription.Keys.Auth)
	if err != nil || len(auth) != 16 {
		return ErrSubscription
	}
	public, err := base64.RawURLEncoding.DecodeString(subscription.Keys.P256dh)
	if err != nil || len(public) != 65 {
		return ErrSubscription
	}
	if x, _ := elliptic.Unmarshal(elliptic.P256(), public); x == nil {
		return ErrSubscription
	}
	return nil
}

func (c Config) Enabled() bool { return c.PublicKey != "" || c.PrivateKey != "" || c.Subject != "" }

// Validate checks the complete key pair without including secrets in errors.
func (c Config) Validate() error {
	if !c.Enabled() {
		return nil
	}
	private, err := base64.RawURLEncoding.DecodeString(c.PrivateKey)
	if err != nil || len(private) != 32 {
		return ErrInvalidConfig
	}
	d := new(big.Int).SetBytes(private)
	curve := elliptic.P256()
	if d.Sign() <= 0 || d.Cmp(curve.Params().N) >= 0 {
		return ErrInvalidConfig
	}
	public, err := base64.RawURLEncoding.DecodeString(c.PublicKey)
	if err != nil {
		return ErrInvalidConfig
	}
	x, y := curve.ScalarBaseMult(private)
	if subtle.ConstantTimeCompare(public, elliptic.Marshal(curve, x, y)) != 1 {
		return ErrInvalidConfig
	}
	if strings.HasPrefix(c.Subject, "https://") {
		u, err := url.Parse(c.Subject)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
			return ErrInvalidConfig
		}
	} else {
		address, err := mail.ParseAddress(c.Subject)
		if err != nil || address.Address != c.Subject || address.Name != "" {
			return ErrInvalidConfig
		}
	}
	return nil
}

// ValidateEndpoint prevents clients from choosing arbitrary network targets.
func ValidateEndpoint(endpoint string) error {
	if len(endpoint) > 2048 {
		return ErrEndpoint
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || (u.Port() != "" && u.Port() != "443") {
		return ErrEndpoint
	}
	host := strings.ToLower(u.Hostname())
	if host != "fcm.googleapis.com" && host != "updates.push.services.mozilla.com" && !(strings.HasSuffix(host, ".push.apple.com") && len(host) > len(".push.apple.com")) {
		return ErrEndpoint
	}
	return nil
}

type Sender struct {
	config Config
	client *http.Client
}

// NewSender uses strict TLS, blocks private IP destinations, and refuses redirects.
// A custom client is used only for deterministic tests.
func NewSender(c Config, client *http.Client) *Sender {
	if client == nil {
		client = &http.Client{
			Timeout: 10 * time.Second,
			Transport: &http.Transport{
				DialContext:            transport.InspectionDialContext(&net.Dialer{Timeout: 5 * time.Second}, false),
				TLSHandshakeTimeout:    5 * time.Second,
				ResponseHeaderTimeout:  5 * time.Second,
				MaxResponseHeaderBytes: 32 << 10,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	return &Sender{config: c, client: client}
}

// ValidActivation checks the device-generated notification activation identifier.
func ValidActivation(value string) bool { return activationPattern.MatchString(value) }

// Send transmits an encrypted code and scope identifiers with a short push-service TTL.
func (s *Sender) Send(ctx context.Context, subscription webpush.Subscription, environment, activation, code string) error {
	if err := s.config.Validate(); err != nil || !s.config.Enabled() || environment == "" || len(environment) > 128 || !ValidActivation(activation) || !codePattern.MatchString(code) {
		return ErrInvalidConfig
	}
	if err := ValidateSubscription(subscription); err != nil {
		return err
	}
	payload, _ := json.Marshal(struct {
		Environment string `json:"environment"`
		Activation  string `json:"activation"`
		Code        string `json:"code"`
	}{Environment: environment, Activation: activation, Code: code})
	response, err := webpush.SendNotificationWithContext(ctx, payload, &subscription, &webpush.Options{
		HTTPClient: s.client, Subscriber: s.config.Subject, VAPIDPublicKey: s.config.PublicKey,
		VAPIDPrivateKey: s.config.PrivateKey, TTL: 30,
	})
	if err != nil {
		return ErrDelivery
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusGone {
		return ErrExpired
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return ErrDelivery
	}
	return nil
}
