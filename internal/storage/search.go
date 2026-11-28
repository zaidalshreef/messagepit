package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/araddon/dateparse"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/tools"
	"github.com/leporo/sqlf"
)

// Search will search a mailbox for search terms.
// The search is broken up by segments (exact phrases can be quoted), and interprets specific terms such as:
// is:read, is:unread, has:attachment, to:<term>, from:<term> & subject:<term>
// Negative searches also also included by prefixing the search term with a `-` or `!`
func Search(search, timezone string, start int, beforeTS int64, limit int) ([]MessageSummary, int, error) {
	return searchMessages(context.Background(), "", search, timezone, start, beforeTS, limit, nil, "", captureOrdering{})
}

// SearchEnvironmentMessages searches email within one environment.
func SearchEnvironmentMessages(environmentID, search, timezone string, start int, beforeTS int64, limit int) ([]MessageSummary, int, error) {
	return SearchEnvironmentMessagesContext(context.Background(), environmentID, search, timezone, start, beforeTS, limit)
}

// SearchEnvironmentMessagesContext searches email until ctx is canceled.
func SearchEnvironmentMessagesContext(ctx context.Context, environmentID, search, timezone string, start int, beforeTS int64, limit int) ([]MessageSummary, int, error) {
	if environmentID == "" {
		return nil, 0, ErrEnvironmentNotFound
	}
	return searchMessages(ctx, environmentID, search, timezone, start, beforeTS, limit, nil, "", captureOrdering{})
}

// literalSearchPattern builds a substring pattern without SQL wildcard expansion.
func literalSearchPattern(query string) string {
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(query)
	return "%" + escaped + "%"
}

