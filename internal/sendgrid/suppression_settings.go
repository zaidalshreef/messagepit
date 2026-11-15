package sendgrid

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/qa"
)

func suppressionBypassSetting(name string) (all, recognized bool) {
	switch {
	case strings.EqualFold(name, "bypass_list_management"):
		return true, true
	case strings.EqualFold(name, "bypass_spam_management"), strings.EqualFold(name, "bypass_bounce_management"), strings.EqualFold(name, "bypass_unsubscribe_management"):
		return false, true
	default:
		return false, false
	}
}

// parseSuppressionBypass supports the complete local list bypass. The narrower
// options cannot be simulated until the local list stores separate reasons.
func parseSuppressionBypass(raw json.RawMessage) (bool, error) {
	if len(raw) == 0 {
		return false, nil
	}
	var settings map[string]json.RawMessage
	if !uniqueRequestObject(raw) || json.Unmarshal(raw, &settings) != nil {
		return false, errors.New("invalid mail_settings")
	}
	bypass := false
	for name, value := range settings {
		all, recognized := suppressionBypassSetting(name)
		if !recognized {
			continue
		}
		invalid := errors.New("invalid mail_settings." + name)
		if !utf8.Valid(value) || !qa.ValidJSONSurrogates(value) || !uniqueRequestObject(value) {
			return false, invalid
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(value, &fields) != nil {
			return false, invalid
		}
		enabled := false
		for field, input := range fields {
			if !strings.EqualFold(field, "enable") {
				return false, invalid
			}
			var flag *bool
			if json.Unmarshal(input, &flag) != nil || flag == nil {
				return false, invalid
			}
			enabled = *flag
		}
		if !all && enabled {
			return false, errors.New("mail_settings." + name + " is not supported in this local environment")
		}
		if all {
			bypass = enabled
		}
	}
	return bypass, nil
}
