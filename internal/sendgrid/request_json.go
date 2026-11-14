package sendgrid

import (
	"bytes"
	"encoding/json"

	"github.com/coreydaley/messagepit/internal/mailadapter"
)

// Go's JSON decoder accepts case variants of struct fields. Reject ambiguous
// typed fields while retaining case-sensitive application-defined maps.
func uniqueRequestObject(data []byte) bool {
	return uniqueObjectKeys(data, true)
}

func uniqueObjectKeys(data []byte, foldCase bool) bool {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if start, err := decoder.Token(); err != nil || start != json.Delim('{') {
		return false
	}
	seen := map[string]bool{}
	for decoder.More() {
		field, err := decoder.Token()
		name, ok := field.(string)
		key := name
		if foldCase {
			key = mailadapter.FoldJSONField(name)
		}
		if err != nil || !ok || seen[key] {
			return false
		}
		seen[key] = true
		var value json.RawMessage
		if decoder.Decode(&value) != nil {
			return false
		}
	}
	end, err := decoder.Token()
	return err == nil && end == json.Delim('}')
}

// Null and omitted values keep their existing validation semantics.
func uniqueTypedObject(data json.RawMessage) bool {
	return len(data) == 0 || bytes.Equal(bytes.TrimSpace(data), []byte("null")) || uniqueRequestObject(data)
}

// Application-defined keys are case-sensitive, but decoded duplicates are ambiguous.
func uniqueCustomArgs(data json.RawMessage) bool {
	return len(data) == 0 || bytes.Equal(bytes.TrimSpace(data), []byte("null")) || uniqueObjectKeys(data, false)
}

func uniqueTypedObjects(groups ...[]json.RawMessage) bool {
	for _, group := range groups {
		for _, item := range group {
			if !uniqueTypedObject(item) {
				return false
			}
		}
	}
	return true
}

func uniqueRequestFields(data []byte) bool {
	if !uniqueRequestObject(data) {
		return false
	}
	var root struct {
		From             json.RawMessage   `json:"from"`
		ReplyTo          json.RawMessage   `json:"reply_to"`
		ReplyToList      []json.RawMessage `json:"reply_to_list"`
		Personalizations []json.RawMessage `json:"personalizations"`
		Content          []json.RawMessage `json:"content"`
		Attachments      []json.RawMessage `json:"attachments"`
		CustomArgs       json.RawMessage   `json:"custom_args"`
	}
	if json.Unmarshal(data, &root) != nil {
		return false
	}
	if !uniqueTypedObject(root.From) || !uniqueTypedObject(root.ReplyTo) || !uniqueTypedObjects(root.ReplyToList, root.Content, root.Attachments) || !uniqueCustomArgs(root.CustomArgs) {
		return false
	}
	for _, item := range root.Personalizations {
		if !uniqueRequestObject(item) {
			return false
		}
		var fields struct {
			From       json.RawMessage   `json:"from"`
			To         []json.RawMessage `json:"to"`
			CC         []json.RawMessage `json:"cc"`
			BCC        []json.RawMessage `json:"bcc"`
			CustomArgs json.RawMessage   `json:"custom_args"`
		}
		if json.Unmarshal(item, &fields) != nil || !uniqueTypedObject(fields.From) || !uniqueTypedObjects(fields.To, fields.CC, fields.BCC) || !uniqueCustomArgs(fields.CustomArgs) {
			return false
		}
	}
	return true
}
