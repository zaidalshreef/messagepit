// Package emailcallback delivers simulated email events to approved test receivers.
package emailcallback

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/callbackpolicy"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/storage"
	"golang.org/x/time/rate"
)

var (
	errDenied  = errors.New("email callback is not permitted")
	errStorage = errors.New("email callback authorization unavailable")
	errLease   = errors.New("email callback lease lost")
	slots      = make(chan struct{}, 16)
	rateLimit  = rate.NewLimiter(20, 20)
)

// Start resumes queued work for the current workspace database lifetime.
func Start() {
	if config.WorkspaceEnabled() {
		storage.StartEmailCallbackRecoveryWorker(recoverCallbacks)
	}
}

func recoverCallbacks(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
	dispatch:
		for i := 0; i < cap(slots); i++ {
			select {
			case slots <- struct{}{}:
			default:
				break dispatch
			}
			job, err := storage.ClaimEmailCallbackJob(ctx, time.Now())
			if err != nil || job == nil {
				<-slots
				if err != nil && ctx.Err() == nil {
					logger.Log().Warn("[email-callback] unable to recover scoped callbacks")
				}
				break
			}
			if !storage.RunCallbackTask(func(ctx context.Context) {
				defer func() { <-slots }()
				deliver(ctx, job)
			}) {
				releaseCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				_ = storage.ReleaseEmailCallbackLease(releaseCtx, job, time.Now())
				cancel()
				<-slots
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

func authorize(ctx context.Context, job *storage.EmailCallbackJob) (callbackpolicy.Destination, error) {
	policy, err := callbackpolicy.Load(config.ScopedEmailCallbackPolicyFile)
	if err != nil {
		return callbackpolicy.Destination{}, errDenied
	}
	destination, ok := policy.Destination(job.EnvironmentID, job.CallbackURL)
	if !ok {
		return callbackpolicy.Destination{}, errDenied
	}
	if _, err := storage.GetProjectEnvironment(ctx, job.EnvironmentID); err != nil {
		if errors.Is(err, storage.ErrEnvironmentNotFound) {
			return callbackpolicy.Destination{}, errDenied
		}
		return callbackpolicy.Destination{}, errStorage
	}
	owned, err := storage.RecordInEnvironment(ctx, "email", job.RecordID, job.EnvironmentID)
	if err != nil {
		return callbackpolicy.Destination{}, errStorage
	}
	if !owned {
		return callbackpolicy.Destination{}, errDenied
	}
	if matches, err := storage.EmailCallbackSigningKeyMatches(job.KeyFingerprint); err != nil || !matches {
		return callbackpolicy.Destination{}, errDenied
	}
	active, err := storage.EmailCallbackLeaseActive(ctx, job, time.Now())
	if err != nil {
		return callbackpolicy.Destination{}, errStorage
	}
	if !active {
		return callbackpolicy.Destination{}, errLease
	}
	return destination, nil
}

func deliver(ctx context.Context, job *storage.EmailCallbackJob) {
	retryAt := time.Now()
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := storage.ReleaseEmailCallbackLease(releaseCtx, job, retryAt); err != nil {
			logger.Log().Warn("[email-callback] unable to release scoped callback")
		}
	}()
	if err := storage.MarkEmailCallbackRunning(ctx, job); err != nil {
		retryAt = time.Now().Add(5 * time.Second)
		return
	}
	for ctx.Err() == nil {
		if err := storage.RenewEmailCallbackLease(ctx, job, time.Now()); err != nil {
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
			if err := storage.RenewEmailCallbackLease(ctx, job, time.Now()); err != nil {
				return
			}
		}
		event := job.Events[job.Step]
		result := post(ctx, job, event)
		if ctx.Err() != nil {
			return
		}
		if result.deferAttempt {
			retryAt = time.Now().Add(5 * time.Second)
			return
		}
		if result.leaseLost {
			return
		}
		attempt := storage.EmailCallbackAttempt{Event: event.Name, Attempt: job.Attempt + 1, Outcome: result.outcome, HTTPStatus: result.httpStatus}
		finished, err := storage.RecordEmailCallbackAttempt(ctx, job, attempt, result.retry, time.Now())
		if err != nil {
			retryAt = time.Now().Add(5 * time.Second)
			logger.Log().Warn("[email-callback] unable to record scoped callback progress")
			return
		}
		if finished {
			return
		}
	}
}

type result struct {
	outcome                        storage.CallbackOutcome
	httpStatus                     int
	retry, deferAttempt, leaseLost bool
}

func post(parent context.Context, job *storage.EmailCallbackJob, event mailevents.PreparedEvent) result {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	if err := rateLimit.Wait(ctx); err != nil {
		return result{outcome: storage.CallbackTimeout, retry: true}
	}
	if _, err := authorize(ctx, job); errors.Is(err, errLease) {
		return result{leaseLost: true}
	} else if errors.Is(err, errStorage) {
		return result{deferAttempt: true}
	} else if err != nil {
		return result{outcome: storage.CallbackBlocked}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, job.CallbackURL, strings.NewReader(string(event.Body)))
	if err != nil {
		return result{outcome: storage.CallbackNetworkError}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-MIM-DevLab-Simulation", "true")
	if job.KeyFingerprint != "" {
		timestamp := strconv.FormatInt(time.Now().Unix(), 10)
		signature, err := mailevents.Sign(config.EmailWebhookPrivateKey(), event.Body, timestamp)
		if err != nil {
			return result{outcome: storage.CallbackNetworkError}
		}
		req.Header.Set("X-Twilio-Email-Event-Webhook-Signature", signature)
		req.Header.Set("X-Twilio-Email-Event-Webhook-Timestamp", timestamp)
	}
	transport := callbackpolicy.Transport(func(ctx context.Context) (callbackpolicy.Destination, error) { return authorize(ctx, job) })
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		if errors.Is(err, errLease) {
			return result{leaseLost: true}
		}
		if errors.Is(err, errStorage) {
			return result{deferAttempt: true}
		}
		if errors.Is(err, errDenied) {
			return result{outcome: storage.CallbackBlocked}
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return result{outcome: storage.CallbackTimeout, retry: true}
		}
		return result{outcome: storage.CallbackNetworkError, retry: true}
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return result{outcome: storage.CallbackAccepted, httpStatus: response.StatusCode}
	}
	if response.StatusCode < 100 || response.StatusCode > 599 {
		return result{outcome: storage.CallbackNetworkError}
	}
	return result{outcome: storage.CallbackHTTPError, httpStatus: response.StatusCode, retry: response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500}
}