// scopedSearchReader keeps scoped SQLite searches in a read transaction.
func scopedSearchReader(ctx context.Context, environmentID string) (sqlf.Executor, *sql.Tx, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	// The standalone rqlite driver has no-op transaction methods. Shared mode
	// requires SQLite, so preserve the existing rqlite behavior without implying a snapshot.
	if environmentID == "" || sqlDriver == "rqlite" {
		return db, nil, nil
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	return tx, tx, nil
}

func withSearchReader(ctx context.Context, environmentID string, search func(sqlf.Executor) error) error {
	reader, tx, err := scopedSearchReader(ctx, environmentID)
	if err != nil {
		return err
	}
	if tx != nil {
		defer tx.Rollback()
	}
	if err := search(reader); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if tx != nil {
		return preferContextError(ctx, tx.Commit())
	}
	return nil
}

func searchMessages(ctx context.Context, environmentID, search, timezone string, start int, beforeTS int64, limit int, after *capturePosition, tag string, ordering captureOrdering) ([]MessageSummary, int, error) {
	var results []MessageSummary
	var total int
	err := withSearchReader(ctx, environmentID, func(reader sqlf.Executor) error {
		var err error
		results, total, err = searchMessagesWithReader(ctx, reader, environmentID, search, timezone, start, beforeTS, limit, after, tag, ordering)
		return err
	})
	if err != nil {
		return nil, 0, err
	}
	markDatabaseAction()
	return results, total, nil
}

func searchMessagesWithReader(ctx context.Context, reader sqlf.Executor, environmentID, search, timezone string, start int, beforeTS int64, limit int, after *capturePosition, tag string, ordering captureOrdering) ([]MessageSummary, int, error) {
	results := []MessageSummary{}
	allResults := []MessageSummary{}
	tsStart := time.Now()
	nrResults := 0
	if limit < 0 {
		limit = 50
	}

	q := searchQueryBuilderOrdered(search, timezone, environmentID, ordering)

	if beforeTS > 0 {
		q = q.Where(`Created < ?`, beforeTS)
	}
	if environmentID != "" {
		q = q.Where(ownershipPredicate("m.ID"), "email", LegacyEnvironmentID, environmentID)
		if tag != "" {
			q = q.Where(`EXISTS (SELECT 1 FROM `+tenant("message_tags")+` AS mt JOIN `+tenant("tags")+` AS t ON t.ID = mt.TagID WHERE mt.ID = m.ID AND t.EnvironmentID = ? AND t.Name = ? COLLATE BINARY)`, emailTagScope(environmentID), tag)
		}
		if err := reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM (`+q.String()+`)`, q.Args()...).Scan(&nrResults); err != nil {
			return nil, 0, preferContextError(ctx, err)
		}
		ordering.applyPosition(q, after)
		q = q.Limit(limit).Offset(start)
	}

	var scanErr error
	if err := q.QueryAndClose(ctx, reader, func(row *sql.Rows) {
		if scanErr != nil {
			return
		}
		var created float64 // use float64 for rqlite compatibility
		var id string
		var messageID string
		var subject string
		var metadata string
		var size float64 // use float64 for rqlite compatibility
		var attachments int
		var snippet string
		var read int
		var ignore string
		em := MessageSummary{}

		if err := row.Scan(&created, &id, &messageID, &subject, &metadata, &size, &attachments, &read, &snippet, &ignore, &ignore, &ignore, &ignore, &ignore); err != nil {
			scanErr = unreadableCapture("email")
			return
		}

		if err := json.Unmarshal([]byte(metadata), &em); err != nil {
			scanErr = unreadableCapture("email")
			return
		}

		em.Created = time.UnixMilli(int64(created))
		em.ID = id
		em.MessageID = messageID
		em.Subject = subject
		em.Size = uint64(size)
		em.Attachments = attachments
		em.Read = read == 1
		em.Snippet = snippet

		allResults = append(allResults, em)
	}); err != nil {
		return nil, 0, preferContextError(ctx, err)
	}
	if scanErr != nil {
		return nil, 0, scanErr
	}
	if environmentID != "" {
		results = allResults
	} else {
		nrResults = len(allResults)
		if nrResults > start {
			end := min(nrResults, start+limit)
			results = allResults[start:end]
		}
	}

	// set tags for listed messages only
	for i, m := range results {
		tags, err := getMessageTags(ctx, reader, m.ID)
		if err != nil {
			return nil, 0, err
		}
		results[i].Tags = tags
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	elapsed := time.Since(tsStart)

	logger.Log().Debugf("[db] email search completed in %s", elapsed)

	return results, nrResults, nil
}

func preferContextError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// SearchUnreadCount returns the number of unread messages matching a search.
// This is run one at a time to allow connected browsers to be updated.
func SearchUnreadCount(search, timezone string, beforeTS int64) (int64, error) {
	tsStart := time.Now()

	q := searchQueryBuilder(search, timezone)

	if beforeTS > 0 {
		q = q.Where(`Created < ?`, beforeTS)
	}

	var unread float64 // use float64 for rqlite compatibility

	q = q.Where("Read = 0").Select(`COUNT(*)`)

	err := q.QueryAndClose(context.TODO(), db, func(row *sql.Rows) {
		var ignore sql.NullString
		if err := row.Scan(&ignore, &ignore, &ignore, &ignore, &ignore, &ignore, &ignore, &ignore, &ignore, &ignore, &ignore, &ignore, &ignore, &ignore, &unread); err != nil {
			logger.Log().Errorf("[db] %s", err.Error())
			return
		}

	})

	markDatabaseAction()

	elapsed := time.Since(tsStart)

	logger.Log().Debugf("[db] counted %d unread search results in %s", int64(unread), elapsed)

	return int64(unread), err
}

// DeleteSearch will delete all messages for search terms.
// The search is broken up by segments (exact phrases can be quoted), and interprets specific terms such as:
// is:read, is:unread, has:attachment, to:<term>, from:<term> & subject:<term>
// Negative searches also also included by prefixing the search term with a `-` or `!`
func DeleteSearch(search, timezone string) error {
	if sqlDriver == "rqlite" {
		q := searchQueryBuilder(search, timezone)
		selection := fmt.Sprintf(`SELECT selected.ID FROM (%s) AS selected LIMIT %d`, q.String(), maxRqliteSearchDeleteMessages+1)
		args := append([]any(nil), q.Args()...)
		q.Close()
		ids, size, err := deleteRqliteSelectedMessages(context.Background(), selection, args, maxRqliteSearchDeleteMessages, pinFail)
		if err != nil {
			return err
		}
		recordSearchDeletion(ids, size)
		return nil
	}
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	q := searchQueryBuilder(search, timezone)

	ids := []string{}
	deleteSize := uint64(0)
	var scanErr error

	if err := q.QueryAndClose(context.TODO(), tx, func(row *sql.Rows) {
		if scanErr != nil {
			return
		}
		var created float64 // use float64 for rqlite compatibility
		var id string
		var messageID string
		var subject string
		var metadata string
		var size float64 // use float64 for rqlite compatibility
		var attachments int
		var read int
		var snippet string
		var ignore string

		if err := row.Scan(&created, &id, &messageID, &subject, &metadata, &size, &attachments, &read, &snippet, &ignore, &ignore, &ignore, &ignore, &ignore); err != nil {
			scanErr = err
			return
		}

		ids = append(ids, id)
		deleteSize = deleteSize + uint64(size)
	}); err != nil {
		return err
	}
	if scanErr != nil {
		return scanErr
	}

	if len(ids) > 0 {
		if _, err := applyPinPolicy(context.Background(), tx, ids, pinFail, "", time.Now().UnixMilli()); err != nil {
			return err
		}
		total := len(ids)

		// split ids into chunks of 1000 ids
		var chunks [][]string
		if total > 1000 {
			chunkSize := 1000
			chunks = make([][]string, 0, (len(ids)+chunkSize-1)/chunkSize)
			remaining := ids
			for chunkSize < len(remaining) {
				remaining, chunks = remaining[chunkSize:], append(chunks, remaining[0:chunkSize:chunkSize])
			}
			if len(remaining) > 0 {
				// add remaining ids <= 1000
				chunks = append(chunks, remaining)
			}
		} else {
			chunks = append(chunks, ids)
		}

		for _, ids := range chunks {
			delIDs := make([]any, len(ids))
			for i, id := range ids {
				delIDs[i] = id
			}

			sqlDelete1 := `DELETE FROM ` + tenant("mailbox") + ` WHERE ID IN (?` + strings.Repeat(",?", len(ids)-1) + `)` // #nosec

			_, err = tx.Exec(sqlDelete1, delIDs...)
			if err != nil {
				return err
			}

			sqlDelete2 := `DELETE FROM ` + tenant("mailbox_data") + ` WHERE ID IN (?` + strings.Repeat(",?", len(ids)-1) + `)` // #nosec

			_, err = tx.Exec(sqlDelete2, delIDs...)
			if err != nil {
				return err
			}

			sqlDelete3 := `DELETE FROM ` + tenant("message_tags") + ` WHERE ID IN (?` + strings.Repeat(",?", len(ids)-1) + `)` // #nosec

			_, err = tx.Exec(sqlDelete3, delIDs...)
			if err != nil {
				return err
			}
		}
		if err := pruneUnusedTagsWith(tx); err != nil {
			return err
		}

		if err := tx.Commit(); err != nil {
			return err
		}

		recordSearchDeletion(ids, deleteSize)
	}

	return nil
}

func recordSearchDeletion(ids []string, deletedSize uint64) {
	if len(ids) == 0 {
		return
	}
	logger.Log().Debugf("[db] deleted %d messages matching search", len(ids))
	markDatabaseAction()
	if len(ids) > 200 {
		broadcast("prune", nil)
	} else {
		for _, id := range ids {
			broadcast("delete", struct{ ID string }{ID: id})
		}
	}
	addDeletedSize(deletedSize)
	logMessagesDeleted(len(ids))
	BroadcastMailboxStats()
}

// SetSearchReadStatus marks all messages matching the search as read or unread
func SetSearchReadStatus(search, timezone string, read bool) error {
	q := searchQueryBuilder(search, timezone).Where("Read = ?", !read)

	ids := []string{}

	if err := q.QueryAndClose(context.TODO(), db, func(row *sql.Rows) {
		var created float64 // use float64 for rqlite compatibility
		var id string
		var messageID string
		var subject string
		var metadata string
		var size float64 // use float64 for rqlite compatibility
		var attachments int
		var read int
		var snippet string
		var ignore string

		if err := row.Scan(&created, &id, &messageID, &subject, &metadata, &size, &attachments, &read, &snippet, &ignore, &ignore, &ignore, &ignore, &ignore); err != nil {
			logger.Log().Errorf("[db] %s", err.Error())
			return
		}

		ids = append(ids, id)
	}); err != nil {
		return err
	}

	if read {
		if err := MarkRead(ids); err != nil {
			return err
		}
	} else {
		if err := MarkUnread(ids); err != nil {
			return err
		}
	}

	return nil
}

// SearchParser returns the SQL syntax for the database search based on the search arguments
func searchQueryBuilder(searchString, timezone string) *sqlf.Stmt {
	return searchQueryBuilderForScope(searchString, timezone, "")
}

// scopedAddressMatch builds validation and decoded-value predicates for one
// fixed address field. The field is never taken from user input.
func scopedAddressMatch(field string) (string, string) {
	var single bool
	switch field {
	case "From":
		single = true
	case "To", "Cc", "Bcc", "ReplyTo":
	default:
		panic("unknown address filter")
	}
	top := `json_each(m.Metadata) AS top WHERE top.key = '` + field + `' COLLATE NOCASE`
	root := `json_each((SELECT top.value FROM ` + top + ` LIMIT 1))`
	members := root + ` AS member`
	later := root
	// Duplicate top-level keys can merge differently when decoded by Go. Do not
	// silently search only one of several ambiguous stored address fields.
	ambiguous := `(SELECT COUNT(*) FROM ` + top + `) > 1`
	kind := `(SELECT top.type FROM ` + top + ` LIMIT 1)`
	invalid := ambiguous + ` OR ` + kind + ` NOT IN ('object', 'null')`
	if !single {
		object := `CASE WHEN address.type = 'object' THEN address.value ELSE '{}' END`
		members = root + ` AS address CROSS JOIN json_each(` + object + `) AS member`
		later = `json_each(` + object + `)`
		invalid = ambiguous + ` OR ` + kind + ` NOT IN ('array', 'null') OR EXISTS (SELECT 1 FROM ` + root + ` AS address WHERE address.type NOT IN ('object', 'null'))`
	}
	// Go's JSON decoder accepts null for a string as a no-op and uses the last
	// non-null duplicate field. Invalid field types must not disappear from a
	// filtered result merely because they cannot be compared as text.
	keys := `member.key COLLATE NOCASE IN ('Name', 'Address')`
	invalid += ` OR EXISTS (SELECT 1 FROM ` + members + ` WHERE ` + keys + ` AND member.type NOT IN ('text', 'null'))`
	match := `EXISTS (SELECT 1 FROM ` + members + ` WHERE ` + keys + ` AND member.type = 'text' AND member.value LIKE ? ESCAPE '\'
		AND NOT EXISTS (SELECT 1 FROM ` + later + ` AS next WHERE next.key = member.key COLLATE NOCASE AND next.id > member.id AND next.type != 'null'))`
	return `(` + invalid + `)`, match
}

func searchQueryBuilderForScope(searchString, timezone, environmentID string) *sqlf.Stmt {
	return searchQueryBuilderOrdered(searchString, timezone, environmentID, captureOrdering{})
}

func searchQueryBuilderOrdered(searchString, timezone, environmentID string, ordering captureOrdering) *sqlf.Stmt {
	literal := environmentID != ""
	searchString, exactTags, valid := extractExactTags(searchString)
	// group strings with quotes as a single argument and remove quotes
	args := tools.ArgsParser(searchString)

	loc := time.Local
	if timezone != "" {
		if l, err := time.LoadLocation(timezone); err != nil {
			logger.Log().Warnf("ignoring invalid timezone:\"%s\"", timezone)
		} else {
			loc = l
		}
	}

	q := sqlf.From(tenant("mailbox") + " m").
		Select(`m.Created, m.ID, m.MessageID, m.Subject, m.Metadata, m.Size, m.Attachments, m.Read,
			m.Snippet,
			IFNULL(json_extract(Metadata, '$.To'), '{}') as ToJSON,
			IFNULL(json_extract(Metadata, '$.From'), '{}') as FromJSON,
			IFNULL(json_extract(Metadata, '$.Cc'), '{}') as CcJSON,
			IFNULL(json_extract(Metadata, '$.Bcc'), '{}') as BccJSON,
			IFNULL(json_extract(Metadata, '$.ReplyTo'), '{}') as ReplyToJSON
		`).
		OrderBy(ordering.orderBy(literal))
	if !valid {
		q.Where("0 = 1")
	}
	for _, tag := range exactTags {
		predicate := `EXISTS (SELECT 1 FROM ` + tenant("message_tags") + ` AS mt JOIN ` + tenant("tags") + ` AS t ON t.ID = mt.TagID WHERE mt.ID = m.ID AND t.Name = ? COLLATE BINARY)`
		if tag.exclude {
			predicate = "NOT " + predicate
		}
		q.Where(predicate, tag.name)
	}

	addMatch := func(fields []string, value string, exclude bool) {
		if value == "" {
			return
		}
		operator, join := " LIKE ?", " OR "
		if exclude {
			operator, join = " NOT LIKE ?", " AND "
		}
		pattern := "%" + escPercentChar(value) + "%"
		if literal {
			operator += ` ESCAPE '\'`
			pattern = literalSearchPattern(value)
		}
		conditions := make([]string, 0, len(fields))
		values := make([]any, 0, len(fields))
		for _, field := range fields {
			conditions = append(conditions, field+operator)
			values = append(values, pattern)
		}
		q.Where("("+strings.Join(conditions, join)+")", values...)
	}
	addAddressMatch := func(fields []string, value string, exclude bool) {
		if value == "" {
			return
		}
		if !literal {
			aliases := make([]string, 0, len(fields))
			for _, field := range fields {
				aliases = append(aliases, field+"JSON")
			}
			addMatch(aliases, value, exclude)
			return
		}
		join := " OR "
		if exclude {
			join = " AND "
		}
		conditions := make([]string, 0, len(fields))
		invalid := make([]string, 0, len(fields))
		values := make([]any, 0, len(fields))
		for _, field := range fields {
			bad, condition := scopedAddressMatch(field)
			invalid = append(invalid, bad)
			if exclude {
				condition = "NOT (" + condition + ")"
			}
			conditions = append(conditions, condition)
			values = append(values, literalSearchPattern(value))
		}
		condition := "CASE WHEN m.Metadata IS NULL OR json_valid(m.Metadata) = 0 OR json_type(m.Metadata) NOT IN ('object', 'null') OR " + strings.Join(invalid, " OR ") + " THEN json('invalid address metadata') ELSE (" + strings.Join(conditions, join) + ") END"
		// SQLite may evaluate the JSON predicate before the outer ownership
		// filter. Do not let another environment's damaged row affect this one.
		condition = "CASE WHEN " + ownershipPredicate("m.ID") + " THEN " + condition + " ELSE 0 END"
		values = append([]any{"email", LegacyEnvironmentID, environmentID}, values...)
		q.Where(condition, values...)
	}
	addressFilter := cleanString
	if literal {
		// SQLite LIKE folds ASCII only. Keep the original non-ASCII case so
		// the query can match the unmodified stored address metadata.
		addressFilter = cleanStringPreserveCase
	}

	for _, w := range args {
		if cleanString(w) == "" {
			continue
		}

		// lowercase search to try match search prefixes
		lw := strings.ToLower(w)

		exclude := false
		// search terms starting with a `-` or `!` imply an exclude
		if len(w) > 1 && (strings.HasPrefix(w, "-") || strings.HasPrefix(w, "!")) {
			exclude = true
			w = w[1:]
			lw = lw[1:]
		}

		// ignore blank searches
		if len(w) == 0 {
			continue
		}

		if strings.HasPrefix(lw, "to:") {
			addAddressMatch([]string{"To"}, addressFilter(w[3:]), exclude)
		} else if strings.HasPrefix(lw, "from:") {
			addAddressMatch([]string{"From"}, addressFilter(w[5:]), exclude)
		} else if strings.HasPrefix(lw, "cc:") {
			addAddressMatch([]string{"Cc"}, addressFilter(w[3:]), exclude)
		} else if strings.HasPrefix(lw, "bcc:") {
			addAddressMatch([]string{"Bcc"}, addressFilter(w[4:]), exclude)
		} else if strings.HasPrefix(lw, "reply-to:") {
			addAddressMatch([]string{"ReplyTo"}, addressFilter(w[9:]), exclude)
		} else if strings.HasPrefix(lw, "addressed:") {
			addAddressMatch([]string{"To", "From", "Cc", "Bcc", "ReplyTo"}, addressFilter(w[10:]), exclude)
		} else if strings.HasPrefix(lw, "subject:") {
			addMatch([]string{"Subject"}, w[8:], exclude)
		} else if strings.HasPrefix(lw, "message-id:") {
			addMatch([]string{"MessageID"}, cleanString(w[11:]), exclude)
		} else if strings.HasPrefix(lw, "tag:") {
			w = cleanString(w[4:])
			if w != "" {
				if exclude {
					q.Where(`m.ID NOT IN (SELECT mt.ID FROM `+tenant("message_tags")+` mt JOIN `+tenant("tags")+` t ON mt.TagID = t.ID WHERE t.Name = ?)`, w)
				} else {
					q.Where(`m.ID IN (SELECT mt.ID FROM `+tenant("message_tags")+` mt JOIN `+tenant("tags")+` t ON mt.TagID = t.ID WHERE t.Name = ?)`, w)
				}
			}
		} else if lw == "is:read" {
			if exclude {
				q.Where("Read = 0")
			} else {
				q.Where("Read = 1")
			}
		} else if lw == "is:unread" {
			if exclude {
				q.Where("Read = 1")
			} else {
				q.Where("Read = 0")
			}
		} else if lw == "is:tagged" {
			if exclude {
				q.Where(`m.ID NOT IN (SELECT DISTINCT mt.ID FROM ` + tenant("message_tags") + ` mt JOIN ` + tenant("tags") + ` t ON mt.TagID = t.ID)`)
			} else {
				q.Where(`m.ID IN (SELECT DISTINCT mt.ID FROM ` + tenant("message_tags") + ` mt JOIN ` + tenant("tags") + ` t ON mt.TagID = t.ID)`)
			}
		} else if lw == "has:inline" || lw == "has:inlines" {
			if exclude {
				q.Where("Inline = 0")
			} else {
				q.Where("Inline > 0")
			}
		} else if lw == "has:attachment" || lw == "has:attachments" {
			if exclude {
				q.Where("Attachments = 0")
			} else {
				q.Where("Attachments > 0")
			}
		} else if strings.HasPrefix(lw, "after:") {
			// Case is kept so ISO date-times such as 2026-11-28T09:30 still parse.
			w = cleanStringPreserveCase(w[6:])
			if w != "" {
				t, err := dateparse.ParseIn(w, loc)
				if err != nil {
					logger.Log().Warnf("ignoring invalid after: date \"%s\"", w)
				} else {
					timestamp := t.UnixMilli()
					if exclude {
						q.Where(`m.Created <= ?`, timestamp)
					} else {
						q.Where(`m.Created >= ?`, timestamp)
					}
				}
			}
		} else if strings.HasPrefix(lw, "before:") {
			// Case is kept so ISO date-times such as 2026-11-28T09:30 still parse.
			w = cleanStringPreserveCase(w[7:])
			if w != "" {
				t, err := dateparse.ParseIn(w, loc)
				if err != nil {
					logger.Log().Warnf("ignoring invalid before: date \"%s\"", w)
				} else {
					timestamp := t.UnixMilli()
					if exclude {
						q.Where(`m.Created >= ?`, timestamp)
					} else {
						q.Where(`m.Created <= ?`, timestamp)
					}
				}
			}
		} else if strings.HasPrefix(lw, "larger:") && sizeToBytes(cleanString(w[7:])) > 0 {
			w = cleanString(w[7:])
			size := sizeToBytes(w)
			if exclude {
				q.Where("Size < ?", size)
			} else {
				q.Where("Size > ?", size)
			}
		} else if strings.HasPrefix(lw, "smaller:") && sizeToBytes(cleanString(w[8:])) > 0 {
			w = cleanString(w[8:])
			size := sizeToBytes(w)
			if exclude {
				q.Where("Size > ?", size)
			} else {
				q.Where("Size < ?", size)
			}
		} else if condition, values, handled := timeSearchCondition(lw, w, loc, "m.Created"); handled {
			if condition != "" {
				if exclude {
					condition = "NOT (" + condition + ")"
				}
				q.Where("("+condition+")", values...)
			}
		} else {
			addMatch([]string{"SearchText"}, cleanString(w), exclude)
		}
	}

	return q
}

