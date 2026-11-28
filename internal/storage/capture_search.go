package storage

import (
	"strconv"
	"strings"
	"time"

	"github.com/araddon/dateparse"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/tools"
)

// searchLocation resolves the zone date and time operators are evaluated in.
func searchLocation(timezone string) *time.Location {
	if timezone == "" {
		return time.Local
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		logger.Log().Warnf("ignoring invalid timezone:\"%s\"", timezone)
		return time.Local
	}
	return location
}

// timeSearchCondition translates the date and time operators shared by every
// channel into a condition on column (Unix milliseconds). handled reports whether
// the token is one of them; an empty condition means its value is ignored.
func timeSearchCondition(lw, w string, loc *time.Location, column string) (condition string, args []any, handled bool) {
	switch {
	case strings.HasPrefix(lw, "after:"), strings.HasPrefix(lw, "before:"):
		name, value, _ := strings.Cut(w, ":")
		// Case is kept so ISO date-times such as 2026-11-28T09:30 still parse.
		value = cleanStringPreserveCase(value)
		if value == "" {
			return "", nil, true
		}
		parsed, err := dateparse.ParseIn(value, loc)
		if err != nil {
			logger.Log().Warnf("ignoring invalid %s: date \"%s\"", strings.ToLower(name), value)
			return "", nil, true
		}
		if strings.HasPrefix(lw, "after:") {
			return column + " >= ?", []any{parsed.UnixMilli()}, true
		}
		return column + " <= ?", []any{parsed.UnixMilli()}, true
	case strings.HasPrefix(lw, "newer_than:"), strings.HasPrefix(lw, "older_than:"):
		duration, ok := relativeSearchDuration(lw[len("newer_than:"):])
		if !ok {
			logger.Log().Warnf("ignoring invalid relative date \"%s\"", w)
			return "", nil, true
		}
		threshold := time.Now().Add(-duration).UnixMilli()
		if strings.HasPrefix(lw, "newer_than:") {
			return column + " >= ?", []any{threshold}, true
		}
		return column + " < ?", []any{threshold}, true
	case strings.HasPrefix(lw, "on:"):
		start, end, ok := searchCalendarDay(cleanString(w[3:]), loc)
		if !ok {
			logger.Log().Warnf("ignoring invalid on: date \"%s\"", w)
			return "", nil, true
		}
		return column + " >= ? AND " + column + " < ?", []any{start, end}, true
	case strings.HasPrefix(lw, "hour:"):
		from, to, ok := searchHourRange(cleanString(w[5:]))
		if !ok {
			logger.Log().Warnf("ignoring invalid hour: range \"%s\"", w)
			return "", nil, true
		}
		offset := timezoneOffsetModifier(loc)
		hour := `CAST(strftime('%H', ` + column + ` / 1000, 'unixepoch', ?) AS INTEGER)`
		join := " AND "
		if from > to {
			join = " OR "
		}
		return hour + " >= ?" + join + hour + " < ?", []any{offset, from, offset, to}, true
	case strings.HasPrefix(lw, "day:"):
		days, ok := searchWeekdays(cleanString(w[4:]))
		if !ok {
			logger.Log().Warnf("ignoring invalid day: list \"%s\"", w)
			return "", nil, true
		}
		args := []any{timezoneOffsetModifier(loc)}
		for _, day := range days {
			args = append(args, day)
		}
		placeholders := strings.TrimSuffix(strings.Repeat("?, ", len(days)), ", ")
		return `CAST(strftime('%w', ` + column + ` / 1000, 'unixepoch', ?) AS INTEGER) IN (` + placeholders + `)`, args, true
	}
	return "", nil, false
}

// searchTerm is one token of a scoped search; -term and !term exclude matches.
type searchTerm struct {
	word, lower string
	exclude     bool
}

