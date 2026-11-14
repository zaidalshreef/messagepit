package twilio

import (
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/internal/storage"
)

// smsListDates retains the requested values for links and binds them to cursors.
type smsListDates struct {
	exact, before, after string
	lower, upper         *time.Time
}

func parseSMSListDates(values url.Values) (smsListDates, error) {
	filter := smsListDates{exact: values.Get("DateSent"), before: values.Get("DateSent<"), after: values.Get("DateSent>")}
	invalid := errors.New("invalid message list parameters")
	for _, key := range []string{"DateSent", "DateSent<", "DateSent>"} {
		if !values.Has(key) {
			continue
		}
		value := values.Get(key)
		op := key
		if key == "DateSent" {
			switch {
			case strings.HasPrefix(value, "<="):
				op, value = "DateSent<", strings.TrimPrefix(value, "<=")
			case strings.HasPrefix(value, ">="):
				op, value = "DateSent>", strings.TrimPrefix(value, ">=")
			}
		}
		day, err := time.Parse(time.DateOnly, value)
		if err != nil {
			day, err = time.Parse(time.RFC3339, value)
		}
		if err != nil {
			return smsListDates{}, invalid
		}
		day = day.UTC()
		day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
		end := day.AddDate(0, 0, 1)
		if op != "DateSent<" && (filter.lower == nil || day.After(*filter.lower)) {
			filter.lower = &day
		}
		if op != "DateSent>" && (filter.upper == nil || end.Before(*filter.upper)) {
			filter.upper = &end
		}
	}
	return filter, nil
}

func (filter smsListDates) values() url.Values {
	values := make(url.Values)
	if filter.exact != "" {
		values.Set("DateSent", filter.exact)
	}
	if filter.before != "" {
		values.Set("DateSent<", filter.before)
	}
	if filter.after != "" {
		values.Set("DateSent>", filter.after)
	}
	return values
}

func (filter smsListDates) matches(message storage.SMSMessage, now time.Time) bool {
	step, _ := simulatedState(message, now)
	sent, ok := simulatedSentTime(message, step.Status)
	return ok && (filter.lower == nil || !sent.Before(*filter.lower)) && (filter.upper == nil || sent.Before(*filter.upper))
}
