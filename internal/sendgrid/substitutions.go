package sendgrid

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
	"golang.org/x/net/http/httpguts"
)

const (
	maxSubstitutions     = 550
	maxSubstitutionBytes = 100000
)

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
		if len(values) > maxSubstitutions || total > maxSubstitutionBytes {
			return nil, invalid
		}
	}
	if end, err := decoder.Token(); err != nil || end != json.Delim('}') {
		return nil, invalid
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	// Longest keys win when tags overlap; replacement values are not expanded again.
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	pairs := make([]string, 0, len(keys)*2)
	for _, key := range keys {
		pairs = append(pairs, key, values[key])
	}
	return strings.NewReplacer(pairs...), nil
}

type boundedReplacement struct {
	strings.Builder
	limit int
}

func (b *boundedReplacement) WriteString(s string) (int, error) {
	if len(s) > b.limit-b.Len() {
		return 0, errExpandedPersonalization
	}
	return b.Builder.WriteString(s)
}

func (b *boundedReplacement) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		return 0, errExpandedPersonalization
	}
	return b.Builder.Write(p)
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
			limit := perRecipient - used
			if replacer == nil {
				if len(value) > limit {
					return "", errExpandedPersonalization
				}
				used += len(value)
				return value, nil
			}
			out := boundedReplacement{limit: limit}
			if _, err := replacer.WriteString(&out, value); err != nil {
				return "", err
			}
			used += out.Len()
			return out.String(), nil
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
