package mailadapter

import (
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/http/httpguts"
)

// ParseScheduledTime validates a local capture date and returns zero for past dates.
func ParseScheduledTime(value string, now time.Time) (time.Time, error) {
	if len(value) == 0 || len(value) > 128 || !utf8.ValidString(value) || !httpguts.ValidHeaderFieldValue(value) || strings.ContainsFunc(value, unicode.IsControl) {
		return time.Time{}, errors.New("invalid scheduled time")
	}
	parts := strings.Fields(value)
	if len(parts) == 0 {
		return time.Time{}, errors.New("invalid scheduled time")
	}
	zone := parts[len(parts)-1]
	if zone != "UT" && zone != "UTC" && zone != "GMT" {
		if len(zone) != 5 || zone[0] != '+' && zone[0] != '-' {
			return time.Time{}, errors.New("scheduled time requires a numeric timezone")
		}
		for _, digit := range zone[1:] {
			if digit < '0' || digit > '9' {
				return time.Time{}, errors.New("invalid scheduled timezone")
			}
		}
		hours := int(zone[1]-'0')*10 + int(zone[2]-'0')
		minutes := int(zone[3]-'0')*10 + int(zone[4]-'0')
		if hours >= 24 || minutes >= 60 {
			return time.Time{}, errors.New("invalid scheduled timezone")
		}
	}
	due, err := mail.ParseDate(value)
	if err != nil || due.After(now.Add(7*24*time.Hour)) {
		return time.Time{}, errors.New("invalid scheduled time")
	}
	if !due.After(now) {
		return time.Time{}, nil
	}
	return due.UTC(), nil
}
