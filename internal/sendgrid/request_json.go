package sendgrid

import (
	"bytes"
	"encoding/json"

	"github.com/coreydaley/messagepit/internal/mailadapter"
)

// Go's JSON decoder accepts case variants of struct fields. Reject ambiguous
// outer fields while retaining case-sensitive variable names inside the model.
func uniqueRequestObject(data []byte) bool {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if start, err := decoder.Token(); err != nil || start != json.Delim('{') {
		return false
	}
	seen := map[string]bool{}
	for decoder.More() {
		field, err := decoder.Token()
		name, ok := field.(string)
		key := mailadapter.FoldJSONField(name)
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

func uniqueRequestFields(data []byte) bool {
	if !uniqueRequestObject(data) {
		return false
	}
	var root struct {
		Personalizations []json.RawMessage `json:"personalizations"`
	}
	if json.Unmarshal(data, &root) != nil {
		return false
	}
	for _, item := range root.Personalizations {
		if !uniqueRequestObject(item) {
			return false
		}
	}
	return true
}