func scopedSearchTerms(query string) []searchTerm {
	var terms []searchTerm
	for _, w := range tools.ArgsParser(query) {
		exclude := false
		if len(w) > 1 && (strings.HasPrefix(w, "-") || strings.HasPrefix(w, "!")) {
			exclude = true
			w = w[1:]
		}
		if strings.TrimSpace(w) == "" {
			continue
		}
		terms = append(terms, searchTerm{word: w, lower: strings.ToLower(w), exclude: exclude})
	}
	return terms
}

// searchConditions ANDs the conditions of a scoped search together.
type searchConditions struct {
	parts []string
	args  []any
}

// add treats a NULL condition as a non-match, so excluding it keeps the row.
func (c *searchConditions) add(exclude bool, condition string, args ...any) {
	if exclude {
		condition = "NOT IFNULL((" + condition + "), 0)"
	} else {
		condition = "(" + condition + ")"
	}
	c.parts = append(c.parts, condition)
	c.args = append(c.args, args...)
}

// like matches value literally and case-insensitively (ASCII) in any of the columns.
func (c *searchConditions) like(exclude bool, value string, columns ...string) {
	if strings.TrimSpace(value) == "" {
		return
	}
	pattern := literalSearchPattern(value)
	parts := make([]string, len(columns))
	args := make([]any, len(columns))
	for i, column := range columns {
		parts[i] = column + ` LIKE ? ESCAPE '\'`
		args[i] = pattern
	}
	c.add(exclude, strings.Join(parts, " OR "), args...)
}

func (c *searchConditions) sql() (string, []any) {
	if len(c.parts) == 0 {
		return "1 = 1", nil
	}
	return strings.Join(c.parts, " AND "), c.args
}

func smsHasMediaSQL(alias string) string {
	return "json_valid(" + alias + ".MediaURLs) AND json_array_length(" + alias + ".MediaURLs) > 0"
}

// scopedSMSSearchCondition parses an environment SMS search. Free text matches
// the ID, numbers or body; from:, to:, body: and service: match one field.
func scopedSMSSearchCondition(query, timezone string) (string, []any) {
	loc := searchLocation(timezone)
	var c searchConditions
	for _, term := range scopedSearchTerms(query) {
		w, lw := term.word, term.lower
		if condition, args, handled := timeSearchCondition(lw, w, loc, "m.Created"); handled {
			if condition != "" {
				c.add(term.exclude, condition, args...)
			}
			continue
		}
		switch {
		case strings.HasPrefix(lw, "from:"):
			c.like(term.exclude, w[5:], "m.FromNumber")
		case strings.HasPrefix(lw, "to:"):
			c.like(term.exclude, w[3:], "m.ToNumber")
		case strings.HasPrefix(lw, "body:"):
			c.like(term.exclude, w[5:], "m.Body")
		case strings.HasPrefix(lw, "service:"):
			c.like(term.exclude, w[8:], "m.MessagingServiceSID")
		case lw == "is:read":
			c.add(term.exclude, "m.Read = 1")
		case lw == "is:unread":
			c.add(term.exclude, "m.Read = 0")
		case lw == "is:inbound", lw == "is:outbound":
			c.add(term.exclude, "m.Direction = ?", lw[3:])
		case lw == "is:scheduled":
			c.add(term.exclude, "COALESCE(CAST(m.ScheduledAt AS TEXT), '') <> ''")
		case lw == "has:media":
			c.add(term.exclude, smsHasMediaSQL("m"))
		case strings.HasPrefix(lw, "longer:"), strings.HasPrefix(lw, "shorter:"):
			name, value, _ := strings.Cut(lw, ":")
			length, err := strconv.Atoi(value)
			if err != nil || length < 0 {
				logger.Log().Warnf("ignoring invalid %s: length \"%s\"", name, value)
				continue
			}
			operator := " > ?"
			if name == "shorter" {
				operator = " < ?"
			}
			c.add(term.exclude, smsBodyLengthSQL+operator, length)
		default:
			c.like(term.exclude, w, "m.ID", "m.FromNumber", "m.ToNumber", "m.Body")
		}
	}
	return c.sql()
}

