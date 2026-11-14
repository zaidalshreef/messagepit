package twilio

import (
	"errors"
	"net/url"
	"strings"
	"time"
)

func requestedSMSSchedule(form url.Values, service string, now time.Time) (*time.Time, error) {
	for _, expected := range []string{"ScheduleType", "SendAt"} {
		for field := range form {
			if field != expected && strings.EqualFold(field, expected) {
				return nil, errors.New("invalid scheduled message field name")
			}
		}
	}
	types, hasType := form["ScheduleType"]
	times, hasTime := form["SendAt"]
	if !hasType && !hasTime {
		return nil, nil
	}
	if len(types) != 1 || len(times) != 1 || types[0] != "fixed" || !validMessagingServiceSID(service) {
		return nil, errors.New("scheduled messages require ScheduleType=fixed, SendAt and a MessagingServiceSid")
	}
	due, err := time.Parse(time.RFC3339Nano, times[0])
	if err != nil || due.Before(now.Add(15*time.Minute)) || due.After(now.Add(35*24*time.Hour)) {
		return nil, errors.New("SendAt must be an ISO-8601 timestamp between 15 minutes and 35 days ahead")
	}
	due = due.UTC().Truncate(time.Millisecond)
	return &due, nil
}
