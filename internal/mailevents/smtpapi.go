package mailevents

import (
	"bytes"
	"encoding/json"
	"strings"
)

// SMTPAPIHeader is the header real SendGrid uses to carry categories and
// custom_args through an SMTP hop. MessagePit reuses it so the SendGrid v3
// handler can hand that metadata to the storage layer without a side channel.
const SMTPAPIHeader = "X-SMTPAPI"

// ScenarioHeader is a MessagePit extension: it pins the lifecycle branch
// explicitly instead of deriving it from the recipient address.
const ScenarioHeader = "X-MessagePit-Scenario"

// smtpAPI is the subset of the X-SMTPAPI payload MessagePit understands.
type smtpAPI struct {
	Category   []string          `json:"category,omitempty"`
	UniqueArgs map[string]string `json:"unique_args,omitempty"`
}

// BuildSMTPAPI renders an X-SMTPAPI header value. Returns "" when there is
// nothing to carry, so callers can skip writing the header entirely.
func BuildSMTPAPI(categories []string, uniqueArgs map[string]string) string {
	if len(categories) == 0 && len(uniqueArgs) == 0 {
		return ""
	}

	b, err := json.Marshal(smtpAPI{Category: categories, UniqueArgs: uniqueArgs})
	if err != nil {
		return ""
	}

	// Header values must stay on one line; JSON encoding already escapes
	// CR/LF inside strings, but be explicit about the invariant.
	return strings.NewReplacer("\r", "", "\n", "").Replace(string(b))
}

// ParseSMTPAPI extracts categories and custom_args from an X-SMTPAPI value.
// A malformed value yields empty results rather than an error — the header is
// advisory metadata, not something worth failing a capture over.
func ParseSMTPAPI(value string) ([]string, map[string]string) {
	categories, uniqueArgs, _ := ParseSMTPAPIForEvent(value)
	return categories, uniqueArgs
}

// ParseSMTPAPIForEvent also reports whether a single category was a string.
func ParseSMTPAPIForEvent(value string) ([]string, map[string]string, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil, false
	}

	var parsed struct {
		Category   json.RawMessage   `json:"category"`
		UniqueArgs map[string]string `json:"unique_args"`
	}
	if err := json.Unmarshal([]byte(value), &parsed); err != nil {
		return nil, nil, false
	}
	category := bytes.TrimSpace(parsed.Category)
	if len(category) == 0 || bytes.Equal(category, []byte("null")) {
		return nil, parsed.UniqueArgs, false
	}
	if category[0] == '"' {
		var name string
		if err := json.Unmarshal(category, &name); err != nil {
			return nil, nil, false
		}
		return []string{name}, parsed.UniqueArgs, true
	}
	var categories []string
	if err := json.Unmarshal(category, &categories); err != nil {
		return nil, nil, false
	}
	return categories, parsed.UniqueArgs, false
}

// EventMetadata applies the notification ID fallback used by captured events.
func EventMetadata(smtpAPI, notification string) ([]string, map[string]string, bool) {
	categories, arguments, scalar := ParseSMTPAPIForEvent(smtpAPI)
	if notification != "" {
		if arguments == nil {
			arguments = map[string]string{}
		}
		if _, exists := arguments["notification_id"]; !exists {
			arguments["notification_id"] = notification
		}
	}
	return categories, arguments, scalar
}
