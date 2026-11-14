package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// Go matches JSON field names case-insensitively, so duplicate spellings of
// either security field must not silently override a stored request.
func validDeliverySecurityEnvelope(data []byte) bool {
	decoder := json.NewDecoder(bytes.NewReader(data))
	start, err := decoder.Token()
	if err != nil {
		return false
	}
	if start == nil {
		return true // Preserve existing handling of legacy null metadata.
	}
	if start != json.Delim('{') {
		return false
	}
	seenSecurity, seenUnavailable := false, false
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok {
			return false
		}
		switch {
		case strings.EqualFold(name, "DeliverySecurity"):
			if seenSecurity {
				return false
			}
			seenSecurity = true
		case strings.EqualFold(name, "DeliverySecurityUnavailable"):
			if seenUnavailable {
				return false
			}
			seenUnavailable = true
		}
		var value json.RawMessage
		if decoder.Decode(&value) != nil {
			return false
		}
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') {
		return false
	}
	_, err = decoder.Token()
	return errors.Is(err, io.EOF)
}

// UnmarshalJSON rejects ambiguous or unknown persisted options instead of
// silently treating an unrepresentable request as fully understood.
func (settings *EmailDeliverySecurity) UnmarshalJSON(data []byte) error {
	invalid := errors.New("invalid delivery security metadata")
	if len(data) > 512 {
		return invalid
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return invalid
	}
	var result EmailDeliverySecurity
	seen := make(map[string]bool, 3)
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok || seen[name] {
			return invalid
		}
		seen[name] = true
		var target **bool
		switch name {
		case "require_tls":
			target = &result.RequireTLS
		case "skip_tls_verification":
			target = &result.SkipTLSVerification
		case "dkim":
			target = &result.DKIM
		default:
			return invalid
		}
		if decoder.Decode(target) != nil {
			return invalid
		}
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') || !ValidEmailDeliverySecurity(&result) {
		return invalid
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return invalid
	}
	*settings = result
	return nil
}
