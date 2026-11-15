package emailcallback

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/mail"
	"strings"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/inboundemail"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/storage"
)

var (
	ErrEventSimulationInvalid     = errors.New("invalid email event simulation")
	ErrEventSimulationDenied      = errors.New("email event destination is not permitted")
	ErrEventSimulationUnavailable = errors.New("email event simulation is unavailable")
)

// SimulateEmailEvents queues one selected lifecycle for an approved receiver.
func SimulateEmailEvents(ctx context.Context, environmentID, recordID, target, recipient, scenario string) (string, error) {
	return SimulateEmailEventsWithFormat(ctx, environmentID, recordID, target, recipient, scenario, "")
}

// SimulateEmailEventsWithFormat queues a supported local event format.
func SimulateEmailEventsWithFormat(ctx context.Context, environmentID, recordID, target, recipient, scenario, format string) (string, error) {
	if environmentID == "" || recordID == "" || recordID == "latest" || target == "" || len(target) > 2048 || !inboundemail.ValidRecipient(recipient) || !mailevents.ValidScenario(scenario) {
		return "", ErrEventSimulationInvalid
	}
	if format != "" && format != "array" && format != "object" || format == "object" && scenario != mailevents.ScenarioDelivered && scenario != mailevents.ScenarioBounce {
		return "", ErrEventSimulationInvalid
	}
	policy, present, err := storage.LoadReceiverPolicy(ctx, storage.EmailEventPolicy, config.ScopedEmailCallbackPolicyFile, environmentID)
	if err != nil || !present {
		return "", ErrEventSimulationUnavailable
	}
	if _, ok := policy.Destination(environmentID, target); !ok {
		return "", ErrEventSimulationDenied
	}
	select {
	case emailSourceSlots <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	defer func() { <-emailSourceSlots }()
	if format == "object" {
		return simulateObjectEmailEvent(ctx, environmentID, recordID, target, recipient, scenario)
	}
	raw, err := storage.ReadIncomingEmailSource(ctx, environmentID, recordID)
	if err != nil {
		return "", err
	}
	// The event only needs headers; bound header parsing independently of body size.
	parsed, err := mail.ReadMessage(io.LimitReader(bytes.NewReader(raw), 1<<20))
	if err != nil {
		return "", inboundemail.ErrInvalid
	}
	categories, arguments, scalar := mailevents.EventMetadata(parsed.Header.Get(mailevents.SMTPAPIHeader), parsed.Header.Get("X-Notification-Id"))
	message := mailevents.Message{
		Email: recipient, Scenario: scenario, MessageID: strings.Trim(parsed.Header.Get("Message-ID"), "<>"),
		Categories: categories, CategoryIsScalar: scalar, UniqueArgs: arguments,
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	id, err := storage.QueueSimulatedEmailEvents(ctx, environmentID, recordID, target, message)
	if errors.Is(err, storage.ErrEmailCallbackQueueFull) || errors.Is(err, storage.ErrEmailCallbackUnavailable) {
		return "", ErrEventSimulationUnavailable
	}
	return id, err
}
