package storage

import (
	"context"

	"github.com/leporo/sqlf"
)

// EnvironmentSearchResult contains one page and total for each capture channel.
type EnvironmentSearchResult struct {
	Email        []MessageSummary
	EmailTotal   int
	EmailNext    string
	SMS          []SMSMessageSummary
	SMSTotal     int
	SMSNext      string
	Webhooks     []WebhookRequestSummary
	WebhookTotal int
	WebhookNext  string
}

// SearchEnvironmentCapturesContext searches all channels in one SQLite snapshot.
func SearchEnvironmentCapturesContext(ctx context.Context, environmentID, query, timezone string, limit int) (EnvironmentSearchResult, error) {
	if environmentID == "" {
		return EnvironmentSearchResult{}, ErrEnvironmentNotFound
	}
	var result EnvironmentSearchResult
	err := withSearchReader(ctx, environmentID, func(reader sqlf.Executor) error {
		var err error
		result.Email, result.EmailTotal, err = searchMessagesWithReader(ctx, reader, environmentID, query, timezone, 0, 0, limit, nil, "", captureOrdering{})
		if err != nil {
			return err
		}
		result.SMS, result.SMSTotal, err = searchSMSWithReader(ctx, reader, environmentID, query, timezone, 0, limit, nil, captureOrdering{})
		if err != nil {
			return err
		}
		result.Webhooks, result.WebhookTotal, err = searchWebhooksWithReader(ctx, reader, environmentID, query, timezone, 0, limit, nil, captureOrdering{})
		return err
	})
	if err != nil {
		return EnvironmentSearchResult{}, err
	}
	if result.EmailTotal > len(result.Email) && len(result.Email) > 0 {
		last := result.Email[len(result.Email)-1]
		result.EmailNext, err = CaptureCursor(environmentID, "email", query, timezone, last.Created, last.ID)
		if err != nil {
			return EnvironmentSearchResult{}, err
		}
	}
	if result.SMSTotal > len(result.SMS) && len(result.SMS) > 0 {
		last := result.SMS[len(result.SMS)-1]
		result.SMSNext, err = CaptureCursor(environmentID, "sms", query, timezone, last.Created, last.ID)
		if err != nil {
			return EnvironmentSearchResult{}, err
		}
	}
	if result.WebhookTotal > len(result.Webhooks) && len(result.Webhooks) > 0 {
		last := result.Webhooks[len(result.Webhooks)-1]
		result.WebhookNext, err = CaptureCursor(environmentID, "webhook", query, timezone, last.Created, last.ID)
		if err != nil {
			return EnvironmentSearchResult{}, err
		}
	}
	markDatabaseAction()
	return result, nil
}
