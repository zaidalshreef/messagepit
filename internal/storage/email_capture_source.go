package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/mail"
	"strings"

	"github.com/coreydaley/messagepit/internal/mailaddress"
)

const maxEmailSourceRecipientBytes = 512 << 10

// EmailCaptureSource records the declared sending domain and actual envelope.
// It is capture provenance, not proof of delivery or domain ownership.
type EmailCaptureSource struct {
	Domain     string
	Recipients []string
}

// ValidEmailSourceDomain requires a lowercase ASCII hostname, including local
// single-label names. The caller is responsible for normalizing ASCII case.
func ValidEmailSourceDomain(domain string) bool {
	if len(domain) == 0 || len(domain) > 253 {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := range label {
			c := label[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

// ValidEmailCaptureSource rejects ambiguous, oversized or noncanonical data.
func ValidEmailCaptureSource(source *EmailCaptureSource) bool {
	if source == nil {
		return true
	}
	if !ValidEmailSourceDomain(source.Domain) || len(source.Recipients) == 0 || len(source.Recipients) > MaxEmailBatchMessages {
		return false
	}
	total := 0
	seen := make(map[string]bool, len(source.Recipients))
	for _, spec := range source.Recipients {
		total += len(spec)
		if len(spec) == 0 || len(spec) > 2048 || total > maxEmailSourceRecipientBytes {
			return false
		}
		address, err := mail.ParseAddress(spec)
		if err != nil || address.Name != "" || mailaddress.Spec(address.Address) != spec {
			return false
		}
		key := mailaddress.Key(address.Address)
		if seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}

// A local copy has exactly one authoritative new envelope: either the generic
// list or the provider source, never both. Existing captures have neither.
func validEmailLocalCopy(localCopy bool, recipients []string, source *EmailCaptureSource) bool {
	if !localCopy || source != nil {
		return recipients == nil
	}
	return ValidEmailCaptureSource(&EmailCaptureSource{Domain: "local", Recipients: recipients})
}

// UnmarshalJSON prevents ambiguous stored provenance from being trusted.
func (source *EmailCaptureSource) UnmarshalJSON(data []byte) error {
	invalid := errors.New("invalid email capture source")
	// JSON escaping can expand a byte to six ASCII bytes, plus field/array syntax.
	if len(data) > 6*maxEmailSourceRecipientBytes+16384 {
		return invalid
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return invalid
	}
	var parsed EmailCaptureSource
	seen := make(map[string]bool, 2)
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok || seen[name] {
			return invalid
		}
		seen[name] = true
		switch name {
		case "Domain":
			err = decoder.Decode(&parsed.Domain)
		case "Recipients":
			err = decoder.Decode(&parsed.Recipients)
		default:
			return invalid
		}
		if err != nil {
			return invalid
		}
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') || !ValidEmailCaptureSource(&parsed) {
		return invalid
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return invalid
	}
	*source = parsed
	return nil
}

// Reject ambiguous source and stream keys, which SQLite and encoding/json
// otherwise resolve differently.
func validEmailSourceEnvelope(data []byte) bool {
	decoder := json.NewDecoder(bytes.NewReader(data))
	start, err := decoder.Token()
	if err != nil || start == nil {
		return err == nil
	}
	if start != json.Delim('{') {
		return false
	}
	sourceKeys, usernameKeys, captureTimeKeys, copyKeys, recipientKeys := 0, 0, 0, 0, 0
	canonical := true
	streamSeen := false
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok {
			return false
		}
		if strings.EqualFold(name, "Source") {
			sourceKeys++
			canonical = canonical && name == "Source"
		}
		if strings.EqualFold(name, "Username") {
			usernameKeys++
			canonical = canonical && name == "Username"
		}
		if strings.EqualFold(name, "CapturedAt") {
			captureTimeKeys++
			canonical = canonical && name == "CapturedAt"
		}
		if strings.EqualFold(name, "LocalCopy") {
			copyKeys++
			canonical = canonical && name == "LocalCopy"
		}
		if strings.EqualFold(name, "LocalCopyRecipients") {
			recipientKeys++
			canonical = canonical && name == "LocalCopyRecipients"
		}
		var value json.RawMessage
		if decoder.Decode(&value) != nil {
			return false
		}
		if strings.EqualFold(name, "EmailStream") {
			var stream string
			if streamSeen || name != "EmailStream" || bytes.Equal(bytes.TrimSpace(value), []byte("null")) ||
				json.Unmarshal(value, &stream) != nil || stream != "" && !ValidEmailStreamID(stream) {
				return false
			}
			streamSeen = true
		}
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') {
		return false
	}
	_, err = decoder.Token()
	return errors.Is(err, io.EOF) && (sourceKeys == 0 && copyKeys == 0 && recipientKeys == 0 ||
		sourceKeys <= 1 && usernameKeys <= 1 && captureTimeKeys <= 1 && copyKeys <= 1 && recipientKeys <= 1 && canonical)
}