var relativeSearchPattern = regexp.MustCompile(`^(\d{1,6})(m|min|h|d|w)$`)

// relativeSearchDuration parses newer_than:/older_than: values; m means minutes.
func relativeSearchDuration(value string) (time.Duration, bool) {
	match := relativeSearchPattern.FindStringSubmatch(strings.TrimSpace(value))
	if match == nil {
		return 0, false
	}
	amount, err := strconv.Atoi(match[1])
	if err != nil || amount <= 0 {
		return 0, false
	}
	unit := map[string]time.Duration{"m": time.Minute, "min": time.Minute, "h": time.Hour, "d": 24 * time.Hour, "w": 7 * 24 * time.Hour}[match[2]]
	duration := time.Duration(amount) * unit
	if duration > 10*365*24*time.Hour {
		return 0, false
	}
	return duration, true
}

// searchCalendarDay returns the [start, end) milliseconds of a local calendar day.
func searchCalendarDay(value string, loc *time.Location) (int64, int64, bool) {
	now := time.Now().In(loc)
	day := now
	switch value {
	case "today":
	case "yesterday":
		day = now.AddDate(0, 0, -1)
	default:
		parsed, err := time.ParseInLocation("2006-01-02", value, loc)
		if err != nil {
			return 0, 0, false
		}
		day = parsed
	}
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
	return start.UnixMilli(), start.AddDate(0, 0, 1).UnixMilli(), true
}

