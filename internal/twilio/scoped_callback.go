package twilio

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/callbackpolicy"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/receiverpolicy"
	"github.com/coreydaley/messagepit/internal/storage"
	"golang.org/x/time/rate"
)

var (
	errCallbackDenied   = errors.New("callback destination not permitted")
	errCallbackBusy     = errors.New("callback service unavailable")
	errCallbackStorage  = errors.New("callback authorization storage unavailable")
	errCallbackLease    = errors.New("callback lease lost")
	scopedCallbackSlots = make(chan struct{}, storage.MaxSMSCallbackJobs)
	scopedCallbackRate  = rate.NewLimiter(20, 20)
)

type scopedCallbackReservation struct {
	active bool
}

// Reserve before storing so an explicitly requested callback is not silently dropped under load.
func reserveScopedCallback(environmentID, callbackURL, accountSID, from, to string) (*scopedCallbackReservation, error) {
	path := config.ScopedCallbackPolicyFile
	if path == "" || callbackURL == "" {
		return nil, nil
	}
	policy, err := callbackpolicy.Load(path)
	if err != nil {
		return nil, errCallbackBusy
	}
	return reserveCallbackForPolicy(policy, environmentID, callbackURL, accountSID, from, to)
}

func reserveCallbackForPolicy(policy callbackpolicy.Policy, environmentID, callbackURL, accountSID, from, to string) (*scopedCallbackReservation, error) {
	if len(accountSID) > 256 || len(from) > 256 || len(to) > 256 || len(callbackURL) > 2048 {
		return nil, errCallbackDenied
	}
	if _, ok := policy.Destination(environmentID, callbackURL); !ok {
		return nil, errCallbackDenied
	}
	select {
	case scopedCallbackSlots <- struct{}{}:
		return &scopedCallbackReservation{active: true}, nil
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

func (reservation *scopedCallbackReservation) start(id string) {
	reservation.active = false
	if !storage.RunCallbackTask(func(ctx context.Context) {
		defer func() { <-scopedCallbackSlots }()
		job, err := storage.ClaimSMSCallbackJob(ctx, id, time.Now())
		if err != nil {
			if ctx.Err() == nil {
				logger.Log().Warn("[twilio-callback] unable to claim scoped callback")
			}
			return
		}
		if job != nil {
			deliverScopedCallback(ctx, job)
		}
	}) {
		<-scopedCallbackSlots
	}
}

// StartScopedCallbackWorker resumes pending work after the database opens.
func StartScopedCallbackWorker() {
	if config.WorkspaceEnabled() {
		storage.StartSMSCallbackRecoveryWorker(scopedCallbackRecovery)
	}
}

func scopedCallbackRecovery(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
	dispatch:
		for i := 0; i < cap(scopedCallbackSlots); i++ {
			select {
			case scopedCallbackSlots <- struct{}{}:
			default:
				break dispatch
			}
			job, err := storage.ClaimSMSCallbackJob(ctx, "", time.Now())
			if err != nil || job == nil {
				<-scopedCallbackSlots
				if err != nil && ctx.Err() == nil {
					logger.Log().Warn("[twilio-callback] unable to recover scoped callbacks")
				}
				break
			}
			if !storage.RunCallbackTask(func(ctx context.Context) {
				defer func() { <-scopedCallbackSlots }()
				deliverScopedCallback(ctx, job)
			}) {
				releaseCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				_ = storage.ReleaseSMSCallbackLease(releaseCtx, job, time.Now())
				cancel()
				<-scopedCallbackSlots
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Recheck the policy, capture and service token before every outbound attempt.
func authorizeScopedCallback(ctx context.Context, job *storage.ClaimedSMSCallbackJob) (callbackpolicy.Destination, error) {
	incoming := len(job.Events) == 1 && job.Events[0].Status == "received"
	var policy callbackpolicy.Policy
	var err error
	if incoming {
		var present bool
		policy, present, err = receiverpolicy.Load(ctx, storage.IncomingSMSPolicy, config.ScopedInboundSMSPolicyFile, job.EnvironmentID)
		if err != nil && config.ScopedInboundSMSPolicyFile == "" {
			return callbackpolicy.Destination{}, errCallbackStorage
		}
		if !present {
			return callbackpolicy.Destination{}, errCallbackDenied
		}
	} else {
		policy, err = callbackpolicy.Load(config.ScopedCallbackPolicyFile)
	}
	if err != nil {
		return callbackpolicy.Destination{}, errCallbackDenied
	}
	destination, ok := policy.Destination(job.EnvironmentID, job.CallbackURL)
	if !ok {
		return callbackpolicy.Destination{}, errCallbackDenied
	}
	if _, err := storage.GetProjectEnvironment(ctx, job.EnvironmentID); err != nil {
		if errors.Is(err, storage.ErrEnvironmentNotFound) {
			return callbackpolicy.Destination{}, errCallbackDenied
		}
		return callbackpolicy.Destination{}, errCallbackStorage
	}
	if job.TokenID == "" {
		if incoming && ((job.Events[0].Origin == storage.SMSCallbackOriginOpen && !config.OpenWorkspace) || (job.Events[0].Origin == storage.SMSCallbackOriginLocal && !config.LocalAuth)) {
			return callbackpolicy.Destination{}, errCallbackDenied
		}
		if !incoming && !config.OpenWorkspace {
			return callbackpolicy.Destination{}, errCallbackDenied
		}
	} else {
		if !config.SharedAuthEnabled() {
			return callbackpolicy.Destination{}, errCallbackDenied
		}
		token, err := storage.ActiveServiceToken(ctx, job.TokenID)
		if err != nil {
			if errors.Is(err, storage.ErrInvalidToken) {
				return callbackpolicy.Destination{}, errCallbackDenied
			}
			return callbackpolicy.Destination{}, errCallbackStorage
		}
		if token.EnvironmentID != job.EnvironmentID || !token.Role.Allows(access.WriteMessages) {
			return callbackpolicy.Destination{}, errCallbackDenied
		}
	}
	owned, err := storage.RecordInEnvironment(ctx, "sms", job.RecordID, job.EnvironmentID)
	if err != nil {
		return callbackpolicy.Destination{}, errCallbackStorage
	}
	if !owned {
		return callbackpolicy.Destination{}, errCallbackDenied
	}
	message, err := storage.GetSMSContext(ctx, job.RecordID)
	if err != nil {
		return callbackpolicy.Destination{}, errCallbackStorage
	}
	if incoming != (message.Direction == "inbound") {
		return callbackpolicy.Destination{}, errCallbackDenied
	}
	active, err := storage.SMSCallbackLeaseActive(ctx, job, time.Now())
	if err != nil {
		return callbackpolicy.Destination{}, errCallbackStorage
	}
	if !active {
		return callbackpolicy.Destination{}, errCallbackLease
	}
	return destination, nil
}

func deliverScopedCallback(ctx context.Context, job *storage.ClaimedSMSCallbackJob) {
	retryAt := time.Now()
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := storage.ReleaseSMSCallbackLease(releaseCtx, job, retryAt); err != nil {
			logger.Log().Warn("[twilio-callback] unable to release scoped callback")
		}
	}()
	report, err := storage.ReadSMSCallbackReport(ctx, job.EnvironmentID, job.RecordID)
	if err != nil || report == nil || (report.State != storage.CallbackPending && report.State != storage.CallbackRunning) {
		retryAt = time.Now().Add(5 * time.Second)
		return
	}
	if err := storage.MarkSMSCallbackRunning(ctx, job); err != nil {
		retryAt = time.Now().Add(5 * time.Second)
		return
	}
	for ctx.Err() == nil {
		if err := storage.RenewSMSCallbackLease(ctx, job, time.Now()); err != nil {
			return
		}
		for delay := time.Until(job.NextAt); delay > 0; delay = time.Until(job.NextAt) {
			timer := time.NewTimer(min(delay, 5*time.Second))
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			if err := storage.RenewSMSCallbackLease(ctx, job, time.Now()); err != nil {
				return
			}
		}
		event := job.Events[job.Step]
		result := postScopedCallback(ctx, job, event)
		if ctx.Err() != nil {
			return
		}
		if result.deferAttempt {
			retryAt = time.Now().Add(5 * time.Second)
			logger.Log().Warn("[twilio-callback] callback authorization is temporarily unavailable")
			return
		}
		if result.leaseLost {
			return
		}
		attempt := storage.SMSCallbackAttempt{Status: event.Status, Attempt: job.Attempt + 1, Outcome: result.outcome, HTTPStatus: result.httpStatus}
		finished, err := storage.RecordSMSCallbackAttempt(ctx, job, attempt, result.retry, time.Now())
		if err != nil {
			retryAt = time.Now().Add(5 * time.Second)
			logger.Log().Warn("[twilio-callback] unable to record scoped callback progress")
			return
		}
		if finished {
			if result.outcome != storage.CallbackAccepted {
				logger.Log().Warnf("[twilio-callback] scoped %s delivery did not complete", event.Status)
			}
			return
		}
	}
}

type callbackResult struct {
	outcome      storage.CallbackOutcome
	httpStatus   int
	retry        bool
	deferAttempt bool
	leaseLost    bool
}

func postScopedCallback(parent context.Context, job *storage.ClaimedSMSCallbackJob, event storage.SMSCallbackEvent) callbackResult {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	if err := scopedCallbackRate.Wait(ctx); err != nil {
		return callbackResult{outcome: storage.CallbackTimeout, retry: true}
	}
	if _, err := authorizeScopedCallback(ctx, job); errors.Is(err, errCallbackLease) {
		return callbackResult{leaseLost: true}
	} else if errors.Is(err, errCallbackStorage) {
		return callbackResult{deferAttempt: true}
	} else if err != nil {
		return callbackResult{outcome: storage.CallbackBlocked}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, job.CallbackURL, strings.NewReader(event.Body))
	if err != nil {
		return callbackResult{outcome: storage.CallbackNetworkError}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "TwilioProxy/1.1")
	req.Header.Set("X-MIM-DevLab-Simulation", "true")
	if event.Signature != "" {
		req.Header.Set("X-Twilio-Signature", event.Signature)
	}
	transport := callbackpolicy.Transport(func(ctx context.Context) (callbackpolicy.Destination, error) {
		return authorizeScopedCallback(ctx, job)
	})
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(req)
	if err != nil {
		if errors.Is(err, errCallbackLease) {
			return callbackResult{leaseLost: true}
		}
		if errors.Is(err, errCallbackStorage) {
			return callbackResult{deferAttempt: true}
		}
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
