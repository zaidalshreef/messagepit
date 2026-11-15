package smtpd

import (
	"encoding/json"
	"strings"
)

// smtpAPISuppressionBypass recognizes only the complete local-list bypass.
// Other filters keep their existing behavior on ordinary, unexpanded messages.
func smtpAPISuppressionBypass(raw json.RawMessage, strict bool) (bool, error) {
	if len(raw) == 0 {
		return false, nil
	}
	var filters map[string]json.RawMessage
	if json.Unmarshal(raw, &filters) != nil || filters == nil {
		if strict {
			return false, errSMTPAPI
		}
		return false, nil
	}
	var bypass json.RawMessage
	found := false
	for name, value := range filters {
		if strings.EqualFold(name, "bypass_list_management") {
			if found {
				return false, errSMTPAPI
			}
			found, bypass = true, value
		} else if strict {
			return false, errSMTPAPI
		}
	}
	if !found {
		if strict {
			return false, errSMTPAPI
		}
		return false, nil
	}
	var filterFields map[string]json.RawMessage
	if json.Unmarshal(bypass, &filterFields) != nil || filterFields == nil {
		return false, errSMTPAPI
	}
	var settings json.RawMessage
	found = false
	for name, value := range filterFields {
		if !strings.EqualFold(name, "settings") || found {
			return false, errSMTPAPI
		}
		found, settings = true, value
	}
	if !found {
		return false, nil
	}
	var settingsFields map[string]json.RawMessage
	if json.Unmarshal(settings, &settingsFields) != nil || settingsFields == nil {
		return false, errSMTPAPI
	}
	var enable json.RawMessage
	found = false
	for name, value := range settingsFields {
		if !strings.EqualFold(name, "enable") || found {
			return false, errSMTPAPI
		}
		found, enable = true, value
	}
	if !found || strings.TrimSpace(string(enable)) == "0" {
		return false, nil
	}
	if strings.TrimSpace(string(enable)) == "1" {
		return true, nil
	}
	return false, errSMTPAPI
}
