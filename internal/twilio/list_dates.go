package twilio

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/internal/storage"
)

// smsListDates retains requested values for pagination and lower/upper bounds.
type smsListDates struct {
	exact, before, after string
	lower, upper         *time.Time
}

// Include any comparison prefix in the bound: original values are retained in links and cursors.
const maxSMSDateFilterBytes = 64

type smsBeforeBoundary bool

const (
	beforeMidnight smsBeforeBoundary = false
	beforeDayEnd   smsBeforeBoundary = true
)

func parseSMSListDates(values url.Values) (smsListDates, error) {
	return parseSMSDateFilter(values, "DateSent", beforeDayEnd)
}

// Media's documented before bound is midnight, while message-list dates
// preserve the existing inclusive-day behavior.
func parseSMSDateFilter(values url.Values, name string, boundary smsBeforeBoundary) (smsListDates, error) {
	filter := smsListDates{exact: values.Get(name), before: values.Get(name + "<"), after: values.Get(name + ">")}
	invalid := errors.New("invalid message list parameters")
	for _, key := range []string{name, name + "<", name + ">"} {
		if !values.Has(key) {
			continue
		}
		value := values.Get(key)
		if len(value) > maxSMSDateFilterBytes {
			return smsListDates{}, invalid
		}
		op := key
		if key == name {
			switch {
			case strings.HasPrefix(value, "<="):
				op, value = name+"<", strings.TrimPrefix(value, "<=")
			case strings.HasPrefix(value, ">="):
				op, value = name+">", strings.TrimPrefix(value, ">=")
			}
		}
		day, err := time.Parse(time.DateOnly, value)
		if err != nil {
			day, err = time.Parse(time.RFC3339, value)
			if err == nil && !validSMSDateOffset(value) {
				return smsListDates{}, invalid
			}
		}
		if err != nil {
			return smsListDates{}, invalid
		}
		day = day.UTC()
		day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
		end := day.AddDate(0, 0, 1)
		if op == name+"<" && boundary == beforeMidnight {
			// A one-nanosecond exclusive bound includes exactly midnight.
			end = day.Add(time.Nanosecond)
		}
		if op != name+"<" && (filter.lower == nil || day.After(*filter.lower)) {
			filter.lower = &day
		}
		if op != name+">" && (filter.upper == nil || end.Before(*filter.upper)) {
			filter.upper = &end
		}
	}
	return filter, nil
}

// Go accepts timezone components of 24 hours or 60 minutes for compatibility;
// RFC 3339 requires hours below 24 and minutes below 60.
func validSMSDateOffset(value string) bool {
	if strings.HasSuffix(value, "Z") {
		return true
	}
	if len(value) < 6 {
		return false
	}
	zone := value[len(value)-6:]
	hour, hourErr := strconv.Atoi(zone[1:3])
	minute, minuteErr := strconv.Atoi(zone[4:6])
	return (zone[0] == '+' || zone[0] == '-') && zone[3] == ':' && hourErr == nil && minuteErr == nil && hour >= 0 && hour < 24 && minute >= 0 && minute < 60
}

func (filter smsListDates) values() url.Values {
	return filter.valuesFor("DateSent")
}

func (filter smsListDates) valuesFor(name string) url.Values {
	values := make(url.Values)
	if filter.exact != "" {
		values.Set(name, filter.exact)
	}
	if filter.before != "" {
		values.Set(name+"<", filter.before)
	}
	if filter.after != "" {
		values.Set(name+">", filter.after)
	}
	return values
}

func (filter smsListDates) matches(message storage.SMSMessage, now time.Time) bool {
	step, _ := simulatedState(message, now)
	sent, ok := simulatedSentTime(message, step.Status)
	return ok && filter.matchesTime(sent)
}

func (filter smsListDates) matchesTime(value time.Time) bool {
	return (filter.lower == nil || !value.Before(*filter.lower)) && (filter.upper == nil || value.Before(*filter.upper))
}
