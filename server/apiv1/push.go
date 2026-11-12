package apiv1

import (
	"context"
	"net/http"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/push"
	"github.com/coreydaley/messagepit/internal/scopedevents"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

var otpPush = newOTPPushManager()

var makeOTPSender = func(configuration push.Config) func(context.Context, webpush.Subscription, string, string, string) error {
	return push.NewSender(configuration, nil).Send
}

// EnvironmentOTPPush enables one environment per local browser session.
func EnvironmentOTPPush(w http.ResponseWriter, r *http.Request) {
	environment, ok := environmentForRequest(w, r, access.ReadMessages)
	if !ok {
		return
	}
	principal, ok := websession.CurrentPrincipal(r.Context())
	lifetime := websession.Lifetime(r.Context())
	open := config.OpenWorkspace && principal.Issuer == websession.OpenIssuer
	if !ok || (principal.Issuer != websession.LocalIssuer && !open) || lifetime == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodDelete {
		otpPush.disable(lifetime, environment.ID)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method == http.MethodGet {
		groupJSON(w, http.StatusOK, struct {
			Configured bool   `json:"configured"`
			Enabled    bool   `json:"enabled"`
			PublicKey  string `json:"public_key,omitempty"`
		}{config.WebPush.Enabled(), otpPush.enabled(lifetime, environment.ID), config.WebPush.PublicKey})
		return
	}
	if !config.WebPush.Enabled() {
		http.Error(w, "Background notifications are not configured", http.StatusServiceUnavailable)
		return
	}
	var input struct {
		Subscription webpush.Subscription `json:"subscription"`
		Activation   string               `json:"activation"`
	}
	if !decodeGroupJSON(w, r, &input) {
		return
	}
	if err := push.ValidateSubscription(input.Subscription); err != nil || !push.ValidActivation(input.Activation) {
		http.Error(w, "Invalid or unsupported push subscription", http.StatusBadRequest)
		return
	}
	send := makeOTPSender(config.WebPush)
	delivery := otpDelivery{
		subscription: input.Subscription,
		authorized: func(ctx context.Context) bool {
			if (!open && !storage.LocalUserActive(ctx, principal)) || (open && !config.OpenWorkspace) {
				return false
			}
			current, err := storage.GetProjectEnvironment(ctx, environment.ID)
			if err != nil || current.ProjectID != environment.ProjectID {
				return false
			}
			if principal.Admin {
				return true
			}
			role, err := storage.ProjectRole(ctx, environment.ProjectID, principal.Issuer, principal.Subject)
			return err == nil && role.Allows(access.ReadMessages)
		},
		lookup: func(ctx context.Context, record scopedevents.Capture) (string, error) {
			owned, err := storage.RecordInEnvironment(ctx, record.Kind, record.ID, environment.ID)
			if err != nil || !owned {
				return "", storage.ErrRecordNotFound
			}
			return verificationCodeForRecord(record.Kind, record.ID)
		},
		send: func(ctx context.Context, subscription webpush.Subscription, code string) error {
			return send(ctx, subscription, environment.ID, input.Activation, code)
		},
	}
	if err := otpPush.enable(lifetime, environment.ID, delivery); err != nil {
		http.Error(w, "Notifications are temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
