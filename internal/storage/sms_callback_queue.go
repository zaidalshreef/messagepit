package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/scopedevents"
)

const MaxSMSCallbackJobs = 16

// MaxIncomingSMSCallbackBytes bounds the form stored and sent for an incoming simulation.
const MaxIncomingSMSCallbackBytes = 24576

const smsCallbackLeaseDuration = 30 * time.Second

const (
	CallbackOriginOpen    = "open"
	CallbackOriginLocal   = "local"
	CallbackOriginService = "service"

	SMSCallbackOriginOpen    = CallbackOriginOpen
	SMSCallbackOriginLocal   = CallbackOriginLocal
	SMSCallbackOriginService = CallbackOriginService
)

var (
	ErrSMSCallbackQueueFull  = errors.New("SMS callback queue is full")
	ErrSMSCallbackInProgress = errors.New("SMS callback is already in progress")
	ErrInvalidSMSCallbackJob = errors.New("invalid SMS callback job")
	ErrSMSCallbackLeaseLost  = errors.New("SMS callback lease lost")
)

// SMSCallbackEvent is the immutable form and signature for one callback.
type SMSCallbackEvent struct {
	Status    string `json:"status"`
	Body      string `json:"body"`
	Signature string `json:"signature"`
	// Origin records the workspace authority for a manually simulated event.
	Origin string `json:"origin,omitempty"`
}

// SMSCallbackJob contains private delivery data and is never an API response.
type SMSCallbackJob struct {
	RecordID      string
	EnvironmentID string
	TokenID       string
	CallbackURL   string
	Events        []SMSCallbackEvent
	Delay         time.Duration
}

// ClaimedSMSCallbackJob is private worker state for one leased sequence.
type ClaimedSMSCallbackJob struct {
	SMSCallbackJob
	Step       int
	Attempt    int
	NextAt     time.Time
	LeaseToken string
}

func validSMSCallbackJob(job SMSCallbackJob) bool {
	return validSMSCallbackJobForMode(job, false)
}

// Older queued callbacks lack this optional field; if present it must match the capture.
func smsCallbackServiceMatches(events []SMSCallbackEvent, service string) bool {
	for _, event := range events {
		params, err := url.ParseQuery(event.Body)
		if err != nil {
			return false
		}
		if values, present := params["MessagingServiceSid"]; present && (len(values) != 1 || values[0] == "" || values[0] != service) {
			return false
		}
	}
	return true
}

// The requested MMS mode is included only in simulated delivery events.
func smsCallbackMMSMatches(events []SMSCallbackEvent, forced bool) bool {
	for _, event := range events {
		params, err := url.ParseQuery(event.Body)
		if err != nil {
			return false
		}
		value, present := params["SentAs"]
		if forced && event.Status == "delivered" {
			if !present || len(value) != 1 || value[0] != "MMS" {
				return false
			}
		} else if present {
			return false
		}
	}
	return true
}

