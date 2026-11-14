package twilio

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/receiverpolicy"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
)

var (
	ErrInvalidInboundSMS     = errors.New("invalid simulated incoming SMS")
	ErrInboundSMSDenied      = errors.New("incoming SMS destination is not permitted")
	ErrInboundSMSUnavailable = errors.New("incoming SMS simulation is unavailable")
)

// SimulatedInboundSMS describes a user-requested message sent to a test receiver.
type SimulatedInboundSMS struct {
	From        string `json:"from"`
	To          string `json:"to"`
	Body        string `json:"body"`
	AccountSID  string `json:"account_id"`
	CallbackURL string `json:"callback_url"`
}

// SimulateInboundSMS commits a scoped capture before delivering its simulated webhook.
func SimulateInboundSMS(ctx context.Context, environmentID string, input SimulatedInboundSMS) (string, error) {
	if environmentID == "" || input.From == "" || input.To == "" || input.AccountSID == "" || strings.TrimSpace(input.Body) == "" || !utf8.ValidString(input.Body) || utf8.RuneCountInString(input.Body) > 1600 || len(input.Body) > 6400 {
		return "", ErrInvalidInboundSMS
	}
	if input.CallbackURL == "" {
		return "", ErrInboundSMSUnavailable
	}
	policy, present, err := receiverpolicy.Load(ctx, storage.IncomingSMSPolicy, config.ScopedInboundSMSPolicyFile, environmentID)
	if err != nil || !present {
		return "", ErrInboundSMSUnavailable
	}
	reservation, err := reserveCallbackForPolicy(policy, environmentID, input.CallbackURL, input.AccountSID, input.From, input.To)
	if errors.Is(err, errCallbackDenied) {
		return "", ErrInboundSMSDenied
	}
	if err != nil {
		return "", ErrInboundSMSUnavailable
	}
	defer reservation.release()
	id, err := storage.NewTwilioSMSID(false)
	if err != nil {
		return "", err
	}
	params := url.Values{
		"MessageSid": {id}, "SmsSid": {id}, "SmsMessageSid": {id}, "SmsStatus": {"received"},
		"AccountSid": {input.AccountSID}, "From": {input.From}, "To": {input.To}, "Body": {input.Body},
		"NumMedia": {"0"}, "NumSegments": {strconv.Itoa(simulatedSMSSegments(input.Body))},
	}
	event := storage.SMSCallbackEvent{Status: "received", Body: params.Encode()}
	if service, ok := websession.CurrentServicePrincipal(ctx); ok && service.ID != "" {
		event.Origin = storage.SMSCallbackOriginService
	} else if principal, ok := websession.CurrentPrincipal(ctx); ok && principal.Issuer == websession.OpenIssuer {
		event.Origin = storage.SMSCallbackOriginOpen
	} else if ok && principal.Issuer == websession.LocalIssuer {
		event.Origin = storage.SMSCallbackOriginLocal
	} else {
		return "", storage.ErrEnvironmentNotFound
	}
	if config.TwilioAuthToken != "" {
		event.Signature = smsCallbackSignature(input.CallbackURL, params, config.TwilioAuthToken)
	}
	job := storage.SMSCallbackJob{RecordID: id, EnvironmentID: environmentID, CallbackURL: input.CallbackURL, Events: []storage.SMSCallbackEvent{event}}
	if service, ok := websession.CurrentServicePrincipal(ctx); ok {
		job.TokenID = service.ID
	}
	message := storage.SMSMessage{ID: id, From: input.From, To: input.To, Body: input.Body, AccountSID: input.AccountSID}
	if err := storage.StoreSimulatedInboundSMS(ctx, environmentID, message, job); err != nil {
		if errors.Is(err, storage.ErrInvalidSMSCallbackJob) {
			return "", ErrInvalidInboundSMS
		}
		if errors.Is(err, storage.ErrSMSCallbackQueueFull) {
			return "", ErrInboundSMSUnavailable
		}
		return "", err
	}
	reservation.start(id)
	return id, nil
}

// simulatedSMSSegments estimates standard GSM-7 or Unicode concatenation.
func simulatedSMSSegments(body string) int {
	const basic = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà"
	const extended = "\f^{}\\[~]|€"
	total, gsm := 0, true
	for _, char := range body {
		switch {
		case strings.ContainsRune(basic, char):
			total++
		case strings.ContainsRune(extended, char):
			total += 2
		default:
			gsm = false
		}
		if !gsm {
			break
		}
	}
	if !gsm {
		total = 0
		for _, char := range body {
			total++
			if char > 0xffff {
				total++
			}
		}
	}
	single, multi := 160, 153
	if !gsm {
		single, multi = 70, 67
	}
	if total <= single {
		return 1
	}
	segments, used := 1, 0
	for _, char := range body {
		width := 1
		if (gsm && strings.ContainsRune(extended, char)) || (!gsm && char > 0xffff) {
			width = 2
		}
		if used+width > multi {
			segments++
			used = 0
		}
		used += width
	}
	return segments
}
