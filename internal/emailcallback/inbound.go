package emailcallback

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/inboundemail"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/google/uuid"
)

var (
	ErrIncomingEmailDenied      = errors.New("incoming email destination is not permitted")
	ErrIncomingEmailUnavailable = errors.New("incoming email simulation is unavailable")
	emailSourceSlots            = make(chan struct{}, 2)
)

// buildIncomingPayload reserves capacity until the caller releases the payload.
func buildIncomingPayload(ctx context.Context, environmentID, recordID, recipient, eventID string, version inboundemail.PayloadVersion) ([]byte, func(), error) {
	select {
	case emailSourceSlots <- struct{}{}:
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	release := func() { <-emailSourceSlots }
	raw, err := storage.ReadIncomingEmailSource(ctx, environmentID, recordID)
	if err != nil {
		release()
		return nil, nil, err
	}
	payload, err := inboundemail.BuildVersion(raw, recipient, eventID, version)
	if err != nil {
		release()
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		release()
		return nil, nil, err
	}
	return payload, release, nil
}

// SimulateIncomingEmail queues a parsed captured email for one approved receiver.
func SimulateIncomingEmail(ctx context.Context, environmentID, recordID, callbackURL, recipient string) (string, error) {
	if environmentID == "" || recordID == "" || recordID == "latest" || callbackURL == "" || len(callbackURL) > 2048 || !inboundemail.ValidRecipient(recipient) {
		return "", inboundemail.ErrInvalid
	}
	policy, present, err := storage.LoadReceiverPolicy(ctx, storage.IncomingEmailPolicy, config.ScopedInboundEmailPolicyFile, environmentID)
	if err != nil || !present {
		return "", ErrIncomingEmailUnavailable
	}
	if _, ok := policy.Destination(environmentID, callbackURL); !ok {
		return "", ErrIncomingEmailDenied
	}
	var event storage.IncomingEmailEvent
	if service, ok := websession.CurrentServicePrincipal(ctx); ok {
		if service.ID == "" || service.EnvironmentID != environmentID || !service.Role.Allows(access.WriteMessages) {
			return "", storage.ErrEnvironmentNotFound
		}
		event.Origin, event.TokenID = storage.CallbackOriginService, service.ID
	} else if principal, ok := websession.CurrentPrincipal(ctx); ok && principal.Issuer == websession.OpenIssuer {
		event.Origin = storage.CallbackOriginOpen
	} else if ok && principal.Issuer == websession.LocalIssuer {
		event.Origin = storage.CallbackOriginLocal
	} else {
		return "", storage.ErrEnvironmentNotFound
	}
	id, err := uuid.NewRandom()
	if err != nil {
		return "", err
	}
	event.EventID = id.String()
	event.PayloadVersion = inboundemail.CurrentPayload
	payload, release, err := buildIncomingPayload(ctx, environmentID, recordID, recipient, event.EventID, event.PayloadVersion)
	if err != nil {
		return "", err
	}
	defer release()
	digest := sha256.Sum256(payload)
	event.Digest = hex.EncodeToString(digest[:])
	encoded, err := json.Marshal(event)
	if err != nil {
		return "", err
	}
	job := storage.EmailCallbackJob{
		ID: event.EventID, RecordID: recordID, EnvironmentID: environmentID, CallbackURL: callbackURL, Recipient: recipient,
		Events: []mailevents.PreparedEvent{{Name: storage.IncomingEmailEventName, Body: encoded}},
	}
	if err := storage.QueueIncomingEmailCallback(ctx, job); err != nil {
		if errors.Is(err, storage.ErrEmailCallbackQueueFull) {
			return "", ErrIncomingEmailUnavailable
		}
		return "", err
	}
	return event.EventID, nil
}