func validSMSCallbackJobForMode(job SMSCallbackJob, allowStandalone bool) bool {
	if job.RecordID == "" || (job.EnvironmentID == "" && (!allowStandalone || job.TokenID != "")) || job.CallbackURL == "" || len(job.CallbackURL) > 2048 ||
		len(job.Events) == 0 || len(job.Events) > 3 || job.Delay < 0 || (!allowStandalone && job.Delay > 10*time.Second) {
		return false
	}
	if len(job.Events) == 1 && job.Events[0].Status == "received" {
		return validIncomingSMSCallback(job, job.Events[0])
	}
	origin := job.Events[0].Origin
	switch origin {
	case "": // Original outgoing callbacks use the captured service credential.
	case SMSCallbackOriginOpen, SMSCallbackOriginLocal:
		if job.TokenID != "" {
			return false
		}
	case SMSCallbackOriginService:
		if job.TokenID == "" {
			return false
		}
	default:
		return false
	}
	for _, event := range job.Events {
		if event.Origin != origin {
			return false
		}
		switch event.Status {
		case "queued", "sent", "delivered", "failed", "undelivered":
		case "canceled":
			if len(job.Events) != 1 {
				return false
			}
		default:
			return false
		}
		if len(event.Body) == 0 || len(event.Body) > 4096 || len(event.Signature) > 128 || (origin == "" && job.TokenID != "" && event.Signature == "") {
			return false
		}
		params, err := url.ParseQuery(event.Body)
		if err != nil {
			return false
		}
		for key, values := range params {
			switch key {
			case "MessageSid", "SmsSid", "MessageStatus", "SmsStatus", "To", "From", "AccountSid", "ApiVersion", "MessagingServiceSid", "SentAs", "RawDlrDoneDate", "ErrorCode", "ErrorMessage":
			default:
				return false
			}
			if len(values) != 1 {
				return false
			}
		}
		for _, key := range []string{"MessageSid", "SmsSid", "MessageStatus", "SmsStatus", "To", "From", "AccountSid", "ApiVersion"} {
			if len(params[key]) != 1 {
				return false
			}
		}
		if params.Get("MessageSid") != job.RecordID || params.Get("SmsSid") != job.RecordID || params.Get("MessageStatus") != event.Status || params.Get("SmsStatus") != event.Status || params.Get("ApiVersion") != "2010-04-01" {
			return false
		}
		if values, present := params["MessagingServiceSid"]; present && values[0] == "" {
			return false
		}
		if values, present := params["SentAs"]; present && (event.Status != "delivered" || values[0] != "MMS") {
			return false
		}
		if values, present := params["RawDlrDoneDate"]; present && ((event.Status != "delivered" && event.Status != "undelivered") || !validSMSReceiptDate(values[0])) {
			return false
		}
		if event.Signature != "" {
			signature, err := base64.StdEncoding.Strict().DecodeString(event.Signature)
			if err != nil || len(signature) != 20 { // HMAC-SHA1 is the callback protocol's signature format.
				return false
			}
		}
	}
	return true
}

func validSMSReceiptDate(value string) bool {
	if len(value) != 10 {
		return false
	}
	for _, c := range value {
		if c < '0' || c > '9' {
			return false
		}
	}
	parsed, err := time.Parse("0601021504", value)
	return err == nil && parsed.Format("0601021504") == value
}

func validIncomingSMSCallback(job SMSCallbackJob, event SMSCallbackEvent) bool {
	switch event.Origin {
	case SMSCallbackOriginOpen, SMSCallbackOriginLocal:
		if job.TokenID != "" {
			return false
		}
	case SMSCallbackOriginService:
		if job.TokenID == "" {
			return false
		}
	default:
		return false
	}
	if len(event.Body) == 0 || len(event.Body) > MaxIncomingSMSCallbackBytes || len(event.Signature) > 128 {
		return false
	}
	params, err := url.ParseQuery(event.Body)
	if err != nil {
		return false
	}
	for _, key := range []string{"MessageSid", "SmsSid", "SmsMessageSid", "SmsStatus", "AccountSid", "From", "To", "Body", "NumMedia", "NumSegments"} {
		if len(params[key]) != 1 {
			return false
		}
	}
	if params.Get("MessageSid") != job.RecordID || params.Get("SmsSid") != job.RecordID || params.Get("SmsMessageSid") != job.RecordID || params.Get("SmsStatus") != "received" {
		return false
	}
	count, err := strconv.Atoi(params.Get("NumMedia"))
	if err != nil || count < 0 || count > MaxSMSMediaURLs || strconv.Itoa(count) != params.Get("NumMedia") || len(params) != 10+count*2 {
		return false
	}
	mediaURLs := make([]string, 0, count)
	for i := 0; i < count; i++ {
		index := strconv.Itoa(i)
		urlValues, typeValues := params["MediaUrl"+index], params["MediaContentType"+index]
		if len(urlValues) != 1 || len(typeValues) != 1 || !ValidSMSMediaContentType(typeValues[0]) {
			return false
		}
		mediaURLs = append(mediaURLs, urlValues[0])
	}
	if ValidateSMSMediaURLs(mediaURLs) != nil {
		return false
	}
	for _, key := range []string{"AccountSid", "From", "To"} {
		value := params.Get(key)
		if value == "" || len(value) > 256 || !utf8.ValidString(value) || strings.TrimSpace(value) != value || strings.ContainsFunc(value, unicode.IsControl) {
			return false
		}
	}
	body := params.Get("Body")
	if (count == 0 && strings.TrimSpace(body) == "") || !utf8.ValidString(body) || utf8.RuneCountInString(body) > 1600 || strings.ContainsFunc(body, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' && r != '\f'
	}) {
		return false
	}
	segments, err := strconv.Atoi(params.Get("NumSegments"))
	if err != nil || segments < 1 || segments > 100 || strconv.Itoa(segments) != params.Get("NumSegments") {
		return false
	}
	if event.Signature != "" {
		signature, err := base64.StdEncoding.Strict().DecodeString(event.Signature)
		if err != nil || len(signature) != 20 {
			return false
		}
	}
	return true
}

