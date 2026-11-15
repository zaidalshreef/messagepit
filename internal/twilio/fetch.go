package twilio

import (
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

// readCapturedSMS shares account, scope and post-read authorization checks.
func readCapturedSMS(w http.ResponseWriter, r *http.Request) (storage.SMSMessage, bool) {
	w.Header().Set("Cache-Control", "no-store")
	account, id := mux.Vars(r)["AccountSid"], mux.Vars(r)["MessageSid"]
	var token storage.ServiceToken
	if config.WorkspaceEnabled() {
		var err error
		token, err = serviceauth.BasicRead(r, account)
		if err != nil {
			status, message := serviceauth.CaptureError(err)
			httpError(w, status, message)
			return storage.SMSMessage{}, false
		}
	} else if config.TwilioAuthToken != "" {
		username, password, ok := r.BasicAuth()
		if !ok || username != account || subtle.ConstantTimeCompare([]byte(password), []byte(config.TwilioAuthToken)) != 1 {
			httpError(w, http.StatusForbidden, "invalid credentials")
			return storage.SMSMessage{}, false
		}
	}

	notFound := func() { twilioError(w, http.StatusNotFound, 20404, "The requested resource was not found") }
	if token.EnvironmentID != "" {
		owned, err := storage.RecordInEnvironment(r.Context(), "sms", id, token.EnvironmentID)
		if err != nil {
			httpError(w, http.StatusInternalServerError, "unable to read message")
			return storage.SMSMessage{}, false
		}
		if !owned {
			notFound()
			return storage.SMSMessage{}, false
		}
	}
	message, err := storage.GetSMSContext(r.Context(), id)
	// The read can outlive a token revocation or a change in record ownership.
	if token.EnvironmentID != "" {
		if _, err := storage.GetProjectEnvironment(r.Context(), token.EnvironmentID); err != nil {
			notFound()
			return storage.SMSMessage{}, false
		}
		if !config.OpenWorkspace {
			active, err := storage.ActiveServiceToken(r.Context(), token.ID)
			if err != nil || active.EnvironmentID != token.EnvironmentID || !active.Role.Allows(access.ReadMessages) {
				notFound()
				return storage.SMSMessage{}, false
			}
		}
		owned, err := storage.RecordInEnvironment(r.Context(), "sms", id, token.EnvironmentID)
		if err != nil {
			httpError(w, http.StatusInternalServerError, "unable to read message")
			return storage.SMSMessage{}, false
		}
		if !owned {
			notFound()
			return storage.SMSMessage{}, false
		}
	}
	if r.Context().Err() != nil {
		return storage.SMSMessage{}, false
	}
	// Recheck the current account and ownership after the potentially slow read.
	owned, ownershipErr := storage.TwilioSMSPageStillOwned(r.Context(), token.EnvironmentID, account, []storage.SMSMessage{{ID: id}})
	if token.EnvironmentID != "" && !currentSMSListAccess(r.Context(), token) {
		notFound()
		return storage.SMSMessage{}, false
	}
	if r.Context().Err() != nil {
		return storage.SMSMessage{}, false
	}
	if ownershipErr != nil {
		httpError(w, http.StatusInternalServerError, "unable to read message")
		return storage.SMSMessage{}, false
	}
	if !owned {
		notFound()
		return storage.SMSMessage{}, false
	}
	if errors.Is(err, sql.ErrNoRows) || err == nil && message.AccountSID != account {
		notFound()
		return storage.SMSMessage{}, false
	}
	if err != nil {
		httpError(w, http.StatusInternalServerError, "unable to read message")
		return storage.SMSMessage{}, false
	}
	return message, true
}

// FetchMessage returns one captured message through the Twilio-compatible API.
func FetchMessage(w http.ResponseWriter, r *http.Request) {
	message, ok := readCapturedSMS(w, r)
	if !ok {
		return
	}
	account := mux.Vars(r)["AccountSid"]
	response := capturedMessageResponse(message, account, time.Now())
	w.Header().Set("X-MIM-DevLab-Simulation", "true")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

func capturedMessageResponse(message storage.SMSMessage, account string, now time.Time) twilioMessageResponse {
	step, updated := simulatedState(message, now)
	var sentAt *string
	if sent, ok := simulatedSentTime(message, step.Status); ok {
		formatted := sent.UTC().Format(time.RFC1123Z)
		sentAt = &formatted
	}
	var errorCode, errorMessage any
	if step.ErrorCode != 0 {
		errorCode = step.ErrorCode
	}
	if step.ErrorMsg != "" {
		errorMessage = step.ErrorMsg
	}
	direction := "outbound-api"
	if message.Direction == "inbound" {
		direction = "inbound"
	}
	segments := smsResponseSegments(message, sentAt != nil)
	return twilioMessageResponse{
		SID: message.ID, AccountSID: account, From: optionalSMSSender(message.From), MessagingServiceSID: message.MessagingServiceSID,
		To: message.To, Body: message.Body, NumMedia: strconv.Itoa(len(message.MediaURLs)),
		Status: step.Status, Direction: direction, NumSegments: segments,
		ErrorCode: errorCode, ErrorMessage: errorMessage,
		DateCreated: message.Created.UTC().Format(time.RFC1123Z), DateUpdated: updated.UTC().Format(time.RFC1123Z), DateSent: sentAt,
		APIVersion: apiVersion, URI: fmt.Sprintf("/%s/Accounts/%s/Messages/%s.json", apiVersion, account, message.ID),
	}
}

// simulatedSentTime is shared by the response and its date filter.
func simulatedSentTime(message storage.SMSMessage, status string) (time.Time, bool) {
	if message.Direction == "inbound" || (status != "sent" && status != "delivered" && status != "undelivered") {
		return time.Time{}, false
	}
	if message.Queue != nil {
		if message.Queue.State != "handed_off" || message.Queue.ResolvedAt == nil {
			return time.Time{}, false
		}
		return *message.Queue.ResolvedAt, true
	}
	sent := message.Created
	if message.ScheduledAt > 0 {
		if message.ReleasedAt == 0 {
			return time.Time{}, false
		}
		sent = time.UnixMilli(message.ReleasedAt)
	}
	if delay := config.TwilioCallbackDelay; delay > 0 {
		sent = sent.Add(delay)
		if message.ScheduledAt == 0 && message.From == "" && message.MessagingServiceSID != "" {
			sent = sent.Add(delay)
		}
	}
	return sent, true
}

// CapturedSMSSegmentCount retains the estimate when the captured body is cleared.
func CapturedSMSSegmentCount(message storage.SMSMessage) int {
	if message.OriginalSegments > 0 {
		return message.OriginalSegments
	}
	if message.ForcedMMS {
		return 1 // Local simulation only; no carrier billing is calculated.
	}
	return smsSegmentCount(message.Body, len(message.MediaURLs))
}

func smsResponseSegments(message storage.SMSMessage, simulatedSent bool) string {
	if !simulatedSent && (message.Queue != nil || message.QueueOptions != nil && message.QueueOptions.ValiditySeconds > 0) {
		return "0"
	}
	if message.ScheduledAt > 0 && !simulatedSent {
		return "0"
	}
	// A sender-less service capture has no estimate until the simulated send.
	if message.Direction != "inbound" && message.From == "" && message.MessagingServiceSID != "" && !simulatedSent {
		return "0"
	}
	return strconv.Itoa(CapturedSMSSegmentCount(message))
}

func smsSegmentCount(body string, mediaCount int) int {
	if mediaCount != 0 {
		return 1 // Media segmentation and pricing are not simulated.
	}
	return simulatedSMSSegments(body)
}

// simulatedState is a time-based scenario, independent of callback delivery.
func simulatedState(message storage.SMSMessage, now time.Time) (statusStep, time.Time) {
	if message.Direction == "inbound" {
		return statusStep{Status: "received"}, message.Created
	}
	start := message.Created
	if message.ScheduledAt > 0 {
		if message.CanceledAt > 0 {
			return statusStep{Status: "canceled"}, time.UnixMilli(message.CanceledAt)
		}
		if message.StoppedAt > 0 {
			return statusStep{Status: "failed", ErrorMsg: "Scheduled simulation stopped because its authorization is no longer active"}, time.UnixMilli(message.StoppedAt)
		}
		if message.ReleasedAt == 0 {
			return statusStep{Status: "scheduled"}, message.Created
		}
		start = time.UnixMilli(message.ReleasedAt)
	}
	if message.Queue != nil {
		switch message.Queue.State {
		case "queued":
			return statusStep{Status: "queued"}, *message.Queue.EnteredAt
		case "expired":
			return statusStep{Status: "failed", ErrorCode: 30036, ErrorMsg: "Message expired in the simulated outgoing queue"}, *message.Queue.ResolvedAt
		case "handed_off":
			start = *message.Queue.ResolvedAt
			steps := progressionFor(message.To)
			index := int64(1)
			delay := config.TwilioCallbackDelay
			if delay > 0 && now.After(start) {
				index += int64(now.Sub(start) / delay)
			}
			if delay <= 0 || index >= int64(len(steps)) {
				index = int64(len(steps) - 1)
			}
			updated := start
			if delay > 0 {
				updated = start.Add(time.Duration(index-1) * delay)
			}
			return steps[index], updated
		}
	}
	steps := progressionFor(message.To)
	delay := config.TwilioCallbackDelay
	if delay <= 0 {
		return steps[len(steps)-1], start
	}
	elapsed := now.Sub(start)
	if elapsed < 0 {
		elapsed = 0
	}
	updated := start
	if message.ScheduledAt == 0 && message.From == "" && message.MessagingServiceSID != "" {
		if elapsed < delay {
			return statusStep{Status: "accepted"}, updated
		}
		elapsed -= delay
		updated = updated.Add(delay)
	}
	index := int64(elapsed / delay)
	if index >= int64(len(steps)) {
		index = int64(len(steps) - 1)
	}
	for i := int64(0); i < index; i++ {
		updated = updated.Add(delay)
	}
	return steps[index], updated
}
