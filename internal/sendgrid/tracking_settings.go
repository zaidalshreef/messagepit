package sendgrid

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
)

// parseTrackingSettings records only explicitly requested settings. It does not
// insert tracking resources or invent account defaults.
func parseTrackingSettings(raw json.RawMessage) (*storage.EmailTracking, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	invalid := errors.New("invalid or unsupported tracking_settings")
	if !utf8.Valid(raw) || !qa.ValidJSONSurrogates(raw) || !uniqueRequestObject(raw) {
		return nil, invalid
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return nil, invalid
	}
	tracking := &storage.EmailTracking{}
	for name, data := range fields {
		if !uniqueRequestObject(data) {
			return nil, invalid
		}
		var options map[string]json.RawMessage
		if json.Unmarshal(data, &options) != nil {
			return nil, invalid
		}
		for key, rawValue := range options {
			var value *bool
			if json.Unmarshal(rawValue, &value) != nil || value == nil {
				return nil, invalid
			}
			switch strings.ToLower(name) + "." + strings.ToLower(key) {
			case "open_tracking.enable":
				tracking.Opens = value
			case "click_tracking.enable":
				tracking.Clicks = value
			case "click_tracking.enable_text":
				tracking.TextClicks = value
			default:
				return nil, invalid
			}
		}
		if !strings.EqualFold(name, "open_tracking") && !strings.EqualFold(name, "click_tracking") {
			return nil, invalid
		}
	}
	if tracking.Opens == nil && tracking.Clicks == nil && tracking.TextClicks == nil {
		return nil, nil
	}
	return tracking, nil
}
