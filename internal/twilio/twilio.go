// Package twilio implements the Twilio Messages API for SMS ingest.
package twilio

import (
	"context"
	"crypto/hmac"
	"crypto/sha1" // #nosec G505 -- Twilio's API uses SHA1; we have no choice
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

// apiVersion is the Twilio REST API version MessagePit emulates.
const apiVersion = "2010-04-01"

const maxTwilioBodyCharacters = 1600

// twilioMessageResponse mirrors the shape of a real Twilio Messages API response.
// The simulator has no billed amount or currency, so these fields remain null.
type twilioMessageResponse struct {
	SID                 string  `json:"sid"`
	AccountSID          string  `json:"account_sid"`
	From                *string `json:"from"`
	MessagingServiceSID string  `json:"messaging_service_sid,omitempty"`
	To                  string  `json:"to"`
	Body                string  `json:"body"`
	NumMedia            string  `json:"num_media"`
	Status              string  `json:"status"`
	Direction           string  `json:"direction"`
	NumSegments         string  `json:"num_segments"`
	Price               *string `json:"price"`
	PriceUnit           *string `json:"price_unit"`
	ErrorCode           any     `json:"error_code"`
	ErrorMessage        any     `json:"error_message"`
	DateCreated         string  `json:"date_created"`
	DateUpdated         string  `json:"date_updated"`
	DateSent            *string `json:"date_sent"`
	APIVersion          string  `json:"api_version"`
	URI                 string  `json:"uri"`
}

func optionalSMSSender(from string) *string {
	if from == "" {
		return nil
	}
	return &from
}

// CreateMessage handles POST /2010-04-01/Accounts/{AccountSid}/Messages.json
// and stores the incoming SMS in the MessagePit database.
func CreateMessage(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	accountSID := vars["AccountSid"]
	captureToken, ok := messageWriter(w, r, accountSID)
	if !ok {
		if !config.WorkspaceEnabled() && config.TwilioAuthToken != "" {
			logger.Log().Warnf("[twilio] invalid credentials from %s", r.RemoteAddr)
		}
		return
	}
	environmentID := captureToken.EnvironmentID
	if config.WorkspaceEnabled() {
		if !storage.ValidCorrelationID(r.Header.Get(storage.CorrelationHeader)) {
			httpError(w, http.StatusBadRequest, "invalid correlation ID")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	}

	if r.Body != nil && r.Body != http.NoBody && r.ContentLength != 0 {
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/x-www-form-urlencoded" {
			httpError(w, http.StatusUnsupportedMediaType, "SMS create requires a URL-encoded form body")
			return
		}
	}
	if err := r.ParseForm(); err != nil {
		httpError(w, http.StatusBadRequest, "invalid form data")
		return
	}

	validitySeconds, validityPresent := 0, false
	for field := range r.Form {
		if field != "ValidityPeriod" && strings.EqualFold(field, "ValidityPeriod") {
			httpError(w, http.StatusBadRequest, "Invalid ValidityPeriod field name")
			return
		}
	}
	if values, present := r.Form["ValidityPeriod"]; present {
		validityPresent = true
		if len(values) != 1 {
			httpError(w, http.StatusBadRequest, "Invalid ValidityPeriod value")
			return
		}
		value := values[0]
		seconds, err := strconv.Atoi(value)
		if value == "" || strings.Trim(value, "0123456789") != "" || err != nil || seconds < 1 || seconds > 36000 {
			twilioError(w, http.StatusBadRequest, 21624, "Invalid ValidityPeriod value")
			return
		}
		validitySeconds = seconds
	}

	// Do not accept privacy instructions unless this simulator can honor them.
	for _, option := range []struct{ field, unsupported string }{
		{"ContentRetention", "discard"},
		{"AddressRetention", "obfuscate"},
	} {
		for field := range r.Form {
			if field != option.field && strings.EqualFold(field, option.field) {
				httpError(w, http.StatusBadRequest, "Invalid "+option.field+" field name")
				return
			}
		}
		values, present := r.Form[option.field]
		if !present {
			continue
		}
		if len(values) != 1 || (values[0] != "retain" && values[0] != option.unsupported) {
			httpError(w, http.StatusBadRequest, "Invalid "+option.field+" value")
			return
		}
		if values[0] == option.unsupported {
			httpError(w, http.StatusBadRequest, option.field+"="+option.unsupported+" is not supported")
			return
		}
	}
	smartEncoded, problem := parseBooleanOption(r.Form, "SmartEncoded")
	if problem != "" {
		httpError(w, http.StatusBadRequest, problem)
		return
	}
	forcedMMS, problem := parseBooleanOption(r.Form, "SendAsMms")
	if problem != "" {
		httpError(w, http.StatusBadRequest, problem)
		return
	}
	// Preserve a single unambiguous value for each scalar message field.
	for _, expected := range []string{"To", "From", "Body", "MessagingServiceSid", "ApplicationSid", "StatusCallback"} {
		for field := range r.Form {
			if field != expected && strings.EqualFold(field, expected) {
				httpError(w, http.StatusBadRequest, "Invalid "+expected+" field name")
				return
			}
		}
		if len(r.Form[expected]) > 1 {
			httpError(w, http.StatusBadRequest, "Invalid "+expected+" value")
			return
		}
	}
	for field := range r.Form {
		if field != "MediaUrl" && strings.EqualFold(field, "MediaUrl") {
			httpError(w, http.StatusBadRequest, "Invalid MediaUrl field name")
			return
		}
	}
	callbackURL := strings.TrimSpace(r.FormValue("StatusCallback"))
	// There is no application registry from which to resolve an implicit URL.
	if strings.TrimSpace(r.FormValue("ApplicationSid")) != "" && callbackURL == "" {
		httpError(w, http.StatusBadRequest, "ApplicationSid requires an explicit StatusCallback; application callbacks are not supported")
		return
	}

	from := strings.TrimSpace(r.FormValue("From"))
	messagingServiceSID := strings.TrimSpace(r.FormValue("MessagingServiceSid"))
	to := strings.TrimSpace(r.FormValue("To"))
	body := r.FormValue("Body")
	mediaURLs := r.Form["MediaUrl"]
	feedback := false
	if values := r.Form["ProvideFeedback"]; len(values) != 0 {
		if len(values) != 1 || (!strings.EqualFold(values[0], "true") && !strings.EqualFold(values[0], "false")) {
			twilioError(w, http.StatusBadRequest, 30400, "Invalid ProvideFeedback value")
			return
		}
		feedback = strings.EqualFold(values[0], "true")
	}

	for _, field := range []string{"ContentSid", "ContentVariables"} {
		for _, value := range r.Form[field] {
			if strings.TrimSpace(value) != "" {
				httpError(w, http.StatusBadRequest, field+" is not supported")
				return
			}
		}
	}
	sendAt, scheduleErr := requestedSMSSchedule(r.Form, messagingServiceSID, time.Now())
	if scheduleErr != nil {
		httpError(w, http.StatusBadRequest, scheduleErr.Error())
		return
	}
	if err := storage.ValidateSMSMediaURLs(mediaURLs); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	if messagingServiceSID != "" && !validMessagingServiceSID(messagingServiceSID) {
		httpError(w, http.StatusBadRequest, "invalid MessagingServiceSid")
		return
	}
	if (from == "" && messagingServiceSID == "") || to == "" || (strings.TrimSpace(body) == "" && len(mediaURLs) == 0) {
		httpError(w, http.StatusBadRequest, "From or MessagingServiceSid, To, and either Body or MediaUrl are required")
		return
	}
	if !utf8.ValidString(body) {
		twilioError(w, http.StatusBadRequest, 30400, "Invalid Body value")
		return
	}
	// Count Unicode scalar values without altering the captured content. Twilio's
	// exact counting for combined and supplementary characters is not specified.
	if utf8.RuneCountInString(body) > maxTwilioBodyCharacters {
		twilioError(w, http.StatusBadRequest, 21617, "The message body exceeds 1600 characters")
		return
	}
	if smartEncoded {
		if len(r.Form["MediaUrl"]) != 0 || forcedMMS {
			httpError(w, http.StatusBadRequest, "SmartEncoded=true is not supported for MMS")
			return
		}
		body = smartEncodeSMS(body)
		if strings.TrimSpace(body) == "" {
			httpError(w, http.StatusBadRequest, "SmartEncoded produced an empty message body")
			return
		}
		if utf8.RuneCountInString(body) > maxTwilioBodyCharacters {
			twilioError(w, http.StatusBadRequest, 21617, "The transformed message body exceeds 1600 characters")
			return
		}
	}

	// Twilio rejects its reserved magic test numbers before queueing, so no
	// message is stored and no status callback ever fires.
	if e := magicAPIError(from, to); e != nil {
		if environmentID != "" {
			logger.Log().Debugf("[twilio] scoped magic number rejection %d", e.Code)
		} else {
			logger.Log().Debugf("[twilio] magic number rejection %d for %s -> %s", e.Code, from, to)
		}
		twilioError(w, http.StatusBadRequest, e.Code, e.Message)
		return
	}

	options := &storage.SMSQueueOptions{}
	if environmentID == "" {
		options.HoldMilliseconds = config.SMSQueueHold.Milliseconds()
		if !validityPresent {
			validitySeconds = config.SMSDefaultValiditySeconds
		}
	} else {
		settings, value, present, err := storage.LoadManagedSMSQueueSettings(r.Context(), environmentID)
		if err != nil {
			httpError(w, http.StatusServiceUnavailable, "SMS queue settings are unavailable")
			return
		}
		options.HoldMilliseconds = int64(settings.HoldSeconds) * 1000
		options.SettingsValue, options.SettingsPresent, options.CheckSettings = value, present, true
		if !validityPresent {
			validitySeconds = settings.DefaultValiditySeconds
		}
	}
	options.ValiditySeconds = validitySeconds
	queueManaged := validitySeconds > 0

	var reservation *scopedCallbackReservation
	if environmentID != "" {
		var reserveErr error
		reservation, reserveErr = reserveScopedCallback(r.Context(), environmentID, callbackURL, accountSID, from, to)
		if reserveErr != nil {
			if reserveErr == errCallbackDenied {
				httpError(w, http.StatusForbidden, "callback destination is not permitted")
			} else {
				httpError(w, http.StatusServiceUnavailable, "callback service is unavailable")
			}
			return
		}
		if reservation != nil {
			defer reservation.release()
		}
	}

	var token *storage.ServiceToken
	if environmentID != "" && !config.OpenWorkspace {
		token = &captureToken
	}
	ctx, correlationID := r.Context(), r.Header.Get(storage.CorrelationHeader)
	if environmentID == "" {
		ctx, correlationID = context.Background(), ""
	}
	message := storage.SMSMessage{
		From: from, To: to, Body: body, AccountSID: accountSID, MessagingServiceSID: messagingServiceSID, MediaURLs: mediaURLs, ForcedMMS: forcedMMS, QueueOptions: options,
	}
	if feedback {
		message.Feedback = "unconfirmed"
	}
	var id string
	var err error
	if sendAt != nil || queueManaged {
		id, err = storage.NewTwilioSMSID(forcedMMS || len(mediaURLs) != 0)
		if err == nil {
			target := callbackURL
			if environmentID == "" && target == "" {
				target = config.TwilioWebhookURL
			}
			var scheduledCallback *storage.ScheduledSMSCallback
			if environmentID == "" && target != "" || reservation != nil {
				signingKey := config.TwilioAuthToken
				if environmentID != "" && !config.OpenWorkspace {
					_, signingKey, _ = r.BasicAuth()
				}
				delay := config.TwilioCallbackDelay
				if environmentID != "" {
					delay = min(delay, 10*time.Second)
				}
				job := storage.SMSCallbackJob{RecordID: id, EnvironmentID: environmentID, TokenID: captureToken.ID,
					CallbackURL: target, Events: signedSMSCallbackEvents(id, accountSID, to, from, messagingServiceSID, target, signingKey, forcedMMS, progressionFor(to)), Delay: delay}
				scheduledCallback = &storage.ScheduledSMSCallback{Job: job, Canceled: signedSMSCallbackEvent(id, accountSID, to, from, messagingServiceSID, target, signingKey, forcedMMS, statusStep{Status: "canceled"})}
				if queueManaged {
					expired := signedSMSCallbackEvent(id, accountSID, to, from, messagingServiceSID, target, signingKey, forcedMMS, statusStep{Status: "failed", ErrorCode: 30036, ErrorMsg: "Message expired in the simulated outgoing queue"})
					scheduledCallback.Expired = &expired
				}
			}
			if sendAt != nil {
				id, err = storage.StoreScheduledTwilioSMS(ctx, environmentID, token, correlationID, message, id, *sendAt, scheduledCallback)
			} else {
				id, err = storage.StoreQueuedTwilioSMS(ctx, environmentID, token, correlationID, message, id, scheduledCallback)
			}
		}
	} else if reservation == nil {
		id, err = storage.StoreTwilioSMS(ctx, environmentID, token, correlationID, false, message)
	} else {
		id, err = storage.NewTwilioSMSID(forcedMMS || len(mediaURLs) != 0)
		if err == nil {
			signingKey := config.TwilioAuthToken
			if !config.OpenWorkspace {
				_, signingKey, _ = r.BasicAuth()
			}
			job := storage.SMSCallbackJob{
				RecordID: id, EnvironmentID: environmentID, TokenID: captureToken.ID,
				CallbackURL: callbackURL, Events: signedSMSCallbackEvents(id, accountSID, to, from, messagingServiceSID, callbackURL, signingKey, forcedMMS, progressionFor(to)), Delay: min(config.TwilioCallbackDelay, 10*time.Second),
			}
			id, err = storage.StoreTwilioSMSWithCallback(ctx, environmentID, token, correlationID, message, job)
		}
	}
	if err != nil {
		if errors.Is(err, storage.ErrInvalidToken) {
			status, message := serviceauth.CaptureError(serviceauth.ErrUnauthorized)
			httpError(w, status, message)
			return
		}
		if errors.Is(err, storage.ErrScheduledSMSAfterExpiry) {
			httpError(w, http.StatusBadRequest, err.Error())
			return
		}
		if errors.Is(err, storage.ErrScheduledSMSUnavailable) {
			if sendAt == nil {
				httpError(w, http.StatusServiceUnavailable, "SMS queue is unavailable")
			} else {
				httpError(w, http.StatusServiceUnavailable, "scheduled SMS service is unavailable")
			}
			return
		}
		if errors.Is(err, storage.ErrSMSQueueSettingsChanged) {
			httpError(w, http.StatusServiceUnavailable, "SMS queue settings changed; retry the request")
			return
		}
		if errors.Is(err, storage.ErrSMSCallbackQueueFull) {
			httpError(w, http.StatusServiceUnavailable, "callback service is unavailable")
			return
		}
		if environmentID != "" {
			logger.Log().Error("[twilio] failed to store scoped SMS")
		} else {
			logger.Log().Errorf("[twilio] failed to store SMS: %s", err.Error())
		}
		httpError(w, http.StatusInternalServerError, "failed to store message")
		return
	}

	// Prefer the per-request StatusCallback URL (mirrors real Twilio behaviour),
	// fall back to the globally configured MP_TWILIO_WEBHOOK_URL.
	if sendAt == nil && !queueManaged && environmentID == "" {
		if callbackURL == "" {
			callbackURL = config.TwilioWebhookURL
		}
		fireSMSCallback(id, accountSID, to, from, messagingServiceSID, callbackURL, forcedMMS)
	} else if sendAt == nil && !queueManaged && reservation != nil {
		reservation.start(id)
	}

	now := time.Now().UTC().Format(time.RFC1123Z)
	status := "queued"
	if sendAt != nil {
		status = "scheduled"
		message.ScheduledAt = sendAt.UnixMilli()
	} else if from == "" && messagingServiceSID != "" {
		status = "accepted"
	}
	resp := twilioMessageResponse{
		SID:                 id,
		AccountSID:          accountSID,
		From:                optionalSMSSender(from),
		MessagingServiceSID: messagingServiceSID,
		To:                  to,
		Body:                body,
		NumMedia:            strconv.Itoa(len(mediaURLs)),
		Status:              status,
		Direction:           "outbound-api",
		NumSegments:         smsResponseSegments(message, false),
		ErrorCode:           nil,
		ErrorMessage:        nil,
		DateCreated:         now,
		DateUpdated:         now,
		APIVersion:          apiVersion,
		URI:                 fmt.Sprintf("/2010-04-01/Accounts/%s/Messages/%s.json", accountSID, id),
	}

	w.Header().Set("Content-Type", "application/json")
	if sendAt != nil || smartEncoded || forcedMMS || queueManaged {
		w.Header().Set("X-MIM-DevLab-Simulation", "true")
	}
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(resp)
}

func parseBooleanOption(form url.Values, name string) (bool, string) {
	for field := range form {
		if field != name && strings.EqualFold(field, name) {
			return false, "Invalid " + name + " field name"
		}
	}
	values, present := form[name]
	if !present {
		return false, ""
	}
	if len(values) != 1 || (!strings.EqualFold(values[0], "true") && !strings.EqualFold(values[0], "false")) {
		return false, "Invalid " + name + " value"
	}
	return strings.EqualFold(values[0], "true"), ""
}

func validMessagingServiceSID(sid string) bool {
	if len(sid) != 34 || !strings.HasPrefix(sid, "MG") {
		return false
	}
	for _, digit := range sid[2:] {
		if !('0' <= digit && digit <= '9') && !('a' <= digit && digit <= 'f') && !('A' <= digit && digit <= 'F') {
			return false
		}
	}
	return true
}

// apiError is a Twilio API-level rejection, returned before the message is
// ever queued. Real Twilio produces these for its reserved magic test numbers.
type apiError struct {
	Code    int
	Message string
}

// magicFromErrors mirrors Twilio's reserved "From" test numbers.
// See https://www.twilio.com/docs/iam/test-credentials
var magicFromErrors = map[string]apiError{
	"15005550001": {21212, "The 'From' number %s is not a valid phone number, shortcode, or alphanumeric sender ID."},
	"15005550007": {21606, "The 'From' phone number %s is not a valid, SMS-capable inbound phone number or short code for your account."},
	"15005550008": {21611, "This 'From' number has exceeded the maximum number of queued messages."},
}

// magicToErrors mirrors Twilio's reserved "To" test numbers.
var magicToErrors = map[string]apiError{
	"15005550001": {21211, "The 'To' number %s is not a valid phone number."},
	"15005550002": {21612, "The 'To' phone number %s is not currently reachable via SMS."},
	"15005550003": {21408, "Permission to send an SMS has not been enabled for the region indicated by the 'To' number %s."},
	"15005550004": {21610, "Attempt to send to unsubscribed recipient %s."},
	"15005550009": {21614, "'To' number %s is not a valid mobile number."},
}

// statusStep is one hop in a message's delivery status progression.
type statusStep struct {
	Status    string
	ErrorCode int
	ErrorMsg  string
}

// deliveredProgression is the happy path every message follows unless a
// MessagePit magic number selects a failure branch.
var deliveredProgression = []statusStep{
	{Status: "queued"},
	{Status: "sent"},
	{Status: "delivered"},
}

// magicToProgressions are MessagePit extensions living in Twilio's reserved
// test range. They exercise the delivery-failure branches, which real Twilio
// has no way to trigger on demand.
var magicToProgressions = map[string][]statusStep{
	// Rejected outright — never leaves Twilio.
	"15005550010": {
		{Status: "queued"},
		{Status: "failed", ErrorCode: 30008, ErrorMsg: "Unknown error"},
	},
	// Handed to the carrier, then rejected downstream.
	"15005550011": {
		{Status: "queued"},
		{Status: "sent"},
		{Status: "undelivered", ErrorCode: 30003, ErrorMsg: "Unreachable destination handset"},
	},
	"15005550012": {
		{Status: "queued"},
		{Status: "sent"},
		{Status: "undelivered", ErrorCode: 30005, ErrorMsg: "Unknown destination handset"},
	},
	"15005550013": {
		{Status: "queued"},
		{Status: "sent"},
		{Status: "undelivered", ErrorCode: 30006, ErrorMsg: "Landline or unreachable carrier"},
	},
	// Carrier never confirms — the progression stalls at "sent".
	"15005550014": {
		{Status: "queued"},
		{Status: "sent"},
	},
}

// magicKey reduces a phone number to its digits so the magic-number lookups
// tolerate the formatting variations a client might send — "+15005550001",
// "15005550001", or "+1 (500) 555-0001" all resolve to the same entry.
func magicKey(number string) string {
	var sb strings.Builder
	for _, r := range number {
		if r >= '0' && r <= '9' {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// magicAPIError returns the Twilio API rejection for a reserved test number,
// or nil when the pair is deliverable. Real Twilio only honours these under
// test credentials; MessagePit is only ever a test environment, so they are
// always active.
func magicAPIError(from, to string) *apiError {
	if e, ok := magicFromErrors[magicKey(from)]; ok {
		return &apiError{Code: e.Code, Message: fmt.Sprintf(e.Message, from)}
	}
	if e, ok := magicToErrors[magicKey(to)]; ok {
		return &apiError{Code: e.Code, Message: fmt.Sprintf(e.Message, to)}
	}
	return nil
}

// progressionFor returns the status callback sequence for a destination number.
func progressionFor(to string) []statusStep {
	if p, ok := magicToProgressions[magicKey(to)]; ok {
		return p
	}
	return deliveredProgression
}

// SimulatedProgression returns the configured test sequence for a destination.
func SimulatedProgression(to string) []qa.DeliveryStep {
	steps := progressionFor(to)
	result := make([]qa.DeliveryStep, 0, len(steps))
	for _, step := range steps {
		result = append(result, qa.DeliveryStep{Status: step.Status, ErrorCode: step.ErrorCode, ErrorMessage: step.ErrorMsg})
	}
	return result
}

// validSignature validates the X-Twilio-Signature header against the request.
// See https://www.twilio.com/docs/usage/webhooks/webhooks-security
func validSignature(r *http.Request, authToken string) bool {
	signature := r.Header.Get("X-Twilio-Signature")
	if signature == "" {
		return false
	}

	// Build the full URL as Twilio would see it
	scheme := "https"
	if r.TLS == nil {
		scheme = "http"
	}
	fullURL := fmt.Sprintf("%s://%s%s", scheme, r.Host, r.RequestURI)

	// Sort POST params and concatenate key+value pairs
	params := url.Values{}
	for k, vs := range r.PostForm {
		params[k] = vs
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var sb strings.Builder
	sb.WriteString(fullURL)
	for _, k := range keys {
		sb.WriteString(k)
		sb.WriteString(params.Get(k))
	}

	mac := hmac.New(sha1.New, []byte(authToken))
	mac.Write([]byte(sb.String())) // #nosec G104
	expected := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	return hmac.Equal([]byte(signature), []byte(expected))
}

// fireSMSCallback replays the message's delivery status progression to
// callbackURL — queued → sent → delivered, or a failure branch selected by a
// MessagePit magic destination number. The call is non-blocking; errors are
// logged but not propagated.
func fireSMSCallback(sid, accountSID, to, from, serviceSID, callbackURL string, forcedMMS bool) {
	if callbackURL == "" {
		return
	}

	steps := progressionFor(to)

	go func() {
		for i, step := range steps {
			if i > 0 && config.TwilioCallbackDelay > 0 {
				time.Sleep(config.TwilioCallbackDelay)
			}
			postStatusCallback(sid, accountSID, to, from, serviceSID, callbackURL, forcedMMS, step)
		}
	}()
}

// postStatusCallback delivers a single status callback.
func postStatusCallback(sid, accountSID, to, from, serviceSID, callbackURL string, forcedMMS bool, step statusStep) {
	params := smsCallbackParams(sid, accountSID, to, from, serviceSID, forcedMMS, step)
	event := storage.SMSCallbackEvent{Status: step.Status, Body: params.Encode()}
	if config.TwilioAuthToken != "" {
		event.Signature = smsCallbackSignature(callbackURL, params, config.TwilioAuthToken)
	}
	postPreparedStatusCallback(context.Background(), sid, callbackURL, event)
}

func postPreparedStatusCallback(ctx context.Context, sid, callbackURL string, event storage.SMSCallbackEvent) {
	req, err := http.NewRequestWithContext(ctx, "POST", callbackURL, strings.NewReader(event.Body))
	if err != nil {
		logger.Log().Error("[twilio-callback] invalid callback URL")
		return
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "TwilioProxy/1.1")
	if event.Signature != "" {
		req.Header.Set("X-Twilio-Signature", event.Signature)
	}

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		logger.Log().Errorf("[twilio-callback] %s", logger.HTTPErrorSummary(err))
		return
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		logger.Log().Warnf("[twilio-callback] endpoint returned %d for status %q", resp.StatusCode, event.Status)
	} else {
		logger.Log().Debugf("[twilio-callback] %s status sent for %s", event.Status, sid)
	}
}

func smsCallbackParams(sid, accountSID, to, from, serviceSID string, forcedMMS bool, step statusStep) url.Values {
	params := url.Values{
		"MessageSid":    {sid},
		"SmsSid":        {sid},
		"MessageStatus": {step.Status},
		"SmsStatus":     {step.Status},
		"To":            {to},
		"From":          {from},
		"AccountSid":    {accountSID},
		"ApiVersion":    {apiVersion},
	}
	if serviceSID != "" {
		params.Set("MessagingServiceSid", serviceSID)
	}
	if forcedMMS && step.Status == "delivered" {
		params.Set("SentAs", "MMS")
	}
	if step.ErrorCode != 0 {
		params.Set("ErrorCode", strconv.Itoa(step.ErrorCode))
		params.Set("ErrorMessage", step.ErrorMsg)
	}

	return params
}

func signedSMSCallbackEvent(id, account, to, from, serviceSID, target, signingKey string, forcedMMS bool, step statusStep) storage.SMSCallbackEvent {
	params := smsCallbackParams(id, account, to, from, serviceSID, forcedMMS, step)
	event := storage.SMSCallbackEvent{Status: step.Status, Body: params.Encode()}
	if signingKey != "" {
		event.Signature = smsCallbackSignature(target, params, signingKey)
	}
	return event
}

func signedSMSCallbackEvents(id, account, to, from, serviceSID, target, signingKey string, forcedMMS bool, steps []statusStep) []storage.SMSCallbackEvent {
	events := make([]storage.SMSCallbackEvent, 0, len(steps))
	for _, step := range steps {
		events = append(events, signedSMSCallbackEvent(id, account, to, from, serviceSID, target, signingKey, forcedMMS, step))
	}
	return events
}

// smsCallbackSignature computes the Twilio request signature for an outgoing status callback.
func smsCallbackSignature(rawURL string, params url.Values, authToken string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	sb.WriteString(rawURL)
	for _, k := range keys {
		sb.WriteString(k)
		sb.WriteString(params.Get(k))
	}
	mac := hmac.New(sha1.New, []byte(authToken)) // #nosec G401
	mac.Write([]byte(sb.String()))               // #nosec G104
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// twilioError writes a Twilio API error response carrying a real Twilio error code.
func twilioError(w http.ResponseWriter, httpStatus, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(httpStatus)
	e := struct {
		Code     int    `json:"code"`
		Message  string `json:"message"`
		MoreInfo string `json:"more_info"`
		Status   int    `json:"status"`
	}{
		Code:     code,
		Message:  msg,
		MoreInfo: fmt.Sprintf("https://www.twilio.com/docs/errors/%d", code),
		Status:   httpStatus,
	}
	_ = json.NewEncoder(w).Encode(e)
}

func httpError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	e := struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  int    `json:"status"`
	}{Code: status, Message: msg, Status: status}
	_ = json.NewEncoder(w).Encode(e)
}
