package storage

import (
	"context"
	"database/sql"
	"slices"

	"github.com/leporo/sqlf"
)

// SMSFacets summarizes the SMS matching one environment search.
type SMSFacets struct {
	Total      int            `json:"total"`
	Unread     int            `json:"unread"`
	Inbound    int            `json:"inbound"`
	Outbound   int            `json:"outbound"`
	Media      int            `json:"media"`
	Senders    []AddressFacet `json:"senders"`
	Recipients []AddressFacet `json:"recipients"`
}

// WebhookFacets summarizes the webhook requests matching one environment search.
type WebhookFacets struct {
	Total        int          `json:"total"`
	Unread       int          `json:"unread"`
	Methods      []ValueFacet `json:"methods"`
	Paths        []ValueFacet `json:"paths"`
	ContentTypes []ValueFacet `json:"content_types"`
}

// ValueFacet counts matching captures sharing one field value.
type ValueFacet struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

const valueFacetLimit = 10

// EnvironmentSMSFacets counts and ranks values across an environment's matching SMS.
func EnvironmentSMSFacets(ctx context.Context, environmentID, query, timezone string) (SMSFacets, error) {
	if environmentID == "" {
		return SMSFacets{}, ErrEnvironmentNotFound
	}
	if len(query) > 512 || len(timezone) > 256 {
		return SMSFacets{}, ErrInvalidCapturePage
	}
	facets := SMSFacets{Senders: []AddressFacet{}, Recipients: []AddressFacet{}}
	err := withSearchReader(ctx, environmentID, func(reader sqlf.Executor) error {
		condition, args := scopedSMSSearchCondition(query, timezone)
		matches := `(SELECT m.ID, m.FromNumber, m.ToNumber, m.Read, m.Direction, m.MediaURLs FROM ` + tenant("sms_mailbox") +
			` m WHERE ` + condition + ` AND ` + ownershipPredicate("m.ID") + `)`
		args = append(slices.Clone(args), "sms", LegacyEnvironmentID, environmentID)

		var total, unread, inbound, outbound, media float64 // float64 for rqlite compatibility
		if err := reader.QueryRowContext(ctx, `SELECT COUNT(*), IFNULL(SUM(f.Read = 0), 0), IFNULL(SUM(f.Direction = 'inbound'), 0),
			IFNULL(SUM(f.Direction = 'outbound'), 0), IFNULL(SUM(`+smsHasMediaSQL("f")+`), 0) FROM `+matches+` f`, args...).
			Scan(&total, &unread, &inbound, &outbound, &media); err != nil {
			return preferContextError(ctx, err)
		}
		facets.Total, facets.Unread, facets.Inbound, facets.Outbound, facets.Media = int(total), int(unread), int(inbound), int(outbound), int(media)
		if facets.Total == 0 {
			return nil
		}
		for _, field := range []struct {
			column string
			into   *[]AddressFacet
		}{{"FromNumber", &facets.Senders}, {"ToNumber", &facets.Recipients}} {
			ranked := `SELECT value, COUNT(*) AS total FROM (SELECT TRIM(f.` + field.column + `) AS value FROM ` + matches + ` f)
				WHERE value IS NOT NULL AND value <> '' GROUP BY value ORDER BY total DESC, value LIMIT ?`
			values, err := queryValueFacets(ctx, reader, ranked, append(slices.Clone(args), valueFacetLimit))
			if err != nil {
				return err
			}
			for _, value := range values {
				*field.into = append(*field.into, AddressFacet{Address: value.Value, Count: value.Count})
			}
		}
		return nil
	})
	if err != nil {
		return SMSFacets{}, err
	}
	return facets, nil
}

// EnvironmentWebhookFacets counts and ranks values across an environment's matching
// webhook requests. Content types are grouped without their parameters.
func EnvironmentWebhookFacets(ctx context.Context, environmentID, query, timezone string) (WebhookFacets, error) {
	if environmentID == "" {
		return WebhookFacets{}, ErrEnvironmentNotFound
	}
	if len(query) > 512 || len(timezone) > 256 {
		return WebhookFacets{}, ErrInvalidCapturePage
	}
	facets := WebhookFacets{Methods: []ValueFacet{}, Paths: []ValueFacet{}, ContentTypes: []ValueFacet{}}
	err := withSearchReader(ctx, environmentID, func(reader sqlf.Executor) error {
		condition, args := scopedWebhookSearchCondition(query, timezone)
		matches := `(SELECT m.ID, m.Method, m.Path, m.ContentType, m.Read FROM ` + tenant("webhook_requests") +
			` m WHERE ` + condition + ` AND ` + ownershipPredicate("m.ID") + `)`
		args = append(slices.Clone(args), "webhook", LegacyEnvironmentID, environmentID)

		var total, unread float64 // float64 for rqlite compatibility
		if err := reader.QueryRowContext(ctx, `SELECT COUNT(*), IFNULL(SUM(f.Read = 0), 0) FROM `+matches+` f`, args...).
			Scan(&total, &unread); err != nil {
			return preferContextError(ctx, err)
		}
		facets.Total, facets.Unread = int(total), int(unread)
		if facets.Total == 0 {
			return nil
		}
		for _, field := range []struct {
			expression string
			into       *[]ValueFacet
		}{
			{"UPPER(TRIM(f.Method))", &facets.Methods},
			{"f.Path", &facets.Paths},
			{"LOWER(TRIM(CASE WHEN instr(f.ContentType, ';') > 0 THEN substr(f.ContentType, 1, instr(f.ContentType, ';') - 1) ELSE f.ContentType END))", &facets.ContentTypes},
		} {
			ranked := `SELECT value, COUNT(*) AS total FROM (SELECT ` + field.expression + ` AS value FROM ` + matches + ` f)
				WHERE value IS NOT NULL AND value <> '' GROUP BY value ORDER BY total DESC, value LIMIT ?`
			values, err := queryValueFacets(ctx, reader, ranked, append(slices.Clone(args), valueFacetLimit))
			if err != nil {
				return err
			}
			*field.into = append(*field.into, values...)
		}
		return nil
	})
	if err != nil {
		return WebhookFacets{}, err
	}
	return facets, nil
}

func queryValueFacets(ctx context.Context, reader sqlf.Executor, query string, args []any) ([]ValueFacet, error) {
	var values []ValueFacet
	err := queryFacetRows(ctx, reader, query, args, func(rows *sql.Rows) error {
		var facet ValueFacet
		var count float64
		if err := rows.Scan(&facet.Value, &count); err != nil {
			return err
		}
		facet.Count = int(count)
		values = append(values, facet)
		return nil
	})
	return values, err
}
