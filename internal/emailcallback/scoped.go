// Package emailcallback delivers simulated email events to approved test receivers.
package emailcallback

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/callbackpolicy"
	"github.com/coreydaley/messagepit/internal/inboundemail"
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
	incoming := len(job.Events) == 1 && job.Events[0].Name == storage.IncomingEmailEventName
	incomingEvent, valid := storage.ParseIncomingEmailCallback(job)
	if incoming && !valid {
		return callbackpolicy.Destination{}, errDenied
	}
	kind, policyFile := storage.EmailEventPolicy, config.ScopedEmailCallbackPolicyFile
	if incoming {
		kind, policyFile = storage.IncomingEmailPolicy, config.ScopedInboundEmailPolicyFile
	}
	policy, present, err := storage.LoadReceiverPolicy(ctx, kind, policyFile, job.EnvironmentID)
	if err != nil && policyFile == "" {
		return callbackpolicy.Destination{}, errStorage
	}
	if err != nil || !present {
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
	if incoming {
		switch incomingEvent.Origin {
		case storage.CallbackOriginOpen:
			if !config.OpenWorkspace {
				return callbackpolicy.Destination{}, errDenied
			}
		case storage.CallbackOriginLocal:
			if !config.LocalAuth {
				return callbackpolicy.Destination{}, errDenied
			}
		case storage.CallbackOriginService:
			if !config.SharedAuthEnabled() {
				return callbackpolicy.Destination{}, errDenied
			}
			token, err := storage.ActiveServiceToken(ctx, incomingEvent.TokenID)
			if errors.Is(err, storage.ErrInvalidToken) {
				return callbackpolicy.Destination{}, errDenied
			}
			if err != nil {
				return callbackpolicy.Destination{}, errStorage
			}
			if token.EnvironmentID != job.EnvironmentID || !token.Role.Allows(access.WriteMessages) {
				return callbackpolicy.Destination{}, errDenied
			}
		}
	} else if matches, err := storage.EmailCallbackSigningKeyMatches(job.KeyFingerprint); err != nil || !matches {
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
	body := []byte(event.Body)
	if event.Name == storage.IncomingEmailEventName {
		preparation, cancel := context.WithTimeout(parent, 30*time.Second)
		if _, err := authorize(preparation, job); errors.Is(err, errLease) {
			cancel()
			return result{leaseLost: true}
		} else if errors.Is(err, errStorage) {
			cancel()
			return result{deferAttempt: true}
		} else if err != nil {
			cancel()
			return result{outcome: storage.CallbackBlocked}
		}
		metadata, _ := storage.ParseIncomingEmailCallback(job)
		var err error
		var release func()
		body, release, err = buildIncomingPayload(preparation, job.EnvironmentID, job.RecordID, job.Recipient, metadata.EventID, metadata.PayloadVersion)
		cancel()
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return result{outcome: storage.CallbackTimeout, retry: true}
		}
		if errors.Is(err, inboundemail.ErrInvalid) || errors.Is(err, inboundemail.ErrTooLarge) || errors.Is(err, storage.ErrRecordNotFound) {
			return result{outcome: storage.CallbackBlocked}
		}
		if err != nil {
			return result{deferAttempt: true}
		}
		defer release()
		digest := sha256.Sum256(body)
		if hex.EncodeToString(digest[:]) != metadata.Digest {
			return result{outcome: storage.CallbackBlocked}
		}
	}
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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, job.CallbackURL, bytes.NewReader(body))
	if err != nil {
		return result{outcome: storage.CallbackNetworkError}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-MIM-DevLab-Simulation", "true")
	if event.Format == mailevents.FormatObject {
		// The persisted ID remains stable when this job is retried.
		req.Header.Set("X-PM-Webhook-Trace-Id", job.ID)
	}
	if job.KeyFingerprint != "" {
		timestamp := strconv.FormatInt(time.Now().Unix(), 10)
		signature, err := mailevents.Sign(config.EmailWebhookPrivateKey(), body, timestamp)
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
