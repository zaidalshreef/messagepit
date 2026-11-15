package storage

import (
	"encoding/json"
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

// decodeSMSMediaOrdinals keeps legacy positions and rejects malformed mappings.
func decodeSMSMediaOrdinals(value string, count int) ([]int, error) {
	if count < 0 || count > MaxSMSMediaURLs || len(value) > 64 {
		return nil, unreadableCapture("SMS")
	}
	if value == "" {
		ordinals := make([]int, count)
		for i := range ordinals {
			ordinals[i] = i
		}
		return ordinals, nil
	}
	var encoded []*int
	if err := json.Unmarshal([]byte(value), &encoded); err != nil || encoded == nil || len(encoded) != count {
		return nil, unreadableCapture("SMS")
	}
	ordinals := make([]int, 0, len(encoded))
	previous := -1
	for _, item := range encoded {
		if item == nil {
			return nil, unreadableCapture("SMS")
		}
		ordinal := *item
		if ordinal <= previous || ordinal >= MaxSMSMediaURLs {
			return nil, unreadableCapture("SMS")
		}
		ordinals = append(ordinals, ordinal)
		previous = ordinal
	}
	return ordinals, nil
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

// decodeDeclaredSMSMediaTypes preserves legacy empty data and rejects corrupt alignment.
func decodeDeclaredSMSMediaTypes(value, direction string, mediaCount int) ([]string, error) {
	const maxEncodedTypes = MaxSMSMediaURLs*(255*6+3) + 2
	if len(value) > maxEncodedTypes {
		return nil, unreadableCapture("SMS")
	}
	var declared []string
	if err := json.Unmarshal([]byte(value), &declared); err != nil || declared == nil {
		return nil, unreadableCapture("SMS")
	}
	if len(declared) == 0 {
		return nil, nil
	}
	if direction != "inbound" || len(declared) != mediaCount || len(declared) > MaxSMSMediaURLs {
		return nil, unreadableCapture("SMS")
	}
	for _, contentType := range declared {
		if !ValidSMSMediaContentType(contentType) {
			return nil, unreadableCapture("SMS")
		}
	}
	return declared, nil
}
