package storage

import (
	"context"

	"github.com/leporo/sqlf"
)

// EnvironmentSearchResult contains one page and total for each capture channel.
type EnvironmentSearchResult struct {
	Email        []MessageSummary
	EmailTotal   int
	SMS          []SMSMessageSummary
	SMSTotal     int
	Webhooks     []WebhookRequestSummary
	WebhookTotal int
}

// SearchEnvironmentCapturesContext searches all channels in one SQLite snapshot.
func SearchEnvironmentCapturesContext(ctx context.Context, environmentID, query, timezone string, limit int) (EnvironmentSearchResult, error) {
	if environmentID == "" {
		return EnvironmentSearchResult{}, ErrEnvironmentNotFound
	}
	var result EnvironmentSearchResult
	err := withSearchReader(ctx, environmentID, func(reader sqlf.Executor) error {
		var err error
		result.Email, result.EmailTotal, err = searchMessagesWithReader(ctx, reader, environmentID, query, timezone, 0, 0, limit)
		if err != nil {
			return err
		}
		result.SMS, result.SMSTotal, err = searchSMSWithReader(ctx, reader, environmentID, query, 0, limit)
		if err != nil {
			return err
		}
		result.Webhooks, result.WebhookTotal, err = searchWebhooksWithReader(ctx, reader, environmentID, query, 0, limit)
		return err
	})
	if err != nil {
		return EnvironmentSearchResult{}, err
	}
	markDatabaseAction()
	return result, nil
}