func insertSMSCallbackJob(ctx context.Context, execer recordExecer, job SMSCallbackJob, created time.Time) error {
	if !validSMSCallbackJob(job) {
		return ErrInvalidSMSCallbackJob
	}
	encoded, err := json.Marshal(job.Events)
	if err != nil || len(encoded) > 32768 {
		return ErrInvalidSMSCallbackJob
	}
	query := fmt.Sprintf(`INSERT INTO %s (RecordID, EnvironmentID, TokenID, CallbackURL, Events, Step, Attempt, DelayMS, NextAt)
		SELECT ?, ?, ?, ?, ?, 0, 0, ?, ? WHERE (SELECT COUNT(*) FROM %s) < ?`, tenant("sms_callback_jobs"), tenant("sms_callback_jobs"))
	result, err := execer.ExecContext(ctx, query, job.RecordID, job.EnvironmentID, job.TokenID, job.CallbackURL, string(encoded), job.Delay.Milliseconds(), created.UnixMilli(), MaxSMSCallbackJobs)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrSMSCallbackQueueFull
	}
	return nil
}

// ClaimSMSCallbackJob leases a ready job; an empty ID chooses the next one.
// A lease can be recovered after a worker dies, so receiver delivery is at least once.
func ClaimSMSCallbackJob(ctx context.Context, id string, now time.Time) (*ClaimedSMSCallbackJob, error) {
	if id == "" {
		query := fmt.Sprintf(`SELECT RecordID FROM %s WHERE NextAt <= ? AND LeaseUntil <= ? ORDER BY NextAt, RecordID LIMIT 1`, tenant("sms_callback_jobs"))
		if err := db.QueryRowContext(ctx, query, now.UnixMilli(), now.UnixMilli()).Scan(&id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, nil
			}
			return nil, err
		}
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, err
	}
	lease := hex.EncodeToString(random[:])
	query := fmt.Sprintf(`UPDATE %s SET LeaseToken = ?, LeaseUntil = ? WHERE RecordID = ? AND NextAt <= ? AND LeaseUntil <= ?`, tenant("sms_callback_jobs"))
	result, err := db.ExecContext(ctx, query, lease, now.Add(smsCallbackLeaseDuration).UnixMilli(), id, now.UnixMilli(), now.UnixMilli())
	if err != nil {
		return nil, err
	}
	count, err := result.RowsAffected()
	if err != nil || count == 0 {
		return nil, err
	}
	var job ClaimedSMSCallbackJob
	var encoded string
	var delay, next int64
	query = fmt.Sprintf(`SELECT RecordID, EnvironmentID, TokenID, CallbackURL, Events, Step, Attempt, DelayMS, NextAt FROM %s WHERE RecordID = ? AND LeaseToken = ?`, tenant("sms_callback_jobs"))
	err = db.QueryRowContext(ctx, query, id, lease).Scan(&job.RecordID, &job.EnvironmentID, &job.TokenID, &job.CallbackURL, &encoded, &job.Step, &job.Attempt, &delay, &next)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	job.Delay, job.NextAt, job.LeaseToken = time.Duration(delay)*time.Millisecond, time.UnixMilli(next), lease
	if len(encoded) > 32768 || json.Unmarshal([]byte(encoded), &job.Events) != nil || !validSMSCallbackJob(job.SMSCallbackJob) || job.Step < 0 || job.Step >= len(job.Events) || job.Attempt < 0 || job.Attempt > 1 {
		return nil, ErrInvalidSMSCallbackJob
	}
	return &job, nil
}

