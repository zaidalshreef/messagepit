package twilio

import (
	"context"
	"time"

	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/storage"
)

// StartScheduledSMSWorker recovers due releases after the database opens.
func StartScheduledSMSWorker() {
	storage.StartScheduledSMSRecoveryWorker(scheduledSMSRecovery)
}

func scheduledSMSRecovery(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		for i := 0; i < 32 && ctx.Err() == nil; i++ {
			claim, err := storage.ClaimScheduledSMSWork(ctx, time.Now())
			if err != nil {
				logger.Log().Warn("[sms-schedule] unable to recover scheduled work")
				break
			}
			if claim == nil {
				break
			}
			if err := storage.NotifyScheduledSMSRelease(ctx, claim); err != nil && ctx.Err() == nil {
				logger.Log().Warn("[sms-schedule] capture notification was not emitted")
			}
			if claim.Queue != nil && claim.Queue.State == "queued" {
				if err := storage.DeferScheduledSMSQueue(ctx, claim); err != nil {
					releaseScheduledClaim(claim)
				}
				continue
			}
			if claim.Callback == nil {
				if err := storage.FinishScheduledSMSWork(ctx, claim, time.Now()); err != nil {
					releaseScheduledClaim(claim)
				}
				continue
			}
			if claim.EnvironmentID != "" {
				if err := storage.TransferScheduledSMSCallback(ctx, claim); err != nil {
					releaseScheduledClaim(claim)
				}
				continue
			}
			select {
			case scopedCallbackSlots <- struct{}{}:
			default:
				releaseScheduledClaim(claim)
				continue
			}
			if !storage.RunCallbackTask(func(ctx context.Context) {
				defer func() { <-scopedCallbackSlots }()
				deliverStandaloneScheduledCallback(ctx, claim)
			}) {
				<-scopedCallbackSlots
				releaseScheduledClaim(claim)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func deliverStandaloneScheduledCallback(ctx context.Context, claim *storage.ClaimedScheduledSMSWork) {
	active, err := storage.ScheduledSMSClaimActive(ctx, claim)
	if err != nil || !active {
		releaseScheduledClaim(claim)
		return
	}
	event := claim.Callback.Canceled
	if !claim.Canceled {
		event = claim.Callback.Job.Events[claim.Step]
	}
	postPreparedStatusCallback(ctx, claim.ID, claim.Callback.Job.CallbackURL, event)
	if ctx.Err() != nil {
		releaseScheduledClaim(claim)
		return
	}
	if err := storage.FinishScheduledSMSWork(ctx, claim, time.Now()); err != nil {
		releaseScheduledClaim(claim)
	}
}

func releaseScheduledClaim(claim *storage.ClaimedScheduledSMSWork) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := storage.ReleaseScheduledSMSWork(ctx, claim, time.Now().Add(5*time.Second)); err != nil {
		logger.Log().Warn("[sms-schedule] unable to release scheduled work")
	}
}
