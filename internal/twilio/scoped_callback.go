package twilio

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/callbackpolicy"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
	"golang.org/x/time/rate"
)

var (
	errCallbackDenied   = errors.New("callback destination not permitted")
	errCallbackBusy     = errors.New("callback service unavailable")
	scopedCallbackSlots = make(chan struct{}, 16)
	scopedCallbackRate  = rate.NewLimiter(20, 20)
)

type scopedCallbackReservation struct {
	active     bool
	policyPath string
}

// Reserve before storing so an explicitly requested callback is not silently dropped under load.
func reserveScopedCallback(environmentID, callbackURL, accountSID, from, to string) (*scopedCallbackReservation, error) {
	path := config.ScopedCallbackPolicyFile
	if path == "" || callbackURL == "" {
		return nil, nil
	}
	if len(accountSID) > 256 || len(from) > 256 || len(to) > 256 || len(callbackURL) > 2048 {
		return nil, errCallbackDenied
	}
	policy, err := callbackpolicy.Load(path)
	if err != nil {
		return nil, errCallbackBusy
	}
	if _, ok := policy.Destination(environmentID, callbackURL); !ok {
		return nil, errCallbackDenied
	}
	select {
	case scopedCallbackSlots <- struct{}{}:
		return &scopedCallbackReservation{active: true, policyPath: path}, nil
	default:
		return nil, errCallbackBusy
	}
}

func (reservation *scopedCallbackReservation) release() {
	if reservation.active {
		reservation.active = false
		<-scopedCallbackSlots
	}
}

func (reservation *scopedCallbackReservation) start(job scopedCallbackJob) {
	reservation.active = false
	job.policyPath = reservation.policyPath
	job.delay = min(config.TwilioCallbackDelay, 10*time.Second)
	go func() {
		defer func() { <-scopedCallbackSlots }()
		job.deliver()
	}()
}

type scopedCallbackJob struct {
	environmentID string
	recordID      string
	tokenID       string
	callbackURL   string
	accountSID    string
	from          string
	to            string
	signingKey    string
	policyPath    string
	openWorkspace bool
	delay         time.Duration
}

// Recheck the policy, capture and service token before every outbound attempt.
func (job scopedCallbackJob) authorize(ctx context.Context) (callbackpolicy.Destination, error) {
	policy, err := callbackpolicy.Load(job.policyPath)
	if err != nil {
		return callbackpolicy.Destination{}, errCallbackDenied
	}
	destination, ok := policy.Destination(job.environmentID, job.callbackURL)
	if !ok {
		return callbackpolicy.Destination{}, errCallbackDenied
	}
	if _, err := storage.GetProjectEnvironment(ctx, job.environmentID); err != nil {
		return callbackpolicy.Destination{}, errCallbackDenied
	}
	if !job.openWorkspace {
		token, err := storage.ActiveServiceToken(ctx, job.tokenID)
		if err != nil || token.EnvironmentID != job.environmentID || !token.Role.Allows(access.WriteMessages) {
			return callbackpolicy.Destination{}, errCallbackDenied
		}
	}
	owned, err := storage.RecordInEnvironment(ctx, "sms", job.recordID, job.environmentID)
	if err != nil || !owned {
		return callbackpolicy.Destination{}, errCallbackDenied
	}
	return destination, nil
}

func (job scopedCallbackJob) deliver() {
	attempts := []storage.SMSCallbackAttempt{}
	if !job.saveReport(storage.CallbackRunning, attempts) {
		return
	}
	steps := progressionFor(job.to)
	for index, step := range steps {
		if index > 0 && job.delay > 0 {
			time.Sleep(job.delay)
		}
		for attempt := 1; attempt <= 2; attempt++ {
			if attempt > 1 {
				time.Sleep(150 * time.Millisecond)
			}
			result := job.post(step)
			attempts = append(attempts, storage.SMSCallbackAttempt{
				Status: step.Status, Attempt: attempt, Outcome: result.outcome, HTTPStatus: result.httpStatus,
			})
			state := storage.CallbackRunning
			switch {
			case result.outcome == storage.CallbackBlocked:
				state = storage.CallbackStopped
			case result.outcome == storage.CallbackAccepted && index == len(steps)-1:
				state = storage.CallbackCompleted
			case result.outcome != storage.CallbackAccepted && (!result.retry || attempt == 2):
				state = storage.CallbackFailed
			}
			if !job.saveReport(state, attempts) {
				return
			}
			if state == storage.CallbackStopped || state == storage.CallbackFailed {
				logger.Log().Warnf("[twilio-callback] scoped %s delivery did not complete", step.Status)
				return
			}
			if result.outcome == storage.CallbackAccepted {
				break
			}
		}
	}
}

func (job scopedCallbackJob) saveReport(state storage.CallbackState, attempts []storage.SMSCallbackAttempt) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := storage.UpdateSMSCallbackReport(ctx, job.environmentID, job.recordID, state, attempts); err != nil {
		logger.Log().Warn("[twilio-callback] unable to record scoped callback progress")
		return false
	}
	return true
}

type callbackResult struct {
	outcome    storage.CallbackOutcome
	httpStatus int
	retry      bool
}

func (job scopedCallbackJob) post(step statusStep) callbackResult {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := scopedCallbackRate.Wait(ctx); err != nil {
		return callbackResult{outcome: storage.CallbackTimeout, retry: true}
	}
	if _, err := job.authorize(ctx); err != nil {
		return callbackResult{outcome: storage.CallbackBlocked}
	}
	params := smsCallbackParams(job.recordID, job.accountSID, job.to, job.from, step)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, job.callbackURL, strings.NewReader(params.Encode()))
	if err != nil {
		return callbackResult{outcome: storage.CallbackNetworkError}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "TwilioProxy/1.1")
	if job.signingKey != "" {
		req.Header.Set("X-Twilio-Signature", smsCallbackSignature(job.callbackURL, params, job.signingKey))
	}
	transport := &http.Transport{
		DisableKeepAlives:      true,
		MaxResponseHeaderBytes: 64 << 10,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			destination, err := job.authorize(ctx)
			if err != nil {
				return nil, err
			}
			return destination.DialContextRechecked(ctx, network, address, job.authorize)
		},
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(req)
	if err != nil {
		if errors.Is(err, errCallbackDenied) {
			return callbackResult{outcome: storage.CallbackBlocked}
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return callbackResult{outcome: storage.CallbackTimeout, retry: true}
		}
		return callbackResult{outcome: storage.CallbackNetworkError, retry: true}
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return callbackResult{outcome: storage.CallbackAccepted, httpStatus: response.StatusCode}
	}
	if response.StatusCode < 100 || response.StatusCode > 599 {
		return callbackResult{outcome: storage.CallbackNetworkError}
	}
	return callbackResult{
		outcome: storage.CallbackHTTPError, httpStatus: response.StatusCode,
		retry: response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500,
	}
}
