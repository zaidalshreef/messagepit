package storage

import (
	"errors"
	"mime"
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

// ValidSMSMediaContentType checks a declared type without inspecting media bytes.
func ValidSMSMediaContentType(value string) bool {
	if len(value) == 0 || len(value) > 255 || strings.TrimSpace(value) != value {
		return false
	}
	mediaType, params, err := mime.ParseMediaType(value)
	if err != nil || len(params) != 0 || !strings.EqualFold(value, mediaType) || strings.Count(mediaType, "/") != 1 {
		return false
	}
	parts := strings.SplitN(mediaType, "/", 2)
	return parts[0] != "" && parts[1] != "" && !strings.Contains(mediaType, "*")
}
