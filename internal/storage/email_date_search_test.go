package storage

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestEnvironmentEmailRelativeDateSearch(t *testing.T) {
	setup("email_relative_dates")
	defer Close()
	ctx := context.Background()
	environmentID := newSearchTestEnvironment(t, ctx, "Relative dates")
	headers := "From: a@example.test\r\nTo: b@example.test\r\nSubject: relative"
	now := time.Now()
	days := storeEmailAt(t, ctx, environmentID, headers, "days", now.Add(-72*time.Hour).UnixMilli())
	hours := storeEmailAt(t, ctx, environmentID, headers, "hours", now.Add(-5*time.Hour).UnixMilli())
	minutes := storeEmailAt(t, ctx, environmentID, headers, "minutes", now.Add(-20*time.Minute).UnixMilli())
	for query, want := range map[string][]string{
		"newer_than:30m":    {minutes},
		"newer_than:1h":     {minutes},
		"newer_than:6h":     {hours, minutes},
		"newer_than:2w":     {days, hours, minutes},
		"older_than:1d":     {days},
		"older_than:10m":    {days, hours, minutes},
		"-newer_than:1h":    {days, hours},
		"-older_than:1d":    {hours, minutes},
		"newer_than:bogus":  {days, hours, minutes},
		"newer_than:99999w": {days, hours, minutes},
	} {
		if got := emailPageIDs(t, ctx, environmentID, query, "UTC", "oldest", 50); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", query, got, want)
		}
	}
}

func TestEnvironmentEmailCalendarDaySearchUsesTimezone(t *testing.T) {
	setup("email_calendar_days")
	defer Close()
	ctx := context.Background()
	environmentID := newSearchTestEnvironment(t, ctx, "Calendar days")
	riyadh, err := time.LoadLocation("Asia/Riyadh")
	if err != nil {
		t.Skip("timezone database unavailable")
	}
	headers := "From: a@example.test\r\nTo: b@example.test\r\nSubject: calendar"
	local := time.Now().In(riyadh)
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, riyadh)
	today := storeEmailAt(t, ctx, environmentID, headers, "today", midnight.Add(30*time.Second).UnixMilli())
	yesterday := storeEmailAt(t, ctx, environmentID, headers, "yesterday", midnight.Add(-time.Minute).UnixMilli())
	earlier := storeEmailAt(t, ctx, environmentID, headers, "earlier", midnight.Add(-26*time.Hour).UnixMilli())
	explicit := midnight.AddDate(0, 0, -1).Format("2006-01-02")
	for query, want := range map[string][]string{
		"on:today":          {today},
		"on:yesterday":      {yesterday},
		"on:" + explicit:    {yesterday},
		"-on:today":         {earlier, yesterday},
		"on:not-a-date":     {earlier, yesterday, today},
		"after:" + explicit: {yesterday, today},
	} {
		if got := emailPageIDs(t, ctx, environmentID, query, "Asia/Riyadh", "oldest", 50); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", query, got, want)
		}
	}
	// 01:00 in Riyadh on 10 March 2024 is still 9 March in UTC.
	early := storeEmailAt(t, ctx, environmentID, headers, "early", time.Date(2024, time.March, 10, 1, 0, 0, 0, riyadh).UnixMilli())
	if got := emailPageIDs(t, ctx, environmentID, "on:2024-03-10", "Asia/Riyadh", "oldest", 50); !reflect.DeepEqual(got, []string{early}) {
		t.Errorf("Riyadh calendar day: got %v", got)
	}
	if got := emailPageIDs(t, ctx, environmentID, "on:2024-03-09", "UTC", "oldest", 50); !reflect.DeepEqual(got, []string{early}) {
		t.Errorf("UTC calendar day: got %v", got)
	}
}

func TestEnvironmentEmailTimeOfDayAndWeekdaySearch(t *testing.T) {
	setup("email_time_of_day")
	defer Close()
	ctx := context.Background()
	environmentID := newSearchTestEnvironment(t, ctx, "Time of day")
	riyadh, err := time.LoadLocation("Asia/Riyadh")
	if err != nil {
		t.Skip("timezone database unavailable")
	}
	headers := "From: a@example.test\r\nTo: b@example.test\r\nSubject: clock"
	at := func(day, hour, minute int) int64 {
		return time.Date(2026, time.November, day, hour, minute, 0, 0, riyadh).UnixMilli()
	}
	// 20 November 2026 is a Friday, 21 a Saturday and 23 a Monday.
	fridayMorning := storeEmailAt(t, ctx, environmentID, headers, "friday-morning", at(20, 8, 30))
	fridayAfternoon := storeEmailAt(t, ctx, environmentID, headers, "friday-afternoon", at(20, 14, 15))
	fridayNight := storeEmailAt(t, ctx, environmentID, headers, "friday-night", at(20, 23, 10))
	saturday := storeEmailAt(t, ctx, environmentID, headers, "saturday", at(21, 10, 0))
	monday := storeEmailAt(t, ctx, environmentID, headers, "monday", at(23, 17, 0))
	all := []string{fridayMorning, fridayAfternoon, fridayNight, saturday, monday}
	for query, want := range map[string][]string{
		"hour:9-17":         {fridayAfternoon, saturday},
		"hour:8":            {fridayMorning},
		"hour:22-6":         {fridayNight},
		"-hour:9-17":        {fridayMorning, fridayNight, monday},
		"hour:17-18":        {monday},
		"hour:25":           all,
		"hour:9-9":          all,
		"day:mon":           {monday},
		"day:fri,sat":       {fridayMorning, fridayAfternoon, fridayNight, saturday},
		"day:Friday":        {fridayMorning, fridayAfternoon, fridayNight},
		"-day:fri":          {saturday, monday},
		"day:someday":       all,
		"day:sat hour:9-12": {saturday},
	} {
		if got := emailPageIDs(t, ctx, environmentID, query, "Asia/Riyadh", "oldest", 50); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", query, got, want)
		}
	}
}

func TestEnvironmentEmailDateTimeBoundsAndSizeUnits(t *testing.T) {
	setup("email_datetime_bounds")
	defer Close()
	ctx := context.Background()
	environmentID := newSearchTestEnvironment(t, ctx, "Date-time bounds")
	riyadh, err := time.LoadLocation("Asia/Riyadh")
	if err != nil {
		t.Skip("timezone database unavailable")
	}
	headers := "From: a@example.test\r\nTo: b@example.test\r\nSubject: bounds"
	at := func(hour int) int64 { return time.Date(2026, 11, 20, hour, 0, 0, 0, riyadh).UnixMilli() }
	morning := storeEmailAt(t, ctx, environmentID, headers, "small", at(8))
	noon := storeEmailAt(t, ctx, environmentID, headers, strings.Repeat("x", 2000), at(12))
	evening := storeEmailAt(t, ctx, environmentID, headers, "small", at(18))
	for query, want := range map[string][]string{
		"after:2026-11-20T10:00":                             {noon, evening},
		"before:2026-11-20T10:00":                            {morning},
		`after:"2026-11-20 10:00" before:"2026-11-20 15:00"`: {noon},
		"after:2026-11-20T10:00 before:2026-11-20T15:00":     {noon},
		"-after:2026-11-20T10:00":                            {morning},
		"larger:1000B":                                       {noon},
		"larger:1000b":                                       {noon},
		"smaller:1000B":                                      {morning, evening},
		"smaller:1GB":                                        {morning, noon, evening},
		"larger:1g":                                          nil,
	} {
		if got := emailPageIDs(t, ctx, environmentID, query, "Asia/Riyadh", "oldest", 50); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", query, got, want)
		}
	}
}
