package twilio

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

var (
	ErrInvalidSMSStatus     = errors.New("invalid simulated SMS status")
	ErrSMSStatusDenied      = errors.New("SMS status destination is not permitted")
	ErrSMSStatusUnavailable = errors.New("SMS status simulation is unavailable")
)

// SimulatedSMSStatus chooses one existing delivery progression for a capture.
type SimulatedSMSStatus struct {
	AccountSID     string `json:"account_id"`
	CallbackURL    string `json:"callback_url"`
	Scenario       string `json:"scenario"`
	ReceiptTimeUTC string `json:"receipt_time_utc"`
}

func selectedSMSProgression(scenario string) ([]statusStep, bool) {
	switch scenario {
	case "delivered":
		return deliveredProgression, true
	case "failed":
		return magicToProgressions["15005550010"], true
	case "unreachable":
		return magicToProgressions["15005550011"], true
	case "unknown":
		return magicToProgressions["15005550012"], true
	case "landline":
		return magicToProgressions["15005550013"], true
	case "sent":
		return magicToProgressions["15005550014"], true
	default:
		return nil, false
	}
}

// SimulateSMSStatus queues a selected local callback for one existing capture.
func SimulateSMSStatus(ctx context.Context, environmentID, id string, input SimulatedSMSStatus) error {
	if !config.WorkspaceEnabled() || config.VerifySharedDatabase() != nil {
		return storage.ErrSMSStatusRequiresSQLite
	}
	steps, valid := selectedSMSProgression(input.Scenario)
	if environmentID == "" || id == "" || id == "latest" || !valid || input.AccountSID == "" || len(input.AccountSID) > 256 ||
		!utf8.ValidString(input.AccountSID) || strings.TrimSpace(input.AccountSID) != input.AccountSID || strings.ContainsFunc(input.AccountSID, unicode.IsControl) ||
		input.CallbackURL == "" || len(input.CallbackURL) > 2048 {
		return ErrInvalidSMSStatus
	}
	receiptDate := ""
	if input.ReceiptTimeUTC != "" {
		lastStatus := steps[len(steps)-1].Status
		const layout = "2006-01-02T15:04"
		parsed, err := time.Parse(layout, input.ReceiptTimeUTC)
		if err != nil || parsed.Year() < 2000 || parsed.Year() > 2099 || parsed.Format(layout) != input.ReceiptTimeUTC || (lastStatus != "delivered" && lastStatus != "undelivered") {
			return ErrInvalidSMSStatus
		}
		receiptDate = parsed.Format("0601021504")
	}
	owned, err := storage.RecordInEnvironment(ctx, "sms", id, environmentID)
	if err != nil {
		return err
	}
	if !owned {
		return storage.ErrRecordNotFound
	}
	message, err := storage.GetSMSContext(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return storage.ErrRecordNotFound
	}
	if err != nil {
		return err
	}
	if message.Direction != "outbound" || message.ScheduledAt != 0 || message.To == "" || (message.AccountSID != "" && input.AccountSID != message.AccountSID) {
		return ErrInvalidSMSStatus
	}
	policy, present, err := storage.LoadReceiverPolicy(ctx, storage.SMSStatusPolicy, config.ScopedCallbackPolicyFile, environmentID)
	if err != nil || !present || config.TwilioCallbackDelay < 0 {
		return ErrSMSStatusUnavailable
	}
	reservation, err := reserveCallbackForPolicy(policy, environmentID, input.CallbackURL, input.AccountSID, message.From, message.To)
	if errors.Is(err, errCallbackDenied) {
		return ErrSMSStatusDenied
	}
	if err != nil {
		return ErrSMSStatusUnavailable
	}
	defer reservation.release()
	origin, tokenID := "", ""
	if service, ok := websession.CurrentServicePrincipal(ctx); ok && service.ID != "" {
		origin, tokenID = storage.SMSCallbackOriginService, service.ID
	} else if principal, ok := websession.CurrentPrincipal(ctx); ok && principal.Issuer == websession.OpenIssuer {
		origin = storage.SMSCallbackOriginOpen
	} else if ok && principal.Issuer == websession.LocalIssuer {
		origin = storage.SMSCallbackOriginLocal
	} else {
		return storage.ErrEnvironmentNotFound
	}
	events := make([]storage.SMSCallbackEvent, 0, len(steps))
	for _, step := range steps {
		params := smsCallbackParams(id, input.AccountSID, message.To, message.From, message.MessagingServiceSID, message.ForcedMMS, step)
		if receiptDate != "" && (step.Status == "delivered" || step.Status == "undelivered") {
			params.Set("RawDlrDoneDate", receiptDate)
		}
		event := storage.SMSCallbackEvent{Status: step.Status, Body: params.Encode(), Origin: origin}
		if config.TwilioAuthToken != "" {
			event.Signature = smsCallbackSignature(input.CallbackURL, params, config.TwilioAuthToken)
		}
		events = append(events, event)
	}
	job := storage.SMSCallbackJob{RecordID: id, EnvironmentID: environmentID, TokenID: tokenID, CallbackURL: input.CallbackURL,
		Events: events, Delay: min(config.TwilioCallbackDelay, 10*time.Second)}
	if err := storage.QueueSimulatedSMSStatus(ctx, environmentID, message, job); err != nil {
		if errors.Is(err, storage.ErrInvalidSMSCallbackJob) {
			return ErrInvalidSMSStatus
		}
		if errors.Is(err, storage.ErrSMSCallbackQueueFull) {
			return ErrSMSStatusUnavailable
		}
		return err
	}
	reservation.start(id)
	return nil
}