// searchHourRange parses hour:H or hour:H-H; the end is exclusive and may wrap past midnight.
func searchHourRange(value string) (int, int, bool) {
	parse := func(text string) (int, bool) {
		hour, err := strconv.Atoi(strings.TrimSpace(text))
		return hour, err == nil && hour >= 0 && hour <= 24
	}
	parts := strings.Split(value, "-")
	switch len(parts) {
	case 1:
		hour, ok := parse(parts[0])
		if !ok || hour > 23 {
			return 0, 0, false
		}
		return hour, hour + 1, true
	case 2:
		from, fromOK := parse(parts[0])
		to, toOK := parse(parts[1])
		if !fromOK || !toOK || from > 23 || from == to {
			return 0, 0, false
		}
		return from, to, true
	}
	return 0, 0, false
}

var searchWeekdayNames = map[string]int{
	"sun": 0, "sunday": 0,
	"mon": 1, "monday": 1,
	"tue": 2, "tues": 2, "tuesday": 2,
	"wed": 3, "wednesday": 3,
	"thu": 4, "thur": 4, "thurs": 4, "thursday": 4,
	"fri": 5, "friday": 5,
	"sat": 6, "saturday": 6,
}

// searchWeekdays parses day:mon,tue lists into SQLite %w day numbers.
func searchWeekdays(value string) ([]int, bool) {
	var days []int
	for _, name := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' }) {
		day, ok := searchWeekdayNames[name]
		if !ok {
			return nil, false
		}
		if !slices.Contains(days, day) {
			days = append(days, day)
		}
	}
	return days, len(days) > 0
}

