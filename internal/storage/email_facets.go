package storage

import (
	"context"
	"database/sql"

	"github.com/leporo/sqlf"
)

// EmailFacets summarizes the email captures matching one environment search.
type EmailFacets struct {
	Total       int            `json:"total"`
	Unread      int            `json:"unread"`
	Attachments int            `json:"attachments"`
	Tagged      int            `json:"tagged"`
	Senders     []AddressFacet `json:"senders"`
	Recipients  []AddressFacet `json:"recipients"`
	Tags        []TagFacet     `json:"tags"`
}

// AddressFacet counts matching captures for one address.
type AddressFacet struct {
	Address string `json:"address"`
	Name    string `json:"name,omitempty"`
	Count   int    `json:"count"`
}

// TagFacet counts matching captures carrying one tag.
type TagFacet struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

const (
	emailAddressFacetLimit = 10
	emailTagFacetLimit     = 20
)

// EnvironmentEmailFacets counts and ranks values across an environment's matching email,
// using the same query language and snapshot rules as scoped search pages.
func EnvironmentEmailFacets(ctx context.Context, environmentID, query, timezone string) (EmailFacets, error) {
	if environmentID == "" {
		return EmailFacets{}, ErrEnvironmentNotFound
	}
	if len(query) > 512 || len(timezone) > 256 {
		return EmailFacets{}, ErrInvalidCapturePage
	}
	facets := EmailFacets{Senders: []AddressFacet{}, Recipients: []AddressFacet{}, Tags: []TagFacet{}}
	err := withSearchReader(ctx, environmentID, func(reader sqlf.Executor) error {
		q := searchQueryBuilderForScope(query, timezone, environmentID)
		q = q.Where(ownershipPredicate("m.ID"), "email", LegacyEnvironmentID, environmentID)
		matches, args := "("+q.String()+")", q.Args()

		var total, unread, attachments float64 // float64 for rqlite compatibility
		if err := reader.QueryRowContext(ctx, `SELECT COUNT(*), IFNULL(SUM(f.Read = 0), 0), IFNULL(SUM(f.Attachments > 0), 0) FROM `+matches+` f`, args...).
			Scan(&total, &unread, &attachments); err != nil {
			return preferContextError(ctx, err)
		}
		facets.Total, facets.Unread, facets.Attachments = int(total), int(unread), int(attachments)
		if facets.Total == 0 {
			return nil
		}

		var tagged float64
		if err := reader.QueryRowContext(ctx, `SELECT COUNT(DISTINCT f.ID) FROM `+matches+` f JOIN `+tenant("message_tags")+` mt ON mt.ID = f.ID`, args...).
			Scan(&tagged); err != nil {
			return preferContextError(ctx, err)
		}
		facets.Tagged = int(tagged)

		senders := `SELECT address, MAX(name), COUNT(*) AS total FROM (
				SELECT CASE WHEN json_valid(f.FromJSON) AND json_type(f.FromJSON) = 'object' THEN LOWER(TRIM(json_extract(f.FromJSON, '$.Address'))) END AS address,
					CASE WHEN json_valid(f.FromJSON) AND json_type(f.FromJSON) = 'object' THEN IFNULL(json_extract(f.FromJSON, '$.Name'), '') ELSE '' END AS name
				FROM ` + matches + ` f
			) WHERE address IS NOT NULL AND address <> '' GROUP BY address ORDER BY total DESC, address LIMIT ?`
		if err := queryFacetRows(ctx, reader, senders, append(args, emailAddressFacetLimit), func(rows *sql.Rows) error {
			var facet AddressFacet
			var count float64
			if err := rows.Scan(&facet.Address, &facet.Name, &count); err != nil {
				return err
			}
			facet.Count = int(count)
			facets.Senders = append(facets.Senders, facet)
			return nil
		}); err != nil {
			return err
		}

		recipients := `SELECT address, COUNT(*) AS total FROM (
				SELECT LOWER(TRIM(json_extract(r.value, '$.Address'))) AS address
				FROM ` + matches + ` f, json_each(CASE WHEN json_valid(f.ToJSON) AND json_type(f.ToJSON) = 'array' THEN f.ToJSON ELSE '[]' END) r
				WHERE r.type = 'object'
			) WHERE address IS NOT NULL AND address <> '' GROUP BY address ORDER BY total DESC, address LIMIT ?`
		if err := queryFacetRows(ctx, reader, recipients, append(args, emailAddressFacetLimit), func(rows *sql.Rows) error {
			var facet AddressFacet
			var count float64
			if err := rows.Scan(&facet.Address, &count); err != nil {
				return err
			}
			facet.Count = int(count)
			facets.Recipients = append(facets.Recipients, facet)
			return nil
		}); err != nil {
			return err
		}

		tags := `SELECT t.Name, COUNT(DISTINCT f.ID) AS total FROM ` + matches + ` f
			JOIN ` + tenant("message_tags") + ` mt ON mt.ID = f.ID
			JOIN ` + tenant("tags") + ` t ON t.ID = mt.TagID
			GROUP BY t.Name ORDER BY total DESC, t.Name LIMIT ?`
		return queryFacetRows(ctx, reader, tags, append(args, emailTagFacetLimit), func(rows *sql.Rows) error {
			var facet TagFacet
			var count float64
			if err := rows.Scan(&facet.Name, &count); err != nil {
				return err
			}
			facet.Count = int(count)
			facets.Tags = append(facets.Tags, facet)
			return nil
		})
	})
	if err != nil {
		return EmailFacets{}, err
	}
	return facets, nil
}

func queryFacetRows(ctx context.Context, reader sqlf.Executor, query string, args []any, scan func(*sql.Rows) error) error {
	rows, err := reader.QueryContext(ctx, query, args...)
	if err != nil {
		return preferContextError(ctx, err)
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return preferContextError(ctx, rows.Err())
}