// RenewSMSCallbackLease keeps a live sequence from being claimed by another worker.
func RenewSMSCallbackLease(ctx context.Context, job *ClaimedSMSCallbackJob, now time.Time) error {
	query := fmt.Sprintf(`UPDATE %s SET LeaseUntil = ? WHERE RecordID = ? AND LeaseToken = ?`, tenant("sms_callback_jobs"))
	result, err := db.ExecContext(ctx, query, now.Add(smsCallbackLeaseDuration).UnixMilli(), job.RecordID, job.LeaseToken)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrSMSCallbackLeaseLost
	}
	return nil
}

// SMSCallbackLeaseActive verifies ownership immediately before a network attempt.
func SMSCallbackLeaseActive(ctx context.Context, job *ClaimedSMSCallbackJob, now time.Time) (bool, error) {
	query := fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s WHERE RecordID = ? AND EnvironmentID = ? AND LeaseToken = ? AND LeaseUntil > ? AND Step = ? AND Attempt = ?)`, tenant("sms_callback_jobs"))
	var active bool
	err := db.QueryRowContext(ctx, query, job.RecordID, job.EnvironmentID, job.LeaseToken, now.UnixMilli(), job.Step, job.Attempt).Scan(&active)
	return active, err
}

// ReleaseSMSCallbackLease makes unfinished work available after retryAt.
func ReleaseSMSCallbackLease(ctx context.Context, job *ClaimedSMSCallbackJob, retryAt time.Time) error {
	query := fmt.Sprintf(`UPDATE %s SET LeaseToken = '', LeaseUntil = 0, NextAt = MAX(NextAt, ?) WHERE RecordID = ? AND LeaseToken = ?`, tenant("sms_callback_jobs"))
	_, err := db.ExecContext(ctx, query, retryAt.UnixMilli(), job.RecordID, job.LeaseToken)
	return err
}

// MarkSMSCallbackRunning updates the report only while this worker owns the job.
func MarkSMSCallbackRunning(ctx context.Context, job *ClaimedSMSCallbackJob) error {
	query := fmt.Sprintf(`UPDATE %s SET State = ?, Updated = ? WHERE RecordID = ? AND EnvironmentID = ? AND State IN (?, ?) AND EXISTS (SELECT 1 FROM %s j WHERE j.RecordID = ? AND j.EnvironmentID = ? AND j.LeaseToken = ?)`, tenant("sms_callback_reports"), tenant("sms_callback_jobs"))
	result, err := db.ExecContext(ctx, query, CallbackRunning, time.Now().UnixMilli(), job.RecordID, job.EnvironmentID, CallbackPending, CallbackRunning, job.RecordID, job.EnvironmentID, job.LeaseToken)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrSMSCallbackLeaseLost
	}
	scopedevents.Notify(job.EnvironmentID)
	return nil
}

// RecordSMSCallbackAttempt atomically advances the job and its content-free report.
func RecordSMSCallbackAttempt(ctx context.Context, job *ClaimedSMSCallbackJob, attempt SMSCallbackAttempt, retry bool, now time.Time) (bool, error) {
	if job == nil || job.Step < 0 || job.Step >= len(job.Events) || attempt.Status != job.Events[job.Step].Status || attempt.Attempt != job.Attempt+1 {
		return false, ErrInvalidSMSCallbackJob
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	var storedStep, storedAttempt int
	query := fmt.Sprintf(`SELECT Step, Attempt FROM %s WHERE RecordID = ? AND EnvironmentID = ? AND LeaseToken = ?`, tenant("sms_callback_jobs"))
	err = tx.QueryRowContext(ctx, query, job.RecordID, job.EnvironmentID, job.LeaseToken).Scan(&storedStep, &storedAttempt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrSMSCallbackLeaseLost
	}
	if err != nil {
		return false, err
	}
	if storedStep != job.Step || storedAttempt != job.Attempt {
		return false, ErrSMSCallbackLeaseLost
	}
	var state CallbackState
	var encoded string
	query = fmt.Sprintf(`SELECT State, Attempts FROM %s WHERE RecordID = ? AND EnvironmentID = ?`, tenant("sms_callback_reports"))
	if err := tx.QueryRowContext(ctx, query, job.RecordID, job.EnvironmentID).Scan(&state, &encoded); err != nil {
		return false, err
	}
	var attempts []SMSCallbackAttempt
	if json.Unmarshal([]byte(encoded), &attempts) != nil || attempts == nil || !validSMSCallbackReport(state, attempts) {
		return false, ErrInvalidSMSCallbackJob
	}
	attempts = append(attempts, attempt)
	nextStep, nextAttempt := job.Step, job.Attempt
	nextAt := now
	state = CallbackRunning
	finished := false
	switch {
	case attempt.Outcome == CallbackBlocked:
		state, finished = CallbackStopped, true
	case attempt.Outcome == CallbackAccepted && job.Step == len(job.Events)-1:
		state, finished = CallbackCompleted, true
	case attempt.Outcome == CallbackAccepted:
		nextStep, nextAttempt, nextAt = job.Step+1, 0, now.Add(job.Delay)
	case !retry || attempt.Attempt >= 2:
		state, finished = CallbackFailed, true
	default:
		nextAttempt, nextAt = job.Attempt+1, now.Add(150*time.Millisecond)
	}
	if !validSMSCallbackReport(state, attempts) {
		return false, ErrInvalidSMSCallbackJob
	}
	data, err := json.Marshal(attempts)
	if err != nil {
		return false, err
	}
	query = fmt.Sprintf(`UPDATE %s SET State = ?, Attempts = ?, Updated = ? WHERE RecordID = ? AND EnvironmentID = ?`, tenant("sms_callback_reports"))
	result, err := tx.ExecContext(ctx, query, state, string(data), now.UnixMilli(), job.RecordID, job.EnvironmentID)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if count != 1 {
		return false, ErrSMSCallbackLeaseLost
	}
	if finished {
		query = fmt.Sprintf(`DELETE FROM %s WHERE RecordID = ? AND EnvironmentID = ? AND LeaseToken = ?`, tenant("sms_callback_jobs"))
		result, err = tx.ExecContext(ctx, query, job.RecordID, job.EnvironmentID, job.LeaseToken)
	} else {
		query = fmt.Sprintf(`UPDATE %s SET Step = ?, Attempt = ?, NextAt = ? WHERE RecordID = ? AND EnvironmentID = ? AND LeaseToken = ?`, tenant("sms_callback_jobs"))
		result, err = tx.ExecContext(ctx, query, nextStep, nextAttempt, nextAt.UnixMilli(), job.RecordID, job.EnvironmentID, job.LeaseToken)
	}
	if err != nil {
		return false, err
	}
	count, err = result.RowsAffected()
	if err != nil {
		return false, err
	}
	if count != 1 {
		return false, ErrSMSCallbackLeaseLost
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	job.Step, job.Attempt, job.NextAt = nextStep, nextAttempt, nextAt
	scopedevents.Notify(job.EnvironmentID)
	return finished, nil
}