// timezoneOffsetModifier converts captures to local time with the zone's current offset.
func timezoneOffsetModifier(loc *time.Location) string {
	_, offset := time.Now().In(loc).Zone()
	return fmt.Sprintf("%+d seconds", offset)
}

// Simple function to return a size in bytes, eg 2kb, 4MB or 1.5m.
//
// K, k, Kb, KB, kB and kb are treated as Kilobytes.
// M, m, Mb, MB and mb are treated as Megabytes.
func sizeToBytes(v string) uint64 {
	v = strings.ToLower(v)
	re := regexp.MustCompile(`^(\d+)(\.\d+)?\s?([a-z]{1,2})?$`)

	m := re.FindAllStringSubmatch(v, -1)
	if len(m) == 0 {
		return 0
	}

	val := fmt.Sprintf("%s%s", m[0][1], m[0][2])
	unit := m[0][3]

	i, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
	if err != nil {
		return 0
	}

	if unit == "" || unit == "b" {
		return uint64(i)
	}

	if unit == "k" || unit == "kb" {
		return uint64(i * 1024)
	}

	if unit == "m" || unit == "mb" {
		return uint64(i * 1024 * 1024)
	}

	if unit == "g" || unit == "gb" {
		return uint64(i * 1024 * 1024 * 1024)
	}

	return 0
}