// webhookBodyContainsSQL matches bytes case-insensitively without LIKE wildcards.
const webhookBodyContainsSQL = `instr(CAST(lower(CAST(m.Body AS TEXT)) AS BLOB), CAST(lower(?) AS BLOB)) > 0`

// scopedWebhookSearchCondition parses an environment webhook search. Free text
// matches the request line, content type, source IP, body and non-credential headers.
func scopedWebhookSearchCondition(query, timezone string) (string, []any) {
	loc := searchLocation(timezone)
	var c searchConditions
	for _, term := range scopedSearchTerms(query) {
		w, lw := term.word, term.lower
		if condition, args, handled := timeSearchCondition(lw, w, loc, "m.Created"); handled {
			if condition != "" {
				c.add(term.exclude, condition, args...)
			}
			continue
		}
		switch {
		case strings.HasPrefix(lw, "method:"):
			methods := strings.FieldsFunc(strings.ToUpper(w[7:]), func(r rune) bool { return r == ',' || r == ' ' })
			if len(methods) == 0 {
				continue
			}
			args := make([]any, len(methods))
			for i, method := range methods {
				args[i] = method
			}
			c.add(term.exclude, "UPPER(m.Method) IN ("+strings.TrimSuffix(strings.Repeat("?, ", len(methods)), ", ")+")", args...)
		case strings.HasPrefix(lw, "path:"):
			c.like(term.exclude, w[5:], "m.Path", "m.EscapedPath")
		case strings.HasPrefix(lw, "query:"):
			c.like(term.exclude, w[6:], "m.Query")
		case strings.HasPrefix(lw, "content-type:"):
			c.like(term.exclude, w[13:], "m.ContentType")
		case strings.HasPrefix(lw, "type:"):
			c.like(term.exclude, w[5:], "m.ContentType")
		case strings.HasPrefix(lw, "ip:"):
			c.like(term.exclude, w[3:], "m.SourceIP")
		case strings.HasPrefix(lw, "host:"):
			c.like(term.exclude, w[5:], "m.Authority")
		case strings.HasPrefix(lw, "header:"):
			if strings.TrimSpace(w[7:]) == "" {
				continue
			}
			predicate, args := scopedWebhookHeaderSearch(literalSearchPattern(w[7:]))
			c.add(term.exclude, predicate, args...)
		case strings.HasPrefix(lw, "body:"):
			if w[5:] == "" {
				continue
			}
			c.add(term.exclude, webhookBodyContainsSQL, w[5:])
		case lw == "is:read":
			c.add(term.exclude, "m.Read = 1")
		case lw == "is:unread":
			c.add(term.exclude, "m.Read = 0")
		case strings.HasPrefix(lw, "larger:"), strings.HasPrefix(lw, "smaller:"):
			name, value, _ := strings.Cut(lw, ":")
			size := sizeToBytes(cleanString(value))
			if size == 0 {
				logger.Log().Warnf("ignoring invalid %s: size \"%s\"", name, value)
				continue
			}
			operator := " > ?"
			if name == "smaller" {
				operator = " < ?"
			}
			c.add(term.exclude, "IFNULL(m.BodySize, 0)"+operator, size)
		default:
			pattern := literalSearchPattern(w)
			headerSearch, headerArgs := scopedWebhookHeaderSearch(pattern)
			fields := []string{"m.Method", "m.Path", "m.Authority", "m.EscapedPath", "m.Query", "m.ContentType", "m.SourceIP"}
			parts := make([]string, 0, len(fields)+2)
			args := make([]any, 0, len(fields)+1+len(headerArgs))
			for _, field := range fields {
				parts = append(parts, field+` LIKE ? ESCAPE '\'`)
				args = append(args, pattern)
			}
			parts = append(parts, webhookBodyContainsSQL, headerSearch)
			args = append(append(args, w), headerArgs...)
			c.add(term.exclude, strings.Join(parts, " OR "), args...)
		}
	}
	return c.sql()
}
