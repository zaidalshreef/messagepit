package storage

import (
	"errors"
	"net/url"
	"strings"
	"unicode/utf8"
)

const (
	MaxSMSMediaURLs     = 10
	MaxSMSMediaURLBytes = 8192
)

// ValidateSMSMediaURLs checks captured references without contacting them.
func ValidateSMSMediaURLs(media []string) error {
	if len(media) > MaxSMSMediaURLs {
		return errors.New("too many media URLs")
	}
	for _, raw := range media {
		if len(raw) == 0 || len(raw) > MaxSMSMediaURLBytes || !utf8.ValidString(raw) || strings.TrimSpace(raw) != raw {
			return errors.New("invalid media URL")
		}
		parsed, err := url.ParseRequestURI(raw)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
			return errors.New("invalid media URL")
		}
	}
	return nil
}
