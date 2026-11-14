package sendgrid

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
	"golang.org/x/net/http/httpguts"
)

const maxSubstitutionBytes = 100000

var errExpandedPersonalization = errors.New("expanded email batch too large")

type preparedPersonalization struct {
	subject string
	content []content
	replies []address
}

// parseSubstitutions rejects ambiguous or unbounded input before any capture.
func parseSubstitutions(raw json.RawMessage) (*strings.Replacer, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	invalid := errors.New("invalid substitutions")
	if !utf8.Valid(raw) || !qa.ValidJSONSurrogates(raw) {
		return nil, invalid
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return nil, invalid
	}
	values := make(map[string]string)
	total := 0
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, invalid
		}
		key, ok := token.(string)
		if !ok || key == "" {
			return nil, invalid
		}
		if _, exists := values[key]; exists {
			return nil, invalid
		}
		var value *string
		if decoder.Decode(&value) != nil || value == nil {
			return nil, invalid
		}
		total += len(key) + len(*value)
		values[key] = *value
		if len(values) > mailadapter.MaxSubstitutions || total > maxSubstitutionBytes {
			return nil, invalid
		}
	}
	if end, err := decoder.Token(); err != nil || end != json.Delim('}') {
		return nil, invalid
	}
	return mailadapter.LiteralReplacer(values), nil
}

// Prepare all substitutions and validate the results before storing any email.
// The expansion budget is shared across recipients and applies in all modes.
func preparePersonalizations(msg *mailSendRequest, replies []address) ([]preparedPersonalization, error) {
	prepared := make([]preparedPersonalization, len(msg.Personalizations))
	hasSubstitutions := false
	for _, p := range msg.Personalizations {
		hasSubstitutions = hasSubstitutions || len(p.Substitutions) > 0
	}
	if !hasSubstitutions {
		if err := validateReplyAddresses(replies); err != nil {
			return nil, err
		}
		for i, p := range msg.Personalizations {
			subject := msg.Subject.value
			if p.Subject.present {
				subject = p.Subject.value
			}
			prepared[i] = preparedPersonalization{subject: subject, content: msg.Content, replies: replies}
		}
		return prepared, nil
	}
	remaining := storage.MaxEmailBatchBytes
	for i, p := range msg.Personalizations {
		replacer, err := parseSubstitutions(p.Substitutions)
		if err != nil {
			return nil, fmt.Errorf("personalizations[%d].substitutions is invalid", i)
		}
		used, perRecipient := 0, remaining/len(p.To)
		render := func(value string) (string, error) {
			result, err := mailadapter.ReplaceLiteral(replacer, value, perRecipient-used)
			if err != nil {
				return "", errExpandedPersonalization
			}
			used += len(result)
			return result, nil
		}
		subject := msg.Subject.value
		if p.Subject.present {
			subject = p.Subject.value
		}
		prepared[i].subject, err = render(subject)
		if err != nil {
			return nil, err
		}
		if prepared[i].subject == "" || !httpguts.ValidHeaderFieldValue(prepared[i].subject) {
			return nil, fmt.Errorf("personalizations[%d].subject is invalid", i)
		}
		prepared[i].replies = make([]address, len(replies))
		for j, reply := range replies {
			prepared[i].replies[j].Email, err = render(reply.Email)
			if err != nil {
				return nil, err
			}
			prepared[i].replies[j].Name, err = render(reply.Name)
			if err != nil {
				return nil, err
			}
		}
		if err := validateReplyAddresses(prepared[i].replies); err != nil {
			return nil, err
		}
		prepared[i].content = make([]content, len(msg.Content))
		for j, part := range msg.Content {
			prepared[i].content[j].Type = part.Type
			prepared[i].content[j].Value, err = render(part.Value)
			if err != nil {
				return nil, err
			}
		}
		remaining -= used * len(p.To)
	}
	return prepared, nil
}
